package main

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestZipSelectionPreservesContentsAndPublishesOnce(t *testing.T) {
	dir := t.TempDir()
	docs := filepath.Join(dir, "资料")
	other := filepath.Join(dir, "其他")
	for _, folder := range []string{filepath.Join(docs, "empty"), other} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	first, second := filepath.Join(docs, "同名.txt"), filepath.Join(other, "同名.txt")
	for p, body := range map[string]string{first: "one", second: "two"} {
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "result.zip")
	want := map[string]string{"资料/": "", "资料/empty/": "", "资料/同名.txt": "one", "同名.txt": "one", "同名 (2).txt": "two"}
	if err := writeZIP(t.Context(), out, []string{docs, first, second}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(z.File) != len(want) {
		t.Fatal(len(z.File), want)
	}
	for _, f := range z.File {
		w, ok := want[f.Name]
		delete(want, f.Name)
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		r.Close()
		if !ok || err != nil || string(b) != w {
			t.Fatal(f.Name, string(b), w, err)
		}
	}
	z.Close()
	if err := writeZIP(t.Context(), out, []string{second}); err == nil {
		t.Fatal("replaced existing archive")
	}
	if err := writeZIP(t.Context(), filepath.Join(docs, "nested.zip"), []string{docs}); err == nil {
		t.Fatal("archived its own output")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	failed := filepath.Join(dir, "failed.zip")
	if err := writeZIP(cancelled, failed, []string{docs}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(failed); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("published a partial ZIP", err)
	}
	if staged, _ := filepath.Glob(filepath.Join(dir, ".transito-zip-*")); len(staged) != 0 {
		t.Fatal(staged)
	}
}

func TestBatchActionsRemoveAndRestoreReferences(t *testing.T) {
	root := t.TempDir()
	first, second, third := filepath.Join(root, "1.txt"), filepath.Join(root, "2.txt"), filepath.Join(root, "3.txt")
	for _, p := range []string{first, second, third} {
		if err := os.WriteFile(p, []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, layout := range []string{"list", "rack", "large"} {
		t.Run(layout, func(t *testing.T) {
			a := testApp(t)
			a.state.Preferences.Layout = layout
			a.state.add([]string{first, second})
			a.state.add([]string{third})
			v := newUITester(a.draw, 356, 350)
			target := "1.txt"
			if layout == "rack" {
				target = "批次 1"
			}
			if err := v.RightClick(target); err != nil {
				t.Fatal(err, v.Texts())
			}
			// On a short window the context menu is scrollable.
			firstRow, _ := v.Find("预览")
			if firstRow.H > 0 {
				v.Scroll(ui.Point{X: firstRow.X + firstRow.W/2, Y: firstRow.Y + firstRow.H/2}, 0, 350)
				v.Advance(250 * time.Millisecond)
			}
			if err := v.Click("删除整个批次"); err != nil {
				t.Fatal(err, v.Texts())
			}
			if len(a.state.Entries) != 1 || a.state.Entries[0].Path != third {
				t.Fatal(a.state.Entries)
			}
			if err := v.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			if len(a.state.Entries) != 3 || a.state.Entries[1].Path != second {
				t.Fatal(a.state.Entries)
			}
			for _, p := range []string{first, second} {
				b, err := os.ReadFile(p)
				if err != nil || string(b) != "source" {
					t.Fatal(p, err)
				}
			}
		})
	}
}

func TestPreviewShowsTextAndDirectoryContents(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	text := strings.Repeat("预览", previewTextLimit/len("预览")+1)
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if p := readPreview(t.Context(), file); !p.ready || !p.hasText || !p.textClipped ||
		!strings.HasPrefix(p.text, "预览") || !strings.HasPrefix(text, p.text) || len(p.text)%len("预") != 0 {
		t.Fatalf("text preview did not stop at a character boundary: %d bytes, clipped=%t", len(p.text), p.textClipped)
	}
	if p := readPreview(t.Context(), dir); len(p.entries) != 1 || p.entries[0].name != "notes.txt" || p.entries[0].directory {
		t.Fatalf("directory entries: %+v", p.entries)
	}
}
