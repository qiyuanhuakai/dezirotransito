package main

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"
)

func TestWindowsEdgeRecoversWithoutShelf(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := testApp(t)
	a.shutdown = make(chan struct{})
	defer func() {
		a.state.Preferences.Edge = "off"
		a.placeEdge()
	}()
	work := mygo.Rectangle{Width: 1280, Height: 720}
	if !a.repairEdgeIn(work) || !a.edgeReady() {
		t.Fatal("could not map the startup edge")
	}
	e := a.edge.(*windowsEdge)
	a.cancelEdgeRepair()
	e.Hide()
	if a.edgeRepair == nil || a.edgeReady() {
		t.Fatal("external hide was not detected")
	}
	a.releaseInactiveEdges()
	if !a.repairEdgeIn(work) || a.edge != e || !e.IsVisible() {
		t.Fatal("idle cleanup lost the hidden edge")
	}
	a.cancelEdgeRepair()
	// Demote the test HWND without changing focus, position or size.
	positionWindow.Call(e.hwnd, ^uintptr(1), 0, 0, 0, 0, 0x13) // HWND_NOTOPMOST
	if a.edgeRepair == nil || !a.repairEdgeIn(work) {
		t.Fatal("lost topmost state was not detected")
	}
	style, _, _ := edgeWindowStyle.Call(e.hwnd, ^uintptr(19))
	if style&8 == 0 {
		t.Fatal("edge did not regain topmost state")
	}
	a.cancelEdgeRepair()
	edgeDestroyWindow.Call(e.hwnd)
	if !e.IsDestroyed() || a.edgeRepair == nil || !a.repairEdgeIn(work) {
		t.Fatal("destroyed edge did not recover")
	}
	next := a.edge.(*windowsEdge)
	if next == e || next.drop == nil || e.drop != nil || a.window != nil || !a.edgeReady() {
		t.Fatal("recovery must replace the drop target without opening the shelf")
	}
}
