package main

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func TestRobocopyBatchSelection(t *testing.T) {
	a, b, dst := t.TempDir(), t.TempDir(), t.TempDir()
	pick := func(dir, name, value string) string {
		path := filepath.Join(dir, name)
		writeFile(t, path, value)
		return path
	}
	paths := []string{pick(a, "第一 item.txt", "one"), pick(a, "b[2].txt", "two"), pick(a, "same", "first"), pick(b, "same", "second")}
	pick(a, "not selected", "excluded")
	writeFile(t, paths[0]+":extra", "stream")
	batch := newTransferBatch(dst, "robocopy")
	job := newTransferJob(paths, dst, "robocopy", "rename")
	batch.robo.plan(t.Context(), job.Items, [][]int{{0}, {1}, {2, 3}}, dst, "rename")
	group := batch.robo.groups[paths[0]]
	if group == nil || group != batch.robo.groups[paths[1]] || len(group.names) != 2 || batch.robo.groups[paths[2]] != nil {
		t.Fatal("unexpected batching of distinct or colliding names")
	}
	sizing := newRoboScheduler(32)
	if sizing.threads(1, 512<<20) != 1 || sizing.threads(8, 128<<20) != 4 || sizing.threads(512, 2<<20) != 8 {
		t.Fatal("unexpected thread allocation")
	}
	result := runEngineTransfer(t, paths, dst, "robocopy", "rename", false)
	if good, _, _ := result.counts(); good != len(paths) {
		t.Fatal(result.Items)
	}
	checkFile(t, filepath.Join(dst, "第一 item.txt:extra"), "stream")
	checkFile(t, filepath.Join(dst, "same"), "first")
	checkFile(t, filepath.Join(dst, "same (2)"), "second")
	items, err := os.ReadDir(dst)
	if err != nil || len(items) != len(paths) {
		t.Fatal(items, err)
	}
}

func TestRobocopySeparatesLargeStreamsFromSmallFiles(t *testing.T) {
	dir, dst := t.TempDir(), t.TempDir()
	var groups [][]int
	var paths []string
	for i, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		p := filepath.Join(dir, name)
		writeFile(t, p, "small")
		if i < 2 {
			if err := os.Truncate(p, largeTransferSize); err != nil {
				t.Fatal(err)
			}
		}
		paths = append(paths, p)
		groups = append(groups, []int{i})
	}
	r := newRoboScheduler(8)
	job := newTransferJob(paths, dst, "robocopy", "rename")
	order := r.plan(t.Context(), job.Items, groups, dst, "rename")
	big, small := r.groups[paths[0]], r.groups[paths[2]]
	if big == small || len(big.names) != 2 || len(small.names) != 6 || r.concurrentGroups != 2 || order[0][0] != 0 || order[1][0] != 2 {
		t.Fatal("both size classes must have an independent leader", order)
	}
}

func TestRobocopyCpuAndBatchLimits(t *testing.T) {
	for _, tc := range []struct {
		cpus, groups, files int
		bytes               int64
		want                int
	}{
		{2, 1, 512, 2 << 20, 4}, {8, 1, 512, 2 << 20, 16}, {24, 1, 512, 2 << 20, 32}, {24, 4, 128, 8 << 20, 8},
		{2, 4, 128, 8 << 20, 4}, {24, 1, 2, 128 << 20, 2}, {24, 1, 0, 0, 1},
	} {
		r := newRoboScheduler(tc.cpus)
		r.concurrentGroups = tc.groups
		if got := r.threads(tc.files, tc.bytes); got != tc.want {
			t.Fatalf("%+v got %d", tc, got)
		}
	}
}
func TestRobocopyStartsBothSizesInFirstWave(t *testing.T) {
	for _, largeFirst := range []bool{false, true} {
		dst := t.TempDir()
		var paths []string
		var groups [][]int
		for i, letter := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
			p := filepath.Join(t.TempDir(), letter)
			writeFile(t, p, "small")
			if (i == 7) != largeFirst {
				if err := os.Truncate(p, largeTransferSize); err != nil {
					t.Fatal(err)
				}
			}
			paths = append(paths, p)
			groups = append(groups, []int{i})
		}
		r := newRoboScheduler(8)
		j := newTransferJob(paths, dst, "robocopy", "rename")
		order := r.plan(t.Context(), j.Items, groups, dst, "rename")
		if len(order) != 8 || order[0][0] != 0 || order[1][0] != 7 {
			t.Fatal(order)
		}
	}
}

func TestRobocopyLargeStreamBudgetByStorage(t *testing.T) {
	r := newRoboScheduler(24)
	r.concurrentGroups = 1
	for _, tt := range []struct {
		profile seekProfile
		want    int
	}{{seekFast, 8}, {seekRotational, 4}, {seekRemote, 4}, {seekUnknown, 4}} {
		r.storage = func() seekProfile { return tt.profile }
		if got := r.threads(16, 1<<30); got != tt.want {
			t.Fatalf("profile %v got %d, want %d", tt.profile, got, tt.want)
		}
	}
}

func TestRobocopyCanceledBeforePublish(t *testing.T) {
	source := filepath.Join(t.TempDir(), "file")
	writeFile(t, source, "original")
	dest := t.TempDir()
	b := newTransferBatch(dest, "robocopy")
	ctx, cancel := context.WithCancel(t.Context())
	// Stop an admitted item before its child process starts.
	var releases []func()
	for range b.limit {
		one, err := b.acquire(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, one)
	}
	done := make(chan error, 1)
	go func() { _, _, err := b.entry(ctx, source, 0, "rename", false); done <- err }()
	cancel()
	err := <-done
	for _, release := range releases {
		release()
	}
	b.close()
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkFile(t, source, "original")
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestRobocopyPreservesSparseInMixedSelectionsAndTrees(t *testing.T) {
	if !roboHasSparseSwitch() {
		t.Skip("installed Robocopy lacks /SPARSE")
	}
	src := t.TempDir()
	sparse, plain := filepath.Join(src, "holes"), filepath.Join(src, "plain")
	f, err := os.Create(sparse)
	if err != nil {
		t.Fatal(err)
	}
	writeSparseFixture(t, f, 32<<20, rand.New(rand.NewSource(9)))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, plain, "regular")
	for _, paths := range [][]string{{plain, sparse}, {src}} {
		dest := t.TempDir()
		job := runEngineTransfer(t, paths, dest, "robocopy", "rename", false)
		if copied, _, _ := job.counts(); copied != len(paths) {
			t.Fatal(job.Items)
		}
		if len(paths) == 1 {
			dest = filepath.Join(dest, filepath.Base(src))
		}
		for _, name := range []string{"holes", "plain"} {
			info, err := os.Lstat(filepath.Join(dest, name))
			if err != nil || sparseSource(info) != (name == "holes") {
				t.Fatalf("unexpected sparse attribute: %s, %v", name, err)
			}
		}
	}
}
