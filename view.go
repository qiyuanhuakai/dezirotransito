package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	presets "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func (a *application) appearanceMode() string {
	mode := a.state.Preferences.Mode
	if mode == "system" {
		mode = "light"
		if mygo.Theme.IsDark() {
			mode = "dark"
		}
	}
	return mode
}

func (a *application) appearance(c *ui.Context) (uikit.Kit, ui.Color) {
	p := a.state.Preferences
	preset := presets.Select(p.Material, a.appearanceMode())
	kit := preset.Kit().WithInterfaceFont(p.InterfaceFont)
	if p.Material == "liquid-glass" {
		kit = kit.WithSurfaceOpacity(int(p.SurfaceOpacity))
	}
	kit.Apply(c)
	if p.Material == "liquid-glass" {
		return kit, preset.WindowBackground(int(p.SurfaceOpacity))
	}
	return kit, preset.WindowBackground(100)
}

const (
	shelfPadding       = 10
	headerActionGap    = 3
	headerButtonSize   = 32
	compactButtonSize  = 24
	headerBrandGap     = 7
	headerIconSize     = 24
	headerTitleSize    = 16
	headerCountSize    = 11
	headerCountPad     = 6
	compactCountSize   = 18
	compactCountWeight = 650
)

const minShelfListHeight = 148

func (a *application) draw(c *ui.Context) {
	a.metadataFrame++
	if len(a.state.Entries) == 0 {
		a.forgetEntryCallbacks()
	}
	kit, background := a.appearance(c)
	palette := *c.Theme()
	if a.state.Preferences.Material == "liquid-glass" {
		clear := palette
		clear.Background = ui.Color{}
		c.SetTheme(&clear)
	}
	// Menus inherit the content palette, independently of the compositor clear.
	surface := ui.Themed(c, &palette).Fill().Background(background)
	surface.Children(func() {
		w, h := c.Size()
		a.windowShortcuts(c)
		var shelfTitle string
		var condensed, mini bool
		if a.view == "" {
			title, fits := a.shelfHeaderTitle(c, false)
			shelfTitle = title
			if !fits {
				shelfTitle, fits = a.shelfHeaderTitle(c, true)
				condensed = true
			}
			mini = !fits || h < minShelfListHeight
			if !mini {
				a.expandedShelf = mygo.Rectangle{Width: int(w), Height: int(h)}
			}
		}
		compactTarget, miniTarget := float32(0), float32(0)
		if condensed || mini {
			compactTarget = 1
		}
		if mini {
			miniTarget = 1
		}
		compact := surface.Animate("header-compact", compactTarget, 160*time.Millisecond)
		miniProgress := surface.Animate("mini-content", miniTarget, 180*time.Millisecond)
		if a.miniMode && !mini && (a.miniMenuWindow != nil || a.miniHint.text != "") {
			time.AfterFunc(0, func() {
				mygo.RunOnMain(func() {
					if !a.miniMode {
						a.closeMiniPopups()
					}
				})
			})
		}
		a.miniMode = mini
		if mini {
			a.drawMini(c, kit, compact, miniProgress)
			return
		}
		ui.Column(c).Fill().Padding(shelfPadding).Gap(6).Children(func() {
			a.drawHeader(c, kit, shelfTitle, condensed, compact)
			switch a.view {
			case "settings":
				a.drawSettings(c, kit)
				if a.restoreSettingsOpen {
					a.drawRestoreConfirmation(c, kit)
				}
			case "transfer":
				a.drawTransfer(c, kit)
			case "preview":
				a.drawPreview(c, kit)
			case "tags":
				a.drawTags(c, kit)
			default:
				a.drawShelf(c, kit, condensed)
			}
			status := a.status
			if a.saveIssue != "" {
				status = a.saveIssue
			}
			if status != "" {
				ui.Row(c).FillWidth().Height(20).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, status).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").FontSize(11).TextColor(c.Theme().TextMuted).Tooltip(status)
				})
			}
		})
	})
}

func button(c *ui.Context, kit uikit.Kit, label string, fn func()) ui.Element {
	return kit.Button(c, uikit.ButtonOptions{Label: label}).OnClick(fn)
}

