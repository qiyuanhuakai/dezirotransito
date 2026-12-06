package main

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	"path/filepath"
	"strings"
	"time"
)

var layouts = []struct {
	id, label  string
	icon, cell float32
}{
	{"list", "内容", 0, 0}, {"compact-list", "列表", 0, 0}, {"large", "大图标", 68, 104}, {"medium", "中图标", 46, 84}, {"small", "小图标", 30, 68}, {"rack", "文件架", 0, 0},
}

func (a *application) forgetEntryCallbacks() {
	a.list.Key, a.list.Label = nil, nil
	a.grid.Key, a.grid.Label = nil, nil
	a.rack.Key = nil
}

func (a *application) drawEntries(c *ui.Context, kit uikit.Kit) {
	a.forgetEntryCallbacks()
	// Virtual rows may be built after a menu action. Keep keys, lengths
	// and display data tied to the same frame's slice.
	entries := a.state.Entries
	key := func(i int) any { return pathKey(entries[i].Path) }
	label := func(i int) string { return filepath.Base(entries[i].Path) }
	mode := a.state.Preferences.Layout
	if mode == "rack" {
		a.drawRack(c, kit, entries)
		return
	}
	for _, layout := range layouts {
		if mode == layout.id && layout.icon > 0 {
			a.grid.Key, a.grid.Label = key, label
			ui.GridView(c.Key(mode), &a.grid, len(entries), layout.cell, layout.cell, func(i int) { a.drawFile(c, kit, entries, i, layout.icon) }).FillWidth().Grow(1).MinHeight(0)
			return
		}
	}
	a.list.Key, a.list.Label = key, label
	ui.List(c.Key("shelf-entries-"+mode), &a.list, len(entries)).FillWidth().Grow(1).MinHeight(0).Rows(func(row ui.ListRow) {
		a.drawFile(row.Context, kit, entries, row.Index, 0)
	})
}

var documentIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M6 2h8l5 5v15H6z M14 2v6h5 M9 12h7 M9 15h5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"/></svg>`))
var directoryIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2 6a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2v10a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/></svg>`))

// File silhouettes remain legible at the smallest icon size. Photos acquire
// their actual thumbnails when the background probe finishes.
func fileGlyph(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.6" d="` + path + `"/></svg>`))
}

var inboxIcon = fileGlyph("M4 14 L7 8 L9 8 M15 8 L17 8 L20 14 M4 14 L8 14 L10 17 L14 17 L16 14 L20 14 L20 20 L4 20 Z M12 3 L12 12 M9 9 L12 12 L15 9")
var launchIcon = fileGlyph("M5 4 H12 L17 9 V20 H5 Z M12 4 V9 H17 M9 16 L13 12 M10 12 H13 V15")
var copyToIcon = fileGlyph("M8 8 H3 V21 H15 V17 M8 3 H16 L20 7 V15 H8 Z M16 3 V7 H20")
var dragAllIcon = fileGlyph("M11 5 H4 V20 H19 V13 M11 13 L21 3 M14 3 H21 V10")
var headerGlyphs = map[string]*ui.SVG{
	"list":     fileGlyph("M8 6H20 M8 12H20 M8 18H20 M4 6h.01 M4 12h.01 M4 18h.01"),
	"pin":      fileGlyph("M15 3 21 9 M19 7 14 12 14 16 11 19 5 13 8 10 12 10 17 5 M8 16 3 21"),
	"tag":      fileGlyph("M3 3H12L21 12 12 21 3 12Z M8 8h.01"),
	"settings": fileGlyph("M10 3H14L15 6 18 6 20 9 18 12 20 15 18 18 15 18 14 21H10L9 18 6 18 4 15 6 12 4 9 6 6 9 6Z M15 12A3 3 0 1 0 9 12A3 3 0 1 0 15 12"),
	"hide":     fileGlyph("M6 6 18 18 M18 6 6 18"),
}

