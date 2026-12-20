package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
)

func TestThemedDirectoryFieldsAtMinimumWidth(t *testing.T) {
	t.Cleanup(func() { setLanguage("zh-Hans") })
	for _, material := range []string{"macos", "liquid-glass"} {
		for _, mode := range []string{"light", "dark"} {
			for _, lang := range []string{"zh-Hans", "en", "eo"} {
				setLanguage(lang)
				a := testApp(t)
				a.state.Preferences.Material, a.state.Preferences.Mode = material, mode
				dir := filepath.Join(t.TempDir(), strings.Repeat("documents-", 10))
				a.state.CopyDirectory, a.destination = dir, dir
				a.settingsTab = "shelf"
				a.targetChecks = map[string]targetStatus{pathKey(dir): targetReady}
				for _, page := range []string{"settings", "transfer"} {
					a.view = page
					v := newUITester(a.draw, detailMinWidth, 1550)
					labels := []string{dir, tr("选择目录…"), tr("恢复默认目录")}
					if page == "transfer" {
						labels = []string{dir, tr("选择…"), tr("复制路径"), tr("开始复制"), tr("移动")}
					}
					for _, label := range labels {
						b, ok := v.Find(label)
						if !ok || b.X < shelfPadding || b.X+b.W > detailMinWidth-shelfPadding || b.H > 50 {
							t.Fatalf("%s/%s/%s %s %q: %+v", material, mode, lang, page, label, b)
						}
					}
				}
			}
		}
	}
}

func TestShakeApplicationFieldEnter(t *testing.T) {
	if !shakeAppFilteringAvailable() {
		t.Skip("application filtering unavailable")
	}
	a := testApp(t)
	a.view, a.settingsTab, a.shakeAppsExpanded = "settings", "entry", true
	a.state.Preferences.Shake = true
	a.state.Preferences.ShakeAppMode = "block"
	path, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	label := "可执行文件路径或命令"
	if runtime.GOOS == "darwin" {
		label, path = "应用路径或 Bundle ID", "io.example.editor"
	}
	v := newUITester(a.draw, detailMinWidth, 1800)
	if err := v.Click(label); err != nil {
		t.Fatal(err)
	}
	v.Type(path)
	v.Key(0, ui.KeyEnter)
	if len(a.state.Preferences.ShakeBlock) != 1 || a.shakeAppInput != "" {
		t.Fatal(a.shakeAppInput, a.status)
	}
}

