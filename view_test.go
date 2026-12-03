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
