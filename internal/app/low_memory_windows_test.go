package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLowMemoryAppearance(t *testing.T) {
	for _, material := range testMaterials {
		t.Run(material, func(t *testing.T) {
			a := testApp(t)
			p := &a.state.Preferences
			p.Material, p.FrostedGlass, p.SurfaceOpacity, p.CoveOpacity = material, true, 0, 40
			a.lowMemoryRenderer = true
			// The saved switch may already be off while waiting for a restart.
			if !a.themeControls().OpaqueOverlays() || len(a.windowBackground()) != 7 {
				t.Fatal("the low-memory session must use opaque windows and overlays")
			}
			a.view, a.settingsTab = "settings", "look"
			v := newUITester(a.draw, detailMinWidth, 540)
			v.SetVibrancy(true)
			if v.Image().RGBAAt(1, 1).A != 255 || v.HasText("磨砂背景") || v.HasText("背景不透明度") || v.HasText("玻璃底色不透明度") {
				t.Fatal("glass options or a transparent background remained active", v.Texts())
			}
			if material == "cove" || material == "liquid-glass" {
				if !v.HasText("低内存软件渲染已关闭窗口透明和磨砂效果。") {
					t.Fatal("missing notice for disabled glass settings")
				}
			}
			if !p.FrostedGlass || p.SurfaceOpacity != 0 || p.CoveOpacity != 40 {
				t.Fatal("the low-memory session changed saved glass settings")
			}
		})
	}
}

func TestLowMemorySwitchWaitsForRestart(t *testing.T) {
	a := testApp(t)
	a.settingsTab = "system"
	a.openSettings()
	v := newUITester(a.draw, 396, 780)
	row, ok := v.Find("低内存软件渲染")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.ClickAt(ui.Point{X: 396 - 48, Y: row.Y + row.H/2})
	if !a.state.Preferences.WindowsSoftwareRenderer || a.lowMemoryRenderer || a.windowBackground() != "#00000000" {
		t.Fatal("the switch should change only the next session")
	}
}

func TestLowMemoryPopups(t *testing.T) {
	a := testApp(t)
	a.lowMemoryRenderer = true
	open := ui.NewSignal(true)
	v := newUITester(func() { a.drawTrayMenu(open, a.trayActions) }, trayMenuWidth, shelfMenuHeight(len(a.trayActions())))
	last, ok := v.Find("退出")
	if !ok || last.Y+last.H > float32(shelfMenuHeight(len(a.trayActions()))) || v.Image().RGBAAt(0, 0).A != 255 {
		t.Fatal("tray menu must fill an opaque panel with all actions visible", last)
	}
	v.Key(0, ui.KeyEscape)
	if open.Peek() {
		t.Fatal("Escape did not close menu")
	}
	tip := newUITester(func() { a.drawMiniTooltip("保持展开") }, 110, 32)
	if !tip.HasText("保持展开") || tip.Image().RGBAAt(0, 0).A != 255 {
		t.Fatal("mini tip must fill the opaque panel")
	}
}

func TestLowMemoryPanelPlacement(t *testing.T) {
	work := mygo.Rectangle{X: -1200, Y: 20, Width: 1200, Height: 780}
	anchor := mygo.Rectangle{X: -500, Y: 800, Width: 32, Height: 30}
	o := mygo.FlyoutOptions{Placement: mygo.PlacementBottomStart, Width: 192, Height: 108, Gap: 4}
	if b := panelBounds(o, anchor, work); b.X != anchor.X || b.Y+b.Height != anchor.Y-4 {
		t.Fatal("tray popup should flip up and retain left alignment", b)
	}
	o.Placement = mygo.PlacementTopEnd
	anchor.X, anchor.Y = -1190, 22
	if b := panelBounds(o, anchor, work); b.X != work.X || b.Y != anchor.Y+anchor.Height+4 {
		t.Fatal("shelf popup should fit below the button near the top-left corner", b)
	}
}
