package main

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

const previewEntryLimit = 180

type previewEntry struct {
	name, member string
	size         int64
	directory    bool
	ordinal      int
}

type previewLocation struct {
	path    string
	archive *archivePreview
	entry   previewEntry
}

func (p previewLocation) name() string {
	if p.entry.member != "" {
		return p.entry.name
	}
	return filepath.Base(p.path)
}

type filePreview struct {
	previewLocation
	request *filePreviewRequest
	ready   bool

	image       *ui.Bitmap
	imageView   uikit.PreviewImage
	vector      *ui.SVG
	visualIssue string
	visualNote  string
	detail      string
	issue       string
	text        string
	hasText     bool
	textClipped bool
	code        *previewCode
	markdown    bool
	table       *previewTable
	entries     []previewEntry
	listClipped bool
	mode        string
}

type filePreviewRequest struct{ cancel context.CancelFunc }

func (a *application) togglePreview() {
	if a.view == "preview" {
		a.backFromDetail()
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
	path = a.resolvePath(path)
	if path == "" {
		return
	}
	a.previewFromTags = a.view == "tags" || a.view == "preview" && a.previewFromTags
	a.previewHistory = nil
	a.showPreview(previewLocation{path: path})
}

func (a *application) showPreview(location previewLocation) {
	if a.preview.request != nil {
		a.preview.request.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	req := &filePreviewRequest{cancel: cancel}
	a.preview = filePreview{previewLocation: location, request: req}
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
		p := readPreviewLocation(ctx, location)
		if ctx.Err() == nil {
			mygo.RunOnMain(func() {
				if a.preview.request == req {
					if runtime.GOOS == "darwin" && a.window != nil && len(a.previewHistory) == 0 &&
						len(p.tabs()) == 0 && a.quickLook(p.path) == nil {
						a.backFromDetail()
						return
					}
					a.preview = p
					a.invalidateShelf()
				}
			})
		}
	}()
}

func (a *application) quickLook(path string) error {
	a.dialogOpen = true
	defer func() { a.dialogOpen = false }()
	return mygo.Shell.PreviewItem(path)
}

func (a *application) previewChild(entry previewEntry) {
	p := a.preview
	a.previewHistory = append(a.previewHistory, p)
	if p.archive != nil {
		a.showPreview(previewLocation{path: p.path, archive: p.archive, entry: entry})
	} else {
		a.showPreview(previewLocation{path: filepath.Join(p.path, entry.name)})
	}
}

func (a *application) previousPreview() {
	if n := len(a.previewHistory); n != 0 {
		if a.preview.request != nil {
			a.preview.request.cancel()
		}
		a.preview = a.previewHistory[n-1]
		a.previewHistory[n-1] = filePreview{}
		a.previewHistory = a.previewHistory[:n-1]
		a.invalidateShelf()
	}
}

func readPreview(ctx context.Context, path string) filePreview {
	return readPreviewLocation(ctx, previewLocation{path: path})
}

func readPreviewLocation(ctx context.Context, location previewLocation) filePreview {
	p := filePreview{previewLocation: location, ready: true}
	if p.archive != nil {
		p.readArchiveMember(ctx)
		return p
	}
	info, err := os.Stat(p.path)
	if err != nil {
		p.issue = tr("此位置不可用：") + err.Error()
		return p
	}
	p.detail = info.ModTime().Format("2006-01-02 15:04")
	if info.IsDir() {
		p.readDirectory(ctx)
		return p
	}
	if !info.Mode().IsRegular() {
		return p
	}
	p.detail = fmt.Sprintf(tr("%s · %d 字节"), p.detail, info.Size())
	f, err := os.Open(p.path)
	if err != nil {
		p.issue = err.Error()
		return p
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(p.path))
	if archive := inspectPreviewArchive(ctx, f, info, ext); archive != nil {
		p.archive = archive
		p.issue = archive.issue
		p.entries, p.listClipped = archive.children("")
		if office := readOfficeText(f, info.Size(), ext); office != "" {
			p.text, p.hasText = office, true
		}
		return p
	}
	p.readContent(ctx, f, info.Size())
	return p
}

func (p *filePreview) readDirectory(ctx context.Context) {
	f, err := os.Open(p.path)
	if err != nil {
		p.issue = err.Error()
		return
	}
	defer f.Close()
	items, err := f.ReadDir(previewEntryLimit + 1)
	if err != nil && err != io.EOF {
		p.issue = err.Error()
		return
	}
	p.listClipped = len(items) > previewEntryLimit
	p.entries = make([]previewEntry, 0, min(previewEntryLimit, len(items)))
	for _, item := range items[:min(previewEntryLimit, len(items))] {
		if ctx.Err() != nil {
			return
		}
		size := int64(-1)
		if !item.IsDir() {
			if info, err := item.Info(); err == nil && info.Mode().IsRegular() {
				size = info.Size()
			}
		}
		p.entries = append(p.entries, previewEntry{name: item.Name(), directory: item.IsDir(), size: size})
	}
	sortPreviewEntries(p.entries)
}

func sortPreviewEntries(entries []previewEntry) {
	slices.SortStableFunc(entries, func(a, b previewEntry) int {
		if a.directory != b.directory {
			if a.directory {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
}

func (p *filePreview) readContent(ctx context.Context, f io.ReadSeeker, size int64) {
	name := p.name()
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".pdf":
		if size > maxPreviewPDF {
			p.issue = tr("PDF 过大，无法预览")
			return
		}
		img, err := renderPDFPreview(ctx, f)
		if err != nil {
			p.issue = tr("无法预览 PDF，请用默认应用打开")
			return
		}
		p.detail += tr(" · 第 1 页")
		p.image = ui.NewBitmap(img)
		return
	case ".svg":
		const maxSVG = 2 << 20
		p.visualIssue = tr("无法渲染 SVG 图像")
		if size <= maxSVG {
			b, err := io.ReadAll(io.LimitReader(probeReader{ctx, f}, maxSVG+1))
			if err == nil && len(b) <= maxSVG {
				if svg, err := parsePreviewSVG(b); err == nil {
					p.vector, p.visualIssue = svg, ""
					if len(svg.Unsupported()) != 0 {
						p.visualNote = tr("部分 SVG 效果无法在此显示")
					}
				}
			}
		}
	default:
		if size <= 32<<20 {
			cfg, _, err := image.DecodeConfig(probeReader{ctx, f})
			if err == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 8192 && cfg.Height <= 8192 &&
				int64(cfg.Width)*int64(cfg.Height) <= 16<<20 {
				if _, err := f.Seek(0, io.SeekStart); err == nil {
					if img, _, err := image.Decode(probeReader{ctx, f}); err == nil {
						p.detail += fmt.Sprintf(" · %d × %d", cfg.Width, cfg.Height)
						p.image = ui.NewBitmap(img)
						return
					}
				}
			}
		}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return
	}
	p.text, p.hasText, p.textClipped = readPreviewText(ctx, f, name)
	if p.hasText {
		p.code = highlightPreview(ctx, name, p.text)
		switch ext {
		case ".md", ".markdown", ".mdown":
			p.markdown = p.text != ""
		case ".csv":
			p.table = readPreviewTable(p.text, ',', p.textClipped)
		case ".tsv":
			p.table = readPreviewTable(p.text, '\t', p.textClipped)
		}
	}
}

func (a *application) drawPreview(kit uikit.Kit) {
	p := a.preview
	tabs := p.tabs()
	mode := p.mode
	if mode == "" && len(tabs) != 0 {
		mode = tabs[0].mode
	}
	selected := ui.NewSignal(mode)
	ui.DynamicOn(selected.Get, func(mode string) {
		if mode == "image" && p.image != nil {
			a.drawImagePreviewToolbar(kit, p)
		} else {
			a.drawPreviewHeading(kit, p)
		}
	})
	var selection controls.TabSelection
	if len(tabs) > 1 {
		options := make([]controls.TabOption, 0, len(tabs))
		for _, tab := range tabs {
			options = append(options, controls.TabOption{ID: tab.mode, Label: tab.label})
		}
		selection = (controls.Kit{}).WithCompactControls().TabStrip(ui.Current(), controls.TabsOptions{
			Label: tr("预览模式"), Value: selected, Tabs: options,
			OnChange: func(value string) { a.preview.mode = value; selected.Set(value) },
		}, false)
	}
	ui.DynamicOn(selected.Get, func(mode string) {
		panel := ui.Column().Key(p.displayPath()+"#"+mode).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(s.Palette.Surface), s.Radius(8), s.Overflow(s.Clip))
		if len(tabs) > 1 {
			option, trigger := selection.Active()
			panel.Role(ui.RoleTabPanel).Label(option.Label).LabelledBy(trigger)
			trigger.Controls(panel)
		}
		panel.Children(func() { a.drawPreviewContent(kit, p, mode) })
	})
}

func (a *application) drawImagePreviewToolbar(kit uikit.Kit, p filePreview) {
	var actions []uikit.ViewerToolbarAction
	if len(a.previewHistory) > 0 {
		actions = append(actions, uikit.ViewerToolbarAction{Label: tr("返回上一级预览"), Icon: "back", Run: a.previousPreview})
	}
	if p.entry.member == "" {
		if runtime.GOOS == "darwin" {
			actions = append(actions, uikit.ViewerToolbarAction{Label: "Quick Look", Icon: "reveal", Run: func() {
				if err := a.quickLook(p.path); err != nil {
					a.note(err.Error())
				}
			}})
		}
		actions = append(actions, uikit.ViewerToolbarAction{Label: tr("用默认应用打开"), Icon: "open", Run: func() { a.openFile(p.path) }})
	}
	kit.ViewerToolbar(ui.Current(), uikit.ViewerToolbarOptions{
		Title: p.name(), Actions: actions,
		Zoom: &uikit.ViewerMagnification{
			Labels: uikit.ImageZoomLabels{
				In: tr("放大"), Out: tr("缩小"), Actual: tr("实际大小"), Fit: tr("适合窗口"), FitLabel: tr("适合"),
			},
			Scale:  func() float32 { scale, _ := a.preview.imageView.Zoom(); return scale },
			Fit:    func() bool { _, fit := a.preview.imageView.Zoom(); return fit },
			Change: a.preview.imageView.SetZoom,
		},
	})
}

func (a *application) drawPreviewHeading(kit uikit.Kit, p filePreview) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		if len(a.previewHistory) > 0 {
			buttonIcon(kit, "back", tr("返回上一级预览"), false, false, 28).OnClick(a.previousPreview)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(p.name()).Style(s.FontWeight(650), s.MaxLines(1), s.Ellipsis("…")).Tooltip(p.displayPath())
			ui.Text(p.detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.Ellipsis("…"))
		})
		if p.entry.member == "" {
			if runtime.GOOS == "darwin" {
				a.glyphButton(kit, pictureIcon, "Quick Look", false, false, 28).OnClick(func() {
					if err := a.quickLook(p.path); err != nil {
						a.note(err.Error())
					}
				})
			}
			a.glyphButton(kit, launchIcon, tr("用默认应用打开"), false, false, 28).OnClick(func() { a.openFile(p.path) })
		}
	})
}

