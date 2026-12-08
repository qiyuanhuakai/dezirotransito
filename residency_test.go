package main

import (
	"context"
	"image"
	"runtime"
	"runtime/debug"
	"testing"
	"time"
)

func TestShakeBackoffOnlyWhenIdle(t *testing.T) {
	var p shakePoll
	now := time.Now()
	tick := uint32(42)
	ok := true
	queries := 0
	stamp := func() (uint32, bool) { queries++; return tick, ok }
	delay := func(ms int, held bool, window int) int {
		return int(p.delay(now.Add(time.Duration(ms)*time.Millisecond), held, window, stamp).Milliseconds())
	}
	for ms := 0; ms < 5000; ms += 100 {
		if delay(ms, false, 640) != 100 {
			t.Fatalf("early backoff at %d", ms)
		}
	}
	if queries != 5 || delay(5000, false, 640) != 200 || delay(5200, false, 250) != 100 {
		t.Fatal("unexpected idle polling or short-gesture delay", queries)
	}
	tick++
	if delay(6000, false, 640) != 100 || delay(11000, false, 640) != 200 {
		t.Fatal("fresh input should reset the idle period")
	}
	if delay(11200, true, 640) != 14 || delay(11214, false, 640) != 100 {
		t.Fatal("drag sampling must bypass idle delay")
	}
	ok = false
	if delay(18000, false, 640) != 100 {
		t.Fatal("missing input timestamp should keep normal polling")
	}
}

func TestQuietMinutePointerWork(t *testing.T) {
	var p shakePoll
	start := time.Now()
	reads, stamps := 0, 0
	stamp := func() (uint32, bool) { stamps++; return 42, true }
	for now := start; now.Before(start.Add(time.Minute)); {
		reads++
		now = now.Add(p.delay(now, false, 640, stamp))
	}
	if reads != 325 || stamps != 60 {
		t.Fatalf("quiet minute: %d pointer reads, %d input timestamp queries", reads, stamps)
	}
}

func TestHiddenShelfExpiryDoesNotWakeForStatus(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer close(a.shutdown)
	defer func() {
		if a.statusTimer != nil {
			a.statusTimer.Stop()
		}
	}()
	a.note("info")
	if a.statusTimer == nil {
		t.Fatal("visible status needs expiry")
	}
	now := time.Now()
	a.hiddenSince = now
	a.syncShelfExpiry(now)
	if a.statusTimer != nil || a.status != "info" {
		t.Fatal("hidden status must keep its deadline without a timer")
	}
	a.hiddenSince = time.Time{}
	a.syncShelfExpiry(now.Add(5 * time.Second))
	if a.status != "" || a.statusTimer != nil {
		t.Fatal("expired status survived reopening")
	}
	a.hiddenSince = now
	a.undo = []undoEntry{{}}
	a.undoUntil = now.Add(20 * time.Second)
	a.note("removed")
	if a.statusTimer == nil || a.statusUntil != a.undoUntil {
		t.Fatal("removed entries need one shared expiry")
	}
	a.syncShelfExpiry(a.undoUntil)
	if a.undo != nil || a.statusTimer != nil || a.status != "" {
		t.Fatal("expired undo retained paths")
	}
}

func TestDirectoryTimeoutCanceledOnNavigation(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer close(a.shutdown)
	a.view, a.destination = "transfer", t.TempDir()
	// Simulate an outstanding network read shared with the previous refresh.
	a.targetBusy = map[string]bool{pathKey(a.destination): true}
	a.checkTargets()
	defer a.stopTargetTimeout()
	if !a.checkingTargets() || a.targetTimer == nil {
		t.Fatal("pending target needs a timeout")
	}
	epoch := a.targetEpoch
	a.closeDetail()
	if a.targetTimer != nil || a.targetEpoch == epoch || a.checkingTargets() {
		t.Fatal("left a target timeout after closing the panel")
	}
}

func TestRingCleanupPreservesShelfDeadlineAndCancelsProbes(t *testing.T) {
	a := testApp(t)
	defer a.stopIdle()
	start := time.Now().Add(-time.Minute)
	a.hiddenSince, a.edgeKind = start, "orb"
	a.scheduleIdle()
	if a.idleTimer != nil {
		t.Fatal("visible ring must not be trimmed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.probeContext, a.probeCancel = ctx, cancel
	a.edgeKind = "edge"
	a.ringClosed()
	if ctx.Err() == nil || a.idleTimer == nil || a.hiddenSince != start {
		t.Fatal("ring close must cancel reads and restart cleanup without extending shelf lifetime")
	}
	a.probes = make(chan *fileProbe, 1)
	a.metadataFor("late.png")
	if a.probeContext != nil || len(a.probes) != 0 {
		t.Fatal("late layout restarted metadata work after the last renderer closed")
	}
	epoch := a.idleEpoch
	a.stopIdle()
	if a.idleEpoch == epoch || a.idleTimer != nil || a.idleTrimTimer != nil {
		t.Fatal("reopening did not invalidate pending cleanup")
	}
}

func TestShakeSleepsUntilShelfHidden(t *testing.T) {
	a := testApp(t)
	a.shutdown, a.pointerWake = make(chan struct{}), make(chan struct{}, 1)
	defer close(a.shutdown)
	a.syncShake()
	a.pauseShake(true)
	reads := make(chan struct{}, 1)
	go a.watchPointer(func() (image.Point, bool) {
		select {
		case reads <- struct{}{}:
		default:
		}
		return image.Point{}, false
	}, func() {})
	select {
	case <-reads:
		t.Fatal("unnecessary polling while shelf visible")
	case <-time.After(120 * time.Millisecond):
	}
	a.pauseShake(false)
	select {
	case <-reads:
	case <-time.After(time.Second):
		t.Fatal("shake detection did not restart")
	}
}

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
