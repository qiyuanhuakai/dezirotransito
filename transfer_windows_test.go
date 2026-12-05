package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWindowsCopyPreservesExistingFileAndOnlyCopiesChosenPaths(t *testing.T) {
	for _, engine := range []string{"native", "parallel", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			source, dest := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(source, "报告.txt"), "selected")
			writeFile(t, filepath.Join(source, "sibling.txt"), "other")
			writeFile(t, filepath.Join(dest, "报告.txt"), "original")
			path, skipped, err := copyEntry(t.Context(), filepath.Join(source, "报告.txt"), dest, engine, "rename")
			if err != nil || skipped || filepath.Base(path) != "报告 (2).txt" {
				t.Fatalf("copy = %q, skipped=%v, err=%v", path, skipped, err)
			}
			checkFile(t, path, "selected")
			checkFile(t, filepath.Join(dest, "报告.txt"), "original")
			if _, err := os.Stat(filepath.Join(dest, "sibling.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unselected sibling stat: %v", err)
			}
			if _, skipped, err := copyEntry(t.Context(), filepath.Join(source, "报告.txt"), dest, engine, "skip"); !skipped || err != nil {
				t.Fatalf("collision skip = %v, err=%v", skipped, err)
			}
		})
	}
}

func TestWindowsCopyOfDirectoryAndCanceledJob(t *testing.T) {
	for _, engine := range []string{"native", "parallel", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			root, target := t.TempDir(), t.TempDir()
			source := filepath.Join(root, "batch")
			if err := os.MkdirAll(filepath.Join(source, "empty"), 0700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(source, "one.txt"), "file content")
			if _, _, err := copyEntry(t.Context(), source, filepath.Join(source, "empty"), engine, "rename"); err == nil {
				t.Fatal("copy into source descendant was accepted")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, _, err := copyEntry(ctx, source, target, engine, "rename"); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
			path, _, err := copyEntry(t.Context(), source, target, engine, "rename")
			if err != nil {
				t.Fatal(err)
			}
			checkFile(t, filepath.Join(path, "one.txt"), "file content")
			if empty, err := os.ReadDir(filepath.Join(path, "empty")); err != nil || len(empty) != 0 {
				t.Fatalf("empty directory not preserved: %v, %v", empty, err)
			}
		})
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, want %q, err=%v", path, got, want, err)
	}
}

func TestWindowsEnginesSupplyByteTelemetry(t *testing.T) {
	for _, engine := range []string{"native", "parallel", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "payload.bin")
			f, err := os.Create(src)
			if err != nil {
				t.Fatal(err)
			}
			block := make([]byte, 1<<20)
			for i := range block {
				block[i] = byte(i * 17)
			}
			for range 48 {
				if _, err := f.Write(block); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			m := &copyMeter{}
			ctx := context.WithValue(t.Context(), progressKey{}, m)
			job := newTransferJob([]string{src}, t.TempDir(), engine, "rename")
			job.run(ctx, func(j *transferJob) { job = *j })
			const expected = 48 << 20
			if !job.Measured || job.BytesDone != expected || job.BytesTotal != expected || job.Items[0].Status != "copied" || m.written < expected {
				t.Fatalf("job=%+v, engine reported %d bytes", job, m.written)
			}
			m.last = time.Now().Add(-time.Second)
			m.lastBytes = 0
			p := m.sample(time.Now())
			if p.Speed <= 0 {
				t.Fatal("missing throughput")
			}
		})
	}
}

func copyEntry(ctx context.Context, source, directory, engine, conflict string) (string, bool, error) {
	parent, err := canonicalDirectory(directory)
	if err != nil {
		return "", false, err
	}
	batch := newTransferBatch(parent, engine)
	defer batch.close()
	dest, status, err := batch.entry(ctx, source, 0, conflict, false)
	return dest, status == "skipped", err
}

func TestMixedTransferOrderPreservesConflicts(t *testing.T) {
	dir := t.TempDir()
	var items []transferItem
	for _, name := range []string{"a", "b", "c", "d"} {
		path := filepath.Join(dir, name)
		writeFile(t, path, "small")
		if name == "a" || name == "c" {
			if err := os.Truncate(path, largeTransferSize); err != nil {
				t.Fatal(err)
			}
		}
		items = append(items, transferItem{Source: path})
	}
	items = append(items, items[0])
	groups := [][]int{{0, 4}, {2}, {1}, {3}}
	if prioritizeMixedRoots(t.Context(), items, groups, 1) != mixedRoots {
		t.Fatal("large inputs classified as tiny")
	}
	if prioritizeMixedRoots(t.Context(), items, [][]int{{1}, {3}}, 1) != tinyRoots {
		t.Fatal("small inputs did not qualify for wide dispatch")
	}
	if len(groups[0]) != 2 || groups[0][0] != 0 || groups[0][1] != 4 || groups[1][0] != 1 || groups[2][0] != 3 || groups[3][0] != 2 {
		t.Fatal(groups)
	}
}

func TestLateLargeRootKeepsEveryNameGroup(t *testing.T) {
	dir := t.TempDir()
	var items []transferItem
	var groups [][]int
	for i := range 137 {
		path := filepath.Join(dir, fmt.Sprintf("file-%d", i))
		writeFile(t, path, "small")
		if i == 1 || i == 125 || i == 136 {
			size := int64(largeTransferSize)
			if i == 136 {
				size *= 8
			}
			if err := os.Truncate(path, size); err != nil {
				t.Fatal(err)
			}
		}
		groups = append(groups, []int{i})
		items = append(items, transferItem{Source: path})
	}
	// A second source with the same destination name must follow its first.
	items = append(items, transferItem{Source: filepath.Join(t.TempDir(), "file-136")})
	groups[136] = append(groups[136], 137)
	if prioritizeMixedRoots(t.Context(), items, groups, 2) != mixedRoots || !slices.Equal(groups[0], []int{136, 137}) {
		t.Fatal("late group was split or not promoted", groups[0])
	}
	seen := map[int]bool{}
	previousSmall := -1
	for _, g := range groups {
		for _, i := range g {
			if seen[i] {
				t.Fatal("repeated input", i)
			}
			seen[i] = true
		}
		i := g[0]
		if i != 1 && i != 125 && i != 136 {
			if i <= previousSmall {
				t.Fatalf("small groups reordered: %d after %d", i, previousSmall)
			}
			previousSmall = i
		}
	}
	if len(seen) != len(items) {
		t.Fatalf("scheduled %d of %d inputs", len(seen), len(items))
	}
}

func TestTransferRetryPersistsActiveDuration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	dir := t.TempDir()
	job := newTransferJob([]string{path}, filepath.Join(dir, "missing"), "native", "rename")
	job.run(t.Context(), func(current *transferJob) { job = *current })
	if job.Elapsed <= 0 || job.Items[0].Status != "failed" {
		t.Fatal(job)
	}
	prior := job.Elapsed
	writeFile(t, path, "sample")
	job.Destination = dir
	job.run(t.Context(), func(current *transferJob) { job = *current })
	if job.Elapsed <= prior || job.Items[0].Status != "copied" {
		t.Fatal(job)
	}
	state := testApp(t).state
	state.Transfer = &job
	saved := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(saved, state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(saved)
	if err != nil || loaded.Transfer == nil || loaded.Transfer.Elapsed != job.Elapsed {
		t.Fatal(loaded.Transfer, err)
	}
}
