package main

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testApp(t *testing.T) *application {
	t.Helper()
	s, err := loadShelf(filepath.Join(t.TempDir(), "new.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.Preferences.Mode = "light"
	a := &application{state: s, metadata: make(map[string]fileMetadata), row: -1, anchor: -1, canShake: true, canEdge: true}
	a.icon, _ = ui.DecodeBitmap(iconPNG)
	return a
}
func TestRemoveLargeFileInEachView(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.img")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	const size = 5 << 30
	if err = f.Truncate(size); err != nil {
		f.Close()
		t.Skip(err)
	}
	f.Close()
	for _, mode := range layouts {
		t.Run(mode.id, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Layout = mode.id
			a.state.add([]string{path, filepath.Join(filepath.Dir(path), "other.txt")})
			v := newUITester(a.draw, shelfWidth, shelfHeight)
			if mode.id == "rack" {
				if err := v.Click("批次 1"); err != nil {
					t.Fatal(err)
				}
			}
			start := time.Now()
			if err := v.Click("移出文件架 · large.img"); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > 2*time.Second {
				t.Fatalf("remove took %v", took)
			}
			if len(a.state.Entries) != 1 || filepath.Base(a.state.Entries[0].Path) != "other.txt" {
				t.Fatal("removed wrong reference", a.state.Entries)
			}
			if err := v.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			if len(a.state.Entries) != 2 || a.state.Entries[0].Path != path {
				t.Fatal("undo lost reference")
			}
		})
	}
	if s, err := os.Stat(path); err != nil || s.Size() != size {
		t.Fatal("original file changed", err)
	}
}
func TestCompactCountAndRestoredLayout(t *testing.T) {
	a := testApp(t)
	v := newUITester(a.draw, shelfWidth, shelfHeight)
	v.Resize(float32(miniWidth), float32(miniHeight))
	if !v.HasText("0") || !v.HasText("文件堆叠") || !v.HasText("设置") || v.HasText("拖出全部") || v.HasText("添加文件") {
		t.Fatal(v.Texts())
	}
	path := filepath.Join(t.TempDir(), "example.txt")
	a.add([]string{path})
	v.Frame()
	if !v.HasText("1") || v.HasText("example.txt") {
		t.Fatal(v.Texts())
	}
	v.Resize(float32(258), float32(shelfHeight))
	if !v.HasText("1") || !v.HasText("example.txt") || v.HasText("DT") || v.HasText("展开文件架") {
		t.Fatal("expected a count-only header above the file list", v.Texts())
	}
	v.Resize(float32(shelfWidth), float32(shelfHeight))
	if !v.HasText("example.txt") {
		t.Fatal(v.Texts())
	}
}
func TestEdgeGeometryAcrossSides(t *testing.T) {
	work := mygo.Rectangle{X: -1200, Y: 32, Width: 1200, Height: 850}
	for _, expanded := range []bool{false, true} {
		depth, length := edgeLip, 26
		if expanded {
			depth, length = orbSize, orbSize
		}
		for _, side := range []string{"left", "right", "top", "bottom"} {
			b := edgeBounds(work, side, expanded, 50)
			if b.Width*b.Height != depth*length {
				t.Fatal(side, b)
			}
			switch side {
			case "left":
				if b.X != work.X || b.Width != depth {
					t.Fatal(b)
				}
			case "right":
				if b.X+b.Width != work.X+work.Width || b.Width != depth {
					t.Fatal(b)
				}
			case "top":
				if b.Y != work.Y || b.Height != depth {
					t.Fatal(b)
				}
			case "bottom":
				if b.Y+b.Height != work.Y+work.Height || b.Height != depth {
					t.Fatal(b)
				}
			}
		}
	}
}
func TestSettingsCaptureAndDirectionHelp(t *testing.T) {
	a := testApp(t)
	a.view = "settings"
	v := newUITester(a.draw, 480, 510)
	for _, s := range []string{"贴边接收", "右侧浮球", "录入全局快捷键"} {
		if _, ok := v.Find(s); !ok {
			t.Fatal(s, v.Texts())
		}
	}
	if err := v.Click("录入全局快捷键"); err != nil || !a.recording {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEscape)
	if a.recording || a.view != "settings" {
		t.Fatal("Escape left settings during recording")
	}
	a.shortcut = "Ctrl+Alt+K"
	a.shortcutIssue = "上次冲突"
	if err := v.Click("录入全局快捷键"); err != nil {
		t.Fatal(err)
	}
	v.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	if a.recording || a.shortcutIssue != "" {
		t.Fatal("keypress did not commit the chord", v.Texts())
	}
	if want := "Ctrl+Alt+K"; shortcutChord(ui.KeyEvent{Key: ui.KeyK, Mods: ui.Ctrl | ui.Alt}) != want {
		t.Fatal(want)
	}
	if err := v.Click("外观"); err != nil || !v.HasText("界面材质") {
		t.Fatal(err, v.Texts())
	}
}
func TestWriterFlushesLatestSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	w := newStateWriter(path, nil)
	var state shelfState
	for i := 0; i < 100; i++ {
		state.Entries = []shelfEntry{{Path: filepath.Join(filepath.Dir(path), fmt.Sprint(i))}}
		state.syncRecords(nil)
		w.save(state)
	}
	w.close()
	got, err := loadShelf(path)
	if err != nil || len(got.Entries) != 1 || got.Entries[0] != state.Entries[0] {
		t.Fatal(got, err)
	}
}

