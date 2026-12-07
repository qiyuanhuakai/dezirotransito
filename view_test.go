package main

import (
	"path/filepath"
	"testing"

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
				a.list.Key = func(i int) any { return pathKey(a.state.Entries[i].Path) }
				view := ui.NewTester(a.draw, shelfWidth, shelfHeight)
				if _, ok := view.Find("notes.txt"); !ok {
					t.Fatal("file row is missing from the native shelf")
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
			actual := ui.NewTester(func(c *ui.Context) {
				kit, background := a.appearance(c)
				ui.Column(c).Fill().Background(background).Padding(shelfPadding).Children(func() {
					a.drawHeader(c, kit, "DeziroTransito", false, 0)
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
				reference := ui.NewTester(func(c *ui.Context) {
					kit, background := a.appearance(c)
					ui.Box(c).Fill().Background(background).Children(func() {
						kit.IconButton(c, action.icon, action.label, action.active, false).
							Absolute().Left(bounds.X).Top(bounds.Y).Size(bounds.W, bounds.H).Padding(0).Center()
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
