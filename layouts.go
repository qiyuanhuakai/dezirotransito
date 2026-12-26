package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

var layouts = []struct {
	id, label  string
	icon, cell float32
	glyph      *ui.SVG
}{
	{"list", "内容", 0, 0, fileGlyph("M3 4h6v6H3z M12 5h9 M12 9h6 M3 14h6v6H3z M12 15h9 M12 19h6")},
	{"compact-list", "列表", 0, 0, shelfListIcon},
	{"large", "大图标", 68, 104, fileGlyph("M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z")},
	{"medium", "中图标", 46, 84, fileGlyph("M5 5h5v5H5z M14 5h5v5h-5z M5 14h5v5H5z M14 14h5v5h-5z")},
	{"small", "小图标", 30, 68, fileGlyph("M4 4h3v3H4z M11 4h3v3h-3z M18 4h3v3h-3z M4 11h3v3H4z M11 11h3v3h-3z M18 11h3v3h-3z M4 18h3v3H4z M11 18h3v3h-3z M18 18h3v3h-3z")},
	{"rack", "文件架", 0, 0, fileGlyph("M3 5v15 M21 5v15 M3 18h18 M3 11h18 M6 6h5v5H6z M13 13h5v5h-5z")},
}

func (a *application) forgetEntryCallbacks() {
	a.entriesScroll, a.rackScroll = nil, nil
}

func (a *application) drawEntries(kit desktopKit) {
	a.forgetEntryCallbacks()
	entries := a.state.Entries
	key := func(entry shelfEntry) string { return pathKey(entry.Path) }
	mode := a.state.Preferences.Layout
	if mode == "rack" {
		a.drawRack(kit, entries)
		return
	}
	layoutStyle := style.Of(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
	for _, layout := range layouts {
		if mode == layout.id && layout.icon > 0 {
			grid := ui.GridView(entries, key, func(_ shelfEntry, row ui.ListRow) {
				a.drawFile(kit, entries, row.Index(), layout.icon)
			}).CellSize(layout.cell, layout.cell).ItemLabel(func(entry shelfEntry) string {
				return filepath.Base(entry.Path)
			})
			grid.Style(layoutStyle)
			a.keepScroll(grid.Element, "shelf-"+mode)
			a.entriesScroll = grid
			a.applyPendingEntryScroll()
			ui.OnCleanup(func() { a.entriesScroll = nil })
			return
		}
	}
	list := ui.List(entries, key, func(_ shelfEntry, row ui.ListRow) {
		a.drawFile(kit, entries, row.Index(), 0)
	})
	list.Style(layoutStyle)
	a.keepScroll(list.Element, "shelf-"+mode)
	a.entriesScroll = list
	a.applyPendingEntryScroll()
	ui.OnCleanup(func() { a.entriesScroll = nil })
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
var undoIcon = fileGlyph("M9 4 L3 10 L9 16 M4 10 H14 C22 10 22 20 14 20")
var shelfListIcon = fileGlyph("M8 6H20 M8 12H20 M8 18H20 M4 6h.01 M4 12h.01 M4 18h.01")

var pictureIcon = fileGlyph("M3 4h18v16H3z M3 16l5-5 4 4 3-3 6 6 M14 8h1")
var filmIcon = fileGlyph("M3 5h18v14H3z M7 5v14 M17 5v14 M3 9h4 M3 15h4 M17 9h4 M17 15h4 M10 9l4 3-4 3z")
var musicIcon = fileGlyph("M9 17V6l11-2v11 M9 7l11-2 M9 17c0 4-6 5-6 2 0-2 3-4 6-2 M20 15c0 4-6 5-6 2 0-2 3-4 6-2")
var archiveIcon = fileGlyph("M3 4h18v5H3z M5 9h14v11H5z M10 13h4")
var codeFileIcon = fileGlyph("M8 7 3 12l5 5 M16 7l5 5-5 5 M14 5l-4 14")
var tableFileIcon = fileGlyph("M3 5h18v14H3z M3 10h18 M3 15h18 M9 5v14 M15 5v14")

func fileTypeGlyph(path string, m fileMetadata) (*ui.SVG, style.Color) {
	icon := documentIcon
	color := style.Palette.Accent
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".webp", ".jpg", ".jpeg", ".gif", ".svg", ".tif", ".tiff", ".bmp", ".heic":
		icon, color = pictureIcon, style.Palette.Success
	case ".mp4", ".mov", ".mkv", ".webm", ".avi":
		icon, color = filmIcon, style.Palette.Text
	case ".mp3", ".wav", ".flac", ".m4a", ".ogg":
		icon, color = musicIcon, style.Palette.Accent
	case ".zip", ".7z", ".gz", ".rar", ".tar", ".bz2", ".xz", ".zst", ".tgz", ".tbz", ".tbz2", ".txz", ".tzst", ".cbz", ".cbr", ".cb7", ".jar", ".apk":
		icon, color = archiveIcon, style.Palette.Warning
	case ".csv", ".tsv", ".xlsx", ".xlsm", ".xls", ".ods":
		icon, color = tableFileIcon, style.Palette.Success
	case ".go", ".rs", ".c", ".h", ".cpp", ".cs", ".java", ".py", ".lua", ".js", ".jsx", ".ts", ".tsx", ".rb", ".swift",
		".kt", ".sh", ".ps1", ".bat", ".html", ".css", ".json", ".xml", ".yaml", ".yml", ".toml", ".sql", ".ini":
		icon = codeFileIcon
	case ".pdf":
		color = style.Palette.Danger
	}
	if m.directory {
		icon, color = directoryIcon, style.Palette.Warning
	}
	if m.missing {
		color = style.Palette.Warning
	}
	return icon, color
}

func fileIcon(e shelfEntry, m fileMetadata, size float32) {
	icon, color := fileTypeGlyph(e.Path, m)
	ui.Column().Style(style.Width(size), style.Height(size), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(color.Alpha(.09))).PassThrough(true).Children(func() {
		if m.thumbnail != nil {
			ui.Image(m.thumbnail).Fit(ui.Contain).Style(style.Width(size), style.Height(size), style.Radius(5), style.Overflow(style.Clip)).PassThrough(true)
		} else {
			ui.Icon(icon).Style(style.Width(size*.64), style.Height(size*.64), style.TextColor(color)).PassThrough(true)
		}
		if !m.directory {
			ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(e.Path), "."))
			if ext == "" {
				ext = tr("文件")
			}
			ui.Text(ext).Style(style.Position(style.Absolute), style.Bottom(0), style.MaxWidth(size), style.MaxLines(1), style.Ellipsis("…"), style.Padding(0, 2, 0, 2), style.Radius(2), style.Background(style.Palette.Surface), style.TextColor(color), style.FontSize(9), style.FontWeight(650)).PassThrough(true)
		}
	})
}