func TestRemovingEntryCancelsPreviewProbe(t *testing.T) {
	a := testApp(t)
	a.probes = make(chan *fileProbe, 1)
	path := filepath.Join(t.TempDir(), "test.png")
	a.state.add([]string{path})
	a.metadataFor(path)
	task := <-a.probes
	a.remove(map[string]bool{pathKey(path): true})
	if task.ctx.Err() == nil {
		t.Fatal("removed item kept its decoder active")
	}
}

func TestEdgeOffsetMovesAlongAllFourSides(t *testing.T) {
	work := mygo.Rectangle{X: -1024, Y: 12, Width: 1024, Height: 900}
	for _, side := range []string{"left", "right", "top", "bottom"} {
		for _, expanded := range []bool{true, false} {
			first, last := edgeBounds(work, side, expanded, 0), edgeBounds(work, side, expanded, 100)
			if side == "left" || side == "right" {
				if first.X != last.X || first.Y != work.Y || last.Y+last.Height != work.Y+work.Height {
					t.Fatal(side, first, last)
				}
			} else if first.Y != last.Y || first.X != work.X || last.X+last.Width != work.X+work.Width {
				t.Fatal(side, first, last)
			}
		}
	}
}

func TestBackgroundCollectionLeavesInteractionAlone(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "one.pdf"), filepath.Join(dir, "two.odt")
	a.add([]string{first})
	a.view = "settings"
	a.collectCopied([]string{first, second, second})
	if len(a.state.Entries) != 2 || a.view != "settings" || a.row != 0 || !a.shelfSelection().Has(pathKey(first)) || a.shelfSelection().Len() != 1 {
		t.Fatal(a.state.Entries, a.view, a.row)
	}
	a.collectCopied([]string{first, second, "relative"})
	if len(a.state.Entries) != 2 || a.state.LastBatch != 2 {
		t.Fatal(a.state)
	}
}

func TestMaterialClearAndFileType(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, material := range []string{"macos", "liquid-glass"} {
			a := testApp(t)
			a.state.Preferences.Material = material
			a.state.Preferences.Mode = mode
			a.state.add([]string{filepath.Join(t.TempDir(), "diagram.ods")})
			for _, opacity := range []float64{0, 38, 100} {
				a.state.Preferences.SurfaceOpacity = opacity
				v := newUITester(a.draw, shelfWidth, shelfHeight)
				if !v.HasText("ODS") {
					t.Fatal(v.Texts())
				}
				p := v.Image().RGBAAt(1, 1)
				if material == "liquid-glass" && int(p.A) != int(opacity*255/100+.5) && int(p.A) != int(opacity*255/100) {
					t.Fatalf("%s %s %.0f: %v", mode, material, opacity, p)
				}
				if material == "macos" && p.A != 255 {
					t.Fatal("flat shell must be opaque", p)
				}
			}
		}
	}
}

