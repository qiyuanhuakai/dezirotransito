package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSilentStartKeepsAReopenRoute(t *testing.T) {
	p := defaultPreferences()
	if !showShelfAtLaunch(p, false, true, false) || showShelfAtLaunch(p, true, true, false) {
		t.Fatal("changed defaults")
	}
	p.SilentStart, p.Pinned = true, true
	if showShelfAtLaunch(p, false, true, false) || showShelfAtLaunch(p, true, false, true) || !showShelfAtLaunch(p, false, false, false) {
		t.Fatal("silent launch must keep a way to open the shelf")
	}
}

func TestSilentStartSettingPersists(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "shelf"
	v := newUITester(a.draw, detailMinWidth, 560)
	label, ok := v.Find("静默启动")
	if !ok {
		t.Fatal("silent startup switch not found")
	}
	v.ClickAt(ui.Point{X: detailMinWidth - 48, Y: label.Y + label.H/2})
	if !a.state.Preferences.SilentStart {
		t.Fatal("silent startup switch was not enabled")
	}
	path := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(path, a.state); err != nil {
		t.Fatal(err)
	}
	s, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Preferences.SilentStart || showShelfAtLaunch(s.Preferences, false, true, false) {
		t.Fatal("saved silent startup setting did not keep the shelf hidden")
	}
}

func TestShelfShortcutCanBeChangedAndPersisted(t *testing.T) {
	a := testApp(t)
	a.state.add([]string{filepath.Join(t.TempDir(), "sample.txt")})
	a.view, a.settingsTab, a.shelfBindingsOpen = "settings", "shelf", true
	v := newUITester(a.draw, detailMinWidth, 1600)
	if err := v.Click("录入：全选"); err != nil {
		t.Fatal(err)
	}
	v.Key(ui.Cmd, ui.KeyV)
	if a.recordingShelf != "select-all" || len(a.state.Preferences.ShelfBindings) != 0 {
		t.Fatal("duplicate shortcut should stay in recording mode")
	}
	v.Key(ui.Alt, ui.KeyF8)
	if a.recordingShelf != "" || a.state.Preferences.ShelfBindings["select-all"] != (shelfChord{ui.Alt, ui.KeyF8}) {
		t.Fatal("changed shortcut not recorded")
	}
	path := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(path, a.state); err != nil {
		t.Fatal(err)
	}
	s, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	a.state = s
	a.closeDetail()
	v.Frame()
	v.Key(ui.Cmd, ui.KeyA)
	if a.shelfSelection().Len() != 0 {
		t.Fatal("old shortcut still active")
	}
	v.Key(ui.Alt, ui.KeyF8)
	if a.shelfSelection().Len() != 1 {
		t.Fatal("restored shortcut not active")
	}
}

func TestSettingsTranslationAtMinimumWidth(t *testing.T) {
	t.Cleanup(func() { setLanguage("zh-Hans") })
	for _, lang := range []string{"en", "eo", "zh-Hans"} {
		setLanguage(lang)
		a := testApp(t)
		a.view, a.settingsTab = "settings", "look"
		v := newUITester(a.draw, detailMinWidth, 900)
		for _, message := range []string{"设置分类", "语言", "界面材质"} {
			label := tr(message)
			b, ok := v.Find(label)
			if !ok || b.X < 0 || b.X+b.W > detailMinWidth {
				t.Fatalf("%s: %s %+v %v", lang, label, b, v.Texts())
			}
		}
	}
}
