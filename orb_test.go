package main

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestOrbSweepAndNativeDrag(t *testing.T) {
	a := testApp(t)
	paths := []string{filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two"), filepath.Join(t.TempDir(), "three")}
	a.state.add(paths)
	a.orbExpanded = true
	geometry := orbGeometry(a.state.Preferences.Edge)
	width, height := geometry.size()
	var exported []string
	v := newUITester(func() {
		ui.Shortcut(0, ui.KeyEscape, func() { a.finishFileDrag(exported, true, transfer.Result{Canceled: true}) })
		a.drawOrbWithDrag(func(paths []string, fromShelf bool) {
			if !fromShelf {
				t.Fatal("batch export lost its source type")
			}
			exported = paths
			a.dragging = true
		})
	}, width, height)
	t.Cleanup(func() {
		if a.orbTimer != nil {
			a.orbTimer.Stop()
		}
	})

	x, y := geometry.point(184, .15)
	v.MoveTo(ui.Point{X: x, Y: y})
	v.Press(ui.Point{X: x, Y: y}, 0)
	v.Frame()
	for _, angle := range []float64{.28, .38, .49, .64, .72} {
		x, y = geometry.point(184, angle)
		v.MoveTo(ui.Point{X: x, Y: y})
		v.Frame()
	}
	if p := a.orbDrag.picked; !p[0] || !p[1] || !p[2] || a.dragging {
		t.Fatalf("expected an internal sweep of all three files, got %v drag=%v", p, a.dragging)
	}
	if !slices.Equal(a.orbDrag.dragPaths(), paths) {
		t.Fatalf("sweep payload: %v", a.orbDrag.dragPaths())
	}
	x, y = geometry.point(orbRim+2, .72)
	v.MoveTo(ui.Point{X: x, Y: y})
	v.Frame()
	if !a.dragging || !slices.Equal(exported, paths) {
		t.Fatalf("leaving the ring did not start a drag of all three files: %v", exported)
	}
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if a.dragging || a.orbDrag.pressed {
		t.Fatal("canceled drag retained gesture state")
	}
	x, y = geometry.point(96, .16)
	v.MoveTo(ui.Point{X: x, Y: y})
	v.Press(ui.Point{X: x, Y: y}, 0)
	v.Frame()
	x, y = geometry.point(113, .16)
	v.MoveTo(ui.Point{X: x, Y: y})
	v.Frame()
	if !a.dragging {
		t.Fatal("dragging an inner segment did not start a native drag")
	}
	v.Key(0, ui.KeyEscape)
}

func TestOrbCtrlSelectKeepsNonAdjacentFilesForDrag(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "one"), filepath.Join(dir, "two"), filepath.Join(dir, "three")}
	a.state.add(paths)
	geometry := orbGeometry(a.state.Preferences.Edge)
	width, height := geometry.size()
	v := newUITester(a.drawOrb, width, height)
	t.Cleanup(func() {
		if a.orbTimer != nil {
			a.orbTimer.Stop()
		}
	})
	firstX, firstY := geometry.point(188, 1.0/6)
	secondX, secondY := geometry.point(188, .5)
	thirdX, thirdY := geometry.point(188, 5.0/6)
	v.ClickAt(ui.Point{X: firstX, Y: firstY})
	clickAtWith(v, ui.Ctrl, ui.Point{X: thirdX, Y: thirdY})
	if got := a.orbDrag.dragPaths(); !slices.Equal(got, []string{paths[0], paths[2]}) {
		t.Fatalf("non-adjacent selection: %v", got)
	}
	clickAtWith(v, ui.Ctrl, ui.Point{X: firstX, Y: firstY})
	if got := a.orbDrag.dragPaths(); !slices.Equal(got, []string{paths[2]}) {
		t.Fatalf("Ctrl click did not deselect the file: %v", got)
	}
	clickAtWith(v, ui.Ctrl, ui.Point{X: firstX, Y: firstY})
	v.Press(ui.Point{X: thirdX, Y: thirdY}, 0)
	if got := a.orbDrag.dragPaths(); !slices.Equal(got, []string{paths[0], paths[2]}) {
		t.Fatalf("pressing a selected file changed the drag payload: %v", got)
	}
	v.Release(ui.Point{X: thirdX, Y: thirdY})
	v.ClickAt(ui.Point{X: secondX, Y: secondY})
	if got := a.orbDrag.dragPaths(); !slices.Equal(got, []string{paths[1]}) {
		t.Fatalf("plain click on a new file did not replace the selection: %v", got)
	}
}