func (a *application) drawPreviewContent(kit uikit.Kit, p filePreview, mode string) {
	switch mode {
	case "image":
		switch {
		case p.image != nil:
			a.preview.imageView.Draw(ui.Current(), p.image, p.name())
		case p.vector != nil:
			if p.visualNote != "" {
				ui.Text(p.visualNote).Style(s.Padding(5, 9), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			ui.Image(p.vector).Fit(ui.Contain).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		default:
			previewMessage(p.visualIssue)
		}
	case "code", "text":
		drawPreviewText(p, mode)
	case "markdown":
		if p.textClipped {
			ui.Text(tr("只显示文件开头")).Style(s.Padding(5, 9), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		drawMarkdownPreview(p.text)
	case "table":
		p.table.draw()
	case "entries":
		a.drawPreviewEntries(kit, p)
	default:
		label := p.issue
		switch {
		case !p.ready:
			label = tr("正在读取预览…")
		case label == "":
			label = tr("此类型可用默认应用打开")
			if p.entry.member != "" {
				label = tr("暂不支持预览此文件类型")
			}
		}
		previewMessage(label)
	}
}

type previewTab struct{ mode, label string }

func (p filePreview) tabs() []previewTab {
	var tabs []previewTab
	if p.image != nil || p.vector != nil {
		tabs = append(tabs, previewTab{"image", tr("图像")})
	}
	if p.markdown {
		tabs = append(tabs, previewTab{"markdown", tr("阅读")})
	}
	if p.table != nil {
		tabs = append(tabs, previewTab{"table", tr("表格")})
	}
	if p.hasText {
		tab := previewTab{"text", tr("正文")}
		if p.code != nil {
			tab = previewTab{"code", tr("代码")}
		}
		tabs = append(tabs, tab)
	}
	if p.vector == nil && p.visualIssue != "" {
		tabs = append(tabs, previewTab{"image", tr("图像")})
	}
	if p.entries != nil {
		tabs = append(tabs, previewTab{"entries", tr("目录")})
	}
	return tabs
}

func (p filePreview) displayPath() string {
	if p.entry.member != "" {
		return p.path + " / " + p.entry.member
	}
	return p.path
}

func previewMessage(label string) {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(10)).Children(func() {
		ui.Text(label).Style(s.TextAlign(s.Center), s.TextColor(s.Palette.TextMuted))
	})
}

func drawPreviewText(p filePreview, mode string) {
	c := ui.Current()
	if p.textClipped {
		ui.Text(tr("只显示文件开头")).Style(s.Padding(5, 9), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	}
	if p.text == "" {
		previewMessage(tr("空文件"))
		return
	}
	if mode == "code" {
		ui.Text(p.code.language).Style(s.Padding(4, 9), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		wrap := !strings.Contains(strings.TrimSpace(p.text), "\n")
		var scroll ui.Element
		if wrap {
			scroll = ui.ScrollView()
		} else {
			scroll = ui.ScrollView().Style(s.Overflow(s.ScrollBoth))
		}
		scroll.Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			code := ui.Spans(p.code.spans(c.Theme())).Style(s.Font("monospace"), s.FontSize(12), s.LineHeight(1.35), s.Padding(9)).Selectable()
			if wrap {
				code.Style(s.Width(s.Fill), s.Wrap(true))
			}
		})
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Text(p.text).Style(s.Width(s.Fill), s.Padding(9)).Selectable()
	})
}

func (a *application) drawPreviewEntries(kit uikit.Kit, p filePreview) {
	c := ui.Current()
	if p.issue != "" {
		ui.Text(p.issue).Style(s.Padding(6, 9), s.TextColor(s.Palette.TextMuted))
	}
	if len(p.entries) == 0 && !p.listClipped {
		label := tr("空文件夹")
		if p.archive != nil && p.entry.member == "" {
			label = tr("空压缩包")
		}
		previewMessage(label)
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4), s.Gap(1)).Children(func() {
			for i, entry := range p.entries {
				kit.ItemCard(c, uikit.ItemCardOptions{
					Summary: entry.name, FlushHorizontal: true, ReadOnly: true,
					Media: func(float32) {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							glyph, ink := fileTypeGlyph(entry.name, fileMetadata{directory: entry.directory})
							ui.Icon(glyph).Style(s.Width(17), s.Height(17), s.TextColor(ink)).PassThrough(true)
							ui.Text(entry.name).Style(s.Grow(1), s.MinWidth(0), s.Ellipsis("…"), s.SingleLine(true)).PassThrough(true)
							if entry.directory {
								ui.Text("›").PassThrough(true).Style(s.TextColor(s.Palette.TextMuted))
							} else if entry.size >= 0 {
								ui.Text(byteLabel(float64(entry.size))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
							}
						})
					},
				}).Key(i).Role(ui.RoleButton).Style(s.Width(s.Fill), s.Height(30), s.Margin(0), s.Padding(3, 7),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Focusable().FocusRing(true).OnClick(func() { a.previewChild(entry) })
			}
			if p.listClipped {
				ui.Text(tr("仅显示部分项目")).Style(s.Padding(6, 7), s.TextColor(s.Palette.TextMuted))
			}
		})
	})
}
