package main

import (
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
	if n, _ := a.state.add(paths); n > 0 {
		a.save()
		a.invalidateShelf()
	}
}

func (a *application) stopIdle() {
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
	trimmed := false
	if a.state.Preferences.TrimWindowsWorkingSet {
		a.idleTrimTimer = time.AfterFunc(5*time.Second, whileHidden(func() {
			trimmed = trimIdleWorkingSet()
		}))
	}
	releaseGoMemory := func() {
		// A forced GC after trimming faults Go pages back in. The usual
		// collector can reclaim them while the window releases native resources.
		if !trimmed {
			go debug.FreeOSMemory()
		}
	}
	release := a.state.Preferences.ReleaseRenderer
	delay := time.Duration(a.state.Preferences.idleSeconds()) * time.Second
	deadline := time.Now().Add(delay)
	first := 15 * time.Second
	if release {
		first = min(first, delay)
	}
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
			releaseGoMemory()
		}
	}
	schedule(first, func() {
		a.stopFileProbes()
		released := len(a.metadata) > 0 || len(a.state.tagLabels) > 0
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
		if released {
			releaseGoMemory()
		}
		if release {
			schedule(time.Until(deadline), destroyShelf)
		}
	})
}
