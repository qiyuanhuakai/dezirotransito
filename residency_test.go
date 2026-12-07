package main

import (
	"context"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

func TestIdleGCPolicyRestoresOriginalSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows working set")
	}
	a := testApp(t)
	originalPercent := debug.SetGCPercent(77)
	originalLimit := debug.SetMemoryLimit(512 << 20)
	defer func() {
		a.stopIdle()
		debug.SetMemoryLimit(originalLimit)
		debug.SetGCPercent(originalPercent)
	}()
	for _, resume := range []func(){a.stopIdle, a.beginBackgroundWork} {
		a.enterIdleGC()
		a.enterIdleGC()
		if a.idleGC == nil || debug.SetMemoryLimit(-1) > 512<<20 {
			t.Fatal("lost process limit")
		}
		resume()
		if a.idleGC != nil || debug.SetMemoryLimit(-1) != 512<<20 || debug.SetGCPercent(77) != 77 {
			t.Fatal("GC policy not restored")
		}
	}
	if !a.idleDeferred {
		t.Fatal("background work should defer idle cleanup")
	}
}

func TestCanceledProbeWorkersDrainAndExit(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer close(a.shutdown)
	a.probes = make(chan *fileProbe, 64)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 128 {
		a.probes <- &fileProbe{ctx: ctx}
		a.startProbeWorker()
		if a.probeWorkers.Load() > 2 {
			t.Fatal("too many outstanding reads")
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(a.probes) != 0 || a.probeWorkers.Load() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("idle file readers did not exit")
		}
		time.Sleep(time.Millisecond)
	}
}
