package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCoveOpacityPreviewAndFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"preferences":{"material":"cove","surfaceOpacity":27}}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err := loadShelf(path)
	if err != nil || state.Preferences.CoveOpacity != 100 {
		t.Fatalf("old settings should preserve the original Cove tint: %+v, %v", state.Preferences, err)
	}
	a := testApp(t)
	a.state, a.view, a.settingsTab = state, "settings", "look"
	v := newUITester(a.draw, detailMinWidth, 540)
	v.SetVibrancy(true)
	v.Advance(time.Second)
	alpha := func() uint8 { return v.Image().RGBAAt(1, 1).A }
	base := alpha()
	b, ok := v.Find("背景不透明度")
	if !ok || base == 255 || base == 0 {
		t.Fatal(b, base, v.Texts())
	}
	mid := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	v.Press(mid, 0)
	v.Frame()
	if preview := alpha(); preview < base/2-3 || preview > base/2+3 || a.state.Preferences.CoveOpacity != 100 {
		t.Fatalf("preview should scale the theme tint before saving: %d of %d, saved %v", preview, base, a.state.Preferences.CoveOpacity)
	}
	v.Release(mid)
	v.Advance(time.Second)
	saved := alpha()
	if after, _ := v.Find("背景不透明度"); after != b || saved < base/2-3 || saved > base/2+3 || a.state.Preferences.SurfaceOpacity != 27 {
		t.Fatal("unexpected slider position or tint after release", after, b, saved)
	}
	v.SetVibrancy(false)
	if alpha() != 255 {
		t.Fatal("missing opaque fallback")
	}
	v.SetVibrancy(true)
	if alpha() != saved {
		t.Fatal("Cove opacity was lost when system blur returned")
	}
}

func TestSettingsSliderPosition(t *testing.T) {
	for _, tc := range []struct{ tab, label string }{
		{"entry", "识别时限"}, {"entry", "沿边垂直位置"}, {"shelf", "文件图标上限"}, {"look", "玻璃底色不透明度"},
	} {
		t.Run(tc.tab, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Shake = true
			a.state.Preferences.Edge = "left"
			a.shakeExpanded = true
			a.settingsTab = tc.tab
			a.view = "settings"
			a.state.Preferences.Material = "liquid-glass"
			v := newUITester(a.draw, 360, 360)
			v.Advance(time.Second)
			b, ok := v.Find(tc.label)
			if !ok {
				t.Fatal(v.Texts())
			}
			v.Scroll(ui.Point{X: 160, Y: 210}, 0, b.Y-206)
			v.Advance(time.Second)
			before := a.state.Preferences
			dragSlider(t, v, tc.label)
			after := a.state.Preferences
			if before.ShakeGesture.WindowMS == after.ShakeGesture.WindowMS && before.MiniIconLimit == after.MiniIconLimit && before.SurfaceOpacity == after.SurfaceOpacity && before.EdgeOffset == after.EdgeOffset {
				t.Fatal("slider did not commit")
			}
			v.Scroll(ui.Point{X: 160, Y: 210}, 0, -40)
			v.Advance(time.Second)
			dragSlider(t, v, tc.label)
		})
	}
}

func TestStandaloneThemeSliderPosition(t *testing.T) {
	a := testApp(t)
	a.state.Preferences.Material = "liquid-glass"
	value := ui.NewSignal(20.0)
	v := newUITester(func() {
		kit, _ := a.appearance()
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Height(500), s.NoShrink(true))
			kit.Inputs().Slider(value, 0, 100, 1, "slider").Style(s.Width(s.Fill))
			ui.Box().Style(s.Height(500), s.NoShrink(true))
		})
	}, 360, 360)
	v.Scroll(ui.Point{X: 160, Y: 210}, 0, 285)
	v.Advance(time.Second)
	dragSlider(t, v, "slider")
	if value.Peek() == 20 {
		t.Fatal("did not drag")
	}
}

func dragSlider(t *testing.T, v *ui.Tester, label string) {
	t.Helper()
	b, ok := v.Find(label)
	if !ok || b.Y < 0 || b.Y+b.H > 360 {
		t.Fatal(label, b)
	}
	start, end := ui.Point{X: b.X + b.W*.23, Y: b.Y + b.H/2}, ui.Point{X: b.X + b.W*.86, Y: b.Y + b.H/2}
	v.Press(start, 0)
	v.MoveTo(end)
	held, _ := v.Find(label)
	v.Release(end)
	after, _ := v.Find(label)
	v.Advance(400 * time.Millisecond)
	settled, _ := v.Find(label)
	t.Logf("before %+v pressed %+v released %+v settled %+v", b, held, after, settled)
	if held != b || after != b || settled != b {
		t.Error("slider moved")
	}
}