var undoIcon = fileGlyph("M9 4 L3 10 L9 16 M4 10 H14 C22 10 22 20 14 20")

func glyphButton(c *ui.Context, icon *ui.SVG, label string, active, disabled bool) ui.Element {
	return glyphControl(c, icon, label, active, disabled, 28, 17)
}

func glyphControl(c *ui.Context, icon *ui.SVG, label string, active, disabled bool, size, glyph float32) ui.Element {
	b := ui.ButtonBase(c).Size(size, size).Center().Radius(size / 4).FocusRing(true).Label(label).Tooltip(label).Disabled(disabled).Selected(active)
	ink := c.Theme().Text
	if active {
		ink = c.Theme().AccentText
		b.Background(c.Theme().Accent)
	}
	if disabled {
		ink = c.Theme().TextMuted.Alpha(.55)
	} else {
		b.Cursor(ui.CursorPointer)
	}
	if b.Hovered() || b.FocusVisible() {
		if active {
			b.Background(c.Theme().AccentHover)
		} else {
			b.Background(c.Theme().SurfaceHover)
		}
	}
	b.Children(func() { ui.Icon(c, icon).Size(glyph, glyph).TextColor(ink).PassThrough() })
	return b
}

var pictureIcon = fileGlyph("M3 4h18v16H3z M3 16l5-5 4 4 3-3 6 6 M14 8h1")
var filmIcon = fileGlyph("M3 5h18v14H3z M7 5v14 M17 5v14 M3 9h4 M3 15h4 M17 9h4 M17 15h4 M10 9l4 3-4 3z")
var musicIcon = fileGlyph("M9 17V6l11-2v11 M9 7l11-2 M9 17c0 4-6 5-6 2 0-2 3-4 6-2 M20 15c0 4-6 5-6 2 0-2 3-4 6-2")
var archiveIcon = fileGlyph("M3 4h18v5H3z M5 9h14v11H5z M10 13h4")
var codeFileIcon = fileGlyph("M8 7 3 12l5 5 M16 7l5 5-5 5 M14 5l-4 14")
var tableFileIcon = fileGlyph("M3 5h18v14H3z M3 10h18 M3 15h18 M9 5v14 M15 5v14")

func fileTypeGlyph(c *ui.Context, path string, m fileMetadata) (*ui.SVG, ui.Color) {
	icon := documentIcon
	color := c.Theme().Accent
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".webp", ".jpg", ".jpeg", ".gif", ".svg", ".tif", ".tiff", ".bmp", ".heic":
		icon, color = pictureIcon, c.Theme().Success
	case ".mp4", ".mov", ".mkv", ".webm", ".avi":
		icon, color = filmIcon, c.Theme().Text
	case ".mp3", ".wav", ".flac", ".m4a", ".ogg":
		icon, color = musicIcon, c.Theme().Accent
	case ".zip", ".7z", ".gz", ".rar", ".tar", ".bz2", ".xz", ".zst", ".tgz", ".tbz", ".tbz2", ".txz", ".tzst", ".cbz", ".cbr", ".cb7", ".jar", ".apk":
		icon, color = archiveIcon, c.Theme().Warning
	case ".csv", ".tsv", ".xlsx", ".xlsm", ".xls", ".ods":
		icon, color = tableFileIcon, c.Theme().Success
	case ".go", ".rs", ".c", ".h", ".cpp", ".cs", ".java", ".py", ".lua", ".js", ".jsx", ".ts", ".tsx", ".rb", ".swift",
		".kt", ".sh", ".ps1", ".bat", ".html", ".css", ".json", ".xml", ".yaml", ".yml", ".toml", ".sql", ".ini":
		icon = codeFileIcon
	case ".pdf":
		color = c.Theme().Danger
	}
	if m.directory {
		icon, color = directoryIcon, c.Theme().Warning
	}
	if m.missing {
		color = c.Theme().Warning
	}
	return icon, color
}