func (a *application) shelfHeaderTitle(c *ui.Context, condensed bool) (title string, fits bool) {
	width, _ := c.Size()
	buttonSize, iconSize := float32(headerButtonSize), float32(headerIconSize)
	if condensed {
		buttonSize, iconSize = compactButtonSize, 19
	}
	available := width - 2*shelfPadding - 5*(buttonSize+headerActionGap)
	if a.icon != nil {
		available -= iconSize + headerBrandGap
	}
	count := fmt.Sprint(len(a.state.Entries))
	badgeWidth, _ := c.MeasureText(0, ui.Span{Text: count, Size: headerCountSize, Weight: 600})
	for _, candidate := range [...]string{"DeziroTransito", "DT"} {
		titleWidth, _ := c.MeasureText(0, ui.Span{Text: candidate, Size: headerTitleSize, Weight: 650})
		if titleWidth+badgeWidth+2*headerCountPad+headerBrandGap+2 <= available {
			return candidate, true
		}
	}
	countWidth, _ := c.MeasureText(0, ui.Span{Text: count, Size: compactCountSize, Weight: compactCountWeight})
	return "", countWidth+2 <= available
}

func (a *application) drawHeader(c *ui.Context, kit uikit.Kit, title string, condensed bool, compact float32) {
	switch a.view {
	case "settings":
		title = tr("设置")
	case "transfer":
		title = tr("文件传输")
	case "preview":
		title = tr("预览")
	case "tags":
		title = tr("标签管理")
	}
	ui.Row(c).FillWidth().Height(34).AlignItems(ui.Center).Gap(headerActionGap).Children(func() {
		if a.view != "" {
			headerButton(c, kit, "back", tr("返回文件架"), false, false, 0).OnClick(a.closeDetail)
		}
		brand := ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Center).Gap(headerBrandGap).DragWindow()
		brand.WindowDoubleClicked()
		brand.Children(func() {
			if a.icon != nil {
				if a.view == "" {
					a.shelfModeIcon(c, compact, false)
				} else {
					a.drawHeaderIcon(c, compact)
				}
			}
			if title != "" {
				ui.Text(c, title).MinWidth(0).SingleLine().Ellipsis("…").FontSize(headerTitleSize).FontWeight(650).PassThrough()
			}
			if a.view == "" {
				count := ui.Text(c, fmt.Sprint(len(a.state.Entries))).Shrink(0).PassThrough()
				if title == "" {
					count.FontSize(compactCountSize).FontWeight(compactCountWeight)
				} else {
					count.FontSize(headerCountSize).FontWeight(600).
						Padding(2, headerCountPad).Radius(6).Background(c.Theme().Surface).TextColor(c.Theme().TextMuted)
				}
			}
		})
		if a.view == "" {
			p := &a.state.Preferences
			attachMenu(c, kit, headerButton(c, kit, "list", tr("排列方式"), false, condensed, compact), true, a.layoutMenu)
			headerButton(c, kit, "pin", tr("保持展开"), p.Pinned, condensed, compact).OnClick(a.togglePin)
			headerButton(c, kit, "tag", tr("标签管理"), false, condensed, compact).OnClick(func() { a.openTagManager(nil) })
			headerButton(c, kit, "settings", tr("设置"), false, condensed, compact).OnClick(a.openSettings)
		}
		headerButton(c, kit, "hide", tr("收起文件架"), false, condensed, compact).OnClick(a.hide)
	})
}

func (a *application) shelfModeIcon(c *ui.Context, compact float32, mini bool) ui.Element {
	size := headerIconSize - 5*compact
	if mini {
		size = 21
	}
	logo := ui.Box(c.Key("shelf-mode-icon")).Size(size, 24).Shrink(0).Center().Radius(5).
		Label(tr("应用图标")).DragWindow()
	if !mini {
		logo.Tooltip(tr("双击切换为迷你文件架"))
	}
	if logo.Hovered() {
		logo.Background(c.Theme().SurfaceHover)
	}
	if logo.WindowDoubleClicked() {
		if mini {
			a.expandShelf()
		} else {
			a.shrinkShelf()
		}
	}
	logo.Children(func() {
		if a.icon != nil {
			a.drawHeaderIcon(c, compact)
		} else {
			ui.Icon(c, shelfListIcon).Size(15, 15).PassThrough()
		}
	})
	return logo
}

