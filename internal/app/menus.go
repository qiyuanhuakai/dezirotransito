package app

import (
	"math"
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

const (
	trayMenuWidth      = 192
	trayMenuHeight     = 122
	shelfMenuWidth     = 280
	shelfMenuMargin    = 4
	shelfMenuMaxHeight = 252
	menuRowHeight      = 30
)

func (a *application) trayActions() []controls.ContextAction {
	return []controls.ContextAction{
		{Label: tr("打开文件架"), Run: func() { a.closeDetail(); a.show("") }},
		{Label: tr("设置"), Run: func() { a.openSettings(); a.show("") }},
		{Label: tr("退出"), Run: mygo.App.Quit},
	}
}

func (a *application) showTrayMenu() {
	if a.tray == nil {
		return
	}
	height := trayMenuHeight
	if a.lowMemoryRenderer {
		height = shelfMenuHeight(len(a.trayActions()))
	}
	a.showMenuFlyout(&a.trayWindow, mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementBottomStart, Gap: 4,
		Width: trayMenuWidth, Height: height,
	}, a.drawTrayMenu, a.trayActions, nil)
}

func (a *application) showMenuFlyout(slot **mygo.Window, options mygo.FlyoutOptions,
	draw func(*ui.Signal[bool], func() []controls.ContextAction), actions func() []controls.ContextAction, onClose func(),
) {
	if *slot != nil {
		(*slot).Destroy()
		return
	}
	open, closing := ui.NewSignal(true), false
	var window *mygo.Window
	closeWith := func(action func()) {
		if closing {
			return
		}
		closing = true
		// The popup may still be building its last frame.
		time.AfterFunc(0, func() {
			mygo.RunOnMain(func() {
				if *slot == window {
					window.Destroy()
				}
				if action != nil {
					action()
				}
			})
		})
	}
	options.Hidden = true
	options.Focusable = true
	options.Content = ui.View(func() {
		draw(open, func() []controls.ContextAction {
			items := actions()
			for i := range items {
				run := items[i].Run
				items[i].Run = func() { closeWith(run) }
			}
			return items
		})
		ui.Watch(open.Get, func(visible, _ bool) {
			if !visible {
				closeWith(nil)
			}
		})
	})
	window = a.newPopup(options)
	if a.lowMemoryRenderer {
		window.OnBlur(func() { closeWith(nil) })
	}
	*slot = window
	window.OnClosed(func() {
		if *slot == window {
			*slot = nil
			if onClose != nil {
				onClose()
			}
		}
	})
	window.Show()
}

func (a *application) drawTrayMenu(open *ui.Signal[bool], actions func() []controls.ContextAction) {
	if a.lowMemoryRenderer {
		a.drawShelfMenu(open, actions)
		return
	}
	c := ui.Current()
	anchor := ui.Point{Y: c.Size().Peek().Height}
	if a.tray != nil && a.trayWindow != nil {
		icon := a.tray.Bounds()
		if icon.Width > 0 && icon.Height > 0 {
			window := a.trayWindow.Bounds()
			// Use the icon's left edge even if work-area constraints slid
			// the native flyout sideways or flipped it above the taskbar.
			anchor.X = float32(icon.X - window.X)
			anchor.Y = float32(icon.Y + icon.Height/2 - window.Y)
		}
	}
	a.drawFloatingMenu(open, actions, anchor)
}

func (a *application) drawFloatingMenu(open *ui.Signal[bool], actions func() []controls.ContextAction, at ui.Point) {
	c := ui.Current()
	a.appearance()
	transparentFlyout(func() {
		a.menuAnchor(c, open, actions()).Style(
			s.Left(func() float32 { return max(0, min(at.X, c.Size().Get().Width-1)) }),
			s.Top(func() float32 { return max(0, min(at.Y, c.Size().Get().Height-1)) }))
	})
}

