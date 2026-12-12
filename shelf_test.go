package main

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestClearingShelfReleasesItsEntryCapacity(t *testing.T) {
	dir := t.TempDir()
	var s shelfState
	s.add([]string{filepath.Join(dir, "first"), filepath.Join(dir, "second")})
	removed := s.remove(nil)
	if len(removed) != 2 || cap(s.Entries) != 0 {
		t.Fatalf("cleared %d entries, kept capacity %d", len(removed), cap(s.Entries))
	}
	s.undo(removed)
	if len(s.Entries) != 2 {
		t.Fatal("cleared entries cannot be restored")
	}
}

func TestUndoRemovalsKeepsThePositionOfFilesAddedAgain(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first")
	moved := filepath.Join(dir, "moved")
	middle := filepath.Join(dir, "middle")
	last := filepath.Join(dir, "last")
	extra := filepath.Join(dir, "extra")
	var s shelfState
	s.add([]string{first, moved, middle, last})
	removed := s.remove(map[string]bool{pathKey(first): true, pathKey(moved): true, pathKey(last): true})
	s.add([]string{extra, moved})
	s.undo(removed)
	want := []string{first, middle, extra, last, moved}
	if len(s.Entries) != len(want) {
		t.Fatalf("restored %d entries, want %d", len(s.Entries), len(want))
	}
	for i, path := range want {
		if s.Entries[i].Path != path {
			t.Fatalf("entry %d is %q, want %q", i, s.Entries[i].Path, path)
		}
	}
}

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
	want := []shelfEntry{
		{Path: one, Batch: 1, Record: s.byPath[pathKey(one)]},
		{Path: two, Batch: 1, Record: s.byPath[pathKey(two)]},
		{Path: three, Batch: 2, Record: s.byPath[pathKey(three)]},
	}
	if !slices.Equal(restored.Entries, want) || restored.Preferences.Mode != "dark" {
		t.Fatalf("unexpected restored shelf: %#v", restored)
	}
}

func TestShakeRequiresHeldButtonAndReversals(t *testing.T) {
	now := time.Now()
	points := []int{0, 50, 0, 52, 1}
	var detector shakeDetector
	for i, x := range points {
		if detector.sample(image.Pt(x, 0), false, now.Add(time.Duration(i)*70*time.Millisecond), defaultShakeGesture()) {
			t.Fatal("shake triggered without the primary button")
		}
	}
	for i, x := range []int{0, 35, 70, 110, 150} {
		if detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i)*70*time.Millisecond), defaultShakeGesture()) {
			t.Fatal("straight movement triggered the shake")
		}
	}
	now = now.Add(time.Second)
	for i, x := range points {
		triggered := detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i)*70*time.Millisecond), defaultShakeGesture())
		if triggered != (i == len(points)-1) {
			t.Fatalf("unexpected result at sample %d: %t", i, triggered)
		}
	}
	for i, x := range points {
		if detector.sample(image.Pt(x, 0), true, now.Add(time.Duration(i+5)*70*time.Millisecond), defaultShakeGesture()) {
			t.Fatal("shake triggered during cooldown")
		}
	}
}

func TestShakeParametersGateTheSameTrace(t *testing.T) {
	cfg := defaultShakeGesture()
	run := func(p shakeGesture, interval time.Duration) bool {
		var d shakeDetector
		start := time.Unix(100, 0)
		for i, x := range []int{0, 50, 0, 52, 1} {
			if d.sample(image.Pt(x, 0), true, start.Add(time.Duration(i)*interval), p) {
				return true
			}
		}
		return false
	}
	if !run(cfg, 70*time.Millisecond) {
		t.Fatal("default trace rejected")
	}
	for _, p := range []shakeGesture{{65, 3, 640, 1150}, {30, 4, 640, 1150}, {30, 3, 250, 1150}} {
		if run(p, 70*time.Millisecond) {
			t.Fatalf("threshold ignored: %+v", p)
		}
	}
	var d shakeDetector
	config := shakeGesture{30, 3, 640, 2400}
	start := time.Unix(200, 0)
	for _, offset := range []int{0, 1500, 3000} {
		got := false
		for i, x := range []int{0, 50, 0, 52, 1} {
			got = got || d.sample(image.Pt(x, 0), true, start.Add(time.Duration(offset+i*40)*time.Millisecond), config)
		}
		if got != (offset != 1500) {
			t.Fatal("cooldown ignored", offset, got)
		}
	}
}
