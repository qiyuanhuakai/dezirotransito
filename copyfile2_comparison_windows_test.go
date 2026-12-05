//go:build transferbench

package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"
)

// Run explicitly: go test -tags transferbench -run '^TestCopyFile2Comparison$' -count=1 -v .
func TestCopyFile2Comparison(t *testing.T) {
	runCopyComparison(t, false)
}

func TestSmartSchedulerComparison(t *testing.T) {
	runCopyComparison(t, true)
}

func runCopyComparison(t *testing.T, matched bool) {
	for _, tc := range []struct {
		name              string
		files, size, dirs int
	}{
		{"selection", 64, 256 << 10, 0}, {"tree", 512, 4096, 16}, {"media", 8, 16 << 20, 0}, {"single64", 1, 64 << 20, 0}, {"single512", 1, 512 << 20, 0}, {"sparse512", 1, 512 << 20, 0}, {"zeroTail512", 1, 512 << 20, 0}, {"mixed-roots", 36, 64 << 10, 0},
	} {
		if tc.name == "mixed-roots" && !matched {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			src := t.TempDir()
			var paths, names []string
			hashes := make(map[string][32]byte)
			rng := rand.New(rand.NewSource(945))
			for i := range tc.files {
				name := fmt.Sprintf("f%04d.bin", i)
				if tc.dirs > 0 {
					name = filepath.Join(fmt.Sprint(i%tc.dirs), name)
				}
				path := filepath.Join(src, name)
				size := tc.size
				if tc.name == "mixed-roots" {
					parent := i % 2
					if i >= 32 {
						parent += 2
						size = 16 << 20
					}
					path = filepath.Join(src, fmt.Sprint(parent), name)
				}
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				h := sha256.New()
				if tc.name == "sparse512" {
					writeSparseFixture(t, f, int64(tc.size), rng)
					_, err = f.Seek(0, io.SeekStart)
					if err == nil {
						_, err = io.Copy(h, f)
					}
				} else if tc.name == "zeroTail512" {
					out := io.MultiWriter(f, h)
					_, err = io.CopyN(out, rng, 32<<20)
					zeros := make([]byte, 1<<20)
					for n := 32 << 20; err == nil && n < tc.size; n += len(zeros) {
						_, err = out.Write(zeros)
					}
				} else {
					_, err = io.CopyN(io.MultiWriter(f, h), rng, int64(size))
				}
				if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
					t.Fatal(err)
				}
				hashes[name] = [32]byte(h.Sum(nil))
				names = append(names, name)
				paths = append(paths, path)
			}
			engines := []string{"direct", "native", "parallel"}
			if tc.files > 1 {
				engines = append(engines, "direct8")
			}
			if tc.name == "sparse512" || tc.name == "zeroTail512" {
				engines = append(engines, "direct-sparse")
			}
			rounds := 2 * len(engines)
			if matched {
				engines = []string{"smart-copyfile2", "matched-c", "parallel", "robocopy", "robocopy-mt8", "smart-copyfile2-sparse"}
				rounds = 2 * len(engines)
			}
			peaks := map[string][]int{}
			times := map[string][]float64{}
			durable := map[string][]float64{}
			if gate := os.Getenv("DEZIRO_COPY_PERF_BASELINE"); !matched && gate != "" && (!slices.Contains(engines, gate) || gate == "parallel") {
				t.Fatalf("unavailable baseline %q", gate)
			}
			var chunkFiles, zeroTails int64
			// A rotation followed by its reverse balances position and carryover.
			for round := -1; round < rounds; round++ {
				order := slices.Clone(engines)
				if round >= 0 {
					k := round % len(order)
					order = append(slices.Clone(order[k:]), order[:k]...)
					if (round/len(engines))%2 == 1 {
						slices.Reverse(order)
					}
				}
				for _, engine := range order {
					dest := t.TempDir()
					out := dest
					if tc.dirs > 0 {
						out = filepath.Join(dest, filepath.Base(src))
					}
					for _, path := range paths {
						f, err := os.Open(path)
						if err != nil {
							t.Fatal(err)
						}
						_, err = io.Copy(io.Discard, f)
						if err := errors.Join(err, f.Close()); err != nil {
							t.Fatal(err)
						}
					}
					started := time.Now()
					if engine == "direct-sparse" {
						p, err := winPath(paths[0])
						if err != nil {
							t.Fatal(err)
						}
						q, err := winPath(filepath.Join(out, names[0]))
						if err != nil {
							t.Fatal(err)
						}
						params := copyFileParams{Flags: 1 | 0x20000000}
						params.Size = uint32(unsafe.Sizeof(params))
						hr, _, _ := copyFile2.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(q)), uintptr(unsafe.Pointer(&params)))
						if uint32(hr) != 0 {
							t.Fatalf("sparse CopyFile2 returned 0x%08x", uint32(hr))
						}
					} else if engine == "direct" || engine == "direct8" {
						// Give direct callers the prepared file list. Copy to final names without application staging or telemetry.
						for i := range tc.dirs {
							if err := os.MkdirAll(filepath.Join(out, fmt.Sprint(i)), 0700); err != nil {
								t.Fatal(err)
							}
						}
						workers := 1
						if engine == "direct8" {
							workers = 8
						}
						if err := directCopySelection(src, out, names, workers); err != nil {
							t.Fatal(err)
						}
					} else {
						selected := paths
						if tc.dirs > 0 {
							selected = []string{src}
						}
						job := newTransferJob(selected, dest, engine, "rename")
						makeBatch := newTransferBatch
						if matched {
							makeBatch = smartComparisonBatch
						}
						job.runWithBatch(context.WithValue(t.Context(), progressKey{}, &copyMeter{}), func(j *transferJob) { job = *j }, makeBatch)
						if matched && round >= 0 {
							peaks[engine] = append(peaks[engine], job.PeakWorkers)
						}
						if round >= 0 && engine == "parallel" {
							chunkFiles += job.ChunkFiles
							zeroTails += job.ZeroTailFiles
						}
						if copied, _, _ := job.counts(); copied != len(selected) {
							t.Fatal(job.Items)
						}
					}
					elapsed := float64(time.Since(started)) / float64(time.Millisecond)
					if round >= 0 {
						times[engine] = append(times[engine], elapsed)
					}
					for _, name := range names {
						f, err := os.OpenFile(filepath.Join(out, name), os.O_RDWR, 0)
						if err != nil {
							t.Fatal(err)
						}
						if err := errors.Join(f.Sync(), f.Close()); err != nil {
							t.Fatal(err)
						}
					}
					if round >= 0 {
						durable[engine] = append(durable[engine], float64(time.Since(started))/float64(time.Millisecond))
					}
					for _, name := range names {
						f, err := os.OpenFile(filepath.Join(out, name), os.O_RDWR, 0)
						if err != nil {
							t.Fatal(err)
						}
						if matched && tc.name == "sparse512" && engine != "smart-copyfile2" {
							info, err := os.Lstat(filepath.Join(out, name))
							if err != nil || !sparseSource(info) {
								f.Close()
								t.Fatalf("%s did not preserve sparse output: %v", engine, err)
							}
						}
						h := sha256.New()
						_, err = io.Copy(h, f)
						if err := errors.Join(err, f.Close()); err != nil {
							t.Fatal(err)
						}
						if [32]byte(h.Sum(nil)) != hashes[name] {
							t.Fatal("content mismatch", name)
						}
					}
					if err := os.RemoveAll(dest); err != nil {
						t.Fatal(err)
					}
				}
			}
			t.Logf("kernel chunks or clones: %d; verified zero tails: %d", chunkFiles, zeroTails)
			for _, engine := range engines {
				t.Logf("%s ms %.2f", engine, times[engine])
				t.Logf("%s including target FlushFileBuffers ms %.2f", engine, durable[engine])
			}
			if matched {
				for _, engine := range engines {
					t.Logf("%s peak active copies %v", engine, peaks[engine])
				}
				baseline := "smart-copyfile2"
				if tc.name == "sparse512" {
					baseline = "smart-copyfile2-sparse"
				}
				for _, pair := range [][2]string{{"matched-c", baseline}, {"parallel", baseline}, {"robocopy", baseline}, {"robocopy", "robocopy-mt8"}, {"smart-copyfile2-sparse", "smart-copyfile2"}} {
					for _, endpoint := range []struct {
						name   string
						values map[string][]float64
					}{{"return", times}, {"flush", durable}} {
						gain, wins := pairedSavings(endpoint.values[pair[0]], endpoint.values[pair[1]])
						t.Logf("%s vs %s %s: paired median %.1f%%; wins %d/%d", pair[0], pair[1], endpoint.name, gain, wins, rounds)
					}
				}
				return
			}
			for _, engine := range engines {
				if engine != "parallel" {
					median, wins := pairedSavings(times["parallel"], times[engine])
					n := len(times[engine])
					t.Logf("smart vs %s: paired median %.1f%%; wins %d/%d", engine, median, wins, n)
					if os.Getenv("DEZIRO_COPY_PERF_BASELINE") == engine && (median < 10 || wins*4 < n*3) {
						t.Errorf("performance threshold missed against %s", engine)
					}
				}
			}
		})
	}
}