func (a *application) menuAnchor(c *ui.Context, open *ui.Signal[bool], items []controls.ContextAction) ui.Element {
	choices := make([]controls.MenuChoice, len(items))
	for i, item := range items {
		choices[i] = controls.MenuChoice{ID: strconv.Itoa(i), Label: item.Label, Disabled: item.Disabled}
	}
	trigger := a.themeControls().WithOpaqueOverlays().Menu(c, open, "", choices, func(id string) {
		i, err := strconv.Atoi(id)
		if err == nil && i >= 0 && i < len(items) && items[i].Run != nil {
			items[i].Run()
		}
	})
	return hiddenMenuAnchor(trigger)
}

func hiddenMenuAnchor(trigger ui.Element) ui.Element {
	return trigger.PassThrough(true).Style(s.Position(s.Absolute), s.Opacity(0), s.Padding(0), s.BorderWidth(0),
		s.Width(1), s.Height(1), s.MinWidth(0), s.MinHeight(0))
}

func transparentFlyout(content func()) {
	c := ui.Current()
	palette := *ui.Untrack(c.Theme)
	clear := palette
	clear.Background = s.Transparent
	c.SetTheme(&clear)
	ui.Themed(ui.NewSignal(&palette)).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Transparent)).Children(content)
}

func attachMenu(kit desktopKit, target ui.Element, actions func() []controls.ContextAction) {
	kit.styles.AttachContextMenu(ui.Current(), target, ui.NewSignal(false), actions)
}

func attachDropdown(target ui.Element, draw func(*ui.Signal[bool]) ui.Element) {
	open := ui.NewSignal(false)
	target.Role(ui.RoleMenuButton).Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) })
	target.Children(func() {
		ui.Show(open.Get, func() {
			draw(open).Style(s.Left(0), s.Bottom(0))
		})
	})
}

func (a *application) drawLayoutMenu(open *ui.Signal[bool]) ui.Element {
	size := ui.Current().Size()
	menu := ui.MenuBase(open)
	current := a.state.Preferences.Layout
	if current == "" {
		current = "list"
	}
	selected := ui.NewSignal(current)
	menu.Popup(func(panel ui.Element) {
		theme := a.themeControls()
		theme.styleScrollableMenu(panel, func() float32 { return min(176, size.Get().Width-2*shelfMenuMargin) })
		for _, mode := range layouts {
			label := tr(mode.label)
			row := menu.RadioItem(selected, mode.id).Label(label).OnClick(func() {
				a.state.Preferences.Layout = mode.id
				a.save()
			})
			theme.styleMenuRow(row)
			row.Children(func() {
				ui.Icon(mode.glyph).Style(s.Width(17), s.Height(17), s.NoShrink(true)).PassThrough(true)
				ui.Text(label).Style(s.Grow(1), s.MinWidth(0)).PassThrough(true)
				if mode.id == current {
					ui.Text("✓").Style(s.NoShrink(true), s.TextColor(s.Palette.Accent)).PassThrough(true)
				}
			})
		}
	}, ui.Placement{EdgeMargin: shelfMenuMargin, Offset: 4})
	return hiddenMenuAnchor(menu.Trigger)
}

func (t themedControls) styleScrollableMenu(panel ui.Element, width func() float32) {
	c := ui.Current()
	palette := t.Theme(c)
	fill, border := palette.Background, palette.Border
	if !c.Preferences().HighContrast {
		fill = s.Hex(t.menu.Tokens.PopupFallback)
		if color, ok := t.PaletteColor(t.menu.Recipes.Menu.Default.Border); ok {
			border = s.RGBA(color[0], color[1], color[2], float32(color[3])/255)
		}
	}
	radius := t.menu.Recipes.Menu.Default.Radius
	if radius == 0 {
		radius = palette.Radius
	}
	panel.Style(s.Width(func() float32 { return max(1, width()) }), s.Overflow(s.Scroll), s.Padding(4), s.Radius(radius),
		s.Background(fill), s.TextColor(palette.Text), s.Font(palette.Font), s.FontSize(palette.FontSize),
		s.BorderWidth(t.menu.Tokens.BorderWidth), s.BorderColor(border)).
		ScrollbarAxes(false, true).KeepScrollbars(true)
}

