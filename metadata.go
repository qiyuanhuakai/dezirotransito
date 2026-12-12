package main

import (
	"container/list"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type fileMetadata struct {
	directory, missing bool
	request            *fileProbe
	modified           time.Time
	bytes              int64
	checked            time.Time
	hasThumbnail       bool
	lastThumbnailFrame uint64
	thumbnail          *ui.Bitmap
}

type fileProbe struct {
	record          fileRecord
	path, key       string
	previous        fileMetadata
	reloadThumbnail bool
	ctx             context.Context
	cancel          context.CancelFunc
}

const thumbnailBudget = 8 << 20

// Bound the retained pixel data without discarding file status for evicted images.
type thumbnailCache struct {
	byPath map[string]*list.Element
	lru    list.List
	bytes  int
}

type cachedThumbnail struct {
	key    string
	bitmap *ui.Bitmap
	bytes  int
}

func (c *thumbnailCache) get(key string) *ui.Bitmap {
	if e := c.byPath[key]; e != nil {
		c.lru.MoveToFront(e)
		return e.Value.(cachedThumbnail).bitmap
	}
	return nil
}

func (c *thumbnailCache) put(key string, bitmap *ui.Bitmap) {
	c.remove(key)
	w, h := bitmap.Size()
	size := w * h * 4
	if size > thumbnailBudget {
		return
	}
	if c.byPath == nil {
		c.byPath = make(map[string]*list.Element)
	}
	for c.bytes+size > thumbnailBudget {
		c.remove(c.lru.Back().Value.(cachedThumbnail).key)
	}
	c.byPath[key] = c.lru.PushFront(cachedThumbnail{key, bitmap, size})
	c.bytes += size
}

func (c *thumbnailCache) remove(key string) {
	if e := c.byPath[key]; e != nil {
		c.bytes -= e.Value.(cachedThumbnail).bytes
		c.lru.Remove(e)
		delete(c.byPath, key)
	}
}

type probeReader struct {
	ctx context.Context
	io.Reader
}

func (r probeReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func readMetadata(probe *fileProbe) fileMetadata {
	path := probe.path
	m := fileMetadata{checked: time.Now()}
	info, err := os.Stat(path)
	if err != nil {
		m.missing = true
		return m
	}
	m.directory = info.IsDir()
	m.modified, m.bytes = info.ModTime(), info.Size()
	old := probe.previous
	if !probe.reloadThumbnail && !old.missing && !old.checked.IsZero() &&
		old.modified.Equal(m.modified) && old.bytes == m.bytes && old.directory == m.directory {
		m.hasThumbnail = old.hasThumbnail
		return m
	}
	if !info.Mode().IsRegular() || info.Size() > 40<<20 {
		return m
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return m
	}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	config, _, err := image.DecodeConfig(probeReader{probe.ctx, f})
	if err != nil || config.Width <= 0 || config.Height <= 0 ||
		config.Width > 10000 || config.Height > 10000 || config.Width*config.Height > 24000000 {
		return m
	}
	if _, err := f.Seek(0, 0); err != nil {
		return m
	}
	src, _, err := image.Decode(probeReader{probe.ctx, f})
	if err != nil || probe.ctx.Err() != nil {
		return m
	}
	bounds := src.Bounds()
	scale := max(1.0, float64(max(bounds.Dx(), bounds.Dy()))/144)
	target := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(bounds.Dx())/scale)), max(1, int(float64(bounds.Dy())/scale))))
	xdraw.ApproxBiLinear.Scale(target, target.Bounds(), src, bounds, xdraw.Over, nil)
	m.thumbnail = ui.NewBitmap(target)
	m.hasThumbnail = m.thumbnail != nil
	return m
}

// Keep at most two reads in flight across rapid hide/show cycles, including
// when the OS is still completing a read from an unavailable share.
func (a *application) startProbeWorker() {
	if a.shutdown == nil {
		return
	}
	for {
		n := a.probeWorkers.Load()
		if n >= 2 {
			return
		}
		if a.probeWorkers.CompareAndSwap(n, n+1) {
			break
		}
	}
	go a.probeFiles()
}

