//go:build transferbench

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirotransito/internal/wincopy"
)

// A persistent process lets the same driver time different revisions without charging
// process startup to either engine. Each request runs the normal transfer entry point.
func TestEngineComparisonWorker(t *testing.T) {
	if os.Getenv("DEZIRO_ENGINE_WORKER") != "1" {
		t.Skip("run through compare_engines.py")
	}
	input := bufio.NewScanner(os.Stdin)
	input.Buffer(make([]byte, 4096), 16<<20)
	for input.Scan() {
		var q struct {
			Paths                     []string
			Destination, Engine       string
			WindowMode, TracePath     string
			Move                      bool
			Threads, Processes        int
			NativeWidth, Width        int
			Trace, Trial, NativeTrial bool
			TraceWindow, AdaptiveIOCP bool
			RequestMiB, IOCPDepth     uint32
		}
		if err := json.Unmarshal(input.Bytes(), &q); err != nil {
			t.Fatal(err)
		}
		ctx := context.WithValue(t.Context(), progressKey{}, &copyMeter{})
		var mu sync.Mutex
		live, peak := 0, 0
		histogram := map[int]int{}
		start := time.Now()
		job := newTransferJob(q.Paths, q.Destination, q.Engine, "rename")
		job.Move = q.Move
		job.AdaptiveIOCP = q.AdaptiveIOCP
		job.WindowMode = q.WindowMode
		if q.WindowMode != "" || (q.RequestMiB > 0 && q.IOCPDepth == 0) {
			job.IndependentIO = false
		}
		update := func(j *transferJob) { job = *j }
		var window wincopy.StreamWindow
		var largestStart, ninetyDone time.Duration
		if q.TracePath != "" && q.Engine == "parallel" {
			finished := 0
			job.runWithBatch(ctx, update, func(parent, engine string) *transferBatch {
				b := newTransferBatch(parent, engine)
				copyFile := b.copySibling
				b.copySibling = func(ctx context.Context, src, name, conflict string, size int64) (string, string, error) {
					if src == q.TracePath {
						largestStart = time.Since(start)
					}
					dst, status, err := copyFile(ctx, src, name, conflict, size)
					mu.Lock()
					finished++
					if finished == (len(q.Paths)*9+9)/10 {
						ninetyDone = time.Since(start)
					}
					mu.Unlock()
					return dst, status, err
				}
				return b
			})
		} else if q.TraceWindow {
			if q.Engine != "parallel" || len(q.Paths) != 1 {
				t.Fatal("chunk window requires one C input")
			}
			job.runWithBatch(ctx, update, func(parent, engine string) *transferBatch {
				b := newTransferBatch(parent, engine)
				b.copySibling = func(ctx context.Context, src, name, conflict string, size int64) (string, string, error) {
					if planned := b.takeStreamWindow(size); planned != nil {
						defer b.wideStream.Store(false)
						window = *planned
					}
					window.RequestMiB = q.RequestMiB
					if q.IOCPDepth != 0 {
						window.Limit = q.IOCPDepth
					}
					return b.copyLooseWithWindow(ctx, src, name, conflict, size, &window)
				}
				return b
			})
		} else if q.Width > 0 && q.Engine == "parallel" {
			job.runWithBatch(ctx, update, func(parent, engine string) *transferBatch {
				b := newTransferBatch(parent, engine)
				b.storage = func() seekProfile { return seekUnknown }
				b.roots, b.limit, b.largeLimit, b.ceiling = q.Width, q.Width, q.Width, q.Width
				return b
			})
		} else if q.Engine == "matched-c" {
			job.runWithBatch(ctx, update, smartComparisonBatch)
		} else if (q.NativeWidth > 0 || q.NativeTrial) && q.Engine == "native" {
			job.runWithBatch(ctx, update, func(parent, engine string) *transferBatch {
				b := newTransferBatch(parent, engine)
				b.nativeOnce.Do(func() {
					if q.NativeTrial {
						// The first NTFS sweep used a single 16-file budget with two large slots.
						b.roots = min(16, max(2, runtime.GOMAXPROCS(0)))
						width, large := 4, 1
						switch b.storage() {
						case seekRemote:
							width = 8
						case seekRotational:
							width = 2
						case seekFast:
							width, large = 16, 2
						}
						b.limit = min(width, b.roots)
						b.ceiling, b.largeLimit = b.limit, min(b.limit, large)
					} else {
						b.roots, b.ceiling, b.limit, b.largeLimit = q.NativeWidth, q.NativeWidth, q.NativeWidth, q.NativeWidth
					}
				})
				return b
			})
		} else if (q.Processes > 0 || q.Trace || q.Trial) && q.Engine == "robocopy" {
			job.runWithBatch(ctx, update, func(parent, engine string) *transferBatch {
				b := newTransferBatch(parent, engine)
				if q.Trial && q.Processes == 0 {
					q.Processes = min(4, max(1, runtime.GOMAXPROCS(0)/4))
				}
				if q.Processes > 0 {
					b.robo.processes = q.Processes
					b.robo.concurrentGroups = q.Processes
					b.limit, b.largeLimit, b.ceiling = q.Processes, q.Processes, q.Processes
				}
				if q.Threads > 0 {
					b.robo.overrideThreads = func(int, int64) int { return q.Threads }
				} else if q.Trial {
					// Reproduce the original sweep with an unclamped per-group CPU share.
					b.robo.overrideThreads = func(files int, size int64) int {
						if files < 2 {
							return 1
						}
						limit := max(1, b.robo.cpuBudget/b.robo.concurrentGroups)
						if size/int64(files) >= 8<<20 {
							limit = min(4, limit)
						}
						return min(files, limit)
					}
				}
				if q.Trace {
					b.robo.observeProcess = func(started bool, threads int) {
						mu.Lock()
						defer mu.Unlock()
						if started {
							live++
							peak = max(peak, live)
							histogram[threads]++
						} else {
							live--
						}
					}
				}
				return b
			})
		} else {
			job.run(ctx, update)
		}
		elapsed := time.Since(start)
		count, _, _ := job.counts()
		if count != len(q.Paths) {
			t.Fatal(job.Items)
		}
		result := map[string]any{"ms": float64(elapsed) / float64(time.Millisecond), "peak": job.PeakWorkers, "iocp_files": job.IOCPFiles, "zero_files": job.ZeroTailFiles, "chunk_files": job.ChunkFiles}
		if q.TracePath != "" && q.Engine == "parallel" {
			if largestStart == 0 || ninetyDone == 0 {
				t.Fatal("missing tail timings")
			}
			result["largest_dispatch_ms"] = float64(largestStart) / float64(time.Millisecond)
			result["last_tenth_ms"] = float64(elapsed-ninetyDone) / float64(time.Millisecond)
		}
		if q.TraceWindow {
			result["pool_blocks"], result["ready_peak"], result["read_ops"], result["write_ops"] = window.PoolPeak, window.ReadyPeak, window.ReadOps, window.WriteOps
			result["zero_bytes"] = window.ZeroBytes
			result["rechecks"], result["switches"] = window.Rechecks, window.Switches
			result["pending_bytes_peak"] = window.PendingBytesPeak
			result["block_mib"] = window.BlockMiB
			result["peak_request_mib"] = window.PeakRequestMiB
			result["pending_peak"] = window.Peak
			result["settled_depth"] = window.Settled
		}
		if q.Trace {
			result["live_peak"], result["threads"] = peak, histogram
		}
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			t.Fatal(err)
		}
	}
	if err := input.Err(); err != nil {
		t.Fatal(err)
	}
}
