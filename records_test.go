package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRecordMoveAndReplacement(t *testing.T) {
	// macOS bookmarks can return the canonical /private/var path for /var.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "素材.png")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	a.statePath = filepath.Join(base, "state", "shelf.json")
	a.state.add([]string{path})
	for _, name := range []string{"素材", "待发送"} {
		if err := a.state.saveTag("", name, []string{path}); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveShelf(a.statePath, a.state); err != nil {
		t.Fatal(err)
	}
	entry := a.state.Entries[0]
	r := a.state.Records[entry.Record]
	if r.Identity.Index == 0 {
		t.Skip("no file ID")
	}
	dir := base
	if runtime.GOOS != "linux" {
		dir = filepath.Join(base, "sub")
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(dir, "移动后.png")
	if err := os.Rename(path, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(a.statePath)
	if err != nil {
		t.Fatal(err)
	}
	a.state = loaded
	a.shelfSelection().Add(pathKey(path))
	if got := a.resolvePath(path); pathKey(got) != pathKey(dest) {
		t.Fatalf("found %q want %q id %+v after %+v", got, dest, r.Identity, identifyPath(dest))
	}
	if a.state.Entries[0].Batch != entry.Batch || a.state.Entries[0].Record != entry.Record || !a.shelfSelection().Has(pathKey(dest)) || a.state.Records[entry.Record].Previous != path {
		t.Fatal(a.state)
	}
	for _, tag := range a.state.Tags {
		if tag.Records[0] != entry.Record || pathKey(tag.Paths[0]) != pathKey(dest) {
			t.Fatal(tag)
		}
	}
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	if got := r.resolve(); got != "" {
		t.Fatalf("bound to replacement: %q", got)
	}
}

func TestKeptFolder(t *testing.T) {
	base := t.TempDir()
	statePath := filepath.Join(base, "state", "shelf.json")
	dir := filepath.Join(base, "素材")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(p, []byte("version1"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := captureCopy(t.Context(), statePath, sourceRecord(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("version2"), 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := captureCopy(t.Context(), statePath, r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if failed, err := captureCopy(t.Context(), statePath, updated); err == nil || failed != updated {
		t.Fatal("lost last good copy")
	}
	for rec, want := range map[fileRecord]string{r: "version1", updated: "version2"} {
		data, err := os.ReadFile(filepath.Join(rec.path(statePath), "file.txt"))
		if err != nil || string(data) != want {
			t.Fatal(string(data), err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := captureCopy(ctx, statePath, r); err == nil {
		t.Fatal("cancellation ignored")
	}
	if _, err := captureCopy(t.Context(), statePath, sourceRecord(base)); err == nil {
		t.Fatal("recursive copy permitted")
	}
}
