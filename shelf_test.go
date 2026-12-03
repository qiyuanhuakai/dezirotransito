package main

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestShelfRestoresReferencesAndOnlyUndoRemovedItems(t *testing.T) {
	root := t.TempDir()
	one, two, three := filepath.Join(root, "a", "note.txt"), filepath.Join(root, "b", "note.txt"), filepath.Join(root, "image.png")
	path := filepath.Join(root, "config", "shelf.json")
	s, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	if added, matched := s.add([]string{one, two, one, "relative.txt"}); added != 2 || len(matched) != 2 {
		t.Fatalf("got %d new files and %d highlighted entries", added, len(matched))
	}
	s.add([]string{three})
	removed := s.remove(map[string]bool{pathKey(two): true})
	s.undo(removed)
	if err := saveShelf(path, s); err != nil {
		t.Fatal(err)
	}
	s.Preferences.Mode = "dark"
	if err := saveShelf(path, s); err != nil {
		t.Fatal(err)
	}
	restored, err := loadShelf(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(restored.Entries, []shelfEntry{{one, 1}, {two, 1}, {three, 2}}) || restored.Preferences.Mode != "dark" {
		t.Fatalf("unexpected restored shelf: %#v", restored)
	}
}

func TestShakeRequiresHeldButtonAndReversals(t *testing.T) {
	now := time.Now()
	points := []int{0, 50, 0, 52, 1}
	var detector shakeDetector
	for i, x := range points {
		if detector.sample(image.Pt(x, 0), false, now.Add(time.Duration(i)*70*time.Millisecond)) {
			t.Fatal("shake triggered without the primary button")
		}
	}
	for i, x := range []int{0, 35, 70, 110, 150} {
		if detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i)*70*time.Millisecond)) {
			t.Fatal("straight movement triggered the shake")
		}
	}
	now = now.Add(time.Second)
	for i, x := range points {
		triggered := detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i)*70*time.Millisecond))
		if triggered != (i == len(points)-1) {
			t.Fatalf("unexpected result at sample %d: %t", i, triggered)
		}
	}
	for i, x := range points {
		if detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i+5)*70*time.Millisecond)) {
			t.Fatal("shake triggered during cooldown")
		}
	}
}