func (a *application) probeFiles() {
	defer func() {
		a.probeWorkers.Add(-1)
		// A producer may have seen two workers just as both were exiting.
		if len(a.probes) > 0 {
			select {
			case <-a.shutdown:
				return
			default:
				a.startProbeWorker()
			}
		}
	}()
	for {
		select {
		default:
			return
		case <-a.shutdown:
			return
		case probe := <-a.probes:
			if probe.ctx.Err() != nil {
				continue
			}
			resolved := probe.path
			if probe.record.Version == "" && probe.record.Source != "" {
				resolved = probe.record.resolve()
			}
			metadata := fileMetadata{missing: true, checked: time.Now()}
			var learned fileRecord
			if resolved == probe.path {
				metadata = readMetadata(probe)
				if !metadata.missing && probe.record.Source != "" && probe.record.Version == "" && probe.record.Identity.Index == 0 {
					learned = sourceRecord(resolved)
				}
			}
			if probe.ctx.Err() != nil {
				continue
			}
			mygo.RunOnMain(func() {
				defer probe.cancel()
				if probe.ctx.Err() != nil || a.metadata[probe.key].request != probe {
					return
				}
				id := a.state.byPath[probe.key]
				r := a.state.Records[id]
				if learned.Identity.Index != 0 && r == probe.record {
					r.Identity, r.Bookmark = learned.Identity, learned.Bookmark
					a.state.Records[id] = r
					a.save()
				}
				if resolved != "" && resolved != probe.path {
					if r == probe.record {
						r.Previous, r.Source = r.Source, resolved
						r.Bookmark = sourceBookmark(resolved)
						if a.replaceRecord(id, r) {
							a.save()
							notifyModel(a.edgeRevision)
							return
						}
					}
				}
				a.applyFileMetadata(probe.key, metadata)
				a.invalidateShelf()
				if a.edgeKind == "orb" && a.edge != nil {
					a.edge.Invalidate()
					notifyModel(a.edgeRevision)
				}
			})
		}
	}
}

func (a *application) applyFileMetadata(key string, m fileMetadata) {
	old := a.metadata[key]
	m.lastThumbnailFrame = old.lastThumbnailFrame
	if m.missing {
		m.directory = old.directory
	}
	if m.thumbnail != nil {
		a.thumbnails.put(key, m.thumbnail)
		m.thumbnail = nil
	} else if !m.hasThumbnail {
		a.thumbnails.remove(key)
	}
	a.metadata[key] = m
}

func (a *application) scheduleProbeRefresh(deadline time.Time) {
	if a.window == nil || !a.hiddenSince.IsZero() || a.probeTimer != nil && !deadline.Before(a.probeDeadline) {
		return
	}
	if a.probeTimer != nil {
		a.probeTimer.Stop()
	}
	a.probeDeadline = deadline
	a.probeTimer = time.AfterFunc(time.Until(deadline), func() {
		mygo.RunOnMain(func() {
			if !a.probeDeadline.Equal(deadline) {
				return
			}
			a.probeTimer, a.probeDeadline = nil, time.Time{}
			if a.shelfVisible() && (a.view == "" || a.view == "tags") {
				a.invalidateShelf()
			}
		})
	})
}

func (a *application) stopFileProbes() {
	if a.probeTimer != nil {
		a.probeTimer.Stop()
		a.probeTimer, a.probeDeadline = nil, time.Time{}
	}
	if a.probeCancel != nil {
		a.probeCancel()
		a.probeContext, a.probeCancel = nil, nil
		a.metadataFrame++
	}
}

func (a *application) metadataFor(path string) fileMetadata {
	key := pathKey(path)
	m := a.metadata[key]
	thumbnail := a.thumbnails.get(key)
	reloadThumbnail := false
	if m.hasThumbnail {
		// Reload when a row comes back into view. A very large viewport may
		// exceed the budget, so rows that stay visible must not fight over it.
		reloadThumbnail = thumbnail == nil &&
			(m.lastThumbnailFrame == 0 || a.metadataFrame-m.lastThumbnailFrame > 1)
		m.lastThumbnailFrame = a.metadataFrame
		a.metadata[key] = m
	}
	if a.probes != nil {
		a.probeMetadata(path, key, m, reloadThumbnail)
	}
	m.thumbnail = thumbnail
	return m
}

func (a *application) probeMetadata(path, key string, m fileMetadata, reloadThumbnail bool) {
	if !a.hiddenSince.IsZero() && a.edgeKind != "orb" {
		return
	}
	if m.request != nil {
		if m.request.ctx.Err() == nil {
			return
		}
		m.request = nil
		a.metadata[key] = m
	}
	if a.probeContext == nil {
		if a.window != nil && !a.shelfVisible() && a.edgeKind != "orb" {
			return
		}
		a.probeContext, a.probeCancel = context.WithCancel(context.Background())
	}
	// A visible row schedules its own next check. One timer services the
	// earliest deadline, so an empty shelf needs no polling or redraws.
	deadline := m.checked.Add(30 * time.Second)
	if !reloadThumbnail && time.Until(deadline) > 0 {
		a.scheduleProbeRefresh(deadline)
		return
	}
	ctx, cancel := context.WithCancel(a.probeContext)
	probe := &fileProbe{path: path, key: key, previous: m, reloadThumbnail: reloadThumbnail, ctx: ctx, cancel: cancel}
	probe.record = a.state.Records[a.state.byPath[key]]
	select {
	case a.probes <- probe:
		a.startProbeWorker()
		if a.metadata == nil {
			a.metadata = make(map[string]fileMetadata)
		}
		m.request = probe
		a.metadata[key] = m
	default:
		cancel()
	}
}

func (a *application) forgetMetadata(key string) {
	if req := a.metadata[key].request; req != nil {
		req.cancel()
	}
	a.thumbnails.remove(key)
	delete(a.metadata, key)
}
