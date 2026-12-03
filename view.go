package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
	presets "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
)

func (a *application) appearance(c *ui.Context) (uikit.Kit, ui.Color) {
	p := a.state.Preferences
	mode := p.Mode
	if mode == "system" {
		mode = "light"
		if mygo.Theme.IsDark() {
			mode = "dark"
		}
	}
	preset := presets.Select(p.Material, mode)
	kit := preset.Kit()
	kit.Apply(c)
	if p.Material == "liquid-glass" && c.Vibrancy() {
		if runtime.GOOS == "windows" {
			return kit, preset.SystemBackdropBackground(86)
		}
		return kit, preset.WindowBackground(85)
	}
	return kit, preset.WindowBackground(100)
}

func (a *application) draw(c *ui.Context) {
	kit, background := a.appearance(c)
	c.OnWindowShortcut(0, ui.KeyEscape, func() {
		if a.view != "" {
			a.view = ""
			a.window.Invalidate()
		} else {
			a.hide()
		}
	})
	ui.Column(c).Fill().Background(background).Padding(15).Gap(11).Children(func() {
		a.drawHeader(c, kit)
		switch a.view {
		case "settings":
			a.drawSettings(c, kit)
		case "transfer":
			a.drawTransfer(c, kit)
		default:
			a.drawShelf(c, kit)
		}
		status := a.status
		if a.saveIssue != "" {
			status = a.saveIssue
		}
		if status != "" || len(a.undo) > 0 {
			ui.Row(c).FillWidth().Height(28).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, status).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").FontSize(11).TextColor(c.Theme().TextMuted).Tooltip(status)
				if len(a.undo) > 0 {
					button(c, kit, "撤销", a.restore).Height(26)
				}
			})
		}
	})
}

func button(c *ui.Context, kit uikit.Kit, label string, fn func()) ui.Element {
	return kit.Button(c, uikit.ButtonOptions{Label: label}).OnClick(fn)
}

func (a *application) drawHeader(c *ui.Context, kit uikit.Kit) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Height(42).AlignItems(ui.Center).Gap(9).DragWindow().Children(func() {
			if a.icon != nil {
				ui.Image(c, a.icon).Size(33, 33).PassThrough()
			}
			ui.Column(c).MinWidth(0).Gap(2).PassThrough().Children(func() {
				title, subtitle := appName, fmt.Sprintf("文件架 · %d 项", len(a.state.Entries))
				if a.view == "settings" {
					title, subtitle = "设置", appName
				} else if a.view == "transfer" {
					title, subtitle = "增强复制", "Windows · 实验性"
				}
				ui.Text(c, title).FontSize(17).FontWeight(650).MaxLines(1).Ellipsis("…").PassThrough()
				ui.Text(c, subtitle).FontSize(11).TextColor(c.Theme().TextMuted).PassThrough()
			})
		})
		if a.view == "" {
			pinned := a.state.Preferences.Pinned
			kit.Button(c, uikit.ButtonOptions{Label: "固定", Selected: pinned}).MinWidth(0).Width(53).PaddingX(6).
				Tooltip("保持展开").OnClick(func() {
				a.state.Preferences.Pinned = !pinned
				a.save()
			})
			button(c, kit, "设置", a.openSettings).MinWidth(0).Width(53).PaddingX(6)
		} else {
			button(c, kit, "返回文件架", func() { a.view = "" })
		}
		button(c, kit, "收起", a.hide).MinWidth(0).Width(53).PaddingX(6).Tooltip("收起文件架 (Esc)")
	})
}

