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
			v := ui.NewTester(a.draw, shelfWidth, shelfHeight)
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
	v := ui.NewTester(a.draw, shelfWidth, shelfHeight)
	v.SetSize(80, 64)
	if !v.HasText("0") || v.HasText("设置") {
		t.Fatal(v.Texts())
	}
	path := filepath.Join(t.TempDir(), "example.txt")
	a.add([]string{path})
	v.Frame()
	if !v.HasText("1") {
		t.Fatal(v.Texts())
	}
	v.SetSize(shelfWidth, shelfHeight)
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
			b := edgeBounds(work, side, expanded)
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
	v := ui.NewTester(a.draw, 480, 510)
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
	if want := "Ctrl+Alt+K"; shortcutChord(ui.InputEvent{Key: ui.KeyK, Mods: ui.Ctrl | ui.Alt}) != want {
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
