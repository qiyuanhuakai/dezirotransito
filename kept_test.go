package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
)

func prepareKept(t *testing.T) (*application, keepRequest) {
	t.Helper()
	a := testApp(t)
	base := t.TempDir()
	path := filepath.Join(base, "文档.txt")
	if err := os.WriteFile(path, []byte("内容"), 0600); err != nil {
		t.Fatal(err)
	}
	a.statePath = filepath.Join(base, "state", "shelf.json")
	legacy := shelfState{Entries: []shelfEntry{{Path: path, Batch: 17}}, Tags: []fileTag{{Name: "A", Paths: []string{path}}, {Name: "B", Paths: []string{path}}}}
	if err := saveShelf(a.statePath, legacy); err != nil {
		t.Fatal(err)
	}
	state, err := loadShelf(a.statePath)
	if err != nil {
		t.Fatal(err)
	}
	a.state = state
	id := state.Entries[0].Record
	if !state.migratedRecords || !validToken(id) || len(state.Records) != 1 || state.Tags[0].Records[0] != id || state.Tags[1].Records[0] != id {
		t.Fatal("record migration", state)
	}
	before := state.Records[id]
	after, err := captureCopy(t.Context(), a.statePath, before)
	if err != nil {
		t.Fatal(err)
	}
	return a, keepRequest{id: id, before: before, after: after}
}

func TestKeptRestartAndLibrary(t *testing.T) {
	a, j := prepareKept(t)
	a.writer = newStateWriter(a.statePath, nil)
	defer a.writer.close()
	a.shelfSelection().Add(pathKey(j.before.Source))
	a.tagSelection().Add(pathKey(j.before.Source))
	a.state.Tags[0].KeepCopies = true
	a.save()
	if n, err := a.publishCopies([]keepRequest{j}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	path := j.after.path(a.statePath)
	if !a.shelfSelection().Has(pathKey(path)) || !a.tagSelection().Has(pathKey(path)) {
		t.Fatal("lost selection")
	}
	if j.before.Identity.Index != 0 && a.pathsWithSavedCopies([]string{j.before.Source})[0] != path {
		t.Fatal("duplicate snapshot")
	}
	if auto := a.newAutoCopies("A", []string{path, j.before.Source}); len(auto) != 1 || auto[0] != j.before.Source {
		t.Fatal(auto)
	}
	if err := os.Remove(j.before.Source); err != nil {
		t.Fatal(err)
	}
	state, err := loadShelf(a.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state.migratedRecords || state.Entries[0].Path != path || state.Entries[0].Record != j.id || state.Entries[0].Batch != 17 || !state.Tags[0].KeepCopies || state.Tags[0].Paths[0] != path || state.Tags[1].Paths[0] != path {
		t.Fatal(state)
	}
	if data, err := os.ReadFile(a.resolvePath(path)); err != nil || string(data) != "内容" {
		t.Fatal(err, string(data))
	}
	a.state.Preferences.RemoveAfterDrag = true
	a.state.Preferences.HideAfterDrag = false
	a.finishFileDrag([]string{path}, true, transfer.Result{Operation: transfer.Copy})
	if len(a.state.Entries) != 1 {
		t.Fatal("drag consumed saved entry")
	}
	a.transferPaths = []string{path}
	a.destination = t.TempDir()
	a.startTransfer(false, true)
	if a.cancel != nil || !a.hasProtectedSource() || !a.moveProtected(filepath.Dir(path)) || a.moveProtected(j.before.Source) {
		t.Fatal("unprotected saved file")
	}
	a.remove(nil)
	a.state.Tags = nil
	a.undo = nil
	a.save()
	if err := a.commitCopies(); err != nil {
		t.Fatal(err)
	}
	state, err = loadShelf(a.statePath)
	if err != nil || len(state.Entries) != 0 || len(state.Tags) != 0 || state.Records[j.id] != j.after {
		t.Fatal(state, err)
	}
	a.state = state
	a.view = "copies"
	view := newUITester(a.draw, detailMinWidth, 380)
	if !view.HasText("已保留的副本") || !view.HasText(j.after.Name) || !view.HasText("更新副本") {
		t.Fatal(view.Texts())
	}
	if err := view.Click("删除副本"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("移入回收站") {
		t.Fatal("missing confirmation", view.Texts())
	}
	if err := view.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestKeptCommitFailureRollsBack(t *testing.T) {
	a, j := prepareKept(t)
	// A directory at the writer's target makes atomic replacement fail.
	a.writer = newStateWriter(t.TempDir(), nil)
	defer a.writer.close()
	if n, err := a.publishCopies([]keepRequest{j}); n != 0 || err == nil {
		t.Fatal(n, err)
	}
	if a.state.Records[j.id] != j.before || a.state.Tags[0].Paths[0] != j.before.Source || a.state.Entries[0].Path != j.before.Source {
		t.Fatal(a.state)
	}
	if _, err := os.Stat(j.after.path(a.statePath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := os.Stat(j.before.Source); err != nil {
		t.Fatal(err)
	}
}

func TestKeptReleaseAndReaddedOriginal(t *testing.T) {
	for _, again := range []bool{true, false} {
		a, j := prepareKept(t)
		if n, err := a.publishCopies([]keepRequest{j}); n != 1 || err != nil {
			t.Fatal(n, err)
		}
		if again {
			a.state.add([]string{j.before.Source})
		}
		a.releaseVersion(j.id)
		if len(a.state.Records) != 1 || len(a.state.Entries) != 1 || a.state.Entries[0].Path != j.before.Source || a.state.Tags[0].Paths[0] != j.before.Source || a.state.Entries[0].Record != a.state.Tags[1].Records[0] {
			t.Fatal(a.state)
		}
	}
}

func TestKeptRejectsSymlinks(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "folder")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(source, "cycle")); err != nil {
		t.Skip(err)
	}
	statePath := filepath.Join(dir, "state", "shelf.json")
	if _, err := captureCopy(t.Context(), statePath, sourceRecord(source)); err == nil {
		t.Fatal("link followed")
	}
	if entries, err := os.ReadDir(copyRoot(statePath)); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
