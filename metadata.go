package main

import (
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
	thumbnail          *ui.Bitmap
}

type fileProbe struct {
	path     string
	previous fileMetadata
	ctx      context.Context
	cancel   context.CancelFunc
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
	if !old.missing && !old.checked.IsZero() && old.modified.Equal(m.modified) && old.bytes == m.bytes && old.directory == m.directory {
		m.thumbnail = old.thumbnail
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
	return m
}

func (a *application) probeFiles() {
	for {
		select {
		case <-a.shutdown:
			return
		case probe := <-a.probes:
			if probe.ctx.Err() != nil {
				continue
			}
			metadata := readMetadata(probe)
			if probe.ctx.Err() != nil {
				continue
			}
			mygo.RunOnMain(func() {
				key := pathKey(probe.path)
				if old, exists := a.metadata[key]; exists && old.request == probe {
					if metadata.missing {
						metadata.directory = old.directory
					}
					a.metadata[key] = metadata
					a.invalidateShelf()
				}
			})
		}
	}
}

func (a *application) scheduleProbeRefresh() {
	if a.probeTimer != nil {
		a.probeTimer.Stop()
	}
	a.probeTimer = time.AfterFunc(5*time.Second, func() {
		mygo.RunOnMain(func() {
			if a.shelfVisible() {
				a.nextProbe = time.Now()
				if a.view == "tags" || (a.view == "" && len(a.state.Entries) > 0) {
					a.invalidateShelf()
				}
				a.scheduleProbeRefresh()
			}
		})
	})
}

func (a *application) metadataFor(path string) fileMetadata {
	key := pathKey(path)
	m := a.metadata[key]
	if m.request == nil && (m.checked.IsZero() || m.checked.Before(a.nextProbe.Add(-25*time.Second))) {
		ctx, cancel := context.WithCancel(context.Background())
		probe := &fileProbe{path: path, previous: m, ctx: ctx, cancel: cancel}
		select {
		case a.probes <- probe:
			m.request = probe
			a.metadata[key] = m
		default:
			cancel()
		}
	}
	return m
}

func (a *application) forgetMetadata(key string) {
	if req := a.metadata[key].request; req != nil {
		req.cancel()
	}
	delete(a.metadata, key)
}
