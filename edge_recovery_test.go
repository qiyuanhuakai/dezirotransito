package main

import (
	"testing"

	"github.com/egoist/mygo"
)

type idleEdge struct {
	edgeWindow
	visible, destroyed bool
}

func (e *idleEdge) IsDestroyed() bool { return e.destroyed }
func (e *idleEdge) IsMinimized() bool { return false }
func (e *idleEdge) IsVisible() bool   { return e.visible }
func (e *idleEdge) Destroy()          { e.destroyed = true }

func TestIdleKeepsActiveEdgeAndRepairsOnlyWhenMissing(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer a.cancelEdgeRepair()
	active, spare := &idleEdge{visible: true}, &idleEdge{}
	a.edge, a.edgeKind = active, "vertical"
	a.edgeWindows = map[string]edgeWindow{"vertical": active, "horizontal": spare}
	if !a.releaseInactiveEdges() || !spare.destroyed || active.destroyed || a.edgeRepair != nil {
		t.Fatal("cleanup should only destroy inactive windows, with no polling")
	}
	active.visible = false
	if a.releaseInactiveEdges() || active.destroyed || a.edge != active || a.edgeRepair == nil {
		t.Fatal("a temporarily hidden edge must be retained and scheduled for repair")
	}
	pending := a.edgeRepair
	a.requestEdgeRepair()
	if a.edgeRepair != pending {
		t.Fatal("duplicate desktop events must share the pending repair")
	}
	a.state.Preferences.Edge = "off"
	a.placeEdge()
	a.requestEdgeRepair()
	if !active.destroyed || a.edge != nil || len(a.edgeWindows) != 0 || a.edgeRepair != nil {
		t.Fatal("disabling the edge must cancel pending repairs")
	}
}

func TestEdgeUnavailableDuringLogin(t *testing.T) {
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer a.cancelEdgeRepair()
	if a.placeEdgeIn(mygo.Rectangle{}) {
		t.Fatal("a missing monitor must request another placement")
	}
	a.releaseInactiveEdges()
	if a.edgeRepair == nil {
		t.Fatal("a missing edge was not retried")
	}
	a.cancelEdgeRepair()
	a.sessionLocked = true
	a.requestEdgeRepair()
	if a.edgeRepair != nil {
		t.Fatal("repair must wait for unlock")
	}
	a.sessionLocked = false
	a.requestEdgeRepair()
	if a.edgeRepair == nil {
		t.Fatal("unlock did not schedule a repair")
	}
}