func (a *application) drawHeaderIcon(c *ui.Context, compact float32) {
	size := headerIconSize - 5*compact
	ui.Image(c, a.icon).Size(size, size).Shrink(0).PassThrough()
}

func headerButton(c *ui.Context, kit uikit.Kit, icon, label string, active, condensed bool, compact float32) ui.Element {
	size, scale := float32(headerButtonSize), 1-compact/4
	if condensed {
		size = compactButtonSize
		scale *= float32(headerButtonSize) / compactButtonSize
	}
	return buttonIcon(c, kit, icon, label, active, false, size).Scale(scale, scale)
}

func (a *application) locateCurrentFile() {
	if a.row >= 0 && a.row < len(a.state.Entries) {
		path := a.state.Entries[a.row].Path
		if !a.metadata[pathKey(path)].missing {
			mygo.Shell.ShowItemInFolder(path)
		}
	}
}

func (a *application) drawShelf(c *ui.Context, kit uikit.Kit, condensed bool) {
	surface := ui.Column(c).Key("files").Grow(1).MinHeight(0).FillWidth().Radius(c.Theme().Radius).
		Border(1, c.Theme().Border).Clip()
	over := a.receiveShelf(surface)
	if over {
		surface.Background(c.Theme().Selection).BorderColor(c.Theme().Accent)
	} else {
		fill := c.Theme().Surface
		if a.state.Preferences.Material == "liquid-glass" {
			fill = fill.Alpha(float32(a.state.Preferences.SurfaceOpacity) / 450)
		}
		surface.Background(fill)
	}
	surface.Children(func() {
		if len(a.state.Entries) == 0 {
			a.drawEmpty(c, over)
			return
		}
		if over {
			ui.Text(c, tr("松开以加入文件架")).FillWidth().Padding(8).TextAlign(ui.Center).
				FontSize(12).FontWeight(650).TextColor(c.Theme().Accent)
		}
		a.drawEntries(c, kit)
	})

	a.drawActions(c, kit, condensed)
}

func (a *application) drawActions(c *ui.Context, kit uikit.Kit, condensed bool) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		add := kit.IconButton(c, "add", tr("添加文件"), false, false).OnClick(func() { a.addFromDialog(false) })
		attachMenu(c, kit, add, false, func() []uikit.MenuAction {
			return []uikit.MenuAction{
				{Label: tr("添加文件夹"), Run: func() { a.addFromDialog(true) }},
				{Label: tr("粘贴文件"), Run: a.clipboardPaste},
			}
		})
		if runtime.GOOS == "windows" {
			a.glyphButton(c, kit, copyToIcon, tr("复制或移动到文件夹"), a.cancel != nil, false, 28).OnClick(a.openShelfTransfer)
		}
		ui.Box(c).Grow(1).MinWidth(0).Height(30)
		count := len(a.state.Entries)
		if !condensed && len(a.undo) > 0 {
			a.glyphButton(c, kit, undoIcon, tr("撤销"), false, false, 28).OnClick(a.restore)
		}
		if !condensed && a.selected.Len() > 0 {
			ui.Text(c, fmt.Sprintf(tr("已选 %d"), a.selected.Len())).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		all := a.glyphButton(c, kit, dragAllIcon, tr("拖出全部"), true, count == 0, 28)
		all.Tooltip(tr("按住并拖到另一应用"))
		if count > 0 {
			a.dragSource(all, func() []string { return a.paths(nil, true) })
		}
		actions := kit.IconButton(c, "more", tr("文件架操作"), false, false)
		attachMenu(c, kit, actions, true, func() []uikit.MenuAction {
			return append([]uikit.MenuAction{{Label: tr("迷你文件架"), Run: a.shrinkShelf}}, a.shelfActionsMenu()...)
		})
	})
}

func (a *application) openShelfTransfer() {
	keys := a.selectedKeys()
	if len(keys) == 0 {
		keys = nil
	}
	a.prepareTransfer(a.paths(keys, true))
}