func TestOrbInnerSelectionAndDragPayload(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.txt"), filepath.Join(dir, "second.txt")
	a.state.add([]string{first})
	a.state.add([]string{second})
	if err := a.state.saveTag("", "Both", []string{first, second}); err != nil {
		t.Fatal(err)
	}
	geometry := orbGeometry(a.state.Preferences.Edge)
	width, height := geometry.size()
	v := newUITester(a.drawOrb, width, height)
	t.Cleanup(func() {
		if a.orbTimer != nil {
			a.orbTimer.Stop()
		}
	})

	fileX, fileY := geometry.point(188, .75)
	v.Press(ui.Point{X: fileX, Y: fileY}, 0)
	if p := a.orbDrag.dragPaths(); !slices.Equal(p, []string{second}) {
		t.Fatalf("single file drag: %v", p)
	}
	v.Release(ui.Point{X: fileX, Y: fileY})

	tagX, tagY := geometry.point(105, .84)
	v.Press(ui.Point{X: tagX, Y: tagY}, 0)
	if p := a.orbDrag.dragPaths(); !slices.Equal(p, []string{first, second}) || a.orbDrag.fromShelf {
		t.Fatalf("entire tag: %v", p)
	}
	v.Release(ui.Point{X: tagX, Y: tagY})
	batchX, batchY := geometry.point(105, .16)
	v.MoveTo(ui.Point{X: batchX, Y: batchY})
	if a.orbGroup != 2 {
		t.Fatal("passing over another segment must keep the selected tag")
	}
	v.Press(ui.Point{X: batchX, Y: batchY}, 0)
	if p := a.orbDrag.dragPaths(); !slices.Equal(p, []string{second}) || !a.orbDrag.fromShelf {
		t.Fatalf("entire latest batch: %v", p)
	}
	v.Release(ui.Point{X: batchX, Y: batchY})
}

func TestOrbSweepFindsSectorsBetweenPointerEvents(t *testing.T) {
	for _, geometry := range []orbGeometry{"left", "right", "top", "bottom"} {
		x, y := geometry.point(228, .32)
		gesture := orbGesture{last: ui.Point{X: x, Y: y}}
		x, y = geometry.point(228, .68)
		gesture.pickAlong(geometry, ui.Point{X: x, Y: y}, orbOuterLimit)
		want := [orbOuterLimit]bool{false, false, true, true, true, true, false, false}
		if gesture.picked != want {
			t.Fatalf("%s: path picked %v", geometry, gesture.picked)
		}
	}
}

func TestOrbHalfRingsFollowEveryScreenEdge(t *testing.T) {
	work := mygo.Rectangle{X: 40, Y: 28, Width: 1100, Height: 720}
	for _, side := range []orbGeometry{"left", "right", "top", "bottom"} {
		for _, offset := range []float64{0, 55, 100} {
			b := side.bounds(work, offset)
			w, h := side.size()
			if b.Width != w || b.Height != h || b.X < work.X || b.Y < work.Y ||
				b.X+b.Width > work.X+work.Width || b.Y+b.Height > work.Y+work.Height {
				t.Fatalf("%s at %v: invalid bounds %+v", side, offset, b)
			}
			x, y := side.project(0, 0)
			edgeX, edgeY := b.X+int(x), b.Y+int(y)
			switch side {
			case "left":
				if edgeX != work.X {
					t.Fatal(side, b)
				}
			case "right":
				if edgeX != work.X+work.Width {
					t.Fatal(side, b)
				}
			case "top":
				if edgeY != work.Y {
					t.Fatal(side, b)
				}
			case "bottom":
				if edgeY != work.Y+work.Height {
					t.Fatal(side, b)
				}
			}
		}
		for count, radius := range map[int]float64{orbInnerLimit: 105, orbOuterLimit: 190} {
			for i := range count {
				x, y := side.point(radius, (float64(i)+.5)/float64(count))
				if ring, sector := side.hit(ui.Point{X: x, Y: y}, orbInnerLimit, orbOuterLimit); ring < 1 || sector != i {
					t.Fatalf("%s: sector %d hit (%d, %d)", side, i, ring, sector)
				}
			}
		}
		x, y := side.project(orbRadius-1, orbRadius-1)
		if ring, _ := side.hit(ui.Point{X: x, Y: y}, orbInnerLimit, orbOuterLimit); ring != -1 {
			t.Fatalf("%s: outer corner must not hit a control", side)
		}
	}
}

func TestOrbPaintLeavesCornersClear(t *testing.T) {
	for _, side := range []orbGeometry{"left", "right", "top", "bottom"} {
		a := testApp(t)
		a.edgeKind = "orb"
		a.state.Preferences.Edge = string(side)
		width, height := side.size()
		v := newUITester(func() { a.drawEdge("orb") }, width, height)
		image := v.Image()
		for _, position := range []struct {
			depth, along float32
			alpha        uint8
		}{{190, 0, 255}, {orbRadius - 1, orbRadius - 1, 0}, {orbRadius - 1, 1 - orbRadius, 0}} {
			x, y := side.project(position.depth, position.along)
			if alpha := image.RGBAAt(int(x), int(y)).A; alpha != position.alpha {
				t.Fatalf("%s pixel (%v,%v) has alpha %d, want %d", side, x, y, alpha, position.alpha)
			}
		}
	}
}

func TestOrbPagesKeepSegmentsLargeAndReachable(t *testing.T) {
	var page int
	items := make([]int, 17)
	for i := range items {
		items[i] = i
	}
	if got := orbPage(items, &page, orbOuterLimit); len(got) != 8 || got[7] != 7 {
		t.Fatal(got)
	}
	page = 2
	if got := orbPage(items, &page, orbOuterLimit); len(got) != 1 || got[0] != 16 {
		t.Fatal(got)
	}
	page = 20
	if got := orbPage(items, &page, orbInnerLimit); len(got) != 5 || page != 2 || got[4] != 16 {
		t.Fatal(got, page)
	}
}
