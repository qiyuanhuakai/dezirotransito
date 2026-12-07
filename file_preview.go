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
						a.closeDetail()
						a.invalidateShelf()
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

var previewBackIcon = fileGlyph("M14 5 L7 12 L14 19")

func (a *application) drawPreview(c *ui.Context, kit uikit.Kit) {
	p := a.preview
	tabs := p.tabs()
	mode := p.mode
	if mode == "" && len(tabs) != 0 {
		mode = tabs[0].mode
	}
	if mode == "image" && p.image != nil {
		a.drawImagePreviewToolbar(c, kit, p)
	} else {
		a.drawPreviewHeading(c, p)
	}
	var activeTab ui.Element
	var panelLabel string
	if len(tabs) > 1 {
		options := make([]controls.TabOption, 0, len(tabs))
		for _, tab := range tabs {
			options = append(options, controls.TabOption{ID: tab.mode, Label: tab.label})
		}
		selected, trigger := controls.TabStrip(c, controls.TabsOptions{
			Label: tr("预览模式"), Value: mode, Tabs: options,
			OnChange: func(value string) { a.preview.mode = value },
		}, controls.TabAppearance{
			List: func(list ui.Element) { list.FillWidth().Gap(4) },
			Tab: func(button ui.Element, tab controls.TabOption, selected bool) {
				button.Height(28).PaddingX(10).Center().Radius(6)
				ink := c.Theme().Text
				if selected {
					button.Background(c.Theme().Accent)
					ink = c.Theme().AccentText
				} else if button.Hovered() {
					button.Background(c.Theme().SurfaceHover)
				}
				button.Children(func() { ui.Text(c, tab.Label).TextColor(ink).FontSize(12).PassThrough() })
			},
		})
		mode, panelLabel, activeTab = selected.ID, selected.Label, trigger
	}
	panel := ui.Column(c.Key(p.displayPath() + "#" + mode)).FillWidth().Grow(1).MinHeight(0).Background(c.Theme().Surface).Radius(8).Clip()
	if panelLabel != "" {
		panel.Role(ui.RoleTabPanel).Label(panelLabel).LabelledBy(activeTab)
		activeTab.Controls(panel)
	}
	panel.Children(func() { a.drawPreviewContent(c, p, mode) })
}

func (a *application) drawImagePreviewToolbar(c *ui.Context, kit uikit.Kit, p filePreview) {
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
	scale, fit := a.preview.imageView.Zoom()
	kit.ViewerToolbar(c, uikit.ViewerToolbarOptions{
		Title: p.name(), Actions: actions,
		Zoom: &uikit.ViewerMagnification{
			Labels: uikit.ImageZoomLabels{
				In: tr("放大"), Out: tr("缩小"), Actual: tr("实际大小"), Fit: tr("适合窗口"), FitLabel: tr("适合"),
			},
			Scale: scale, Fit: fit, Change: a.preview.imageView.SetZoom,
		},
	})
}

func (a *application) drawPreviewHeading(c *ui.Context, p filePreview) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		if len(a.previewHistory) > 0 {
			glyphButton(c, previewBackIcon, tr("返回上一级预览"), false, false).OnClick(a.previousPreview)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, p.name()).FontWeight(650).MaxLines(1).Ellipsis("…").Tooltip(p.displayPath())
			ui.Text(c, p.detail).FontSize(11).TextColor(c.Theme().TextMuted).MaxLines(1).Ellipsis("…")
		})
		if p.entry.member == "" {
			if runtime.GOOS == "darwin" {
				glyphButton(c, pictureIcon, "Quick Look", false, false).OnClick(func() {
					if err := a.quickLook(p.path); err != nil {
						a.note(err.Error())
					}
				})
			}
			glyphButton(c, launchIcon, tr("用默认应用打开"), false, false).OnClick(func() { a.openFile(p.path) })
		}
	})
}