func (a *application) drawShelf(c *ui.Context, kit uikit.Kit) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyA, a.selectAll)
	c.OnWindowShortcut(ui.Cmd, ui.KeyV, a.clipboardPaste)
	c.OnWindowShortcut(ui.Cmd, ui.KeyC, func() { a.clipboardCopy(a.selectedKeys(), false) })
	c.OnWindowShortcut(ui.Cmd|ui.Shift, ui.KeyC, func() { a.clipboardCopy(a.selectedKeys(), true) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyZ, a.restore)
	c.OnWindowShortcut(0, ui.KeyDelete, func() { a.remove(a.selectedKeys()) })
	c.OnWindowShortcut(0, ui.KeyBackspace, func() { a.remove(a.selectedKeys()) })
	for _, modifiers := range []ui.Modifiers{0, ui.Shift} {
		c.OnWindowShortcut(modifiers, ui.KeyUp, func() { a.moveSelection(-1, modifiers) })
		c.OnWindowShortcut(modifiers, ui.KeyDown, func() { a.moveSelection(1, modifiers) })
	}
	c.OnWindowShortcut(0, ui.KeyEnter, func() {
		if a.row >= 0 && a.row < len(a.state.Entries) {
			path := a.state.Entries[a.row].Path
			if !a.metadata[pathKey(path)].missing {
				mygo.Shell.ShowItemInFolder(path)
			}
		}
	})

	surface := ui.Column(c).Key("files").Grow(1).MinHeight(0).FillWidth().Radius(12).
		Border(1, c.Theme().Border).Clip()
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
			a.add(paths)
		} else {
			a.note("拖入内容没有可暂存的本地文件")
		}
	}
	if over {
		surface.Background(c.Theme().Selection).BorderColor(c.Theme().Accent)
	} else {
		surface.Background(c.Theme().Surface.Alpha(.55))
	}
	surface.Children(func() {
		if len(a.state.Entries) == 0 {
			a.drawEmpty(c, over)
			return
		}
		if over {
			ui.Text(c, "松开以加入文件架").FillWidth().Padding(8).TextAlign(ui.Center).
				FontSize(12).FontWeight(650).TextColor(c.Theme().Accent)
		}
		ui.List(c.Key("shelf-entries"), &a.list, len(a.state.Entries)).
			FillWidth().Grow(1).MinHeight(0).Rows(func(row ui.ListRow) {
			a.drawFile(row.Context, row.Index)
		})
	})

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		button(c, kit, "添加文件", func() { a.addFromDialog(false) }).ContextMenu(func(m *ui.Menu) {
			if m.Item("添加文件夹").Chosen() {
				a.addFromDialog(true)
			}
			if m.Item("粘贴文件").Chosen() {
				a.clipboardPaste()
			}
		})
		if runtime.GOOS == "windows" {
			button(c, kit, "复制到…", func() {
				keys := a.selectedKeys()
				if len(keys) == 0 {
					keys = nil
				}
				a.prepareTransfer(a.paths(keys, true))
			})
		}
		ui.Box(c).Grow(1)
		count := len(a.state.Entries)
		if a.selected.Len() > 0 {
			ui.Text(c, fmt.Sprintf("已选 %d", a.selected.Len())).FontSize(11).TextColor(c.Theme().TextMuted)
		}
		all := kit.Button(c, uikit.ButtonOptions{Label: "拖出全部", Primary: true, Disabled: count == 0})
		all.Tooltip("按住并拖到另一应用")
		if count > 0 {
			a.dragSource(all, func() []string { return a.paths(nil, true) })
		}
		actions := kit.Button(c, uikit.ButtonOptions{Label: "•••"}).Label("文件架操作")
		actions.PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("添加文件夹").Chosen() {
				a.addFromDialog(true)
			}
			if m.Item("粘贴文件").Chosen() {
				a.clipboardPaste()
			}
			m.Separator()
			if m.Item("全选").Disabled(count == 0).Chosen() {
				a.selectAll()
			}
			if m.Item("复制选中文件").Disabled(a.selected.Len() == 0).Chosen() {
				a.clipboardCopy(a.selectedKeys(), false)
			}
			if m.Item("移除所选").Disabled(a.selected.Len() == 0).Chosen() {
				a.remove(a.selectedKeys())
			}
			if m.Item("清空文件架").Disabled(count == 0).Chosen() {
				a.remove(nil)
			}
		})
	})
}

func (a *application) drawEmpty(c *ui.Context, over bool) {
	ui.Column(c).Fill().Center().Gap(7).PassThrough().Children(func() {
		if a.icon != nil {
			ui.Image(c, a.icon).Size(62, 62).PassThrough()
		}
		title := "拖入文件或文件夹"
		if over {
			title = "松开以暂存"
		}
		ui.Text(c, title).FontSize(18).FontWeight(650).PassThrough()
		shortcut := "Ctrl+V"
		if runtime.GOOS == "darwin" {
			shortcut = "⌘V"
		}
		ui.Text(c, "也可按 "+shortcut+" 粘贴文件").FontSize(12).TextColor(c.Theme().TextMuted).PassThrough()
	})
}