func TestGlassPopoverHasIndependentBackground(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, menu := range []struct{ button, item string }{{"排列方式", "大图标"}, {"文件架操作", "添加文件夹"}} {
			a := testApp(t)
			a.state.Preferences.Material = "liquid-glass"
			a.state.Preferences.Mode = mode
			a.state.Preferences.SurfaceOpacity = 0
			v := newUITester(a.draw, 316, 296)
			if v.Image().RGBAAt(2, 2).A != 0 {
				t.Fatal("unexpected shell tint")
			}
			if err := v.Click(menu.button); err != nil {
				t.Fatal(err)
			}
			v.Advance(time.Second)
			r, ok := v.Find(menu.item)
			if !ok {
				t.Fatal(menu, v.Texts())
			}
			pixel := v.Image().RGBAAt(int(r.X+3), int(r.Y+r.H/2))
			if pixel.A < 128 {
				t.Fatalf("%s %s menu background: %v", mode, menu.button, pixel)
			}
		}
	}
}

func TestThemedDropdownSelectsLayoutWithKeyboard(t *testing.T) {
	a := testApp(t)
	v := newUITester(a.draw, shelfWidth, shelfHeight)
	if err := v.Click("排列方式"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEnd)
	v.Key(0, ui.KeyEnter)
	if a.state.Preferences.Layout != "rack" || v.HasText("大图标") {
		t.Fatal("keyboard selection did not apply and dismiss the menu", a.state.Preferences.Layout, v.Texts())
	}
	if err := v.Click("排列方式"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEscape)
	if v.HasText("大图标") {
		t.Fatal("Escape left the menu open")
	}
}

func TestLayoutMenuCanScrollInShortShelf(t *testing.T) {
	a := testApp(t)
	v := newUITester(a.draw, shelfWidth, minShelfListHeight)
	if err := v.Click("排列方式"); err != nil {
		t.Fatal(err)
	}
	first, ok := v.Find("内容")
	if !ok {
		t.Fatal("layout menu did not open")
	}
	last, ok := v.Find("文件架")
	if !ok || last.Y+last.H/2 < minShelfListHeight {
		t.Fatalf("the short shelf should require scrolling to reach the last layout: %+v", last)
	}
	v.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 320)
	v.Advance(250 * time.Millisecond)
	if err := v.Click("文件架"); err != nil || a.state.Preferences.Layout != "rack" {
		t.Fatalf("cannot scroll to and select the last layout: %v, %q", err, a.state.Preferences.Layout)
	}
}

