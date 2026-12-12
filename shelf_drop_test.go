package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestFileDragDataPreservesLocalPaths(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "Q版花裙像素精灵.png"),
		filepath.Join(dir, "中文 空格 #100% + 🗂️.txt"),
		filepath.Join(dir, "literal%20%2F%23.txt"),
	}
	if runtime.GOOS == "windows" {
		paths = append(paths, `\\server\共享目录\项目 A.txt`)
	}
	for _, want := range [][]string{paths[:1], paths[1:2], paths} {
		data, err := fileDragData(want...)
		if err != nil {
			t.Fatal(err)
		}
		got, err := data.Files()
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("dragged paths %q, want %q (error %v)", got, want, err)
		}
		formats := data.Formats()
		if runtime.GOOS == "windows" {
			if !slices.Equal(formats, []transfer.Format{transfer.FileList}) {
				t.Fatalf("Windows must offer only local files, got %v", formats)
			}
		} else if !slices.Contains(formats, transfer.URIList) {
			t.Fatal("lost the native URI list on non-Windows platforms")
		}
	}
	if _, err := fileDragData("relative.png"); err == nil {
		t.Fatal("accepted a relative path")
	}
}

func TestShelfDropImportsImageWithoutLocalPath(t *testing.T) {
	a := testApp(t)
	a.statePath = filepath.Join(t.TempDir(), "shelf.json")
	shelf := ui.NewTester(a.draw, 316, 296)
	data := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.URIList, []byte("https://example.invalid/image.png")),
		transfer.Bytes(transfer.PNG, iconPNG),
	))
	for range 2 {
		if shelf.DropData(ui.Point{X: 110, Y: 100}, data, transfer.Copy) != transfer.Copy {
			t.Fatal("the shelf rejected the image drop")
		}
	}
	if len(a.state.Entries) != 2 || a.state.Entries[0].Path == a.state.Entries[1].Path {
		t.Fatalf("each drop should have its own file: %+v", a.state.Entries)
	}
	for _, entry := range a.state.Entries {
		raw, err := os.ReadFile(entry.Path)
		if err != nil || !bytes.Equal(raw, iconPNG) {
			t.Fatalf("imported file %q does not match the image: %v", entry.Path, err)
		}
	}
}

func TestDropImportRejectsInvalidNamesAndPartialFiles(t *testing.T) {
	a := testApp(t)
	a.statePath = filepath.Join(t.TempDir(), "shelf.json")
	for _, name := range []string{"../image.png", `..\image.png`, `image.png:Zone.Identifier`, "image. "} {
		if _, err := a.importDropFile(name, bytes.NewReader(nil), 0, 3); err == nil {
			t.Errorf("accepted unsafe filename %q", name)
		}
	}
	if _, err := a.importDropFile("image.png", bytes.NewReader([]byte{1, 2, 3, 4}), -1, 3); err == nil {
		t.Fatal("accepted oversized file")
	}
	if _, err := a.importDropFile("image.png", bytes.NewReader([]byte{1}), 2, 3); err == nil {
		t.Fatal("accepted incomplete file")
	}
	files, err := os.ReadDir(filepath.Join(filepath.Dir(a.statePath), "imports"))
	if err != nil || len(files) != 0 {
		t.Fatalf("left partially written files: %v, %v", files, err)
	}
}
