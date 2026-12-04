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
}

func (a *application) scheduleIdle() {
	a.stopIdle()
	epoch := a.idleEpoch
	schedule := func(after time.Duration, run func()) {
		a.idleTimer = time.AfterFunc(after, func() {
			mygo.RunOnMain(func() {
				if epoch == a.idleEpoch && !a.shelfVisible() {
					run()
				}
			})
		})
	}
	release := a.state.Preferences.ReleaseRenderer
	delay := time.Duration(a.state.Preferences.idleSeconds()) * time.Second
	deadline := time.Now().Add(delay)
	first := 15 * time.Second
	if release {
		first = min(first, delay)
	}
	destroyShelf := func() {
		if a.dragging {
			a.scheduleIdle()
			return
		}
		if w := a.window; w != nil {
			width, height := w.Size()
			a.lastShelfSize = mygo.Rectangle{Width: width, Height: height}
			a.window = nil
			w.Destroy()
		}
		a.releaseIdleMemory(true)
	}
	schedule(first, func() {
		for key := range a.metadata {
			a.forgetMetadata(key)
		}
		for kind, w := range a.edgeWindows {
			if w != a.edge || !w.IsVisible() {
				delete(a.edgeWindows, kind)
				if w == a.edge {
					a.edge = nil
				}
				w.Destroy()
			}
		}
		switch {
		case !release:
			a.releaseIdleMemory(true)
		case first == delay:
			destroyShelf()
		default:
			a.releaseIdleMemory(false)
			schedule(time.Until(deadline), destroyShelf)
		}
	})
}

func (a *application) releaseIdleMemory(final bool) {
	trim := final && a.state.Preferences.TrimWindowsWorkingSet
	go func() {
		debug.FreeOSMemory()
		if trim {
			mygo.RunOnMain(func() {
				if !a.shelfVisible() {
					trimIdleWorkingSet()
				}
			})
		}
	}()
}