func (t themedControls) styleMenuRow(row ui.Element) {
	c := ui.Current()
	palette := t.Theme(c)
	active := s.Background(palette.Selection)
	if c.Preferences().HighContrast {
		active = s.Of(active, s.TextColor(palette.AccentText))
	}
	row.Style(s.Width(s.Fill), s.MinHeight(menuRowHeight), s.Align(s.Center), s.Gap(8), s.Padding(4, 10),
		s.Radius(t.menu.Recipes.MenuItem.Default.Radius), s.Cursor(s.CursorPointer),
		s.Hover(active), s.Focused(active), s.Disabled(s.Cursor(s.CursorDefault), s.TextColor(palette.TextMuted)))
}

func (a *application) menuWithActions(open *ui.Signal[bool], actions func() []controls.ContextAction, fillFlyout bool) ui.Element {
	size := ui.Current().Size()
	menu := ui.MenuBase(open)
	menu.Popup(func(panel ui.Element) {
		items := actions()
		theme := a.themeControls()
		theme.styleScrollableMenu(panel, func() float32 { return min(shelfMenuWidth-2*shelfMenuMargin, size.Get().Width-2*shelfMenuMargin) })
		if fillFlyout {
			panel.Style(s.Height(func() float32 {
				return max(1, min(size.Get().Height, float32(shelfMenuHeight(len(items))))-2*shelfMenuMargin)
			}))
		}
		for _, item := range items {
			row := menu.Item().Label(item.Label).Disabled(item.Disabled).OnClick(item.Run)
			theme.styleMenuRow(row)
			row.Children(func() {
				ui.Text(item.Label).Style(s.Grow(1), s.MinWidth(0), s.Wrap(true)).PassThrough(true)
			})
		}
	}, ui.Placement{EdgeMargin: shelfMenuMargin})
	return hiddenMenuAnchor(menu.Trigger)
}

func (a *application) attachShelfActions(target ui.Element) {
	if a.window == nil {
		attachDropdown(target, func(open *ui.Signal[bool]) ui.Element { return a.menuWithActions(open, a.toolbarActions, false) })
		return
	}
	c, parent := ui.Current(), a.window
	expanded := ui.NewSignal(false)
	target.Tooltip(func() string {
		if expanded.Get() {
			return ""
		}
		return tr("文件架操作")
	})
	target.Role(ui.RoleMenuButton).Expanded(expanded.Get).OnClick(func() {
		box := target.Bounds()
		anchor := mygo.Rectangle{
			X: int(math.Round(float64(box.X))), Y: int(math.Round(float64(box.Y))),
			Width: int(math.Round(float64(box.W))), Height: int(math.Round(float64(box.H))),
		}
		c.Post(func() {
			if a.window == parent && a.shelfVisible() && a.view == "" && !a.miniMode {
				previous := a.shelfMenuWindow
				a.showShelfMenu(anchor, mygo.PlacementTopEnd, a.toolbarActions)
				if menu := a.shelfMenuWindow; menu != nil && menu != previous {
					expanded.Set(true)
					menu.OnClosed(func() { expanded.Set(false) })
				}
			}
		})
	})
}

func (a *application) toolbarActions() []controls.ContextAction {
	return append([]controls.ContextAction{{Label: tr("迷你文件架"), Run: a.shrinkShelf}}, a.shelfActionsMenu()...)
}

func (a *application) showShelfMenu(anchor mygo.Rectangle, placement mygo.Placement, actions func() []controls.ContextAction) {
	a.closeMiniTooltip()
	a.showMenuFlyout(&a.shelfMenuWindow, mygo.FlyoutOptions{
		Parent: a.window, Anchor: anchor, Placement: placement, Gap: 3,
		Width: shelfMenuWidth, Height: shelfMenuHeight(len(actions())),
	}, a.drawShelfMenu, actions, func() {
		if !a.closingApp && a.shelfVisible() {
			a.armBlur()
		}
	})
}

func shelfMenuHeight(rows int) int {
	return min(shelfMenuMaxHeight, menuRowHeight*rows+4*shelfMenuMargin+2)
}

func (a *application) drawShelfMenu(open *ui.Signal[bool], actions func() []controls.ContextAction) {
	_, background := a.appearance()
	content := func() {
		a.menuWithActions(open, actions, true).Style(s.Left(0), s.Top(0))
	}
	if a.lowMemoryRenderer {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background)).Children(content)
		return
	}
	transparentFlyout(content)
}

