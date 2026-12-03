package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCopyPreservesExistingFileAndOnlyCopiesChosenPaths(t *testing.T) {
	for _, engine := range []string{"native", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			source, dest := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(source, "报告.txt"), "selected")
			writeFile(t, filepath.Join(source, "sibling.txt"), "other")
			writeFile(t, filepath.Join(dest, "报告.txt"), "original")
			path, skipped, err := copyEntry(t.Context(), filepath.Join(source, "报告.txt"), dest, engine, "rename")
			if err != nil || skipped || filepath.Base(path) != "报告 (2).txt" {
				t.Fatalf("copy = %q, skipped=%v, err=%v", path, skipped, err)
			}
			checkFile(t, path, "selected")
			checkFile(t, filepath.Join(dest, "报告.txt"), "original")
			if _, err := os.Stat(filepath.Join(dest, "sibling.txt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unselected sibling stat: %v", err)
			}
			if _, skipped, err := copyEntry(t.Context(), filepath.Join(source, "报告.txt"), dest, engine, "skip"); !skipped || err != nil {
				t.Fatalf("collision skip = %v, err=%v", skipped, err)
			}
		})
	}
}

func TestWindowsCopyOfDirectoryAndCanceledJob(t *testing.T) {
	for _, engine := range []string{"native", "robocopy"} {
		t.Run(engine, func(t *testing.T) {
			root, target := t.TempDir(), t.TempDir()
			source := filepath.Join(root, "batch")
			if err := os.MkdirAll(filepath.Join(source, "empty"), 0700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(source, "one.txt"), "file content")
			if _, _, err := copyEntry(t.Context(), source, filepath.Join(source, "empty"), engine, "rename"); err == nil {
				t.Fatal("copy into source descendant was accepted")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, _, err := copyEntry(ctx, source, target, engine, "rename"); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
			path, _, err := copyEntry(t.Context(), source, target, engine, "rename")
			if err != nil {
				t.Fatal(err)
			}
			checkFile(t, filepath.Join(path, "one.txt"), "file content")
			if empty, err := os.ReadDir(filepath.Join(path, "empty")); err != nil || len(empty) != 0 {
				t.Fatalf("empty directory not preserved: %v, %v", empty, err)
			}
		})
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, want %q, err=%v", path, got, want, err)
	}
}
