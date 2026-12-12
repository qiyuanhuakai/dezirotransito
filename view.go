package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	presets "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func (a *application) appearanceMode() string {
	mode := a.state.Preferences.Mode
	if mode == "system" {
		mode = "light"
		if a.shutdown != nil && mygo.Theme.IsDark() {
			mode = "dark"
		}
	}
	return mode
}

func (a *application) appearance() (uikit.Kit, s.Color) {
	p := a.state.Preferences
	preset := presets.Select(p.Material, a.appearanceMode())
	kit := preset.Kit().WithInterfaceFont(p.InterfaceFont)
	if p.Material == "liquid-glass" {
		kit = kit.WithSurfaceOpacity(int(p.SurfaceOpacity))
	}
	kit.Apply(ui.Current())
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

func (a *application) draw() {
	ui.OnCleanup(func() { a.scrollPositions = nil })
	if a.shelfRevision == nil {
		a.shelfRevision = ui.NewSignal(uint64(0))
	}
	compact := ui.AnimateTo(func() float32 {
		_ = a.shelfRevision.Get()
		_, condensed, mini := a.responsiveShelf()
		if condensed || mini {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 160 * time.Millisecond})
	miniContent := ui.AnimateTo(func() float32 {
		_ = a.shelfRevision.Get()
		_, _, mini := a.responsiveShelf()
		if mini {
			return 1
		}
		return 0
	}, ui.Animation{Duration: 180 * time.Millisecond})
	observeModel(&a.shelfRevision, func() { a.drawShelfWindow(compact.Get, miniContent.Get) })
}

func (a *application) responsiveShelf() (title string, condensed, mini bool) {
	if a.view != "" {
		return "", false, false
	}
	height := ui.Current().Size().Get().Height
	title, fits := a.shelfHeaderTitle(false)
	if !fits {
		title, fits = a.shelfHeaderTitle(true)
		condensed = true
	}
	return title, condensed, !fits || height < minShelfListHeight
}

func (a *application) drawShelfWindow(compact, miniProgress func() float32) {
	c := ui.Current()
	a.windowShortcuts()
	a.metadataFrame++
	if len(a.state.Entries) == 0 {
		a.forgetEntryCallbacks()
	}
	kit, background := a.appearance()
	palette := *c.Theme()
	palette.InactiveAccent = palette.Accent
	if a.state.Preferences.Material == "liquid-glass" {
		clear := palette
		clear.Background = s.Color{}
		c.SetTheme(&clear)
	}
	// Menus inherit the content palette, independently of the compositor clear.
	surface := ui.Themed(ui.NewSignal(&palette)).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background))
	surface.Children(func() {
		viewport := c.Size().Get()
		w, h := viewport.Width, viewport.Height
		shelfTitle, condensed, mini := a.responsiveShelf()
		if a.view == "" && !mini {
			a.expandedShelf = mygo.Rectangle{Width: int(w), Height: int(h)}
		}
		if a.miniMode != mini && (a.shelfMenuWindow != nil || a.miniHint.text != "") {
			menu := a.shelfMenuWindow
			time.AfterFunc(0, func() {
				mygo.RunOnMain(func() {
					if a.miniMode == mini && a.shelfMenuWindow == menu {
						a.dismissShelfPopups()
					}
				})
			})
		}
		a.miniMode = mini
		a.shelfDropZone, a.destinationDropZone = nil, nil
		if mini {
			a.drawMini(kit, compact, miniProgress)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(shelfPadding), s.Gap(6)).Children(func() {
			a.drawHeader(kit, shelfTitle, condensed, compact)
			switch a.view {
			case "settings":
				a.drawSettings(kit)
				if a.restoreSettingsOpen {
					a.drawRestoreConfirmation(kit)
				} else if a.storage.confirm {
					a.drawMigrationConfirmation(kit)
				} else if a.updateState.prompt {
					a.drawUpdatePrompt(kit)
				}
			case "transfer":
				a.drawTransfer(kit)
			case "preview":
				a.drawPreview(kit)
			case "copies":
				a.drawCopies(kit)
			case "tags":
				a.drawTags(kit)
			default:
				a.drawShelf(kit, condensed)
			}
			status := a.status
			if status == "" && a.storage.migrating {
				status = a.storage.status
			} else if status == "" && a.copyCancel != nil {
				status = tr("正在保存副本…")
			}
			if a.saveIssue != "" {
				status = a.saveIssue
			}
			if status != "" {
				ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(status).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Tooltip(status)
				})
			}
		})
	})
}

