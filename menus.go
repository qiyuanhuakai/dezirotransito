package main

import (
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

const (
	trayMenuWidth  = 192
	trayMenuHeight = 122
)

func (a *application) trayActions() []uikit.MenuAction {
	return []uikit.MenuAction{
		{Label: tr("打开文件架"), Run: func() { a.closeDetail(); a.show("") }},
		{Label: tr("设置"), Run: func() { a.openSettings(); a.show("") }},
		{Label: tr("退出"), Run: mygo.App.Quit},
	}
}

func (a *application) showTrayMenu() {
	if a.tray == nil {
		return
	}
	showMenuFlyout(&a.trayWindow, mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementBottomEnd, Gap: 4,
		Width: trayMenuWidth, Height: trayMenuHeight,
	}, a.drawTrayMenu, a.trayActions, nil)
}

func showMenuFlyout(slot **mygo.Window, options mygo.FlyoutOptions,
	draw func(*ui.Signal[bool], func() []uikit.MenuAction), actions func() []uikit.MenuAction, onClose func(),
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
		draw(open, func() []uikit.MenuAction {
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
	window = mygo.NewFlyout(options)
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

func (a *application) drawTrayMenu(open *ui.Signal[bool], actions func() []uikit.MenuAction) {
	c := ui.Current()
	viewport := c.Size().Peek()
	width, height := viewport.Width, viewport.Height
	anchor := ui.Point{X: width, Y: height}
	if a.tray != nil && a.trayWindow != nil {
		icon := a.tray.Bounds()
		if icon.Width > 0 && icon.Height > 0 {
			window := a.trayWindow.Bounds()
			// Project the icon into the flyout so the visible menu follows
			// the icon even when the native window flips above the taskbar.
			anchor.X = float32(icon.X + icon.Width/2 - window.X)
			anchor.Y = float32(icon.Y + icon.Height/2 - window.Y)
		}
	}
	a.drawFloatingMenu(open, actions, anchor)
}

func (a *application) drawFloatingMenu(open *ui.Signal[bool], actions func() []uikit.MenuAction, at ui.Point) {
	c := ui.Current()
	a.appearance()
	transparentFlyout(func() {
		menuAnchor(c, open, actions()).Style(
			s.Left(func() float32 { return max(0, min(at.X, c.Size().Get().Width-1)) }),
			s.Top(func() float32 { return max(0, min(at.Y, c.Size().Get().Height-1)) }))
	})
}

func menuAnchor(c *ui.Context, open *ui.Signal[bool], items []uikit.MenuAction) ui.Element {
	choices := make([]controls.MenuChoice, len(items))
	for i, item := range items {
		choices[i] = controls.MenuChoice{ID: strconv.Itoa(i), Label: item.Label, Disabled: item.Disabled}
	}
	return (controls.Kit{}).WithOpaqueOverlays().Menu(c, open, "", choices, func(id string) {
		i, err := strconv.Atoi(id)
		if err == nil && i >= 0 && i < len(items) && items[i].Run != nil {
			items[i].Run()
		}
	}).PassThrough(true).Style(s.Position(s.Absolute), s.Opacity(0), s.Padding(0), s.BorderWidth(0),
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

func attachMenu(kit uikit.Kit, target ui.Element, actions func() []uikit.MenuAction) {
	kit.AttachContextMenu(ui.Current(), target, ui.NewSignal(false), actions)
}

func attachDropdown(target ui.Element, actions func() []uikit.MenuAction) {
	open := ui.NewSignal(false)
	target.Role(ui.RoleMenuButton).Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) })
	target.Children(func() {
		ui.Show(open.Get, func() {
			menuAnchor(ui.Current(), open, actions()).Style(s.Left(0), s.Bottom(0))
		})
	})
}

func (a *application) layoutMenu() []uikit.MenuAction {
	items := make([]uikit.MenuAction, 0, len(layouts))
	for _, mode := range layouts {
		label := tr(mode.label)
		current := a.state.Preferences.Layout
		if current == mode.id || current == "" && mode.id == "list" {
			label += " ✓"
		}
		items = append(items, uikit.MenuAction{Label: label, Run: func() {
			a.state.Preferences.Layout = mode.id
			a.save()
		}})
	}
	return items
}

func (a *application) shelfActionsMenu() []uikit.MenuAction {
	empty := len(a.state.Entries) == 0
	items := []uikit.MenuAction{
		{Label: tr("添加文件"), Run: func() { a.addFromDialog(false) }},
		{Label: tr("添加文件夹"), Run: func() { a.addFromDialog(true) }},
		{Label: tr("粘贴文件"), Run: a.clipboardPaste},
		{Label: tr("标签管理"), Run: func() { a.openTagManager(nil) }},
	}
	if runtime.GOOS == "windows" {
		items = append(items, uikit.MenuAction{Label: tr("复制或移动到文件夹"), Run: a.openShelfTransfer})
	}
	items = append(items,
		uikit.MenuAction{Label: tr("全选"), Disabled: empty, Run: a.selectAll},
		uikit.MenuAction{Label: tr("撤销"), Disabled: len(a.undo) == 0, Run: a.restore},
	)
	items = append(items, a.selectionMenu(a.selectedKeys(), true)...)
	return append(items,
		uikit.MenuAction{Label: tr("移除所选"), Disabled: a.shelfSelection().Len() == 0, Run: func() { a.remove(a.selectedKeys()) }},
		uikit.MenuAction{Label: tr("清空文件架"), Disabled: empty, Run: func() { a.remove(nil) }},
	)
}

func (a *application) fileMenu(entry shelfEntry, metadata fileMetadata) []uikit.MenuAction {
	key := pathKey(entry.Path)
	items := []uikit.MenuAction{
		{Label: tr("预览"), Disabled: metadata.missing, Run: func() { a.previewFile(entry.Path) }},
		{Label: tr("用默认应用打开"), Disabled: metadata.missing, Run: func() { a.openFile(entry.Path) }},
		{Label: tr("打开所在位置"), Disabled: metadata.missing, Run: func() { mygo.Shell.ShowItemInFolder(entry.Path) }},
	}
	keys := map[string]bool{key: true}
	if a.shelfSelection().Has(key) {
		keys = a.selectedKeys()
	}
	items = append(items, a.selectionMenu(keys, false)...)
	items = append(items, uikit.MenuAction{Label: tr("重新定位…"), Disabled: !metadata.missing, Run: func() { a.relocate(entry, metadata.directory) }})
	if metadata.missing && !metadata.directory {
		items = append(items, uikit.MenuAction{Label: tr("重新定位文件夹…"), Run: func() { a.relocate(entry, true) }})
	}
	if runtime.GOOS == "windows" {
		items = append(items, uikit.MenuAction{Label: tr("复制或移动到…"), Disabled: metadata.missing, Run: func() { a.prepareTransfer(a.rowPaths(key)) }})
	}
	items = append(items, uikit.MenuAction{Label: tr("移除此项"), Run: func() { a.remove(map[string]bool{key: true}) }})
	return append(items, a.batchAction(entry.Batch))
}

func (a *application) batchAction(batch uint64) uikit.MenuAction {
	return uikit.MenuAction{Label: tr("删除整个批次"), Run: func() { a.removeBatch(batch) }}
}

func (a *application) selectionMenu(keys map[string]bool, toolbar bool) []uikit.MenuAction {
	empty := len(keys) == 0
	items := []uikit.MenuAction{
		{Label: tr("给所选文件打标签…"), Disabled: empty, Run: func() { a.openTagManager(a.paths(keys, false)) }},
	}
	if toolbar {
		items = append(items, uikit.MenuAction{Label: tr("复制选中文件"), Disabled: empty, Run: func() { a.clipboardCopy(keys, false) }})
	}
	label := tr("复制路径")
	if toolbar || len(keys) > 1 {
		label = tr("复制所选文件路径")
	}
	return append(items,
		uikit.MenuAction{Label: label, Disabled: empty, Run: func() { a.clipboardCopy(keys, true) }},
		uikit.MenuAction{Label: tr("将选中文件压缩为 ZIP…"), Disabled: empty || a.archiveCancel != nil, Run: func() { a.compressSelected(keys, false) }},
		uikit.MenuAction{Label: tr("压缩为 ZIP 并暂存到文件架"), Disabled: empty || a.archiveCancel != nil, Run: func() { a.compressSelected(keys, true) }},
	)
}
