package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTagReferencesSurviveRemovalAndReload(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	second := filepath.Join(root, "second.txt")
	replacement := filepath.Join(root, "moved.txt")
	state := shelfState{}
	state.add([]string{first, second})
	if err := state.saveTag("", " Deliver ", []string{first, first, second, "relative"}); err != nil {
		t.Fatal(err)
	}
	if err := state.saveTag("", "deliver", nil); err == nil {
		t.Fatal("accepted duplicate tag name")
	}
	if err := state.saveTag("", "Other", []string{first}); err != nil {
		t.Fatal(err)
	}
	state.remove(nil)
	state.relocateTaggedPath(pathKey(first), replacement)
	path := filepath.Join(root, "shelf.json")
	if err := saveShelf(path, state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Entries) != 0 || len(loaded.Tags) != 2 ||
		!slices.Equal(loaded.Tags[0].Paths, []string{replacement, second}) ||
		loaded.tagsForPath(pathKey(replacement)) != "#Deliver #Other" {
		t.Fatalf("unexpected persisted references: %+v", loaded)
	}
}

func TestIdleSecondsMigrationAndDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shelf.json")
	initial, err := loadShelf(path)
	if err != nil || initial.Preferences.IdleSeconds != 300 {
		t.Fatal(initial.Preferences.IdleSeconds, err)
	}
	for _, test := range []struct {
		data string
		want int
	}{
		{`{"preferences":{"idleMinutes":15}}`, 900},
		{`{"preferences":{"idleMinutes":5,"idleSeconds":3}}`, 3},
		{`{"preferences":{"idleSeconds":-1}}`, 300},
		{`{"preferences":{"idleSeconds":2147483648}}`, 300},
	} {
		if err := os.WriteFile(path, []byte(test.data), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := loadShelf(path)
		if err != nil || got.Preferences.IdleSeconds != test.want || got.Preferences.IdleMinutes != 0 {
			t.Fatal(test, got.Preferences, err)
		}
	}
}

func TestTagManagementThroughFileMenu(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.txt"), filepath.Join(dir, "second.txt")
	a.add([]string{first, second})
	v := ui.NewTester(a.draw, 396, 480)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	click("文件架操作")
	click("给所选文件打标签…")
	click("标签名称")
	v.Type("Deliver")
	click("创建标签")
	if !v.HasText("标签管理") || len(a.state.Tags) != 1 || !slices.Equal(a.state.Tags[0].Paths, []string{first, second}) {
		t.Fatal(a.state.Tags, v.Texts())
	}
	click("从标签移除 · first.txt")
	if !slices.Equal(a.state.Tags[0].Paths, []string{second}) || len(a.state.Entries) != 2 {
		t.Fatal(a.state.Tags, a.state.Entries)
	}
	click("返回文件架")
	a.remove(nil)
	click("标签管理")
	click("选择标签")
	click("Deliver · 1 项")
	click("加入文件架")
	if a.view != "" || len(a.state.Entries) != 1 || a.state.Entries[0].Path != second {
		t.Fatal(a.view, a.state.Entries, v.Texts())
	}
}

func TestCompactListStillSelectsFiles(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "example.txt")
	a.state.add([]string{file})
	v := ui.NewTester(a.draw, shelfWidth, shelfHeight)
	for _, label := range []string{"排列方式", "列表", "example.txt"} {
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	if a.state.Preferences.Layout != "compact-list" || !a.selected.Has(pathKey(file)) || v.HasText(dir) {
		t.Fatal(a.state.Preferences.Layout, v.Texts())
	}
	if err := v.Click("排列方式"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("内容"); err != nil || !v.HasText(dir) {
		t.Fatal(err, v.Texts())
	}
}

func TestTagManagerHeaderAtSmallSizes(t *testing.T) {
	for _, size := range [][2]int{{miniWidth, miniHeight}, {258, shelfHeight}, {shelfWidth, shelfHeight}} {
		a := testApp(t)
		v := ui.NewTester(a.draw, size[0], size[1])
		tag, ok := v.Find("标签管理")
		settings, found := v.Find("设置")
		if !ok || !found || tag.X+tag.W > settings.X || settings.X+settings.W > float32(size[0]) {
			t.Fatalf("header actions overlap at %v: tag=%+v settings=%+v", size, tag, settings)
		}
		if err := v.Click("标签管理"); err != nil || a.view != "tags" {
			t.Fatal(size, err, a.view)
		}
	}
}