func (a *application) drawEmpty(c *ui.Context, over bool) {
	ui.Column(c).Fill().Center().Gap(7).PassThrough().Children(func() {
		ui.Box(c).Size(44, 44).Radius(12).Center().Background(c.Theme().Accent.Alpha(.09)).PassThrough().Children(func() {
			ui.Icon(c, inboxIcon).Size(28, 28).TextColor(c.Theme().Accent).PassThrough()
		})
		title := tr("拖入文件或文件夹")
		if over {
			title = tr("松开以暂存")
		}
		ui.Text(c, title).FontSize(18).FontWeight(650).PassThrough()
		shortcut := "Ctrl+V"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘V"
		}
		hint := tr("切换窗口后再拖出 · ") + shortcut + tr(" 粘贴")
		if w, _ := c.Size(); w < 290 {
			hint = shortcut + tr(" 粘贴文件")
		}
		ui.Text(c, hint).FontSize(12).TextColor(c.Theme().TextMuted).PassThrough()
	})
}

func (a *application) drawFile(c *ui.Context, kit uikit.Kit, entries []shelfEntry, i int, size float32) {
	entry := entries[i]
	key := pathKey(entry.Path)
	metadata := a.metadataFor(entry.Path)
	compact := size == 0 && a.state.Preferences.Layout == "compact-list"
	if size == 0 && a.state.Preferences.Layout != "rack" && a.state.Preferences.Batches && (i == 0 || entries[i-1].Batch != entry.Batch) {
		batch := ui.Row(c).Key("batch").Height(23).FillWidth().PaddingX(9).AlignItems(ui.Center)
		batch.Tooltip(tr("拖动此行可拖出整批"))
		attachMenu(c, kit, batch, false, func() []uikit.MenuAction { return []uikit.MenuAction{a.batchAction(entry.Batch)} })
		batch.Children(func() {
			ui.Text(c, fmt.Sprintf(tr("批次 %d"), entry.Batch)).FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
		})
		a.dragSource(batch, func() []string {
			var paths []string
			for _, candidate := range a.state.Entries {
				if candidate.Batch == entry.Batch && !a.metadata[pathKey(candidate.Path)].missing {
					paths = append(paths, candidate.Path)
				}
			}
			return paths
		})
	}
	row := ui.Row(c)
	if size > 0 {
		row = ui.Column(c).Fill().Center().Padding(4).Gap(3)
	} else {
		height := float32(44)
		if compact {
			height = 30
		}
		row.FillWidth().Height(height).Padding(3, 6).Gap(7).AlignItems(ui.Center)
	}
	row.Key(key).
		Radius(8).Label(filepath.Base(entry.Path)).Tooltip(entry.Path).Cursor(ui.CursorPointer)
	if a.selected.Has(key) {
		row.Background(c.Theme().Selection)
	} else if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	if row.Clicked() {
		a.selectRow(i, row.ClickModifiers())
	}
	if row.DoubleClicked() && !metadata.missing {
		mygo.Shell.ShowItemInFolder(entry.Path)
	}
	attachMenu(c, kit, row, false, func() []uikit.MenuAction { return a.fileMenu(entry, metadata) })
	if !metadata.missing {
		a.dragSource(row, func() []string { return a.rowPaths(key) })
	}
	row.Children(func() {
		iconSize := size
		if size == 0 {
			iconSize = 30
		}
		if compact {
			iconSize = 22
		}
		fileIcon(c, entry, metadata, iconSize)
		name := filepath.Base(entry.Path)
		if size > 0 {
			ui.Text(c, name).FillWidth().TextAlign(ui.Center).MaxLines(1).Ellipsis("…").FontSize(11).PassThrough()
			if metadata.missing {
				ui.Text(c, tr("位置失效")).FontSize(10).TextColor(c.Theme().Warning).PassThrough()
			}
			if a.state.Preferences.Batches {
				ui.Text(c, fmt.Sprintf(tr("批次 %d"), entry.Batch)).FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
			}
		} else {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).PassThrough().Children(func() {
				if compact {
					color := c.Theme().Text
					if metadata.missing {
						color = c.Theme().Warning
					}
					ui.Text(c, name).MaxLines(1).Ellipsis("…").FontSize(12).TextColor(color).PassThrough()
					return
				}
				ui.Text(c, name).MaxLines(1).Ellipsis("…").FontSize(13).FontWeight(600).PassThrough()
				location := filepath.Dir(entry.Path)
				if tags := a.state.tagsForPath(key); tags != "" {
					location = tags + " · " + location
				}
				if metadata.missing {
					location = tr("位置失效 · ") + location
				}
				ui.Text(c, location).MaxLines(1).Ellipsis("…").FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
			})
			fileAction(c, kit, "open", tr("打开所在位置 · ")+name, metadata.missing).OnClick(func() { mygo.Shell.ShowItemInFolder(entry.Path) })
		}
		open := a.glyphButton(c, kit, launchIcon, tr("用默认应用打开 · ")+name, false, metadata.missing, 26)
		if size > 0 {
			open.Absolute().Left(2).Top(2)
		}
		open.OnClick(func() { a.openFile(entry.Path) })
		remove := fileAction(c, kit, "clear", tr("移出文件架 · ")+name, false)
		if size > 0 {
			remove.Absolute().Right(2).Top(2)
		}
		remove.OnClick(func() { a.remove(map[string]bool{key: true}) })
	})
}

