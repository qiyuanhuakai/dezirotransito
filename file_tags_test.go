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

func TestTagLabelsFollowRenameAndRelocation(t *testing.T) {
	root := t.TempDir()
	path, moved := filepath.Join(root, "file"), filepath.Join(root, "moved")
	var s shelfState
	if err := s.saveTag("", "First", []string{path}); err != nil {
		t.Fatal(err)
	}
	if got := s.tagsForPath(pathKey(path)); got != "#First" {
		t.Fatal(got)
	}
	if got := s.tagsForPath(pathKey(moved)); got != "" {
		t.Fatal(got)
	}
	if err := s.saveTag("First", "Renamed", nil); err != nil {
		t.Fatal(err)
	}
	if got := s.tagsForPath(pathKey(path)); got != "#Renamed" {
		t.Fatal(got)
	}
	s.relocateTaggedPath(pathKey(path), moved)
	if s.tagsForPath(pathKey(path)) != "" || s.tagsForPath(pathKey(moved)) != "#Renamed" {
		t.Fatal("relocation left stale tag labels")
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
	v := newUITester(a.draw, 396, 480)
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
	if len(a.state.Tags[0].Paths) != 2 || a.tagRemoval == nil {
		t.Fatal("removing a tag item should require confirmation")
	}
	click("移除")
	if !slices.Equal(a.state.Tags[0].Paths, []string{second}) || len(a.state.Entries) != 2 {
		t.Fatal(a.state.Tags, a.state.Entries)
	}
	click("返回文件架")
	a.remove(nil)
	v.Frame()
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
	v := newUITester(a.draw, shelfWidth, shelfHeight)
	for _, label := range []string{"排列方式", "列表", "example.txt"} {
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	if a.state.Preferences.Layout != "compact-list" || !a.shelfSelection().Has(pathKey(file)) || v.HasText(dir) {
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
	for _, size := range [][2]int{{205, shelfHeight}, {258, shelfHeight}, {shelfWidth, shelfHeight}} {
		a := testApp(t)
		v := newUITester(a.draw, size[0], size[1])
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

func TestTagListSelectionAndDragPaths(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	first, middle, last := filepath.Join(dir, "first.txt"), filepath.Join(dir, "middle.txt"), filepath.Join(dir, "last.txt")
	paths := []string{first, middle, last}
	if err := a.state.saveTag("", "Release", paths); err != nil {
		t.Fatal(err)
	}
	a.openTagManager(nil)
	if a.tagActive != "Release" {
		t.Fatal("the first tag must be selected when the manager opens")
	}
	v := newUITester(a.draw, 396, 480)
	for _, label := range []string{"添加文件夹…", "删除标签", "拖出整个标签"} {
		if _, ok := v.Find(label); !ok {
			t.Fatalf("action %q should be visible directly", label)
		}
	}
	if err := v.Click("first.txt"); err != nil {
		t.Fatal(err)
	}
	if err := clickWith(v, ui.Cmd, "last.txt"); err != nil {
		t.Fatal(err)
	}
	if got := a.tagDragPaths(paths, true); !slices.Equal(got, []string{first, last}) {
		t.Fatal("wrong files for the selected drag", got, v.Texts())
	}
	if got := a.tagDragPaths(paths, false); !slices.Equal(got, paths) {
		t.Fatal("wrong files for the whole-tag drag", got)
	}
	if err := v.Click("first.txt"); err != nil {
		t.Fatal(err)
	}
	if err := clickWith(v, ui.Shift, "last.txt"); err != nil {
		t.Fatal(err)
	}
	if got := a.tagDragPaths(paths, true); !slices.Equal(got, paths) {
		t.Fatal("wrong files for the range", got)
	}
	a.metadata[pathKey(middle)] = fileMetadata{missing: true}
	if got := a.tagDragPaths(paths, false); !slices.Equal(got, []string{first, last}) {
		t.Fatal("invalid references should not be dragged", got)
	}
	if got := a.state.Tags[0].Paths; !slices.Equal(got, paths) || len(a.state.Entries) != 0 {
		t.Fatal("dragging must not alter the tag or shelf", a.state.Tags, a.state.Entries)
	}
}

func TestTagRowsAndGroupStartFileDrags(t *testing.T) {
	for _, label := range []string{"first.txt", "拖出整个标签"} {
		t.Run(label, func(t *testing.T) {
			a := testApp(t)
			root := t.TempDir()
			first, second := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt")
			if err := a.state.saveTag("", "Release", []string{first, second}); err != nil {
				t.Fatal(err)
			}
			a.openTagManager(nil)
			a.selectTag("Release")
			v := newUITester(a.draw, 396, 480)
			if err := v.Click("first.txt"); err != nil {
				t.Fatal(err)
			}
			if err := clickWith(v, ui.Cmd, "second.txt"); err != nil {
				t.Fatal(err)
			}
			r, ok := v.Find(label)
			if !ok {
				t.Fatal(v.Texts())
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			v.Press(ui.Point{X: x, Y: y}, 0)
			v.MoveTo(ui.Point{X: x + 24, Y: y})
			if !a.dragging || a.tagSelection().Len() != 2 {
				t.Fatalf("%q did not start a file drag with selection intact", label)
			}
			v.Release(ui.Point{X: x + 24, Y: y})
		})
	}
}

func TestTagShortcutsKeepSelectionAcrossPreviewAndConfirmBulkRemoval(t *testing.T) {
	a := testApp(t)
	first := writePreviewFixture(t, "first.txt", "first")
	second := writePreviewFixture(t, "second.txt", "second")
	third := writePreviewFixture(t, "third.txt", "third")
	paths := []string{first, second, third}
	if err := a.state.saveTag("", "Release", paths); err != nil {
		t.Fatal(err)
	}
	if err := a.state.saveTag("", "Other", []string{third}); err != nil {
		t.Fatal(err)
	}
	a.state.add(paths)
	a.openTagManager(nil)
	v := newUITester(a.draw, 396, 480)
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	click("first.txt")
	v.Key(ui.Shift, ui.KeyDown)
	v.Key(ui.Shift, ui.KeyRight)
	if a.tagRow != 2 || a.tagSelection().Len() != 3 {
		t.Fatal("Shift+Down/Right should extend selection to the last item")
	}
	v.Key(ui.Shift, ui.KeyUp)
	v.Key(ui.Shift, ui.KeyLeft)
	if a.tagRow != 0 || a.tagSelection().Len() != 1 {
		t.Fatal("Shift+Up/Left should contract the selection back to the anchor")
	}
	v.Key(ui.Shift, ui.KeyDown)
	v.Key(0, ui.KeySpace)
	if a.view != "preview" || a.preview.path != second {
		t.Fatalf("Space should preview the current item in the range: %q, %q", a.view, a.preview.path)
	}
	v.Key(0, ui.KeyEscape)
	if a.view != "tags" || a.tagActive != "Release" || a.tagSelection().Len() != 2 {
		t.Fatal("closing preview should restore tag and selection")
	}
	v.Key(0, ui.KeyDelete)
	if a.tagRemoval == nil || len(a.tagRemoval.keys) != 2 || len(a.state.Tags[0].Paths) != 3 {
		t.Fatal("Delete should request confirmation for the range")
	}
	v.Key(0, ui.KeyEscape)
	if a.view != "tags" || a.tagRemoval != nil || len(a.state.Tags[0].Paths) != 3 {
		t.Fatal("Escape should dismiss the removal dialog without changing the tag")
	}
	click("移除所选")
	click("移除")
	if !slices.Equal(a.state.Tags[0].Paths, []string{third}) || len(a.state.Entries) != 3 {
		t.Fatal("bulk removal must only unlink selected tag items", a.state.Tags, a.state.Entries)
	}
	click("删除标签")
	v.Key(0, ui.KeyEscape)
	if len(a.state.Tags) != 2 {
		t.Fatal("canceling tag deletion should retain every tag")
	}
	click("删除标签")
	click("删除")
	if len(a.state.Tags) != 1 || a.tagActive != "Other" || len(a.state.Entries) != 3 {
		t.Fatal("tag deletion must preserve source files and select the next tag")
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("tag removal changed a disk file", err)
		}
	}
}