func (a *application) drawRack(kit desktopKit, entries []shelfEntry) {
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
	key := func(slot slot) any {
		if slot.count == 0 {
			return pathKey(entries[slot.index].Path)
		}
		return entries[slot.index].Batch
	}
	list := ui.List(slots, key, func(s slot, _ ui.ListRow) {
		c := ui.Current()
		e := entries[s.index]
		if s.count == 0 {
			a.drawFile(kit, entries, s.index, 0)
			return
		}
		stack := ui.Row().Style(style.Width(style.Fill), style.Height(62), style.Padding(6, 10), style.Gap(9), style.Align(style.Center), style.BorderColor(c.Theme().Border), style.Background(c.Theme().Surface), style.Radius(6), style.BorderWidth(0, 0, 2, 0)).Label(fmt.Sprintf(tr("批次 %d"), e.Batch)).Tooltip(tr("点击查看文件，拖动可送出整批"))
		stack.OnClick(func() {
			if a.openBatches == nil {
				a.openBatches = map[uint64]bool{}
			}
			a.openBatches[e.Batch] = !a.openBatches[e.Batch]
			a.invalidateShelf()
		})
		attachMenu(kit, stack, func() []controls.ContextAction { return a.batchActions(e.Batch) })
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
			ui.Box().Style(style.Width(46), style.Height(42)).PassThrough(true).Children(func() {
				n := min(s.count, 3)
				for j := n - 1; j >= 0; j-- {
					item := entries[s.index+j]
					ui.Box().Style(style.Position(style.Absolute), style.Left(float32(j*5)), style.Top(float32((n-1-j)*3)), style.Width(32), style.Height(32), style.Radius(6), style.Background(c.Theme().Surface)).PassThrough(true).Children(func() {
						fileIcon(item, a.metadataFor(item.Path), 32)
					})
				}
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).PassThrough(true).Children(func() {
				ui.Text(fmt.Sprintf(tr("批次 %d · %d 项"), e.Batch, s.count)).Style(style.FontSize(13), style.FontWeight(650)).PassThrough(true)
				names := make([]string, 0, 3)
				for _, item := range entries[s.index : s.index+min(3, s.count)] {
					names = append(names, filepath.Base(item.Path))
				}
				ui.Text(strings.Join(names, "、")).Style(style.MaxLines(1), style.Ellipsis("…"), style.FontSize(11), style.TextColor(c.Theme().TextMuted)).PassThrough(true)
			})
			glyph := "›"
			if a.openBatches[e.Batch] {
				glyph = "⌄"
			}
			ui.Text(glyph).Style(style.FontSize(17)).PassThrough(true)
		})
	})
	list.Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
	a.keepScroll(list.Element, "shelf-rack")
	a.rackScroll = list
	if a.pendingRackScroll != nil {
		list.ScrollTo(*a.pendingRackScroll, style.Center)
		a.pendingRackScroll = nil
	}
	ui.OnCleanup(func() { a.rackScroll = nil })
}

