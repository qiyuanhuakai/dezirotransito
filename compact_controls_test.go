package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMiniShelfStackDragAndContextMenu(t *testing.T) {
	a := testApp(t)
	a.add([]string{filepath.Join(t.TempDir(), "notes.pdf"), filepath.Join(t.TempDir(), "picture.png")})
	v := newUITester(a.draw, miniWidth, miniHeight)
	count, ok := v.Find("2")
	if !ok || count.X+count.W/2 < miniWidth/2-2 || count.X+count.W/2 > miniWidth/2+2 {
		t.Fatalf("file count is not centered: %+v", count)
	}
	stack, ok := v.Find("文件堆叠")
	if !ok || v.HasText("添加文件") || v.HasText("拖出全部") || v.HasText("标签管理") {
		t.Fatal(v.Texts())
	}
	if count.Y < stack.Y || count.Y+count.H >= stack.Y+stack.H {
		t.Fatalf("file count is outside the stack: count %+v, stack %+v", count, stack)
	}
	x, y := stack.X+stack.W/2, stack.Y+stack.H/2
	v.Press(ui.Point{X: x, Y: y}, 0)
	v.MoveTo(ui.Point{X: x + 12, Y: y})
	if !a.dragging {
		t.Fatal("dragging the center did not start a file drag")
	}
	v.Key(0, ui.KeyEscape)
	if a.dragging {
		t.Fatal("cancel left dragging active")
	}
	if err := v.RightClick("文件堆叠"); err != nil {
		t.Fatal(err)
	}
	// Navigate the headless fallback independently of the row heights
	// and available scroll area in the tiny inline viewport.
	selectAll := tr("全选")
	if !v.HasText(selectAll) {
		t.Fatalf("right-click did not open the shelf menu: %v", v.Texts())
	}
	v.Key(0, ui.KeyHome)
	for _, item := range a.shelfActionsMenu() {
		if item.Label == selectAll {
			break
		}
		if !item.Disabled {
			v.Key(0, ui.KeyDown)
		}
	}
	v.Key(0, ui.KeyEnter)
	if a.shelfSelection().Len() != 2 {
		t.Fatal("context menu did not act on the shelf")
	}
}

func TestMiniPopupsUseIndependentContentBounds(t *testing.T) {
	a := testApp(t)
	a.state.add([]string{filepath.Join(t.TempDir(), "notes.pdf")})
	open := ui.NewSignal(true)
	height := shelfMenuHeight(len(a.shelfActionsMenu()))
	menu := newUITester(func() { a.drawShelfMenu(open, a.shelfActionsMenu) }, shelfMenuWidth, height)
	last, ok := menu.Find("清空文件架")
	if !ok || height <= miniHeight || last.Y+last.H <= float32(height) || height > shelfMenuMaxHeight {
		t.Fatalf("long mini menu should extend past the shelf and scroll: menu height %d, last row %+v", height, last)
	}
	img := menu.Image()
	if img.RGBAAt(shelfMenuWidth/2, height-shelfMenuMargin-4).A == 0 {
		t.Fatal("menu content leaves a gap before the outer margin")
	}
	for y := height - 2; y < height; y++ {
		for x := 0; x < shelfMenuWidth; x++ {
			if img.RGBAAt(x, y).A != 0 {
				t.Fatalf("floating menu painted below its panel at (%d, %d)", x, y)
			}
		}
	}
	if err := menu.Click("全选"); err != nil || a.shelfSelection().Len() != 1 || open.Peek() {
		t.Fatal("floating menu did not apply the command and dismiss", err)
	}
	label := tr("按住拖出全部文件，右键打开菜单")
	tip := newUITester(func() { a.drawMiniTooltip(label) }, miniTipWidth, 54)
	bounds, ok := tip.Find(label)
	if !ok || bounds.W <= miniWidth || bounds.X+bounds.W > miniTipWidth {
		t.Fatalf("tooltip should use the width of its own floating window: %+v", bounds)
	}
}