func smartComparisonBatch(parent, engine string) *transferBatch {
	if engine == "robocopy" || engine == "robocopy-mt8" {
		b := newTransferBatch(parent, "robocopy")
		if engine == "robocopy-mt8" {
			b.robo.overrideThreads = func(int, int64) int { return 8 }
		}
		return b
	}
	b := newTransferBatch(parent, "parallel")
	switch engine {
	case "parallel":
		return b
	case "matched-c":
	case "smart-copyfile2", "smart-copyfile2-sparse":
		b.copyEntry = func(ctx context.Context, src, dst string, info os.FileInfo) error {
			dir := info.IsDir()
			var flags uint32
			if !dir && engine == "smart-copyfile2-sparse" {
				flags = 0x20000000 // COPY_FILE_ENABLE_SPARSE_COPY
			}
			return copyNativeFileWithFlags(ctx, src, dst, dir, flags, -1)
		}
	default:
		panic("unknown benchmark engine: " + engine)
	}
	// Both matched arms stage into the same private directory and publish by rename.
	b.copySibling = nil
	return b
}

func pairedSavings(candidate, baseline []float64) (float64, int) {
	gains := make([]float64, len(candidate))
	wins := 0
	for i, v := range candidate {
		gains[i] = 100 * (1 - v/baseline[i])
		if gains[i] > 0 {
			wins++
		}
	}
	slices.Sort(gains)
	n := len(gains)
	return (gains[(n-1)/2] + gains[n/2]) / 2, wins
}

func directCopySelection(src, dst string, names []string, workers int) error {
	copyOne := func(name string) error {
		from, err := winPath(filepath.Join(src, name))
		if err != nil {
			return err
		}
		to, err := winPath(filepath.Join(dst, name))
		if err != nil {
			return err
		}
		return rawCopyFile2(from, to)
	}
	if workers == 1 {
		for _, name := range names {
			if err := copyOne(name); err != nil {
				return err
			}
		}
		return nil
	}
	jobs := make(chan string)
	var group sync.WaitGroup
	var first error
	var once sync.Once
	for range workers {
		group.Go(func() {
			for name := range jobs {
				if err := copyOne(name); err != nil {
					once.Do(func() { first = err })
				}
			}
		})
	}
	for _, name := range names {
		jobs <- name
	}
	close(jobs)
	group.Wait()
	return first
}

func rawCopyFile2(from, to *uint16) error {
	hr, _, _ := copyFile2.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0)
	if uint32(hr) != 0 {
		return fmt.Errorf("CopyFile2: 0x%08x", uint32(hr))
	}
	return nil
}