func (a *application) shelfActionsMenu() []controls.ContextAction {
	empty := len(a.state.Entries) == 0
	items := []controls.ContextAction{
		{Label: tr("添加文件"), Run: func() { a.addFromDialog(false) }},
		{Label: tr("添加文件夹"), Run: func() { a.addFromDialog(true) }},
		{Label: tr("粘贴文件"), Run: a.clipboardPaste},
		{Label: tr("标签管理"), Run: func() { a.openTagManager(nil) }},
		{Label: tr("已保留的副本"), Run: func() { a.openDetail("copies") }},
	}
	if runtime.GOOS == "windows" {
		items = append(items, controls.ContextAction{Label: tr("复制或移动到文件夹"), Run: a.openShelfTransfer})
	}
	items = append(items,
		controls.ContextAction{Label: tr("全选"), Disabled: empty, Run: a.selectAll},
		controls.ContextAction{Label: tr("撤销"), Disabled: len(a.undo) == 0, Run: a.restore},
	)
	items = append(items, a.selectionMenu(a.selectedKeys(), true)...)
	return append(items,
		controls.ContextAction{Label: tr("移除所选"), Disabled: a.shelfSelection().Len() == 0, Run: func() { a.remove(a.selectedKeys()) }},
		controls.ContextAction{Label: tr("清空文件架"), Disabled: empty, Run: func() { a.remove(nil) }},
	)
}

func (a *application) fileMenu(entry shelfEntry, metadata fileMetadata) []controls.ContextAction {
	key := pathKey(entry.Path)
	items := []controls.ContextAction{
		{Label: tr("预览"), Disabled: metadata.missing, Run: func() { a.previewFile(entry.Path) }},
		{Label: tr("用默认应用打开"), Disabled: metadata.missing, Run: func() { a.openFile(entry.Path) }},
		{Label: tr("打开所在位置"), Disabled: metadata.missing, Run: func() { a.revealFile(entry.Path) }},
	}
	keys := map[string]bool{key: true}
	if a.shelfSelection().Has(key) {
		keys = a.selectedKeys()
	}
	items = append(items, a.selectionMenu(keys, false)...)
	items = append(items, a.relocationActions(entry, metadata)...)
	if runtime.GOOS == "windows" {
		items = append(items, controls.ContextAction{Label: tr("复制或移动到…"), Disabled: metadata.missing, Run: func() { a.prepareTransfer(a.rowPaths(key)) }})
	}
	items = append(items, controls.ContextAction{Label: tr("移除此项"), Run: func() { a.remove(map[string]bool{key: true}) }})
	return append(items, a.batchAction(entry.Batch))
}

func (a *application) batchAction(batch uint64) controls.ContextAction {
	return controls.ContextAction{Label: tr("删除整个批次"), Run: func() { a.removeBatch(batch) }}
}

func (a *application) selectionMenu(keys map[string]bool, toolbar bool) []controls.ContextAction {
	empty := len(keys) == 0
	items := []controls.ContextAction{
		{Label: tr("给所选文件打标签…"), Disabled: empty, Run: func() { a.openTagManager(a.paths(keys, false)) }},
	}
	items = append(items, a.keepActions(a.paths(keys, false))...)
	if toolbar {
		items = append(items, controls.ContextAction{Label: tr("复制选中文件"), Disabled: empty, Run: func() { a.clipboardCopy(keys, false) }})
	}
	label := tr("复制路径")
	if toolbar || len(keys) > 1 {
		label = tr("复制所选文件路径")
	}
	return append(items,
		controls.ContextAction{Label: label, Disabled: empty, Run: func() { a.clipboardCopy(keys, true) }},
		controls.ContextAction{Label: tr("将选中文件压缩为 ZIP…"), Disabled: empty || a.archiveCancel != nil, Run: func() { a.compressSelected(keys, false) }},
		controls.ContextAction{Label: tr("压缩为 ZIP 并暂存到文件架"), Disabled: empty || a.archiveCancel != nil, Run: func() { a.compressSelected(keys, true) }},
	)
}
