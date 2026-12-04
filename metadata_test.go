package main

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestThumbnailBudgetEvictsLeastRecentlyViewed(t *testing.T) {
	a := testApp(t)
	const side = 144
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, side, side)))
	limit := thumbnailBudget / (side * side * 4)
	for i := 0; i < limit; i++ {
		a.applyFileMetadata(fmt.Sprint(i), fileMetadata{hasThumbnail: true, thumbnail: bitmap})
	}
	a.thumbnails.get("0")
	a.applyFileMetadata("new", fileMetadata{hasThumbnail: true, thumbnail: bitmap})
	if a.thumbnails.get("0") == nil || a.thumbnails.get("1") != nil || a.thumbnails.get("new") == nil {
		t.Fatal("thumbnail cache did not evict its least recently viewed entry")
	}
	if a.thumbnails.bytes > thumbnailBudget || len(a.thumbnails.byPath) != limit ||
		!a.metadata["1"].hasThumbnail || a.metadata["0"].thumbnail != nil {
		t.Fatal("eviction exceeded the pixel budget or discarded metadata")
	}
	a.forgetMetadata("new")
	if a.thumbnails.get("new") != nil || a.thumbnails.bytes != (limit-1)*side*side*4 {
		t.Fatal("removed file kept its thumbnail allocation")
	}
}

func TestFileProbesCancelWhenShelfIsHiddenAndRestartOnDemand(t *testing.T) {
	a := testApp(t)
	a.probes = make(chan *fileProbe, 2)
	path := filepath.Join(t.TempDir(), "first.png")
	a.metadataFor(path)
	a.metadataFor(filepath.Join(t.TempDir(), "second.png"))
	first, second := <-a.probes, <-a.probes
	a.stopFileProbes()
	if first.ctx.Err() == nil || second.ctx.Err() == nil {
		t.Fatal("hidden shelf left file reads pending")
	}
	a.metadataFor(path)
	select {
	case next := <-a.probes:
		if next == first || next.path != path || next.ctx.Err() != nil {
			t.Fatal("showing the file did not schedule a fresh read")
		}
	default:
		t.Fatal("missing replacement read for canceled request")
	}
	a.stopFileProbes()
}

func TestEvictedThumbnailIsReadAgainWhenRowReturns(t *testing.T) {
	a := testApp(t)
	a.probes = make(chan *fileProbe, 1)
	path := filepath.Join(t.TempDir(), "photo.png")
	a.metadataFrame = 5
	a.metadata[pathKey(path)] = fileMetadata{
		checked: time.Now(), hasThumbnail: true, lastThumbnailFrame: 4,
	}
	a.metadataFor(path)
	if len(a.probes) != 0 {
		t.Fatal("a continuously visible row retried an evicted thumbnail")
	}
	a.metadataFrame += 2
	a.metadataFor(path)
	select {
	case probe := <-a.probes:
		if !probe.reloadThumbnail {
			t.Fatal("returning row did not request the thumbnail again")
		}
	default:
		t.Fatal("returning row did not schedule a read")
	}
	a.stopFileProbes()
}