func TestShelfActionsScrollbarReachesLastAction(t *testing.T) {
	a := testApp(t)
	a.state.add([]string{filepath.Join(t.TempDir(), "notes.pdf")})
	open := ui.NewSignal(true)
	const height = 150
	menu := newUITester(func() { a.drawShelfMenu(open, a.toolbarActions) }, shelfMenuWidth, height)
	last, ok := menu.Find("清空文件架")
	if !ok || last.Y < height {
		t.Fatalf("the last menu item must start outside the short viewport: %+v", last)
	}
	x := float32(shelfMenuWidth - shelfMenuMargin - 4)
	menu.Press(ui.Point{X: x, Y: 16}, 0)
	menu.MoveTo(ui.Point{X: x, Y: height - 5})
	menu.Release(ui.Point{X: x, Y: height - 5})
	if err := menu.Click("清空文件架"); err != nil || len(a.state.Entries) != 0 || open.Peek() {
		last, _ = menu.Find("清空文件架")
		t.Fatalf("dragging the scrollbar did not make the last command available: %+v, %v", last, err)
	}
}

func TestOrbCanShowSmallDockWithoutRingsAndDescribeFiles(t *testing.T) {
	a := testApp(t)
	p := a.state.Preferences
	work := mygo.Rectangle{Width: 1200, Height: 800}
	if bounds, ring := edgePlacement(work, p, true); !ring || bounds.Width != orbRadius {
		t.Fatal(bounds, ring)
	}
	p.DisableOrbRing = true
	if bounds, ring := edgePlacement(work, p, true); ring || bounds.Width != orbSize || bounds.Height != orbSize {
		t.Fatal(bounds, ring)
	}
	path := filepath.Join(t.TempDir(), "Guide.pdf")
	a.add([]string{path})
	a.metadata[pathKey(path)] = fileMetadata{checked: time.Now(), bytes: 2048}
	a.edgeKind = "orb"
	geometry := orbGeometry(p.Edge)
	w, h := geometry.size()
	v := newUITester(func() { a.drawEdge("orb") }, w, h)
	t.Cleanup(func() {
		if a.orbTimer != nil {
			a.orbTimer.Stop()
		}
	})
	x, y := geometry.point(188, .5)
	v.MoveTo(ui.Point{X: x, Y: y})
	if !v.HasText("文件详情") || !v.HasText("Guide.pdf") || !v.HasText("PDF · "+byteLabel(2048)) {
		t.Fatal(v.Texts())
	}
	x, y = geometry.point(100, .5)
	v.MoveTo(ui.Point{X: x, Y: y})
	if v.HasText("文件详情") {
		t.Fatal("file details persisted outside the file sector")
	}
}

func TestOrbFileDetailsStayInsideHub(t *testing.T) {
	for _, geometry := range []orbGeometry{"left", "right", "top", "bottom"} {
		t.Run(string(geometry), func(t *testing.T) {
			width, height := geometry.size()
			v := newUITester(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					geometry.fileDetails("a-long-file-name.pdf", fileMetadata{})
				})
			}, width, height)
			details, ok := v.Find("文件详情")
			if !ok {
				t.Fatal(v.Texts())
			}
			for _, x := range []float32{details.X, details.X + details.W} {
				for _, y := range []float32{details.Y, details.Y + details.H} {
					if distance, _ := geometry.offset(ui.Point{X: x, Y: y}); distance >= orbHub {
						t.Fatalf("detail card overlaps inner ring: %+v", details)
					}
				}
			}
		})
	}
}

func TestMiniShelfCountScalesWithTheWindow(t *testing.T) {
	a := testApp(t)
	a.add([]string{filepath.Join(t.TempDir(), "notes.pdf"), filepath.Join(t.TempDir(), "picture.png")})
	v := newUITester(a.draw, miniWidth, miniHeight)
	small, ok := v.Find("2")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.Resize(float32(190), float32(135))
	v.Advance(time.Second)
	large, ok := v.Find("2")
	if !ok || large.H <= small.H || large.W <= small.W {
		t.Fatalf("mini count did not scale from %+v to %+v", small, large)
	}
}
