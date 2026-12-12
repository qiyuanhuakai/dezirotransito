package main

import (
	"runtime"
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
)

func (a *application) invalidateShelf() {
	// show always refreshes the model. Rebuilding a hidden tree can restart
	// file probes, layout and animations long after the working set was trimmed.
	if !a.hiddenSince.IsZero() {
		return
	}
	notifyModel(a.shelfRevision)
}

func (a *application) shelfVisible() bool {
	return a.window != nil && a.window.IsVisible()
}

func (a *application) syncClipboard() {
	if a.stopClipboard != nil {
		a.stopClipboard()
		a.stopClipboard = nil
	}
	if !a.state.Preferences.CollectCopies {
		return
	}
	a.stopClipboard = mygo.Clipboard.OnChanged(func() {
		if !a.state.Preferences.CollectCopies {
			return
		}
		if paths, err := mygo.Clipboard.ReadFiles(); err == nil {
			a.collectCopied(paths)
		}
	})
}

// Background collection must not change the current selection, view or focus.
func (a *application) collectCopied(paths []string) {
	a.beginBackgroundWork()
	defer a.finishBackgroundWork()
	if n, _ := a.state.add(paths); n > 0 {
		a.save()
		if a.edgeKind == "orb" {
			notifyModel(a.edgeRevision)
		}
	}
}

func (a *application) stopIdle() {
	a.resumeGC()
	a.idleDeferred = false
	a.idleEpoch++
	if a.idleTimer != nil {
		a.idleTimer.Stop()
		a.idleTimer = nil
	}
	if a.idleTrimTimer != nil {
		a.idleTrimTimer.Stop()
		a.idleTrimTimer = nil
	}
}

// A time-triggered collection walks cold pages even if the hidden shelf hasn't
// allocated anything. Retain a memory trigger for background work and respect
// an existing lower GOMEMLIMIT. All policy changes run on the UI thread.
type idleGCPolicy struct {
	percent int
	limit   int64
}

func (a *application) enterIdleGC() {
	if a.idleGC != nil || runtime.GOOS != "windows" {
		return
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	limit := debug.SetMemoryLimit(-1)
	budget := int64(m.Sys-m.HeapReleased) + (8 << 20)
	debug.SetMemoryLimit(min(limit, budget))
	a.idleGC = &idleGCPolicy{percent: debug.SetGCPercent(-1), limit: limit}
}

func (a *application) resumeGC() {
	if gc := a.idleGC; gc != nil {
		debug.SetGCPercent(gc.percent)
		debug.SetMemoryLimit(gc.limit)
		a.idleGC = nil
	}
}

func (a *application) beginBackgroundWork() {
	if a.idleGC != nil {
		a.resumeGC()
		a.idleDeferred = true
	}
}

func (a *application) busyInBackground() bool {
	return a.cancel != nil || a.archiveCancel != nil || a.copyCancel != nil || a.updateState.busy
}

func (a *application) finishBackgroundWork() {
	if a.idleDeferred && !a.busyInBackground() && !a.shelfVisible() && !a.closingApp {
		a.scheduleIdle()
	}
}

func (a *application) ringClosed() {
	a.orbDrag = orbGesture{}
	a.orbSawPointer = false
	a.orbGeneration++
	if a.orbTimer != nil {
		a.orbTimer.Stop()
		a.orbTimer = nil
	}
	if !a.shelfVisible() && !a.closingApp {
		a.stopFileProbes()
		a.scheduleCleanup(true)
	}
}

func (a *application) scheduleIdle() {
	a.scheduleCleanup(false)
}

func (a *application) scheduleCleanup(afterRing bool) {
	a.stopIdle()
	if a.hiddenSince.IsZero() {
		a.hiddenSince = time.Now()
		a.syncShelfExpiry(a.hiddenSince)
	}
	if a.edgeKind == "orb" {
		return // ringClosed will resume cleanup, preserving the shelf deadline.
	}
	epoch := a.idleEpoch
	whileHidden := func(run func()) func() {
		return func() {
			mygo.RunOnMain(func() {
				if epoch == a.idleEpoch && !a.closingApp && !a.shelfVisible() && a.edgeKind != "orb" {
					run()
				}
			})
		}
	}
	schedule := func(after time.Duration, run func()) {
		a.idleTimer = time.AfterFunc(after, whileHidden(run))
	}
	// Finish each renderer teardown and heap walk before trimming. A ring
	// may close minutes before the hidden shelf is due for destruction.
	finish := func(released bool) {
		if a.busyInBackground() || a.dragging {
			a.idleDeferred = true
			return
		}
		trim := a.state.Preferences.TrimWindowsWorkingSet
		afterRelease := whileHidden(func() {
			a.idleTrimTimer = time.AfterFunc(2*time.Second, whileHidden(func() {
				if a.busyInBackground() || a.dragging {
					a.idleDeferred = true
					return
				}
				a.enterIdleGC()
				if !trimIdleWorkingSet() {
					a.resumeGC()
				}
			}))
		})
		if released {
			go func() {
				debug.FreeOSMemory()
				if trim {
					afterRelease()
				}
			}()
		} else if trim {
			afterRelease()
		}
	}
	release := a.state.Preferences.ReleaseRenderer && a.window != nil
	delay := time.Duration(a.state.Preferences.idleSeconds()) * time.Second
	deadline := a.hiddenSince.Add(delay)
	first := 15 * time.Second
	if afterRing {
		// Coalesce rapid re-entry, even if the shelf was already destroyed.
		first = 2 * time.Second
	}
	if release {
		first = min(first, max(time.Until(deadline), time.Second))
	}
	var released bool
	destroyShelf := func() {
		if a.dragging {
			a.idleDeferred = true
			return
		}
		a.resumeGC()
		if w := a.window; w != nil {
			width, height := w.Size()
			a.lastShelfSize = mygo.Rectangle{Width: width, Height: height}
			a.window = nil
			w.Destroy()
			a.forgetEntryCallbacks()
			released = true
		}
		finish(released)
	}
	schedule(first, func() {
		a.syncShelfExpiry(time.Now())
		a.stopFileProbes()
		released = afterRing || len(a.metadata) > 0 || len(a.state.tagLabels) > 0
		a.forgetEntryCallbacks()
		a.metadata = nil
		a.thumbnails = thumbnailCache{}
		a.state.tagLabels = nil
		for kind, w := range a.edgeWindows {
			if w != a.edge || !w.IsVisible() {
				delete(a.edgeWindows, kind)
				if w == a.edge {
					a.edge = nil
				}
				w.Destroy()
				released = true
			}
		}
		if release && time.Until(deadline) <= time.Millisecond {
			destroyShelf()
			return
		}
		if release {
			if afterRing && time.Until(deadline) > 4*time.Second {
				finish(released)
			}
			schedule(time.Until(deadline), destroyShelf)
		} else {
			finish(released)
		}
	})
}