func (a *application) drawFile(c *ui.Context, i int) {
	entry := a.state.Entries[i]
	key := pathKey(entry.Path)
	metadata := a.metadataFor(entry.Path)
	if a.state.Preferences.Batches && (i == 0 || a.state.Entries[i-1].Batch != entry.Batch) {
		batch := ui.Row(c).Key("batch").Height(23).FillWidth().PaddingX(9).AlignItems(ui.Center)
		batch.Tooltip("拖动此行可拖出整批")
		batch.Children(func() {
			ui.Text(c, fmt.Sprintf("批次 %d", entry.Batch)).FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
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
	row := ui.Row(c).Key("file").FillWidth().Height(51).Padding(5, 8).Gap(9).AlignItems(ui.Center).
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
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("打开所在位置").Disabled(metadata.missing).Chosen() {
			mygo.Shell.ShowItemInFolder(entry.Path)
		}
		if m.Item("复制路径").Chosen() {
			mygo.Clipboard.WriteText(entry.Path)
			a.note("已复制文件路径")
		}
		if m.Item("重新定位…").Disabled(!metadata.missing).Chosen() {
			a.relocate(entry, metadata.directory)
		}
		if metadata.missing && !metadata.directory && m.Item("重新定位文件夹…").Chosen() {
			a.relocate(entry, true)
		}
		if runtime.GOOS == "windows" && m.Item("复制到…").Disabled(metadata.missing).Chosen() {
			a.prepareTransfer(a.rowPaths(key))
		}
		m.Separator()
		if m.Item("移除此项").Chosen() {
			a.remove(map[string]bool{key: true})
		}
	})
	if !metadata.missing {
		a.dragSource(row, func() []string { return a.rowPaths(key) })
	}
	row.Children(func() {
		if metadata.thumbnail != nil {
			ui.Image(c, metadata.thumbnail).Size(33, 33).Radius(6).Clip().PassThrough()
		} else {
			ui.Column(c).Size(34, 34).Center().Radius(7).Background(c.Theme().Surface).PassThrough().Children(func() {
				label := strings.TrimPrefix(strings.ToUpper(filepath.Ext(entry.Path)), ".")
				if metadata.directory {
					label = "目录"
				} else if len(label) == 0 || len(label) > 4 {
					label = "文件"
				}
				ui.Text(c, label).FontSize(9).FontWeight(650).TextColor(c.Theme().TextMuted).PassThrough()
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).PassThrough().Children(func() {
			ui.Text(c, filepath.Base(entry.Path)).MaxLines(1).Ellipsis("…").FontSize(13).FontWeight(600).PassThrough()
			ui.Text(c, filepath.Dir(entry.Path)).MaxLines(1).Ellipsis("…").FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
		})
		if metadata.missing {
			ui.Text(c, "位置失效").FontSize(10).TextColor(c.Theme().Warning).PassThrough()
		}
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
	a.window.Invalidate()
}

func (a *application) moveSelection(direction int, mods ui.Modifiers) {
	if len(a.state.Entries) == 0 {
		return
	}
	i := max(0, min(a.row+direction, len(a.state.Entries)-1))
	a.selectRow(i, mods)
	a.list.ScrollTo(i, ui.Center)
}

func (a *application) selectRow(i int, mods ui.Modifiers) {
	if i < 0 || i >= len(a.state.Entries) {
		return
	}
	key := pathKey(a.state.Entries[i].Path)
	if mods&ui.Shift != 0 && a.anchor >= 0 && a.anchor < len(a.state.Entries) {
		if mods&ui.Cmd == 0 {
			a.selected.Clear()
		}
		for j := min(i, a.anchor); j <= max(i, a.anchor); j++ {
			a.selected.Add(pathKey(a.state.Entries[j].Path))
		}
	} else {
		a.anchor = i
		if mods&ui.Cmd == 0 {
			a.selected.Clear()
		}
		if a.selected.Has(key) {
			a.selected.Remove(key)
		} else {
			a.selected.Add(key)
		}
	}
	a.row = i
	a.window.Invalidate()
}

func (a *application) relocate(entry shelfEntry, directory bool) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.window, Title: "重新定位项目", Directory: directory,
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
				a.note("此位置已在文件架中")
				return
			}
			a.state.Entries[i].Path = paths[0]
			a.selected.Remove(oldKey)
			a.selected.Add(newKey)
			delete(a.metadata, oldKey)
			a.save()
			a.note("已更新文件位置")
			return
		}
	}
}

func (a *application) drawEdge(c *ui.Context) {
	_, background := a.appearance(c)
	box := ui.Column(c).Fill().Center().Background(background).Radius(8).
		Border(1, c.Theme().Border).Label("打开 dezirotransito 文件架").Cursor(ui.CursorPointer)
	options := fileDrop
	if a.dragging {
		options.Formats = nil
	}
	_, over := ui.DataDragOver(box, options)
	if over != a.edgeHover {
		a.edgeHover = over
		if over {
			time.AfterFunc(0, func() {
				mygo.RunOnMain(func() {
					if a.edgeHover && a.edge.IsVisible() && !a.window.IsVisible() {
						a.view = ""
						a.show("edge")
					}
				})
			})
		} else if a.passive == "edge" {
			a.armPassive()
		}
	}
	if drop, ok := ui.DropData(box, options); ok && !a.dragging {
		if paths, err := drop.Data.Files(); err == nil {
			if !a.window.IsVisible() {
				a.show("edge")
			}
			a.add(paths)
		}
	}
	if over {
		box.Background(c.Theme().Selection).BorderColor(c.Theme().Accent)
	}
	box.OnClick(func() { a.view = ""; a.show("") })
	box.Children(func() {
		if a.icon != nil {
			ui.Image(c, a.icon).Size(18, 18).PassThrough()
		}
	})
}
