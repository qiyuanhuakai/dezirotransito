package main

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func runTestTransfer(t *testing.T, paths []string, dest, conflict string, move bool) *transferJob {
	t.Helper()
	return runEngineTransfer(t, paths, dest, "parallel", conflict, move)
}

func runEngineTransfer(t *testing.T, paths []string, dest, engine, conflict string, move bool) *transferJob {
	t.Helper()
	job := newTransferJob(paths, dest, engine, conflict)
	job.Move = move
	ctx := context.WithValue(t.Context(), progressKey{}, &copyMeter{})
	job.run(ctx, func(j *transferJob) { job = *j })
	return &job
}

func TestParallelSelectionAndMove(t *testing.T) {
	source, dest := t.TempDir(), t.TempDir()
	var paths []string
	for i := range 40 {
		dir := filepath.Join(source, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("p%d", i%32)
		path := filepath.Join(dir, name)
		writeFile(t, path, fmt.Sprint(i))
		paths = append(paths, path)
	}
	job := runTestTransfer(t, paths, dest, "skip", false)
	done, skip, attention := job.counts()
	if done != 32 || skip != 8 || attention != 0 || job.BytesDone != job.BytesTotal {
		t.Fatal(job)
	}
	for i, item := range job.Items[:32] {
		checkFile(t, item.Destination, fmt.Sprint(i))
	}
	existing, err := sourceIdentity(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	job = runTestTransfer(t, paths, dest, "rename", true)
	for i, item := range job.Items {
		if item.Status != "moved" {
			t.Fatal(item)
		}
		checkFile(t, item.Destination, fmt.Sprint(i))
		if _, err := os.Lstat(item.Source); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	moved, err := sourceIdentity(job.Items[0].Destination)
	if err != nil || existing != moved {
		t.Fatal("same-volume identity lost", err)
	}
}

func TestCrossVolumeFallbackAndStreams(t *testing.T) {
	parent, dest := t.TempDir(), t.TempDir()
	source := filepath.Join(parent, "tree")
	if err := os.MkdirAll(filepath.Join(source, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "a")
	writeFile(t, file, "primary")
	writeFile(t, file+":note", "stream")
	writeFile(t, source+":note", "dir stream")
	if err := os.Chmod(file, 0400); err != nil {
		t.Fatal(err)
	}
	b := newTransferBatch(dest, "parallel")
	defer b.close()
	b.rename = func(string, string) error { return windows.ERROR_NOT_SAME_DEVICE }
	target, status, err := b.entry(t.Context(), source, 0, "rename", true)
	if err != nil || status != "moved" {
		t.Fatal(status, err)
	}
	checkFile(t, filepath.Join(target, "a"), "primary")
	checkFile(t, filepath.Join(target, "a")+":note", "stream")
	checkFile(t, target+":note", "dir stream")
	if _, err := os.Lstat(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestMoveCleanupKeepsChangedFiles(t *testing.T) {
	for _, scenario := range []string{"mismatch", "replacement", "new-child", "locked", "canceled", "stream"} {
		t.Run(scenario, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			s, d := filepath.Join(src, "f"), filepath.Join(dst, "f")
			writeFile(t, s, "abc")
			writeFile(t, d, "abc")
			srcID, err := sourceIdentity(s)
			if err != nil {
				t.Fatal(err)
			}
			manifest := map[string]fileIdentity{".": srcID}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch scenario {
			case "mismatch":
				writeFile(t, d, "xyz")
			case "replacement":
				if err := os.Rename(s, s+".old"); err != nil {
					t.Fatal(err)
				}
				writeFile(t, s, "abc")
			case "new-child":
				s, d = src, dst
				writeFile(t, filepath.Join(s, "new"), "keep")
				id, err := sourceIdentity(s)
				if err != nil {
					t.Fatal(err)
				}
				manifest = map[string]fileIdentity{".": id, "f": srcID}
			case "locked":
				f, err := os.Open(s)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
			case "canceled":
				cancel()
			case "stream":
				writeFile(t, s+":x", "123")
				writeFile(t, d+":x", "456")
				id, err := sourceIdentity(s)
				if err != nil {
					t.Fatal(err)
				}
				manifest["."] = id
			}
			batch := newTransferBatch(dst, "parallel")
			if err := batch.cleanMovedTree(ctx, s, d, manifest); err == nil {
				t.Fatal("expected source retained")
			}
			if scenario == "new-child" {
				checkFile(t, filepath.Join(s, "new"), "keep")
			} else {
				checkFile(t, s, "abc")
			}
		})
	}
}

func TestParallelBudgetAndCancellation(t *testing.T) {
	b := newTransferBatch(t.TempDir(), "parallel")
	big1, _ := b.acquire(t.Context(), 64<<20)
	defer big1()
	big2, _ := b.acquire(t.Context(), 64<<20)
	defer big2()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := b.acquire(ctx, 64<<20); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	release, err := b.acquire(t.Context(), 1024)
	if err != nil {
		t.Fatal(err)
	}
	release()
	b.window = time.Now().Add(-time.Second)
	b.completions = b.limit
	start := b.limit
	release, _ = b.acquire(t.Context(), 1)
	release()
	if b.limit != min(start+4, b.ceiling) {
		t.Fatal("did not expand", b.limit)
	}
	b.window = time.Now().Add(-time.Second)
	b.completions = b.limit
	b.lastRate = 1e8
	release, _ = b.acquire(t.Context(), 1)
	release()
	if b.limit >= start+4 {
		t.Fatal("did not back off", b.limit)
	}
}

func TestTransferMigrationAndInterruptedMove(t *testing.T) {
	state := shelfState{Preferences: defaultPreferences()}
	state.Preferences.Engine = "robocopy"
	state.Transfer = &transferJob{Move: true, Active: true, Engine: "robocopy", Items: []transferItem{{Status: "copying"}, {Status: "moved"}}}
	path := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(path, state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	job := loaded.Transfer
	if job.Engine != "robocopy" || loaded.Preferences.Engine != "robocopy" || job.Active || job.retryable() || job.Items[0].Status != "interrupted" || job.Items[1].Status != "moved" {
		t.Fatal(job, loaded.Preferences.Engine)
	}
}

func TestMovingFolderUpdatesShelfAndTags(t *testing.T) {
	a := testApp(t)
	root := t.TempDir()
	src := filepath.Join(root, "A")
	child := filepath.Join(src, "report")
	dest := filepath.Join(root, "B")
	a.state.add([]string{src, child})
	if err := a.state.saveTag("", "work", []string{child}); err != nil {
		t.Fatal(err)
	}
	a.shelfSelection().Add(pathKey(child))
	job := &transferJob{Move: true, Items: []transferItem{{Source: src, Destination: dest, Status: "moved"}}}
	a.applyMovedPaths(nil, job)
	newChild := filepath.Join(dest, "report")
	if a.state.Entries[1].Path != newChild || a.state.tagsForPath(pathKey(newChild)) != "#work" || !a.shelfSelection().Has(pathKey(newChild)) {
		t.Fatal(a.state.Entries, a.state.Tags)
	}
}

func TestRetainedMoveAndRetryOfFailedCopy(t *testing.T) {
	srcRoot, dest := t.TempDir(), t.TempDir()
	src := filepath.Join(srcRoot, "a")
	writeFile(t, src, "source")
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	b := newTransferBatch(dest, "parallel")
	defer b.close()
	b.rename = func(string, string) error { return windows.ERROR_NOT_SAME_DEVICE }
	item := b.transfer(t.Context(), transferItem{Source: src}, 0, "rename", true)
	f.Close()
	if item.Status != "retained" || !item.finished() {
		t.Fatal(item)
	}
	checkFile(t, item.Destination, "source")
	checkFile(t, src, "source")
	second := filepath.Join(srcRoot, "b")
	job := runTestTransfer(t, []string{src, second}, dest, "rename", false)
	if job.Items[1].Status != "failed" {
		t.Fatal(job)
	}
	firstDest := job.Items[0].Destination
	writeFile(t, second, "retry")
	job.run(t.Context(), func(j *transferJob) { job = j })
	if job.Items[0].Destination != firstDest || job.Items[1].Status != "copied" {
		t.Fatal(job)
	}
	checkFile(t, job.Items[1].Destination, "retry")
}

func TestMoveFolderSkipsNestedSelection(t *testing.T) {
	src := filepath.Join(t.TempDir(), "tree")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "file")
	writeFile(t, file, "nested")
	job := runTestTransfer(t, []string{file, src}, t.TempDir(), "rename", true)
	if job.Items[0].Status != "skipped" || job.Items[1].Status != "moved" || job.BytesTotal != 0 {
		t.Fatal(job)
	}
	checkFile(t, filepath.Join(job.Items[1].Destination, "file"), "nested")
}

// Supply a second writable filesystem to exercise the actual Windows rename error.
func TestMoveBetweenVolumes(t *testing.T) {
	other := os.Getenv("DEZIRO_TRANSFER_TEST_VOLUME")
	if other == "" {
		t.Skip("set DEZIRO_TRANSFER_TEST_VOLUME to a second writable filesystem")
	}
	remote, err := os.MkdirTemp(other, "deziro-move-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(remote); err != nil {
			t.Error(err)
		}
	})
	local := t.TempDir()
	for _, engine := range []string{"parallel", "native", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			for _, pair := range [][2]string{{local, remote}, {remote, local}} {
				for _, tree := range []bool{false, true} {
					name := "payload.bin"
					if tree {
						name = "folder"
					}
					src := filepath.Join(pair[0], name)
					rel := "."
					if tree {
						rel = "a.bin"
						if err := os.MkdirAll(filepath.Join(src, "empty"), 0700); err != nil {
							t.Fatal(err)
						}
					}
					writeFile(t, filepath.Join(src, rel), "verified bytes")
					if !tree {
						copyJob := runEngineTransfer(t, []string{src}, pair[1], engine, "rename", false)
						if item := copyJob.Items[0]; item.Status != "copied" {
							t.Fatalf("cross-volume copy %+v", item)
						} else {
							checkFile(t, item.Destination, "verified bytes")
							if err := os.Remove(item.Destination); err != nil {
								t.Fatal(err)
							}
						}
					}
					job := runEngineTransfer(t, []string{src}, pair[1], engine, "rename", true)
					item := job.Items[0]
					if item.Status != "moved" || job.BytesTotal <= 0 {
						t.Fatalf("cross-volume move %+v; copied bytes %d", item, job.BytesTotal)
					}
					checkFile(t, filepath.Join(item.Destination, rel), "verified bytes")
					if tree {
						if stat, err := os.Stat(filepath.Join(item.Destination, "empty")); err != nil || !stat.IsDir() {
							t.Fatal("missing directory", err)
						}
					}
					if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
						t.Fatal(src, err)
					}
					if err := os.RemoveAll(item.Destination); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestCancellationBeforePublish(t *testing.T) {
	src := filepath.Join(t.TempDir(), "f")
	dest := t.TempDir()
	writeFile(t, src, "keep source")
	b := newTransferBatch(dest, "parallel")
	b.publishMu.Lock()
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan transferItem, 1)
	go func() { finished <- b.transfer(ctx, transferItem{Source: src}, 0, "rename", false) }()
	deadline := time.Now().Add(5 * time.Second)
	staged := false
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(dest, ".dezirotransito-*"))
		if len(files) > 0 {
			staged = true
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	b.publishMu.Unlock()
	item := <-finished
	b.close()
	if !staged || item.Status != "canceled" {
		t.Fatal("staged", staged, item)
	}
	checkFile(t, src, "keep source")
	files, err := os.ReadDir(dest)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestDenseCollisionUsesFirstAvailableSuffix(t *testing.T) {
	dst := t.TempDir()
	for i := 1; i <= 84; i++ {
		if i == 37 {
			continue
		}
		name := fmt.Sprintf("note (%d).bin", i)
		if i == 1 {
			name = "note.bin"
		}
		writeFile(t, filepath.Join(dst, name), "existing")
	}
	src := filepath.Join(t.TempDir(), "note.bin")
	writeFile(t, src, "new")
	job := runEngineTransfer(t, []string{src}, dst, "parallel", "rename", false)
	item := job.Items[0]
	if item.Status != "copied" || filepath.Base(item.Destination) != "note (37).bin" {
		t.Fatal(item)
	}
	checkFile(t, item.Destination, "new")
	checkFile(t, filepath.Join(dst, "note (38).bin"), "existing")
}

func TestSeekPenaltyConstrainsSelfCopy(t *testing.T) {
	b := newTransferBatch(t.TempDir(), "parallel")
	b.storage = func() seekProfile { return seekRotational }
	b.primeDirectory()
	if b.limit > 4 || b.ceiling > 4 || b.largeLimit != 1 {
		t.Fatal("rotational device exceeded budget", b.limit, b.ceiling, b.largeLimit)
	}
}

func TestOnlyOneLargeStreamUsesWideQueue(t *testing.T) {
	b := newTransferBatch(t.TempDir(), "parallel")
	b.storage = func() seekProfile { return seekFast }
	if b.takeStreamWindow(10<<30) != nil {
		t.Fatal("legacy/default job expanded its queue")
	}
	for _, tc := range []struct {
		mode     string
		requests uint32
		adaptive bool
	}{{"256", 16, false}, {"512", 32, false}, {"1024", 64, false}, {"adaptive", 64, true}} {
		b.windowMode = tc.mode
		w := b.takeStreamWindow(10 << 30)
		if w == nil || w.Limit != tc.requests || w.Adaptive != tc.adaptive {
			t.Fatal(tc, w)
		}
		b.wideStream.Store(false)
	}
	b.windowMode = "1024"
	if b.takeStreamWindow(1<<29) != nil {
		t.Fatal("small stream took the large window")
	}
	if first := b.takeStreamWindow(10 << 30); first == nil || first.Limit < 16 {
		t.Fatal(first)
	}
	if b.takeStreamWindow(10<<30) != nil {
		t.Fatal("two files acquired the expanded window")
	}
	b.wideStream.Store(false)
	b.storage = func() seekProfile { return seekRotational }
	if b.takeStreamWindow(10<<30) != nil {
		t.Fatal("rotating volume acquired the expanded window")
	}
}

func TestSingleCopyFile2SubmitsOnce(t *testing.T) {
	src := filepath.Join(t.TempDir(), "one.bin")
	writeFile(t, src, "one system copy")
	dest := t.TempDir()
	job := newTransferJob([]string{src}, dest, "native", "rename")
	calls := 0
	job.runWithBatch(t.Context(), func(j *transferJob) { job = *j }, func(parent, engine string) *transferBatch {
		b := newTransferBatch(parent, engine)
		b.storage = func() seekProfile { t.Error("unexpected storage query for one file"); return seekUnknown }
		copyEntry := b.copyEntry
		b.copyEntry = func(ctx context.Context, src, dst string, info os.FileInfo) error {
			calls++
			return copyEntry(ctx, src, dst, info)
		}
		return b
	})
	if calls != 1 || job.PeakWorkers != 1 || job.Items[0].Status != "copied" {
		t.Fatal(calls, job)
	}
	checkFile(t, job.Items[0].Destination, "one system copy")
}

func TestSettingsCopyFile2UsesOwnAdmissionPolicy(t *testing.T) {
	dir, dest := t.TempDir(), t.TempDir()
	b := newTransferBatch(dest, "native")
	if b.roots < 2 || b.ceiling != 1 || b.copySibling != nil {
		t.Fatalf("unexpected CopyFile2 policy: roots %d, ceiling %d", b.roots, b.ceiling)
	}
	b.storage = func() seekProfile { return seekRotational }
	b.prepareNative()
	if b.limit != 2 || b.largeLimit != 1 {
		t.Fatal("unexpected disk budget", b.limit, b.largeLimit)
	}
	var paths []string
	for i := range 48 {
		p := filepath.Join(dir, fmt.Sprint(i))
		writeFile(t, p, "copy with the saved native setting")
		paths = append(paths, p)
	}
	j := runEngineTransfer(t, paths, dest, "native", "rename", false)
	copied, _, _ := j.counts()
	if copied != len(paths) || j.PeakWorkers < 2 || j.PeakWorkers > b.roots {
		t.Fatal(j)
	}
	for _, p := range paths {
		checkFile(t, filepath.Join(dest, filepath.Base(p)), "copy with the saved native setting")
	}
}

func TestMissingNamePredecessor(t *testing.T) {
	for _, engine := range []string{"parallel", "native", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			var paths []string
			for i := range 3 {
				path := filepath.Join(t.TempDir(), "note.bin")
				if i != 1 {
					writeFile(t, path, fmt.Sprint(i))
				}
				paths = append(paths, path)
			}
			dst := t.TempDir()
			job := runEngineTransfer(t, paths, dst, engine, "rename", false)
			if done, _, failed := job.counts(); done != 2 || failed != 1 {
				t.Fatal(job.Items)
			}
			checkFile(t, filepath.Join(dst, "note.bin"), "0")
			checkFile(t, filepath.Join(dst, "note (2).bin"), "2")
		})
	}
}

func TestRobocopyIsolatesLockedMember(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	var paths []string
	for i := range 32 {
		path := filepath.Join(src, fmt.Sprintf("item-%02d.bin", i))
		writeFile(t, path, fmt.Sprint(i))
		paths = append(paths, path)
	}
	p, _ := windows.UTF16PtrFromString(paths[5])
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	job := newTransferJob(paths, dst, "robocopy", "rename")
	var launches atomic.Int32
	job.runWithBatch(t.Context(), func(j *transferJob) { job = *j }, func(parent, engine string) *transferBatch {
		b := newTransferBatch(parent, engine)
		b.robo.observeProcess = func(started bool, threads int) {
			if started {
				launches.Add(1)
			}
		}
		return b
	})
	if done, _, failed := job.counts(); done != 31 || failed != 1 || launches.Load() > 13 {
		t.Fatalf("copied %d, failed %d, processes %d", done, failed, launches.Load())
	}
	for i, path := range paths {
		dest := filepath.Join(dst, filepath.Base(path))
		if i == 5 {
			if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		} else {
			checkFile(t, dest, fmt.Sprint(i))
		}
	}
	t.Logf("started %d Robocopy processes", launches.Load())
}

// A staged sibling waiting for its name must leave the only I/O permit
// available to an earlier input. Cancellation must discard its private file.
func TestOrderedSiblingReleasesPermit(t *testing.T) {
	for _, cancelBeforePublish := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelBeforePublish), func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "note.bin")
			dst := t.TempDir()
			writeFile(t, src, "data")
			b := newTransferBatch(dst, "parallel")
			b.independentIO = true
			b.limit = 1
			previous := make(chan struct{})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			ctx = context.WithValue(ctx, nameTurnKey{}, nameTurn{previous: previous})
			done := make(chan error, 1)
			go func() {
				_, _, err := b.copyLoose(ctx, src, "note.bin", "rename", 4)
				done <- err
			}()
			for {
				files, err := os.ReadDir(dst)
				if err != nil {
					t.Fatal(err)
				}
				if len(files) > 0 {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("returned before staging: %v", err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(time.Millisecond):
				}
			}
			release, err := b.acquire(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			release()
			if cancelBeforePublish {
				cancel()
			} else {
				close(previous)
			}
			err = <-done
			if cancelBeforePublish {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				files, e := os.ReadDir(dst)
				if e != nil || len(files) != 0 {
					t.Fatalf("remaining files %v, error %v", files, e)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				checkFile(t, filepath.Join(dst, "note.bin"), "data")
			}
		})
	}
}
