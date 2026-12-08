package main

import (
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestPopulatedShelfRendersWithBothPresets(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(material+"/"+mode, func(t *testing.T) {
				a := &application{metadata: make(map[string]fileMetadata)}
				a.state.Preferences.Material = material
				a.state.Preferences.Mode = mode
				a.state.add([]string{filepath.Join(t.TempDir(), "notes.txt")})
				view := newUITester(a.draw, shelfWidth, shelfHeight)
				if _, ok := view.Find("notes.txt"); !ok {
					t.Fatal("file row is missing from the native shelf")
				}
			})
		}
	}
}

func TestTrayMenuLeavesTransparentWindowCorners(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		t.Run(material, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Material = material
			open := ui.NewSignal(true)
			view := newUITester(func() { a.drawTrayMenu(open, a.trayActions) }, trayMenuWidth, trayMenuHeight)
			if !view.HasText("打开文件架") || !view.HasText("退出") {
				t.Fatal("tray menu items or their labels are missing", view.Texts())
			}
			img := view.Image()
			item, _ := view.Find("打开文件架")
			if alpha := img.RGBAAt(int(item.X+3), int(item.Y+item.H/2)).A; alpha != 255 {
				t.Fatalf("the tray menu surface shows the desktop through, alpha %d", alpha)
			}
			for _, p := range [][2]int{{0, 0}, {trayMenuWidth - 1, 0}, {0, trayMenuHeight - 1}, {trayMenuWidth - 1, trayMenuHeight - 1}} {
				if alpha := img.RGBAAt(p[0], p[1]).A; alpha > 64 {
					t.Fatalf("tray menu painted the host window at %v, alpha %d", p, alpha)
				}
			}
			last, _ := view.Find("退出")
			if rightInset, bottomInset := trayMenuWidth-item.X-item.W, trayMenuHeight-last.Y-last.H; rightInset > 12 || bottomInset > 12 {
				t.Fatalf("menu leaves too much space between its visible edge and the tray: right %.1f, bottom %.1f", rightInset, bottomInset)
			}
			view.Key(0, ui.KeyEscape)
			if open.Peek() || view.HasText("打开文件架") {
				t.Fatal("Escape did not dismiss the tray menu")
			}
		})
	}
}

func TestTrayMenuCanAlignToIconAboveFlyout(t *testing.T) {
	a := testApp(t)
	open := ui.NewSignal(true)
	view := newUITester(func() {
		a.drawFloatingMenu(open, a.trayActions, ui.Point{X: trayMenuWidth, Y: -16})
	}, trayMenuWidth, trayMenuHeight)
	item, ok := view.Find("打开文件架")
	if !ok || item.Y > 12 || trayMenuWidth-item.X-item.W > 12 {
		t.Fatalf("menu should follow an icon at the top right: %+v", item)
	}
}

func TestCustomGlyphButtonKeepsStockBorderAndHighlight(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(material+"/"+mode, func(t *testing.T) {
				a := testApp(t)
				a.state.Preferences.Material, a.state.Preferences.Mode = material, mode
				for _, active := range []bool{false, true} {
					draw := func(custom bool) *ui.Tester {
						return newUITester(func() {
							kit, background := a.appearance()
							ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								if custom {
									a.glyphButton(kit, inboxIcon, "Action", active, false, 32)
								} else {
									buttonIcon(kit, "add", "Action", active, false, 32)
								}
							})
						}, 72, 72)
					}
					custom, stock := draw(true), draw(false)
					for _, hovered := range []bool{false, true} {
						if hovered {
							for _, v := range []*ui.Tester{custom, stock} {
								v.MoveTo(ui.Point{X: 36, Y: 36})
								v.Advance(250 * time.Millisecond)
							}
						}
						got, want := custom.Image(), stock.Image()
						for x := 16; x <= 26; x++ {
							if got.RGBAAt(x, 36) != want.RGBAAt(x, 36) {
								t.Fatalf("custom button disagrees with stock button at x=%d, active=%t, hovered=%t", x, active, hovered)
							}
						}
					}
				}
			})
		}
	}
}

func TestTagAddAndSaveShareTrailingColumn(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		a := testApp(t)
		a.state.Preferences.Material = material
		file := filepath.Join(t.TempDir(), "notes.txt")
		for _, label := range []string{"创建标签", "保存标签"} {
			if label == "保存标签" {
				if err := a.state.saveTag("", "Release", []string{file}); err != nil {
					t.Fatal(err)
				}
			}
			a.openTagManager([]string{file})
			for _, width := range []int{detailMinWidth, 520} {
				view := newUITester(a.draw, width, 480)
				add, hasAdd := view.Find("新建标签")
				save, hasSave := view.Find(label)
				if !hasAdd || !hasSave || add.X != save.X || add.W != save.W || add.H != save.H {
					t.Fatalf("%s at %d: add %+v and %s %+v do not align", material, width, add, label, save)
				}
			}
		}
	}
}

func TestShelfHeaderUsesThemeIconButtons(t *testing.T) {
	for _, preset := range []string{"macos", "liquid-glass"} {
		t.Run(preset, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Material = preset
			a.state.Preferences.Pinned = true
			const width, height = 420, 58
			actual := newUITester(func() {
				kit, background := a.appearance()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background), s.Padding(shelfPadding)).Children(func() {
					a.drawHeader(kit, "DeziroTransito", false, func() float32 { return 0 })
				})
			}, width, height)
			image := actual.Image()
			for _, action := range []struct {
				icon, label string
				active      bool
			}{
				{"pin", "保持展开", true},
				{"hide", "收起文件架", false},
			} {
				bounds, ok := actual.Find(action.label)
				if !ok {
					t.Fatal("missing header action", action.label)
				}
				reference := newUITester(func() {
					kit, background := a.appearance()
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background)).Children(func() {
						kit.IconButton(ui.Current(), action.icon, action.label, action.active, false).
							Style(s.Position(s.Absolute), s.Left(bounds.X), s.Top(bounds.Y), s.Width(bounds.W), s.Height(bounds.H),
								s.Padding(0), s.Align(s.Center), s.Justify(s.Center))
					})
				}, width, height)
				expected, ok := reference.Find(action.label)
				if !ok {
					t.Fatal("missing reference button", action.label)
				}
				// Sample the button background between the border and the icon.
				got := image.RGBAAt(int(bounds.X)+6, int(bounds.Y+bounds.H/2))
				want := reference.Image().RGBAAt(int(expected.X)+6, int(expected.Y+expected.H/2))
				if got != want {
					t.Fatalf("%s background is %v, themed button background is %v", action.label, got, want)
				}
			}
		})
	}
}