func (a *application) drawPreviewContent(c *ui.Context, p filePreview, mode string) {
	switch mode {
	case "image":
		switch {
		case p.image != nil:
			a.preview.imageView.Draw(c, p.image, p.name())
		case p.vector != nil:
			if p.visualNote != "" {
				ui.Text(c, p.visualNote).Padding(5, 9).FontSize(11).TextColor(c.Theme().TextMuted)
			}
			ui.Image(c, p.vector).FillWidth().Grow(1).MinHeight(0).Fit(ui.Contain)
		default:
			previewMessage(c, p.visualIssue)
		}
	case "code", "text":
		drawPreviewText(c, p, mode)
	case "markdown":
		if p.textClipped {
			ui.Text(c, tr("只显示文件开头")).Padding(5, 9).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		drawMarkdownPreview(c, p.text)
	case "table":
		p.table.draw(c)
	case "entries":
		a.drawPreviewEntries(c, p)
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
		previewMessage(c, label)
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

func previewMessage(c *ui.Context, label string) {
	ui.Box(c).Fill().Center().Padding(10).Children(func() {
		ui.Text(c, label).Wrap().TextAlign(ui.Center).TextColor(c.Theme().TextMuted)
	})
}

func drawPreviewText(c *ui.Context, p filePreview, mode string) {
	if p.textClipped {
		ui.Text(c, tr("只显示文件开头")).Padding(5, 9).FontSize(11).TextColor(c.Theme().TextMuted)
	}
	if p.text == "" {
		previewMessage(c, tr("空文件"))
		return
	}
	if mode == "code" {
		ui.Text(c, p.code.language).Padding(4, 9).FontSize(11).TextColor(c.Theme().TextMuted)
		wrap := !strings.Contains(strings.TrimSpace(p.text), "\n")
		var scroll ui.Element
		if wrap {
			scroll = ui.Scroll(c)
		} else {
			scroll = ui.ScrollBoth(c)
		}
		scroll.FillWidth().Grow(1).MinHeight(0).Children(func() {
			code := ui.RichText(c, p.code.spans(c.Theme())...).Font("monospace").FontSize(12).
				LineHeight(1.35).Padding(9).Selectable()
			if wrap {
				code.FillWidth().Wrap()
			}
		})
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Text(c, p.text).FillWidth().Wrap().Padding(9).Selectable()
	})
}

func (a *application) drawPreviewEntries(c *ui.Context, p filePreview) {
	if p.issue != "" {
		ui.Text(c, p.issue).Padding(6, 9).Wrap().TextColor(c.Theme().TextMuted)
	}
	if len(p.entries) == 0 && !p.listClipped {
		label := tr("空文件夹")
		if p.archive != nil && p.entry.member == "" {
			label = tr("空压缩包")
		}
		previewMessage(c, label)
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(4).Gap(1).Children(func() {
			for i, entry := range p.entries {
				row := ui.ButtonBase(c.Key(i)).FillWidth().Height(30).PaddingX(7).Gap(8).AlignItems(ui.Center).
					Radius(5).Label(entry.name).FocusRing(true).Cursor(ui.CursorPointer)
				if row.Hovered() || row.FocusVisible() {
					row.Background(c.Theme().SurfaceHover)
				}
				row.OnClick(func() { a.previewChild(entry) })
				row.Children(func() {
					glyph, ink := fileTypeGlyph(c, entry.name, fileMetadata{directory: entry.directory})
					ui.Icon(c, glyph).Size(17, 17).TextColor(ink).PassThrough()
					ui.Text(c, entry.name).Grow(1).MinWidth(0).Ellipsis("…").SingleLine().PassThrough()
					if entry.directory {
						ui.Text(c, "›").PassThrough().TextColor(c.Theme().TextMuted)
					} else if entry.size >= 0 {
						ui.Text(c, byteLabel(float64(entry.size))).FontSize(11).TextColor(c.Theme().TextMuted).PassThrough()
					}
				})
			}
			if p.listClipped {
				ui.Text(c, tr("仅显示部分项目")).Padding(6, 7).TextColor(c.Theme().TextMuted)
			}
		})
	})
}
