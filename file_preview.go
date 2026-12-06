package main

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

type filePreview struct {
	path         string
	request      *filePreviewRequest
	ready        bool
	image        *ui.Bitmap
	detail, text string
}
type filePreviewRequest struct{ cancel context.CancelFunc }

func (a *application) togglePreview() {
	if a.view == "preview" {
		a.closeDetail()
		a.invalidateShelf()
		return
	}
	keys := a.selectedKeys()
	paths := a.paths(keys, true)
	if len(paths) == 0 {
		a.note(tr("请选择可预览的项目"))
		return
	}
	chosen := paths[0]
	if a.row >= 0 && a.row < len(a.state.Entries) {
		p := a.state.Entries[a.row].Path
		if keys[pathKey(p)] && !a.metadata[pathKey(p)].missing {
			chosen = p
		}
	}
	a.previewFile(chosen)
}

func (a *application) previewFile(path string) {
	if runtime.GOOS == "darwin" && a.window != nil {
		a.dialogOpen = true
		err := mygo.Shell.PreviewItem(path)
		a.dialogOpen = false
		if err == nil {
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := &filePreviewRequest{cancel: cancel}
	a.preview = filePreview{path: path, request: req}
	if a.window != nil {
		w, h := a.window.Size()
		if w < detailMinWidth || h < minShelfListHeight {
			a.window.SetSize(max(w, a.expandedShelf.Width, detailMinWidth), max(h, a.expandedShelf.Height, shelfHeight))
		}
	}
	a.view = "preview"
	a.invalidateShelf()
	go func() {
		defer cancel()
		p := readPreview(ctx, path)
		if ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			if a.preview.request == req {
				a.preview = p
				a.invalidateShelf()
			}
		})
	}()
}

func readPreview(ctx context.Context, path string) filePreview {
	p := filePreview{path: path, ready: true}
	info, err := os.Stat(path)
	if err != nil {
		p.detail = tr("此位置不可用：") + err.Error()
		return p
	}
	p.detail = info.ModTime().Format("2006-01-02 15:04")
	if info.IsDir() {
		dir, err := os.Open(path)
		if err != nil {
			p.text = err.Error()
			return p
		}
		defer dir.Close()
		items, err := dir.ReadDir(101)
		var names []string
		for _, item := range items[:min(100, len(items))] {
			name := item.Name()
			if item.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		if len(items) > 100 {
			names = append(names, "…")
		}
		if err != nil && err != io.EOF {
			names = append(names, err.Error())
		}
		if len(names) == 0 {
			names = append(names, tr("空文件夹"))
		}
		p.text = strings.Join(names, "\n")
		return p
	}
	p.detail = fmt.Sprintf(tr("%s · %d 字节"), p.detail, info.Size())
	if !info.Mode().IsRegular() {
		return p
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		if info.Size() > maxPreviewPDF {
			p.text = tr("PDF 过大，无法预览")
			return p
		}
		img, err := renderPDFPreview(ctx, path)
		if err != nil {
			p.text = tr("无法预览 PDF，请用默认应用打开")
			return p
		}
		p.detail += tr(" · 第 1 页")
		p.image = ui.NewBitmap(img)
		return p
	case ".zip", ".docx", ".pptx", ".xlsx", ".odt", ".ods", ".odp", ".epub":
		p.text = previewArchive(path, ext)
		return p
	}
	f, err := os.Open(path)
	if err != nil {
		p.text = err.Error()
		return p
	}
	defer f.Close()
	if info.Size() <= 20<<20 {
		cfg, _, err := image.DecodeConfig(probeReader{ctx, f})
		if err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 4096 && cfg.Height <= 4096 && cfg.Width*cfg.Height <= 8<<20 {
			if _, err := f.Seek(0, 0); err == nil {
				if img, _, err := image.Decode(probeReader{ctx, f}); err == nil {
					p.image = ui.NewBitmap(img)
					return p
				}
			}
		}
	}
	if _, err := f.Seek(0, 0); err != nil {
		return p
	}
	const limit = 64 << 10
	b, err := io.ReadAll(io.LimitReader(probeReader{ctx, f}, limit+1))
	if err != nil {
		return p
	}
	if len(b) > limit {
		end := limit
		for end > 0 && !utf8.RuneStart(b[end]) {
			end--
		}
		b = b[:end]
	}
	if utf8.Valid(b) && strings.IndexFunc(string(b), func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) < 0 {
		p.text = strings.TrimPrefix(string(b), "\ufeff")
		if int64(len(b)) < info.Size() {
			p.text += "\n…"
		}
	}
	return p
}

func (a *application) drawPreview(c *ui.Context) {
	p := a.preview
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, filepath.Base(p.path)).FontWeight(650).MaxLines(1).Ellipsis("…").Tooltip(p.path)
			ui.Text(c, p.detail).FontSize(11).TextColor(c.Theme().TextMuted).MaxLines(1).Ellipsis("…")
		})
		glyphButton(c, launchIcon, tr("用默认应用打开"), false, false).OnClick(func() { a.openFile(p.path) })
	})
	panel := ui.Column(c).FillWidth().Grow(1).MinHeight(0).Background(c.Theme().Surface).Radius(8).Clip()
	panel.Children(func() {
		switch {
		case p.image != nil:
			ui.Image(c, p.image).Fill().Fit(ui.Contain)
		case p.text != "":
			ui.Scroll(c).Fill().Children(func() { ui.Text(c, p.text).FillWidth().Wrap().Padding(9) })
		default:
			label := tr("此类型可用默认应用打开")
			if !p.ready {
				label = tr("正在读取预览…")
			}
			ui.Box(c).Fill().Center().Children(func() { ui.Text(c, label).TextColor(c.Theme().TextMuted) })
		}
	})
}