func (a *application) rowPaths(key string) []string {
	if a.selected.Has(key) {
		return a.paths(a.selectedKeys(), true)
	}
	return a.paths(map[string]bool{key: true}, true)
}

func (a *application) selectAll() {
	for _, entry := range a.state.Entries {
		a.selected.Add(pathKey(entry.Path))
	}
	if a.window != nil {
		a.invalidateShelf()
	}
}

func (a *application) moveSelection(direction int, mods ui.Modifiers) {
	if len(a.state.Entries) == 0 {
		return
	}
	i := max(0, min(a.row+direction, len(a.state.Entries)-1))
	a.selectRow(i, mods)
	a.list.ScrollTo(i, ui.Center)
	a.grid.ScrollTo(i, ui.Center)
	if a.state.Preferences.Layout == "rack" {
		if a.openBatches == nil {
			a.openBatches = map[uint64]bool{}
		}
		a.openBatches[a.state.Entries[i].Batch] = true
		slot := 0
		for j, e := range a.state.Entries[:i+1] {
			if j == 0 || e.Batch != a.state.Entries[j-1].Batch {
				slot++
			}
			if j < i && a.openBatches[e.Batch] {
				slot++
			}
		}
		a.rack.ScrollTo(slot, ui.Center)
	}
}

func (a *application) selectRow(i int, mods ui.Modifiers) {
	if i < 0 || i >= len(a.state.Entries) {
		return
	}
	selectPathRow(&a.selected, &a.anchor, i, len(a.state.Entries), mods, func(i int) string {
		return pathKey(a.state.Entries[i].Path)
	})
	a.row = i
	a.invalidateShelf()
}

func selectPathRow(selection *ui.Selection[string], anchor *int, index, count int, mods ui.Modifiers, keyAt func(int) string) {
	if mods&ui.Shift != 0 && *anchor >= 0 && *anchor < count {
		if mods&ui.Cmd == 0 {
			selection.Clear()
		}
		for i := min(index, *anchor); i <= max(index, *anchor); i++ {
			selection.Add(keyAt(i))
		}
		return
	}
	*anchor = index
	key := keyAt(index)
	if mods&ui.Cmd == 0 {
		selection.Clear()
	}
	if selection.Has(key) {
		selection.Remove(key)
	} else {
		selection.Add(key)
	}
}

func (a *application) relocate(entry shelfEntry, directory bool) {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{
		Parent: a.window, Title: tr("重新定位项目"), Directory: directory,
		DefaultPath: filepath.Dir(entry.Path),
	})
	if err != nil || len(paths) == 0 {
		if err != nil {
			a.note(err.Error())
		}
		return
	}
	oldKey, newKey := pathKey(entry.Path), pathKey(paths[0])
	for i, item := range a.state.Entries {
		if pathKey(item.Path) == oldKey {
			if oldKey != newKey && len(a.paths(map[string]bool{newKey: true}, false)) > 0 {
				a.note(tr("此位置已在文件架中"))
				return
			}
			a.state.Entries[i].Path = paths[0]
			a.state.relocateTaggedPath(oldKey, paths[0])
			a.selected.Remove(oldKey)
			a.selected.Add(newKey)
			a.forgetMetadata(oldKey)
			a.save()
			a.note(tr("已更新文件位置"))
			return
		}
	}
}