func button(kit uikit.Kit, label string, fn func()) ui.Element {
	return kit.CompactSettingsAction(ui.Current(), label, false).OnClick(fn)
}

func (a *application) shelfHeaderTitle(condensed bool) (title string, fits bool) {
	c := ui.Current()
	width := c.Size().Get().Width
	buttonSize, iconSize := float32(headerButtonSize), float32(headerIconSize)
	if condensed {
		buttonSize, iconSize = compactButtonSize, 19
	}
	available := width - 2*shelfPadding - 5*(buttonSize+headerActionGap)
	if a.icon != nil {
		available -= iconSize + headerBrandGap
	}
	count := fmt.Sprint(len(a.state.Entries))
	badgeWidth := measureLabel(c, count, headerCountSize, 600)
	for _, candidate := range [...]string{"DeziroTransito", "DT"} {
		titleWidth := measureLabel(c, candidate, headerTitleSize, 650)
		if titleWidth+badgeWidth+2*headerCountPad+headerBrandGap+2 <= available {
			return candidate, true
		}
	}
	countWidth := measureLabel(c, count, compactCountSize, compactCountWeight)
	return "", countWidth+2 <= available
}

func (a *application) drawHeader(kit uikit.Kit, title string, condensed bool, compact func() float32) {
	switch a.view {
	case "settings":
		title = tr("设置")
	case "transfer":
		title = tr("文件传输")
	case "preview":
		title = tr("预览")
	case "copies":
		title = tr("已保留的副本")
	case "tags":
		title = tr("标签管理")
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Gap(headerActionGap)).Children(func() {
		if a.view != "" {
			label := tr("返回文件架")
			if a.view == "copies" && a.copiesFromSettings {
				label = tr("返回设置")
			}
			if a.view == "preview" && a.previewFromTags {
				label = tr("返回标签管理")
			}
			headerButton(kit, "back", label, false, false, func() float32 { return 0 }).OnClick(a.backFromDetail)
		}
		brand := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Gap(headerBrandGap)).DragWindow()
		brand.OnWindowDoubleClick(func() {})
		brand.Children(func() {
			if a.icon != nil {
				if a.view == "" {
					a.shelfModeIcon(compact, false)
				} else {
					a.drawHeaderIcon(compact)
				}
			}
			if title != "" {
				ui.Text(title).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(headerTitleSize), s.FontWeight(650)).PassThrough(true)
			}
			if a.view == "" {
				count := ui.Text(fmt.Sprint(len(a.state.Entries))).Style(s.NoShrink(true)).PassThrough(true)
				if title == "" {
					count.Style(s.FontSize(compactCountSize), s.FontWeight(compactCountWeight))
				} else {
					count.Style(s.FontSize(headerCountSize), s.FontWeight(600), s.Padding(2, headerCountPad), s.Radius(6),
						s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted))
				}
			}
		})
		if a.view == "" {
			p := &a.state.Preferences
			attachDropdown(headerButton(kit, "list", tr("排列方式"), false, condensed, compact), a.drawLayoutMenu)
			headerButton(kit, "pin", tr("保持展开"), p.Pinned, condensed, compact).OnClick(a.togglePin)
			headerButton(kit, "tag", tr("标签管理"), false, condensed, compact).OnClick(func() { a.openTagManager(nil) })
			headerButton(kit, "settings", tr("设置"), false, condensed, compact).OnClick(a.openSettings)
		}
		headerButton(kit, "hide", tr("收起文件架"), false, condensed, compact).OnClick(a.hide)
	})
}