func fileIcon(c *ui.Context, e shelfEntry, m fileMetadata, size float32) {
	icon, color := fileTypeGlyph(c, e.Path, m)
	ui.Column(c).Size(size, size).Center().Radius(6).Background(color.Alpha(.09)).PassThrough().Children(func() {
		if m.thumbnail != nil {
			ui.Image(c, m.thumbnail).Fit(ui.Contain).Size(size, size).Radius(5).Clip().PassThrough()
		} else {
			ui.Icon(c, icon).Size(size*.64, size*.64).TextColor(color).PassThrough()
		}
		if !m.directory {
			ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(e.Path), "."))
			if ext == "" {
				ext = tr("文件")
			}
			ui.Text(c, ext).Absolute().Bottom(0).MaxWidth(size).MaxLines(1).Ellipsis("…").PaddingX(2).Radius(2).
				Background(c.Theme().Surface).TextColor(color).FontSize(9).FontWeight(650).PassThrough()
		}
	})
}

func (a *application) drawRack(c *ui.Context, kit uikit.Kit, entries []shelfEntry) {
	type slot struct{ index, count int }
	var slots []slot
	for first := 0; first < len(entries); {
		last := first + 1
		for last < len(entries) && entries[last].Batch == entries[first].Batch {
			last++
		}
		slots = append(slots, slot{first, last - first})
		if a.openBatches[entries[first].Batch] {
			for i := first; i < last; i++ {
				slots = append(slots, slot{i, 0})
			}
		}
		first = last
	}
	key := func(i int) any {
		slot := slots[i]
		if slot.count == 0 {
			return pathKey(entries[slot.index].Path)
		}
		return entries[slot.index].Batch
	}
	a.rack.Key = key
	ui.List(c.Key("batches"), &a.rack, len(slots)).FillWidth().Grow(1).MinHeight(0).Rows(func(row ui.ListRow) {
		c := row.Context
		s := slots[row.Index]
		e := entries[s.index]
		if s.count == 0 {
			a.drawFile(c, kit, entries, s.index, 0)
			return
		}
		stack := ui.Row(c).FillWidth().Height(62).Padding(6, 10).Gap(9).AlignItems(ui.Center).BorderColor(c.Theme().Border).BorderWidth(0, 0, 2, 0).Background(c.Theme().Surface).Radius(6).Label(fmt.Sprintf(tr("批次 %d"), e.Batch)).Tooltip(tr("点击查看文件，拖动可送出整批"))
		stack.OnClick(func() {
			if a.openBatches == nil {
				a.openBatches = map[uint64]bool{}
			}
			a.openBatches[e.Batch] = !a.openBatches[e.Batch]
		})
		stack.ContextMenu(func(m *ui.Menu) { a.batchMenu(m, e.Batch) })
		a.dragSource(stack, func() []string {
			var paths []string
			for _, item := range entries[s.index : s.index+s.count] {
				if !a.metadata[pathKey(item.Path)].missing {
					paths = append(paths, item.Path)
				}
			}
			return paths
		})
		stack.Children(func() {
			ui.Box(c).Size(46, 42).PassThrough().Children(func() {
				n := min(s.count, 3)
				for j := n - 1; j >= 0; j-- {
					item := entries[s.index+j]
					ui.Box(c).Absolute().Left(float32(j*5)).Top(float32((n-1-j)*3)).Size(32, 32).Radius(6).Background(c.Theme().Surface).PassThrough().Children(func() { fileIcon(c, item, a.metadataFor(item.Path), 32) })
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).PassThrough().Children(func() {
				ui.Text(c, fmt.Sprintf(tr("批次 %d · %d 项"), e.Batch, s.count)).FontSize(13).FontWeight(650).PassThrough()
				names := make([]string, 0, 3)
				for _, item := range entries[s.index : s.index+min(3, s.count)] {
					names = append(names, filepath.Base(item.Path))
				}
				ui.Text(c, strings.Join(names, "、")).MaxLines(1).Ellipsis("…").FontSize(11).TextColor(c.Theme().TextMuted).PassThrough()
			})
			glyph := "›"
			if a.openBatches[e.Batch] {
				glyph = "⌄"
			}
			ui.Text(c, glyph).FontSize(17).PassThrough()
		})
	})
}

type edgeWindow interface {
	NativeHandle() uintptr
	Bounds() mygo.Rectangle
	SetBounds(mygo.Rectangle)
	ShowInactive()
	Hide()
	IsVisible() bool
	Invalidate()
	Destroy()
}

const miniWidth, miniHeight = 112, 84

func (a *application) drawMini(c *ui.Context, compact, transition float32) {
	area := ui.Column(c).Fill().Padding(5).Gap(1).Label(tr("迷你文件架"))
	if a.receiveShelf(area) {
		area.Border(1, c.Theme().Accent)
	}
	area.Children(func() {
		title := ui.Row(c).FillWidth().Height(26).AlignItems(ui.Center).Gap(2).DragWindow()
		title.WindowDoubleClicked()
		title.Children(func() {
			a.shelfModeIcon(c, compact, true)
			ui.Box(c).Grow(1).MinWidth(0).FillHeight().PassThrough()
			headerButton(c, "pin", tr("保持展开"), a.state.Preferences.Pinned, true, compact).OnClick(a.togglePin)
			headerButton(c, "settings", tr("设置"), false, true, compact).OnClick(a.openSettings)
			headerButton(c, "hide", tr("收起文件架"), false, true, compact).OnClick(a.hide)
		})
		center := ui.Box(c).FillWidth().Grow(1).MinHeight(0).Center().Radius(9).
			Label(tr("文件堆叠")).Tooltip(tr("按住拖出全部文件，右键打开菜单")).
			ContextMenu(a.shelfActionsMenu)
		count := len(a.state.Entries)
		if count > 0 {
			center.Cursor(ui.CursorGrab)
			a.dragSource(center, func() []string { return a.paths(nil, true) })
		}
		if center.Hovered() {
			center.Background(c.Theme().SurfaceHover)
		}
		center.Children(func() { a.drawMiniStack(c, transition) })
	})
}

func (a *application) drawMiniStack(c *ui.Context, transition float32) {
	width, height := c.Size()
	entries := a.state.Entries
	limit := min(len(entries), a.state.Preferences.miniIconLimit())
	scale := min((width-20)/84, (height-37)/50)
	chip := 22 * scale
	stackWidth := (30 + 8*float32(max(0, limit-1))) * scale
	nudge := 1 - transition
	ui.Column(c).AlignSelf(ui.Center).AlignItems(ui.Center).Gap(3*scale).PassThrough().
		Translate((39-width/2)*nudge, 0).Children(func() {
		ui.Text(c, fmt.Sprint(len(entries))).TextAlign(ui.Center).FontSize(16 * scale).
			FontWeight(compactCountWeight).FixedLineHeight(19 * scale).PassThrough()
		if limit == 0 {
			return
		}
		ui.Box(c).Size(stackWidth, 28*scale).PassThrough().Children(func() {
			for i, entry := range entries[:limit] {
				meta := a.metadataFor(entry.Path)
				glyph, ink := fileTypeGlyph(c, entry.Path, meta)
				offset := float32(i) - float32(limit-1)/2
				ui.Box(c.Key(entry.Path)).Absolute().Left((stackWidth-chip)/2+offset*8*scale).Top(3*scale).
					Size(chip, chip).Center().Rotate(offset*4).Radius(5*scale).Border(1, c.Theme().Border).
					Background(c.Theme().Surface).PassThrough().Children(func() {
					ui.Icon(c, glyph).Size(14*scale, 14*scale).TextColor(ink).PassThrough()
				})
			}
		})
	})
}

func edgePlacement(work mygo.Rectangle, p preferences, expanded bool) (mygo.Rectangle, bool) {
	if expanded && !p.DisableOrbRing {
		if ring := orbGeometry(p.Edge).bounds(work, p.EdgeOffset); ring.Width != 0 {
			return ring, true
		}
	}
	return edgeBounds(work, p.Edge, expanded, p.EdgeOffset), false
}

func edgeBounds(work mygo.Rectangle, side string, expanded bool, offset float64) mygo.Rectangle {
	depth := edgeLip
	if expanded {
		depth = orbSize
	}
	length := orbSize
	if !expanded {
		length = 26
	}
	w, h := depth, length
	if side == "top" || side == "bottom" {
		w, h = h, w
	}
	return dockRect(work, side, w, h, offset)
}

func dockRect(work mygo.Rectangle, side string, w, h int, offset float64) mygo.Rectangle {
	fraction := min(100, max(0, offset)) / 100
	x, y := work.X+int(float64(work.Width-w)*fraction), work.Y+int(float64(work.Height-h)*fraction)
	switch side {
	case "left":
		x = work.X
	case "right":
		x = work.X + work.Width - w
	case "top":
		y = work.Y
	case "bottom":
		y = work.Y + work.Height - h
	}
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

func (a *application) trackOrb(pointed bool) {
	if pointed == a.orbPointed {
		return
	}
	a.orbPointed = pointed
	delay := 320 * time.Millisecond
	if pointed {
		delay = 100 * time.Millisecond
	}
	a.afterOrb(delay, func() {
		if a.edgeHover || a.dragging || a.orbDrag.pressed {
			return
		}
		a.orbExpanded = pointed
		a.placeEdge()
		if pointed {
			a.checkOrbLeave()
		}
	})
}

// A native window can miss the leave event when it changes size under
// the pointer. Check only while expanded, including after a fast crossing.
func (a *application) checkOrbLeave() {
	delay := 350 * time.Millisecond
	if !a.canShake {
		delay = 1800 * time.Millisecond
	}
	a.afterOrb(delay, func() {
		if !a.orbExpanded || a.edge == nil || !a.edge.IsVisible() {
			return
		}
		if a.dragging || a.orbDrag.pressed {
			a.checkOrbLeave()
			return
		}
		if a.canShake {
			b, p := a.edge.Bounds(), mygo.Screen.CursorScreenPoint()
			x, y := p.X-b.X, p.Y-b.Y
			if x >= 0 && x < b.Width && y >= 0 && y < b.Height {
				r, _ := orbGeometry(a.state.Preferences.Edge).offset(ui.Point{X: float32(x), Y: float32(y)})
				if a.edgeKind != "orb" || r <= orbRadius {
					a.checkOrbLeave()
					return
				}
			}
		} else if a.edgeHover || a.orbSawPointer && a.orbPointed {
			a.checkOrbLeave()
			return
		}
		// Keep the previous hover state until new native input arrives;
		// a stale hover during the resize must not immediately reopen it.
		a.orbExpanded = false
		a.placeEdge()
	})
}
func (a *application) afterOrb(delay time.Duration, run func()) {
	a.orbGeneration++
	generation := a.orbGeneration
	if a.orbTimer != nil {
		a.orbTimer.Stop()
	}
	a.orbTimer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if generation == a.orbGeneration {
				run()
			}
		})
	})
}

func (a *application) shrinkShelf() {
	if a.window != nil {
		a.window.SetSize(miniWidth, miniHeight)
	}
}

func (a *application) expandShelf() {
	if a.window == nil {
		return
	}
	w, h := a.expandedShelf.Width, a.expandedShelf.Height
	if w <= 0 || h <= 0 {
		w, h = shelfWidth, shelfHeight
	}
	a.window.SetSize(w, h)
}