type edgeWindow interface {
	NativeHandle() uintptr
	Bounds() mygo.Rectangle
	SetBounds(mygo.Rectangle)
	ShowInactive()
	Hide()
	IsVisible() bool
	IsDestroyed() bool
	IsMinimized() bool
	Invalidate()
	Destroy()
}

const miniWidth, miniHeight = 112, 84

func (a *application) drawMini(kit desktopKit, compact, transition func() float32) {
	area := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(5), style.Gap(1)).Label(tr("迷你文件架"))
	over := a.receiveShelf(area)
	area.Style(style.BorderColor(style.Palette.Accent), style.BorderWidth(func() float32 {
		if over.Get() {
			return 1
		}
		return 0
	}))
	area.Children(func() {
		title := ui.Row().Style(style.Width(style.Fill), style.Height(26), style.Align(style.Center), style.Gap(2)).DragWindow()
		title.OnWindowDoubleClick(func() {})
		title.Children(func() {
			logo := a.shelfModeIcon(compact, true)
			a.miniTooltipFor(logo, tr("双击展开文件架"))
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).PassThrough(true)
			pin := headerButton(kit, "pin", "", a.state.Preferences.Pinned, true, compact).Label(tr("保持展开")).OnClick(a.togglePin)
			a.miniTooltipFor(pin, tr("保持展开"))
			settings := headerButton(kit, "settings", "", false, true, compact).Label(tr("设置")).OnClick(a.openSettings)
			a.miniTooltipFor(settings, tr("设置"))
			hide := headerButton(kit, "hide", "", false, true, compact).Label(tr("收起文件架")).OnClick(a.hide)
			a.miniTooltipFor(hide, tr("收起文件架"))
		})
		center := ui.Box().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(9)).
			Label(tr("文件堆叠")).Focusable()
		a.attachMiniMenu(kit, center)
		a.miniTooltipFor(center, tr("按住拖出全部文件，右键打开菜单"))
		count := len(a.state.Entries)
		if count > 0 {
			center.Style(style.Cursor(style.CursorGrab))
			a.dragSource(center, func() []string { return a.paths(nil, true) })
		}
		center.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
		center.Children(func() { a.drawMiniStack(transition) })
	})
}

func (a *application) drawMiniStack(transition func() float32) {
	c := ui.Current()
	viewport := c.Size().Get()
	width, height := viewport.Width, viewport.Height
	entries := a.state.Entries
	limit := min(len(entries), a.state.Preferences.miniIconLimit())
	scale := min((width-20)/84, (height-37)/50)
	chip := 22 * scale
	stackWidth := (30 + 8*float32(max(0, limit-1))) * scale
	ui.Column().Style(style.AlignSelf(style.Center), style.Align(style.Center), style.Gap(3*scale),
		style.X(func() float32 { return (39 - width/2) * (1 - transition()) })).PassThrough(true).
		Children(func() {
			ui.Text(fmt.Sprint(len(entries))).Style(style.TextAlign(style.Center), style.FontSize(16*scale), style.FontWeight(style.Weight(
				compactCountWeight)), style.FixedLineHeight(19*scale)).PassThrough(true)
			if limit == 0 {
				return
			}
			ui.Box().Style(style.Width(stackWidth), style.Height(28*scale)).PassThrough(true).Children(func() {
				for i, entry := range entries[:limit] {
					meta := a.metadataFor(entry.Path)
					glyph, ink := fileTypeGlyph(entry.Path, meta)
					offset := float32(i) - float32(limit-1)/2
					ui.Box().Key(entry.Path).Style(style.Position(style.Absolute), style.Left((stackWidth-chip)/2+offset*8*scale), style.Top(3*scale), style.Width(chip), style.Height(chip), style.Align(style.Center), style.Justify(style.Center), style.Radius(5*scale), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface), style.Rotate(offset*4)).
						PassThrough(true).Children(func() {
						ui.Icon(glyph).Style(style.Width(14*scale), style.Height(14*scale), style.TextColor(ink)).PassThrough(true)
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
		if !a.orbExpanded {
			return
		}
		if !a.edgeReady() {
			a.requestEdgeRepair()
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