func (a *application) shelfModeIcon(compact func() float32, mini bool) ui.Element {
	size := func() float32 {
		if mini {
			return 21
		}
		return headerIconSize - 5*compact()
	}
	logo := ui.Box().Key("shelf-mode-icon").Style(s.Width(size), s.Height(24), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(5)).
		Label(tr("应用图标")).DragWindow()
	if !mini {
		logo.Tooltip(tr("双击切换为迷你文件架"))
	}
	logo.Style(s.Hover(s.Background(s.Palette.SurfaceHover))).OnWindowDoubleClick(func() {
		if mini {
			a.expandShelf()
		} else {
			a.shrinkShelf()
		}
	})
	logo.Children(func() {
		if a.icon != nil {
			a.drawHeaderIcon(compact)
		} else {
			ui.Icon(shelfListIcon).Style(s.Width(15), s.Height(15)).PassThrough(true)
		}
	})
	return logo
}

func (a *application) drawHeaderIcon(compact func() float32) {
	size := func() float32 { return headerIconSize - 5*compact() }
	ui.Image(a.icon).Style(s.Width(size), s.Height(size), s.NoShrink(true)).PassThrough(true)
}

func headerButton(kit uikit.Kit, icon, label string, active, condensed bool, compact func() float32) ui.Element {
	size := float32(headerButtonSize)
	if condensed {
		size = compactButtonSize
	}
	return buttonIcon(kit, icon, label, active, false, size).
		Style(s.Scale(func() float32 { return (1 - compact()/4) * headerButtonSize / size }))
}

func (a *application) locateCurrentFile() {
	if a.row >= 0 && a.row < len(a.state.Entries) {
		path := a.state.Entries[a.row].Path
		if !a.metadata[pathKey(path)].missing {
			a.revealFile(path)
		}
	}
}

func (a *application) drawShelf(kit uikit.Kit, condensed bool) {
	c := ui.Current()
	surface := ui.Column().Key("files").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(c.Theme().Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip))
	over := a.receiveShelf(surface)
	fill := s.Palette.Surface
	if a.state.Preferences.Material == "liquid-glass" {
		fill = fill.Alpha(float32(a.state.Preferences.SurfaceOpacity) / 450)
	}
	surface.Style(s.Background(func() s.Color {
		if over.Get() {
			return s.Palette.Selection
		}
		return fill
	}))
	surface.Children(func() {
		if len(a.state.Entries) == 0 {
			ui.DynamicOn(over.Get, a.drawEmpty)
			return
		}
		ui.Show(over.Get, func() {
			ui.Text(tr("松开以加入文件架")).Style(s.Width(s.Fill), s.Padding(8), s.TextAlign(s.Center), s.FontSize(12), s.FontWeight(650), s.TextColor(s.Palette.Accent))
		})
		a.drawEntries(kit)
	})

	a.drawActions(kit, condensed)
}

func (a *application) drawActions(kit uikit.Kit, condensed bool) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		add := buttonIcon(kit, "add", tr("添加文件"), false, false, headerButtonSize).OnClick(func() { a.addFromDialog(false) })
		attachMenu(kit, add, func() []uikit.MenuAction {
			return []uikit.MenuAction{
				{Label: tr("添加文件夹"), Run: func() { a.addFromDialog(true) }},
				{Label: tr("粘贴文件"), Run: a.clipboardPaste},
			}
		})
		if runtime.GOOS == "windows" {
			a.glyphButton(kit, copyToIcon, tr("复制或移动到文件夹"), a.cancel != nil, false, 28).OnClick(a.openShelfTransfer)
		}
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(30))
		count := len(a.state.Entries)
		if !condensed && len(a.undo) > 0 {
			a.glyphButton(kit, undoIcon, tr("撤销"), false, false, 28).OnClick(a.restore)
		}
		if !condensed {
			selection := a.shelfSelection()
			ui.Show(func() bool { return selection.Len() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprintf(tr("已选 %d"), selection.Len()) }).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		}
		all := a.glyphButton(kit, dragAllIcon, tr("拖出全部"), true, count == 0, 28)
		all.Tooltip(tr("按住并拖到另一应用"))
		if count > 0 {
			a.dragSource(all, func() []string { return a.paths(nil, true) })
		}
		a.attachShelfActions(buttonIcon(kit, "more", tr("文件架操作"), false, false, headerButtonSize))
	})
}

func (a *application) openShelfTransfer() {
	keys := a.selectedKeys()
	if len(keys) == 0 {
		keys = nil
	}
	a.prepareTransfer(a.paths(keys, true))
}

