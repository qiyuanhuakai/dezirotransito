package main

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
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
	directory, missing, pending bool
	checked                     time.Time
	thumbnail                   *ui.Bitmap
}

func readMetadata(path string) fileMetadata {
	m := fileMetadata{checked: time.Now()}
	info, err := os.Stat(path)
	if err != nil {
		m.missing = true
		return m
	}
	m.directory = info.IsDir()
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
	config, _, err := image.DecodeConfig(f)
	if err != nil || config.Width <= 0 || config.Height <= 0 ||
		config.Width > 10000 || config.Height > 10000 || config.Width*config.Height > 24000000 {
		return m
	}
	if _, err := f.Seek(0, 0); err != nil {
		return m
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return m
	}
	bounds := src.Bounds()
	scale := float64(max(bounds.Dx(), bounds.Dy())) / 72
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
		case path := <-a.probes:
			metadata := readMetadata(path)
			mygo.RunOnMain(func() {
				key := pathKey(path)
				if old, exists := a.metadata[key]; exists && old.pending {
					if metadata.missing {
						metadata.directory = old.directory
					}
					a.metadata[key] = metadata
					a.window.Invalidate()
				}
			})
		}
	}
}

func (a *application) refreshProbes() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.shutdown:
			return
		case now := <-ticker.C:
			mygo.RunOnMain(func() {
				if a.window.IsVisible() && a.view == "" && len(a.state.Entries) > 0 {
					a.nextProbe = now
					a.window.Invalidate()
				}
			})
		}
	}
}

func (a *application) metadataFor(path string) fileMetadata {
	key := pathKey(path)
	m := a.metadata[key]
	if !m.pending && (m.checked.IsZero() || m.checked.Before(a.nextProbe.Add(-25*time.Second))) {
		select {
		case a.probes <- path:
			m.pending = true
			a.metadata[key] = m
		default:
		}
	}
	return m
}
