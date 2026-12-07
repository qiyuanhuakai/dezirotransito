package main

import (
	"runtime"
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
)

func (a *application) invalidateShelf() {
	if a.window != nil {
		a.window.Invalidate()
	}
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
		a.invalidateShelf()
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
	return a.cancel != nil || a.archiveCancel != nil || a.updateState.busy
}

func (a *application) finishBackgroundWork() {
	if a.idleDeferred && !a.busyInBackground() && !a.shelfVisible() && !a.closingApp {
		a.scheduleIdle()
	}
}

func (a *application) scheduleIdle() {
	a.stopIdle()
	epoch := a.idleEpoch
	whileHidden := func(run func()) func() {
		return func() {
			mygo.RunOnMain(func() {
				if epoch == a.idleEpoch && !a.shelfVisible() {
					run()
				}
			})
		}
	}
	schedule := func(after time.Duration, run func()) {
		a.idleTimer = time.AfterFunc(after, whileHidden(run))
	}
	// Destroying the renderer and walking the heap touch many cold pages.
	// Finish both before the one optional trim, never on a periodic timer.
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
	deadline := time.Now().Add(delay)
	first := 15 * time.Second
	if release {
		first = min(first, delay)
	}
	var released bool
	var destroyShelf func()
	destroyShelf = func() {
		if a.dragging {
			schedule(delay, destroyShelf)
			return
		}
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
		a.stopFileProbes()
		released = len(a.metadata) > 0 || len(a.state.tagLabels) > 0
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
		if release && first == delay {
			destroyShelf()
			return
		}
		if release {
			schedule(time.Until(deadline), destroyShelf)
		} else {
			finish(released)
		}
	})
}