func (a *application) drawEmpty(over bool) {
	c := ui.Current()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(7)).PassThrough(true).Children(func() {
		ui.Box().Style(s.Width(44), s.Height(44), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Accent.Alpha(.09))).PassThrough(true).Children(func() {
			ui.Icon(inboxIcon).Style(s.Width(28), s.Height(28), s.TextColor(s.Palette.Accent)).PassThrough(true)
		})
		title := tr("拖入文件或文件夹")
		if over {
			title = tr("松开以暂存")
		}
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(650)).PassThrough(true)
		shortcut := "Ctrl+V"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘V"
		}
		hint := tr("切换窗口后再拖出 · ") + shortcut + tr(" 粘贴")
		if c.Size().Get().Width < 290 {
			hint = shortcut + tr(" 粘贴文件")
		}
		ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
	})
}

func (a *application) drawFile(kit uikit.Kit, entries []shelfEntry, i int, size float32) {
	entry := entries[i]
	key := pathKey(entry.Path)
	metadata := a.metadataFor(entry.Path)
	compact := size == 0 && a.state.Preferences.Layout == "compact-list"
	if size == 0 && a.state.Preferences.Layout != "rack" && a.state.Preferences.Batches && (i == 0 || entries[i-1].Batch != entry.Batch) {
		batch := ui.Row().Key("batch").Style(s.Height(23), s.Width(s.Fill), s.Padding(0, 9, 0, 9), s.Align(s.Center))
		batch.Tooltip(tr("拖动此行可拖出整批"))
		attachMenu(kit, batch, func() []uikit.MenuAction { return a.batchActions(entry.Batch) })
		batch.Children(func() {
			ui.Textf(tr("批次 %d"), entry.Batch).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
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
	row := ui.Row()
	if size > 0 {
		row = ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(4), s.Gap(3))
	} else {
		height := float32(44)
		if compact {
			height = 30
		}
		row.Style(s.Width(s.Fill), s.Height(height), s.Padding(3, 6), s.Gap(7), s.Align(s.Center))
	}
	selection := a.shelfSelection()
	row.Key(key).Label(filepath.Base(entry.Path)).Tooltip(a.recordTip(entry.Path)).Style(s.Radius(8), s.Cursor(s.CursorPointer))
	styleFileSelection(row, func() bool { return selection.Has(key) })
	var mods ui.Modifiers
	row.OnPointer(func(ev ui.PointerEvent) {
		mods = ev.Mods
		if ev.Kind == ui.PointerRelease && ev.Button == 0 && ev.Clicks == 2 && !metadata.missing {
			a.revealFile(entry.Path)
		}
	})
	row.OnClick(func() {
		a.selectRow(i, mods)
	})
	attachMenu(kit, row, func() []uikit.MenuAction { return a.fileMenu(entry, metadata) })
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
		fileIcon(entry, metadata, iconSize)
		name := filepath.Base(entry.Path)
		if size > 0 {
			ui.Text(name).Style(s.Width(s.Fill), s.TextAlign(s.Center), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(11)).PassThrough(true)
			if metadata.missing {
				ui.Text(tr("位置失效")).Style(s.FontSize(10), s.TextColor(s.Palette.Warning)).PassThrough(true)
			}
			if a.state.Preferences.Batches {
				ui.Textf(tr("批次 %d"), entry.Batch).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
			}
		} else {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).PassThrough(true).Children(func() {
				if compact {
					color := s.Palette.Text
					if metadata.missing {
						color = s.Palette.Warning
					}
					ui.Text(name).Style(s.MaxLines(1), s.Ellipsis("…"), s.FontSize(12), s.TextColor(color)).PassThrough(true)
					return
				}
				ui.Text(name).Style(s.MaxLines(1), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(600)).PassThrough(true)
				location := a.locationLabel(entry.Path, filepath.Dir(entry.Path))
				if tags := a.state.tagsForPath(key); tags != "" {
					location = tags + " · " + location
				}
				if metadata.missing {
					location = tr("位置失效 · ") + location
				}
				ui.Text(location).Style(s.MaxLines(1), s.Ellipsis("…"), s.FontSize(10), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
			})
			fileAction(kit, "open", tr("打开所在位置 · ")+name, metadata.missing).OnClick(func() { a.revealFile(entry.Path) })
		}
		open := a.glyphButton(kit, launchIcon, tr("用默认应用打开 · ")+name, false, metadata.missing, 26)
		if size > 0 {
			open.Style(s.Position(s.Absolute), s.Left(2), s.Top(2))
		}
		open.OnClick(func() { a.openFile(entry.Path) })
		remove := fileAction(kit, "clear", tr("移出文件架 · ")+name, false)
		if size > 0 {
			remove.Style(s.Position(s.Absolute), s.Right(2), s.Top(2))
		}
		remove.OnClick(func() { a.remove(map[string]bool{key: true}) })
	})
}