func (a *application) drawEdge(c *ui.Context, kind string) {
	if a.edgeKind != kind {
		return
	}
	_, _ = a.appearance(c)
	palette := *c.Theme()
	palette.Background = ui.Color{}
	c.SetTheme(&palette)
	if kind == "orb" {
		a.drawOrb(c)
		return
	}
	box := ui.Column(c).Fill().Center().Radius(18).
		Background(c.Theme().Accent.Alpha(.50)).Label(tr("打开 dezirotransito 文件架")).Cursor(ui.CursorPointer)
	options := fileDrop
	if a.dragging {
		options.Formats = nil
	}
	_, over := ui.DataDragOver(box, options)
	a.setEdgeHover(over)
	if drop, ok := ui.DropData(box, options); ok && !a.dragging {
		if paths, err := drop.Data.Files(); err == nil {
			a.receiveEdgeFiles(paths)
		}
	}
	if over {
		box.Background(c.Theme().Selection).BorderColor(c.Theme().Accent)
	}
	if !over {
		a.trackOrb(box.Hovered())
	}
	box.ObserveInput(func(e ui.InputEvent) {
		if e.Kind == ui.InputPointerMove && !a.orbExpanded && a.orbPointed {
			// Fresh motion after idle retraction.
			a.orbPointed = false
			a.trackOrb(true)
		}
	})
	if a.orbExpanded {
		box.Background(c.Theme().Surface).Border(1, c.Theme().Border)
	}
	box.OnClick(func() { a.closeDetail(); a.show("") })
	box.Children(func() {
		if a.icon != nil && a.orbExpanded {
			ui.Image(c, a.icon).Size(25, 25).PassThrough()
		}
	})
}

func (a *application) setEdgeHover(over bool) {
	if over == a.edgeHover {
		return
	}
	a.edgeHover = over
	if over {
		time.AfterFunc(0, func() {
			mygo.RunOnMain(func() {
				if a.edgeHover && a.edge != nil && a.edge.IsVisible() && !a.shelfVisible() {
					a.view = ""
					a.show("edge")
				}
			})
		})
	} else if a.passive == "edge" {
		a.armPassive()
	}
}

func (a *application) receiveEdgeFiles(paths []string) {
	if !a.shelfVisible() {
		a.show("edge")
	}
	a.receiveFiles(paths)
}

func (a *application) receiveShelf(surface ui.Element) bool {
	options := fileDrop
	if a.dragging {
		options.Formats = nil
	}
	_, over := ui.DataDragOver(surface, options)
	if a.shelfHover != over {
		a.shelfHover = over
		if !over && a.passive != "" {
			a.armPassive()
		}
	}
	if drop, ok := ui.DropData(surface, options); ok && !a.dragging {
		if paths, err := drop.Data.Files(); err == nil {
			a.receiveFiles(paths)
		} else {
			a.note(tr("拖入内容没有可暂存的本地文件"))
		}
	}
	return over
}

func fileAction(c *ui.Context, kit uikit.Kit, icon, label string, disabled bool) ui.Element {
	return buttonIcon(c, kit, icon, label, false, disabled, 26)
}

func buttonIcon(c *ui.Context, kit uikit.Kit, icon, label string, active, disabled bool, size float32) ui.Element {
	return kit.IconButton(c, icon, label, active, disabled).Size(size, size).Padding(0).Center().Shrink(0)
}

// Reserve the stock icon button's face for an app-specific symbol.
func (a *application) glyphButton(c *ui.Context, kit uikit.Kit, icon *ui.SVG, label string, active, disabled bool, size float32) ui.Element {
	b := buttonIcon(c, kit, "", "", active, disabled, size).Label(label).Tooltip(label)
	ink := c.Theme().Text
	if active {
		ink = c.Theme().AccentText
		if kit.Mode == "dark" || a.state.Preferences.Material == "liquid-glass" {
			ink = c.Theme().Accent
		}
	}
	return b.Children(func() {
		ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Center().PassThrough().Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(ink).PassThrough()
		})
	})
}
