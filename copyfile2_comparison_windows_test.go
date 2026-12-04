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
	for _, tc := range []struct {
		name              string
		files, size, dirs int
	}{
		{"selection", 64, 256 << 10, 0}, {"tree", 512, 4096, 16}, {"media", 8, 16 << 20, 0}, {"single64", 1, 64 << 20, 0}, {"single512", 1, 512 << 20, 0}, {"sparse512", 1, 512 << 20, 0}, {"zeroTail512", 1, 512 << 20, 0},
	} {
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
					_, err = io.CopyN(io.MultiWriter(f, h), rng, int64(tc.size))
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
			times := map[string][]float64{}
			durable := map[string][]float64{}
			if gate := os.Getenv("DEZIRO_COPY_PERF_BASELINE"); gate != "" && (!slices.Contains(engines, gate) || gate == "parallel") {
				t.Fatalf("unavailable baseline %q", gate)
			}
			var chunkFiles, zeroTails int64
			// A rotation followed by its reverse balances position and carryover.
			for round := -1; round < 2*len(engines); round++ {
				order := slices.Clone(engines)
				if round >= 0 {
					k := round % len(order)
					order = append(slices.Clone(order[k:]), order[:k]...)
					if round >= len(engines) {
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
						job.run(context.WithValue(t.Context(), progressKey{}, &copyMeter{}), func(j *transferJob) { job = *j })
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
			for _, engine := range engines {
				if engine != "parallel" {
					var gains []float64
					wins := 0
					for i, v := range times["parallel"] {
						gain := 100 * (1 - v/times[engine][i])
						gains = append(gains, gain)
						if gain > 0 {
							wins++
						}
					}
					slices.Sort(gains)
					n := len(gains)
					median := (gains[(n-1)/2] + gains[n/2]) / 2
					t.Logf("smart vs %s: paired median %.1f%%; wins %d/%d", engine, median, wins, n)
					if os.Getenv("DEZIRO_COPY_PERF_BASELINE") == engine && (median < 10 || wins*4 < n*3) {
						t.Errorf("performance threshold missed against %s", engine)
					}
				}
			}
		})
	}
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