func (a *application) rowPaths(key string) []string {
	if a.shelfSelection().Has(key) {
		return a.paths(a.selectedKeys(), true)
	}
	return a.paths(map[string]bool{key: true}, true)
}

func (a *application) selectAll() {
	var keys []string
	for _, entry := range a.state.Entries {
		keys = append(keys, pathKey(entry.Path))
	}
	a.shelfSelection().Replace(keys...)
}

func (a *application) moveSelection(direction int, mods ui.Modifiers) {
	if len(a.state.Entries) == 0 {
		return
	}
	i := max(0, min(a.row+direction, len(a.state.Entries)-1))
	a.selectRow(i, mods)
	a.scrollEntries(i)
	if a.state.Preferences.Layout == "rack" {
		if a.openBatches == nil {
			a.openBatches = map[uint64]bool{}
		}
		batch := a.state.Entries[i].Batch
		wasOpen := a.openBatches[batch]
		a.openBatches[batch] = true
		slot := 0
		for j, e := range a.state.Entries[:i+1] {
			if j == 0 || e.Batch != a.state.Entries[j-1].Batch {
				slot++
			}
			if j < i && a.openBatches[e.Batch] {
				slot++
			}
		}
		if !wasOpen {
			a.pendingRackScroll = &slot
			a.invalidateShelf()
		} else if a.rackScroll != nil {
			a.rackScroll.ScrollTo(slot, s.Center)
		}
	}
}

func (a *application) selectRow(i int, mods ui.Modifiers) {
	if i < 0 || i >= len(a.state.Entries) {
		return
	}
	selectPathRow(a.shelfSelection(), &a.anchor, i, len(a.state.Entries), mods, func(i int) string {
		return pathKey(a.state.Entries[i].Path)
	})
	a.row = i
}
func selectPathRow(selection *ui.Set[string], anchor *int, index, count int, mods ui.Modifiers, keyAt func(int) string) {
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
		selection.Delete(key)
	} else {
		selection.Add(key)
	}
}

func (a *application) relocate(entry shelfEntry, directory bool) {
	id := a.state.byPath[pathKey(entry.Path)]
	r, ok := a.state.Records[id]
	if !ok || a.keeping[id] {
		return
	}
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{
		Parent: a.window, Title: tr("重新定位项目"), Directory: directory,
		DefaultPath: filepath.Dir(r.Source),
	})
	if err != nil || len(paths) == 0 {
		if err != nil {
			a.note(err.Error())
		}
		return
	}
	if a.managedPath(paths[0]) {
		a.note(tr("请选择副本目录以外的位置"))
		return
	}
	next := sourceRecord(paths[0])
	next.Previous = r.Source
	next.Version, next.Name, next.Saved = r.Version, r.Name, r.Saved
	next.Storage = r.Storage
	if a.state.Records[id] != r || !a.replaceRecord(id, next) {
		a.note(tr("此位置已在文件架中"))
		return
	}
	a.save()
	notifyModel(a.edgeRevision)
	a.note(tr("已更新文件位置"))
}

func (a *application) drawEdge(kind string) {
	observeModel(&a.edgeRevision, func() { a.drawEdgeContent(kind) })
}