func TestResetButtonUsesSettingsTheme(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(material+"/"+mode, func(t *testing.T) {
				a := testApp(t)
				p := &a.state.Preferences
				p.Material, p.Mode, p.SurfaceOpacity = material, mode, 40
				draw := func(stock bool) *ui.Tester {
					return newUITester(func() {
						kit, _ := a.appearance()
						ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.RGB(122, 80, 30)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							if stock {
								kit.Form().CompactAction(ui.Current(), "恢复默认参数", false)
							} else {
								button(kit, "恢复默认参数", func() {})
							}
						})
					}, 200, 60)
				}
				reset, stock := draw(false), draw(true)
				for _, hover := range []bool{false, true} {
					if hover {
						for _, v := range []*ui.Tester{reset, stock} {
							v.MoveTo(ui.Point{X: 100, Y: 30})
							v.Advance(300 * time.Millisecond)
						}
					}
					got, want := reset.Image(), stock.Image()
					t.Logf("hover=%t fill=%v", hover, got.RGBAAt(100, 20))
					for x := 0; x < 200; x++ {
						if got.RGBAAt(x, 20) != want.RGBAAt(x, 20) {
							t.Fatalf("button differs from theme at x=%d, hover=%t", x, hover)
						}
					}
				}
			})
		}
	}
}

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
			if bottomInset := trayMenuHeight - last.Y - last.H; item.X > 12 || bottomInset > 12 {
				t.Fatalf("menu leaves too much space between its visible edge and the tray: left %.1f, bottom %.1f", item.X, bottomInset)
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
	const iconLeft = 24
	view := newUITester(func() {
		a.drawFloatingMenu(open, a.trayActions, ui.Point{X: iconLeft, Y: -16})
	}, trayMenuWidth, trayMenuHeight)
	item, ok := view.Find("打开文件架")
	if !ok || item.Y > 12 || item.X < iconLeft || item.X > iconLeft+8 {
		t.Fatalf("the panel should start at the icon's left edge: %+v", item)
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
									glyphButton(kit, inboxIcon, "Action", active, false, 32)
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

func TestNativeWindowRecipeAndGlassFallback(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(material+"/"+mode, func(t *testing.T) {
				a := testApp(t)
				p := &a.state.Preferences
				p.Material, p.Mode, p.SurfaceOpacity = material, mode, 38
				kit := a.themeControls()
				if id, selected := kit.DesktopPreset(); id != material || selected != mode {
					t.Fatalf("unexpected Native design %q/%q", id, selected)
				}
				glass := material == "liquid-glass"
				window := kit.DesktopWindow(true)
				if (window.BackdropBlur > 0) != glass {
					t.Fatalf("unexpected backdrop blur %v", window.BackdropBlur)
				}
				view := newUITester(a.draw, shelfWidth, shelfHeight)
				background := view.Image().RGBAAt(1, 1)
				if (background.A < 255) != glass {
					t.Fatalf("unexpected background %v", background)
				}
				view.SetPreferences(ui.Preferences{ReduceTransparency: true})
				view.Frame()
				fallback := view.Image().RGBAAt(1, 1)
				if fallback.A != 255 {
					t.Fatalf("reduced transparency should use an opaque window, got %v", fallback)
				}
			})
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
					_, background := a.appearance()
					// Compare with the shipped recipe, independently of the app's desktop adapter.
					native := a.themeControls()
					kit := desktop.FromRecipe(native.Kit, theme.Select(native.mode), desktop.Options{}, nil)
					ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background)).Children(func() {
						kit.Toolbar().IconButton(ui.Current(), shelfGlyphs[action.icon], action.label, action.active, false).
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

func TestTaggedFileStaysInPlaceAndUsesLightSelectionWhenInactive(t *testing.T) {
	for _, material := range []string{"macos", "liquid-glass"} {
		t.Run(material, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Material = material
			path := writePreviewFixture(t, "notes.txt", "notes")
			if err := a.state.saveTag("", "Release", []string{path}); err != nil {
				t.Fatal(err)
			}
			a.openTagManager(nil)
			view := newUITester(a.draw, 396, 480)
			row, rowOK := view.Find("notes.txt")
			action, actionOK := view.Find("从标签移除 · notes.txt")
			if !rowOK || !actionOK {
				t.Fatal("missing tag row or its action")
			}
			view.MoveTo(ui.Point{X: action.X + action.W/2, Y: action.Y + action.H/2})
			view.Advance(400 * time.Millisecond)
			if hovered, _ := view.Find("notes.txt"); hovered != row {
				t.Fatalf("hover moved the row from %+v to %+v", row, hovered)
			}
			if hovered, _ := view.Find("从标签移除 · notes.txt"); hovered != action {
				t.Fatalf("hover moved the action from %+v to %+v", action, hovered)
			}
			if err := view.Click("notes.txt"); err != nil {
				t.Fatal(err)
			}
			view.MoveTo(ui.Point{X: 2, Y: 2})
			view.Advance(400 * time.Millisecond)
			x, y := int(action.X)-9, int(action.Y+action.H/2)
			focused := view.Image().RGBAAt(x, y)
			view.SetWindowActive(false)
			view.Advance(400 * time.Millisecond)
			unfocused := view.Image().RGBAAt(x, y)
			if focused.R < 170 || unfocused.R < 190 || focused.B <= focused.R || unfocused.B <= unfocused.R {
				t.Fatalf("selected rows should have a readable accent tint: active %v, inactive %v", focused, unfocused)
			}
		})
	}
}