func TestRestoreSettingsUsesThemedConfirmation(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "system"
	a.state.Preferences.AutoCheck = false
	view := newUITester(func() {
		// Reset restores the system theme, which requires the native event loop.
		if a.state.Preferences.Mode == "system" {
			a.state.Preferences.Mode = "light"
		}
		a.draw()
	}, detailMinWidth, 950)
	if err := view.Click("恢复初始设置"); err != nil || !a.restoreSettingsOpen {
		t.Fatal("confirmation did not open", err, view.Texts())
	}
	view.Key(0, ui.KeyEscape)
	if a.restoreSettingsOpen || a.state.Preferences.AutoCheck || a.view != "settings" {
		t.Fatal("Escape should dismiss the confirmation and preserve the settings page and preference")
	}
	if err := view.Click("恢复初始设置"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("恢复"); err != nil || !a.state.Preferences.AutoCheck || a.restoreSettingsOpen {
		t.Fatal("confirmed reset did not apply", err, view.Texts())
	}
}

func TestSettingsWidthsAndGesturePreferences(t *testing.T) {
	a := testApp(t)
	a.view = "settings"
	a.settingsTab = "look"
	v := newUITester(a.draw, 900, 750)
	r, ok := v.Find("设置分类")
	if !ok || r.W > settingsCardWidth || r.X < 200 || r.X+r.W > 700 {
		t.Fatal("settings navigation", r)
	}
	r, ok = v.Find("界面材质")
	if !ok || r.X < 200 || r.X+r.W > 700 {
		t.Fatal("settings card", r)
	}
	if _, ok := v.Find("选择界面字体"); !ok {
		t.Fatal(v.Texts())
	}
	v.Resize(float32(360), float32(630))
	if r, ok = v.Find("设置分类"); !ok || r.X < 0 || r.X+r.W > 360.5 {
		t.Fatal("narrow navigation", r)
	}

	a.settingsTab = "entry"
	a.shakeExpanded = true
	v.Resize(float32(430), float32(1200))
	v.Frame()
	r, ok = v.Find("最少折返次数")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.ClickAt(ui.Point{X: r.X + r.W*.78, Y: r.Y + r.H/2})
	v.Frame()
	cfg := a.shakeConfig.Load()
	if cfg == nil || cfg.Turns < 4 || *cfg != a.state.Preferences.ShakeGesture {
		t.Fatalf("gesture not applied: %+v", cfg)
	}
	if err := v.Click("恢复默认参数"); err != nil {
		t.Fatal(err)
	}
	if *a.shakeConfig.Load() != defaultShakeGesture() {
		t.Fatal(a.shakeConfig.Load())
	}
}

func TestNarrowSettingsKeepNavigationAndActionsInsidePanel(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		a := testApp(t)
		a.state.Preferences.Material = material
		a.state.Preferences.ShakeAppMode = "allow"
		a.view, a.settingsTab = "settings", "entry"
		a.shakeAppsExpanded = true
		for _, width := range []int{detailMinWidth, 224} {
			a.settingsTab = "entry"
			v := newUITester(a.draw, width, 1800)
			nav, ok := v.Find("设置分类")
			if !ok || nav.X < shelfPadding || nav.X+nav.W > float32(width)-shelfPadding || nav.H > 40 {
				t.Fatalf("%s: category selector %+v", material, nav)
			}
			if shakeAppFilteringAvailable() {
				prevY := float32(-1)
				for _, label := range []string{"刷新已打开的窗口", "选择应用文件…", "添加"} {
					b, ok := v.Find(label)
					if !ok || b.X < shelfPadding || b.X+b.W > float32(width)-shelfPadding || b.Y <= prevY {
						t.Fatalf("%s: %s %+v", material, label, b)
					}
					prevY = b.Y
				}
			}
			if err := v.Click("设置分类"); err != nil {
				t.Fatal(err)
			}
			if err := v.Click("文件架"); err != nil {
				t.Fatal(err)
			}
			if a.settingsTab != "shelf" || !v.HasText("静默启动") {
				t.Fatal(a.settingsTab, v.Texts())
			}
		}
	}
}

func TestChooseAndRestoreInstalledFont(t *testing.T) {
	choices := interfaceFontChoices()
	if len(choices) < 2 {
		t.Skip("no fonts installed")
	}
	font := choices[1].Value
	a := testApp(t)
	a.view = "settings"
	a.settingsTab = "look"
	v := newUITester(a.draw, 396, 730)
	if err := v.Click("选择界面字体"); err != nil {
		t.Fatal(err)
	}
	v.Type(font)
	if err := v.Click(font); err != nil {
		t.Fatal(err, v.Texts())
	}
	if a.state.Preferences.InterfaceFont != font {
		t.Fatal("font not selected")
	}
	var family string
	newUITester(func() { c := ui.Current(); a.appearance(); family = c.Theme().Font }, 300, 200)
	if family != font {
		t.Fatalf("selected %q, rendered with %q", font, family)
	}
	path := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(path, a.state); err != nil {
		t.Fatal(err)
	}
	state, err := loadShelf(path)
	if err != nil || state.Preferences.InterfaceFont != font {
		t.Fatal(err, state.Preferences.InterfaceFont)
	}
	if err := v.Click("选择界面字体"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("跟随主题"); err != nil {
		t.Fatal(err)
	}
	if a.state.Preferences.InterfaceFont != "" {
		t.Fatal("did not restore theme font")
	}
}
