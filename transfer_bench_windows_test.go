package main

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// Run explicitly with -bench BenchmarkTransfer -benchtime=1x -count=5.
// Full byte comparisons, fixture creation and removal are untimed.
func BenchmarkTransfer(b *testing.B) {
	for _, c := range []struct {
		name        string
		count, size int
		tree        bool
	}{
		{"selection", 64, 256 << 10, false}, {"tree", 512, 4096, true}, {"single", 1, 64 << 20, false},
	} {
		b.Run(c.name, func(b *testing.B) {
			src := filepath.Join(b.TempDir(), "source")
			if err := os.Mkdir(src, 0700); err != nil {
				b.Fatal(err)
			}
			data := make([]byte, c.size)
			rand.New(rand.NewSource(1)).Read(data)
			var files, relatives []string
			for i := range c.count {
				rel := fmt.Sprintf("%04d.bin", i)
				if c.tree {
					rel = filepath.Join(fmt.Sprint(i%16), rel)
				}
				f := filepath.Join(src, rel)
				if err := os.MkdirAll(filepath.Dir(f), 0700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(f, data, 0600); err != nil {
					b.Fatal(err)
				}
				files = append(files, f)
				relatives = append(relatives, rel)
			}
			paths := files
			if c.tree {
				paths = []string{src}
			}
			for _, engine := range []string{"native", "parallel", "robocopy-MT8"} {
				b.Run(engine, func(b *testing.B) {
					b.StopTimer()
					for range b.N {
						dest := b.TempDir()
						out := dest
						if c.tree {
							out = filepath.Join(dest, filepath.Base(src))
						}
						for _, srcFile := range files {
							if _, err := os.ReadFile(srcFile); err != nil {
								b.Fatal(err)
							}
						}
						b.StartTimer()
						if engine == "robocopy-MT8" {
							args := []string{src, out}
							if c.tree {
								args = append(args, "/E")
							} else {
								args = append(args, relatives...)
							}
							args = append(args, "/MT:8", "/R:0", "/W:0", "/NFL", "/NDL", "/NJH", "/NJS", "/NP")
							output, err := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "robocopy.exe"), args...).CombinedOutput()
							if e, ok := err.(*exec.ExitError); err != nil && (!ok || e.ExitCode() < 0 || e.ExitCode() >= 8) {
								b.Fatalf("%v: %s", err, output)
							}
						} else {
							job := newTransferJob(paths, dest, engine, "rename")
							ctx := context.WithValue(b.Context(), progressKey{}, &copyMeter{})
							job.run(ctx, func(j *transferJob) { job = *j })
							b.ReportMetric(float64(job.PeakWorkers), "peak-workers")
							if copied, _, _ := job.counts(); copied != len(paths) {
								b.Fatal(job.Items)
							}
						}
						b.StopTimer()
						for _, rel := range relatives {
							got, err := os.ReadFile(filepath.Join(out, rel))
							if err != nil || !bytes.Equal(got, data) {
								b.Fatal(rel, err)
							}
						}
						items, err := os.ReadDir(dest)
						if err != nil || slices.ContainsFunc(items, func(d os.DirEntry) bool { return len(d.Name()) > 0 && d.Name()[0] == '.' }) {
							b.Fatal("unexpected staging artifacts", err)
						}
					}
				})
			}
		})
	}
}
