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
	id, label   string
	icon, width float32
}{
	{"list", "列表", 0, 0}, {"large", "大图标", 68, 128}, {"medium", "中图标", 46, 96}, {"small", "小图标", 27, 75}, {"rack", "文件架", 0, 0},
}

func (a *application) drawEntries(c *ui.Context, kit uikit.Kit) {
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
			height := layout.icon + 30
			if a.state.Preferences.Batches {
				height += 15
			}
			ui.GridView(c.Key(mode), &a.grid, len(entries), layout.width, height, func(i int) { a.drawFile(c, kit, entries, i, layout.icon) }).FillWidth().Grow(1).MinHeight(0)
			return
		}
	}
	a.list.Key, a.list.Label = key, label
	ui.List(c.Key("shelf-entries"), &a.list, len(entries)).FillWidth().Grow(1).MinHeight(0).Rows(func(row ui.ListRow) {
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

var inboxIcon = fileGlyph("M3 14l3-6h4 M14 8h4l3 6v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z M3 14h5l2 3h4l2-3h5 M12 2v10 M9 9l3 3 3-3")
var pictureIcon = fileGlyph("M3 4h18v16H3z M3 16l5-5 4 4 3-3 6 6 M14 8h1")
var filmIcon = fileGlyph("M3 5h18v14H3z M7 5v14 M17 5v14 M3 9h4 M3 15h4 M17 9h4 M17 15h4 M10 9l4 3-4 3z")
var musicIcon = fileGlyph("M9 17V6l11-2v11 M9 7l11-2 M9 17c0 4-6 5-6 2 0-2 3-4 6-2 M20 15c0 4-6 5-6 2 0-2 3-4 6-2")
var archiveIcon = fileGlyph("M3 4h18v5H3z M5 9h14v11H5z M10 13h4")

func fileIcon(c *ui.Context, e shelfEntry, m fileMetadata, size float32) {
	if m.thumbnail != nil {
		ui.Image(c, m.thumbnail).Fit(ui.Contain).Size(size, size).Radius(5).Clip().PassThrough()
		return
	}
	icon := documentIcon
	color := c.Theme().Accent
	switch strings.ToLower(filepath.Ext(e.Path)) {
	case ".png", ".webp", ".jpg", ".jpeg", ".gif", ".svg", ".tif", ".heic":
		icon, color = pictureIcon, c.Theme().Success
	case ".mp4", ".mov", ".mkv", ".webm", ".avi":
		icon, color = filmIcon, c.Theme().Text
	case ".mp3", ".wav", ".flac", ".m4a", ".ogg":
		icon, color = musicIcon, c.Theme().Accent
	case ".zip", ".7z", ".gz", ".rar", ".tar":
		icon, color = archiveIcon, c.Theme().Warning
	case ".pdf":
		color = c.Theme().Danger
	}
	if m.directory {
		icon, color = directoryIcon, c.Theme().Warning
	}
	if m.missing {
		color = c.Theme().Warning
	}
	ui.Column(c).Size(size, size).Center().Radius(6).Background(color.Alpha(.09)).PassThrough().Children(func() {
		ui.Icon(c, icon).Size(size*.60, size*.60).TextColor(color).PassThrough()
		if ext := strings.TrimPrefix(strings.ToUpper(filepath.Ext(e.Path)), "."); size >= 46 && !m.directory && len(ext) > 0 && len(ext) <= 6 {
			ui.Text(c, ext).FontSize(9).TextColor(color).PassThrough()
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
		stack := ui.Row(c).FillWidth().Height(62).Padding(6, 10).Gap(9).AlignItems(ui.Center).BorderColor(c.Theme().Border).BorderWidth(0, 0, 2, 0).Background(c.Theme().Surface).Radius(6).Label(fmt.Sprintf("批次 %d", e.Batch)).Tooltip("点击查看文件，拖动可送出整批")
		stack.OnClick(func() {
			if a.openBatches == nil {
				a.openBatches = map[uint64]bool{}
			}
			a.openBatches[e.Batch] = !a.openBatches[e.Batch]
		})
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
				ui.Text(c, fmt.Sprintf("批次 %d · %d 项", e.Batch, s.count)).FontSize(13).FontWeight(650).PassThrough()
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

func (a *application) drawCount(c *ui.Context, bg ui.Color) {
	box := ui.Column(c).Fill().Center().Radius(14).Background(bg).Label("迷你文件架").Tooltip("双击展开 · 拖入文件暂存 · 拖动数字送出全部")
	over := a.receiveShelf(box)
	if over {
		box.Background(c.Theme().Selection)
	}
	if (box.WindowDoubleClicked() || box.DoubleClicked()) && a.window != nil {
		a.expandShelf()
	}
	box.ContextMenu(func(m *ui.Menu) {
		if m.Item("展开文件架").Chosen() {
			a.expandShelf()
		}
		if m.Item("设置").Chosen() {
			a.openSettings()
		}
	})
	box.Children(func() { ui.Text(c, fmt.Sprint(len(a.state.Entries))).FontSize(29).FontWeight(650).PassThrough() })
	if len(a.state.Entries) > 0 {
		a.dragSource(box, func() []string { return a.paths(nil, true) })
	} else {
		box.DragWindow()
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyV, a.clipboardPaste)
	c.OnWindowShortcut(ui.Cmd, ui.KeyZ, a.restore)
}

func edgeBounds(work mygo.Rectangle, side string, expanded bool) mygo.Rectangle {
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
	return dockRect(work, side, w, h)
}

func dockRect(work mygo.Rectangle, side string, w, h int) mygo.Rectangle {
	x, y := work.X+(work.Width-w)/2, work.Y+(work.Height-h)/2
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
		if a.edgeHover {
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
		if a.canShake {
			b, p := a.edge.Bounds(), mygo.Screen.CursorScreenPoint()
			if p.X >= b.X && p.X < b.X+b.Width && p.Y >= b.Y && p.Y < b.Y+b.Height {
				a.checkOrbLeave()
				return
			}
		} else if a.edgeHover {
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

func (a *application) expandShelf() {
	w, h := a.expandedShelf.Width, a.expandedShelf.Height
	if w <= 0 || h <= 0 {
		w, h = shelfWidth, shelfHeight
	}
	a.window.SetSize(w, h)
}
