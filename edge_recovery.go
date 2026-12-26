package main

import (
	"time"

	"github.com/egoist/mygo"
)

func (a *application) edgeReady() bool {
	return a.edge != nil && !a.edge.IsDestroyed() && !a.edge.IsMinimized() && a.edge.IsVisible()
}

// Visibility can change while the desktop is being restored. Only a window
// superseded by a different shape is disposable during idle cleanup.
func (a *application) releaseInactiveEdges() bool {
	released := false
	for kind, w := range a.edgeWindows {
		if w != a.edge {
			delete(a.edgeWindows, kind)
			w.Destroy()
			released = true
		}
	}
	if !a.edgeReady() {
		a.requestEdgeRepair()
	}
	return released
}

func (a *application) cancelEdgeRepair() {
	a.edgeRepairEpoch++
	if a.edgeRepair != nil {
		a.edgeRepair.Stop()
		a.edgeRepair = nil
	}
}

func (a *application) canRepairEdge() bool {
	return a.shutdown != nil && !a.closingApp && !a.sessionLocked && a.canEdge && a.state.Preferences.Edge != "off"
}

func (a *application) requestEdgeRepair() {
	a.scheduleEdgeRepair(0)
}

// Coalesce shell notifications and retry only if the desktop or window is
// still unavailable. Never poll a healthy dock or reuse the hover timer.
func (a *application) scheduleEdgeRepair(attempt int) {
	delays := [...]time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second}
	if !a.canRepairEdge() || a.edgeRepair != nil || attempt >= len(delays) {
		return
	}
	epoch := a.edgeRepairEpoch
	a.edgeRepair = time.AfterFunc(delays[attempt], func() {
		mygo.RunOnMain(func() {
			if epoch != a.edgeRepairEpoch {
				return
			}
			// Keep the timer registered during placement. A native show or
			// resize can synchronously deliver another window notification.
			ok := !a.canRepairEdge() || a.repairEdgeIn(mygo.Screen.PrimaryDisplay().WorkArea)
			a.edgeRepair = nil
			if !ok {
				a.scheduleEdgeRepair(attempt + 1)
			}
		})
	})
}

func (a *application) repairEdgeIn(work mygo.Rectangle) bool {
	if !a.edgeReady() {
		// A hidden ring no longer receives the pointer leave that folds it.
		a.orbPointed, a.orbExpanded, a.edgeHover = false, false, false
		a.orbGeneration++
	}
	return a.placeEdgeIn(work)
}
