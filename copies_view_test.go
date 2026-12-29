package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestCopyIconLayout(t *testing.T) {
	for _, material := range testMaterials {
		for _, mode := range []string{"light", "dark"} {
			t.Run(material+"-"+mode, func(t *testing.T) {
				a, j := prepareKept(t)
				a.state.Preferences.Material = material
				a.state.Preferences.Mode = mode
				if _, err := a.publishCopies([]keepRequest{j}); err != nil {
					t.Fatal(err)
				}
				a.view = "copies"
				v := newUITester(a.draw, detailMinWidth, 340)
				groups := [][]string{{"保留文件…", "保留文件夹…"}, {"打开副本", "加入文件架", "更新副本", "删除副本"}}
				for _, group := range groups {
					var y, last float32
					for i, label := range group {
						b, ok := v.Find(label)
						if !ok || b.W != b.H || b.W < 24 || b.X < last || b.X+b.W > detailMinWidth-shelfPadding || i > 0 && b.Y != y {
							t.Fatalf("%s button is not aligned: %+v, expected y=%v, min x=%v", label, b, y, last)
						}
						y, last = b.Y, b.X+b.W
					}
				}
				// Sample empty card space just to the left of the toolbar.
				open, _ := v.Find("打开副本")
				alpha := v.Image().RGBAAt(int(open.X)-4, int(open.Y+open.H/2)).A
				if (material == "liquid-glass") != (alpha < 255) {
					t.Fatalf("%s card has unexpected opacity %d", material, alpha)
				}
				if material == "liquid-glass" {
					a.state.Preferences.SurfaceOpacity = 0
					a.invalidateShelf()
					v.Frame()
					if got := v.Image().RGBAAt(int(open.X)-4, int(open.Y+open.H/2)); got.A != 0 {
						t.Fatalf("zero-opacity glass retained a card tint: %v", got)
					}
				}
				if err := v.Click("加入文件架"); err != nil || a.view != "" || len(a.state.Entries) != 1 {
					t.Fatal(err, a.view, a.state.Entries)
				}
			})
		}
	}
}

func TestCopySettings(t *testing.T) {
	a := testApp(t)
	a.statePath = filepath.Join(t.TempDir(), "shelf.json")
	a.settingsTab = "shelf"
	a.openSettings()
	if a.state.Preferences.KeepOnAdd || a.state.Preferences.KeepOnNewTag {
		t.Fatal("copying should be opt-in")
	}
	v := newUITester(a.draw, detailMinWidth, 1220)
	for _, label := range []string{"手动收纳时保留副本", "新标签默认保留副本", "管理副本…", "返回设置"} {
		if err := v.Click(label); err != nil {
			t.Fatalf("%s: %v %v", label, err, v.Texts())
		}
	}
	if a.view != "settings" || a.settingsTab != "shelf" {
		t.Fatal(a.view, a.settingsTab)
	}
	if err := saveShelf(a.statePath, a.state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(a.statePath)
	if err != nil || !loaded.Preferences.KeepOnAdd || !loaded.Preferences.KeepOnNewTag {
		t.Fatal(err, loaded.Preferences)
	}
}

func TestCopyPreferencesOnlyAffectNewItems(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	a.statePath = filepath.Join(dir, "shelf.json")
	// Hold the queue so this test can check which IDs the UI enqueues.
	a.copyCancel = func() {}
	first, second, third := filepath.Join(dir, "old"), filepath.Join(dir, "new"), filepath.Join(dir, "clipboard")
	a.add([]string{first})
	a.tagNameDraft = "old"
	a.commitTag()
	a.state.Preferences.KeepOnAdd = true
	a.state.Preferences.KeepOnNewTag = true
	a.add([]string{first, second, second})
	a.collectCopied([]string{third})
	secondID := a.state.byPath[pathKey(second)]
	if !slices.Equal(a.keepQueue, []string{secondID}) {
		t.Fatal("unexpected manual saves", a.keepQueue)
	}
	a.selectTag("old")
	a.tagPending = []string{first}
	a.commitTag()
	if a.state.Tags[0].KeepCopies || len(a.keepQueue) != 1 {
		t.Fatal("existing tag opted in")
	}
	a.selectTag("")
	a.tagNameDraft = "new"
	a.tagPending = []string{first, second}
	a.commitTag()
	if !a.state.Tags[1].KeepCopies || !slices.Equal(a.keepQueue, []string{secondID, a.state.byPath[pathKey(first)]}) {
		t.Fatal("new tag did not enqueue initial members", a.keepQueue)
	}
	if err := saveShelf(a.statePath, a.state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(a.statePath)
	if err != nil || loaded.Tags[0].KeepCopies || !loaded.Tags[1].KeepCopies {
		t.Fatal(err, loaded.Tags)
	}
}