func (a *application) drawEdgeContent(kind string) {
	c := ui.Current()
	if a.edgeKind != kind {
		return
	}
	_, _ = a.appearance()
	palette := *c.Theme()
	palette.Background = s.Color{}
	c.SetTheme(&palette)
	if kind == "orb" {
		a.drawOrb()
		return
	}
	box := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Radius(18), s.Background(s.Palette.Accent.Alpha(.50)), s.Cursor(s.CursorPointer)).Label(tr("打开 dezirotransito 文件架"))
	over := ui.NewSignal(false)
	box.OnDataDragOver(func(_ transfer.Offer, active bool) {
		active = active && !a.dragging
		over.Set(active)
		a.setEdgeHover(active)
	}).OnDataDrop(shelfDrop, func(drop transfer.Drop) {
		if !a.dragging {
			a.receiveShelfDrop(drop.Data, a.receiveEdgeFiles)
		}
	}).OnHover(func(in bool) {
		if !over.Peek() {
			a.trackOrb(in)
		}
	}).OnPointerMove(func(_, _ float32) {
		if !a.orbExpanded && a.orbPointed {
			// Fresh motion after idle retraction.
			a.orbPointed = false
			a.trackOrb(true)
		}
	})
	fill := s.Palette.Accent.Alpha(.50)
	if a.orbExpanded {
		fill = s.Palette.Surface
		box.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	box.Style(s.Background(func() s.Color {
		if over.Get() {
			return s.Palette.Selection
		}
		return fill
	}))
	box.OnClick(func() { a.closeDetail(); a.show("") })
	box.Children(func() {
		if a.icon != nil && a.orbExpanded {
			ui.Image(a.icon).Style(s.Width(25), s.Height(25)).PassThrough(true)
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

func (a *application) receiveShelf(surface ui.Element) *ui.Signal[bool] {
	over := ui.NewSignal(false)
	setHover := func(active bool) {
		active = active && !a.dragging
		over.Set(active)
		if a.shelfHover != active {
			a.shelfHover = active
			if !active && a.passive != "" {
				a.armPassive()
			}
		}
	}
	a.shelfDropZone = &fileDropZone{element: surface, hover: setHover, receive: a.receiveFiles, importFiles: true}
	surface.OnDataDragOver(func(_ transfer.Offer, active bool) { setHover(active) }).OnDataDrop(shelfDrop, func(drop transfer.Drop) {
		if !a.dragging {
			a.receiveShelfDrop(drop.Data, a.receiveFiles)
		}
	})
	return over
}

func fileAction(kit uikit.Kit, icon, label string, disabled bool) ui.Element {
	return buttonIcon(kit, icon, label, false, disabled, 26)
}

func styleFileSelection(row ui.Element, selected func() bool) {
	c := ui.Current()
	active := c.WindowActive()
	row.AccessSelected(selected).Style(s.Dynamic(func() s.Attr {
		if !selected() {
			return s.Hover(s.Background(s.Palette.SurfaceHover))
		}
		palette := c.Theme()
		strength := float32(.12)
		if active.Get() {
			strength = .20
		}
		fill := palette.Resolve(palette.Surface).Alpha(1).Mix(palette.Resolve(palette.Accent), strength)
		return s.Background(fill)
	}))
}

func buttonIcon(kit uikit.Kit, icon, label string, active, disabled bool, size float32) ui.Element {
	alignment := s.Of(s.Padding(0), s.X(0), s.Y(0), s.Align(s.Center), s.Justify(s.Center))
	return kit.IconButton(ui.Current(), icon, label, active, disabled).
		Style(s.Width(size), s.Height(size), s.NoShrink(true), alignment,
			s.Hover(alignment), s.Pressed(alignment), s.FocusVisible(alignment))
}

// Reserve the stock icon button's face for an app-specific symbol.
func (a *application) glyphButton(kit uikit.Kit, icon *ui.SVG, label string, active, disabled bool, size float32) ui.Element {
	b := buttonIcon(kit, "", "", active, disabled, size).Label(label).Tooltip(label)
	ink := s.Palette.Text
	if active {
		ink = s.Palette.AccentText
		if kit.Mode == "dark" || a.state.Preferences.Material == "liquid-glass" {
			ink = s.Palette.Accent
		}
	}
	return b.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).PassThrough(true).Children(func() {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(ink)).PassThrough(true)
		})
	})
}
