package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestDesktopSelectionArguments(t *testing.T) {
	dir := t.TempDir()
	files := []string{"notes 你好.txt", "-draft.txt", "--paste-to", "folder"}
	want := make([]string, 0, len(files))
	for _, file := range files {
		want = append(want, filepath.Join(dir, file))
	}
	if got := argumentPaths(append([]string{"--collect"}, files...), dir); !slices.Equal(got, want) {
		t.Fatalf("desktop selection: %q, want %q", got, want)
	}
}
