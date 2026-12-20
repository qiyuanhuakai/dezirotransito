package main

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

var updateCopyIcon = fileGlyph("M20 4v6h-6 M4 20v-6h6 M20 10a8 8 0 0 0-14-3 M4 14a8 8 0 0 0 14 3")

func (a *application) hasProtectedSource() bool {
	return slices.ContainsFunc(a.transferPaths, a.moveProtected)
}

// An import may name the original even though we already keep a copy.
// Reuse only an unambiguous match to that original object.
func (a *application) pathsWithSavedCopies(paths []string) []string {
	bySource := make(map[string]fileRecord)
	for _, r := range a.state.Records {
		if r.Version == "" {
			continue
		}
		key := pathKey(r.Source)
		if _, ok := bySource[key]; ok {
			bySource[key] = fileRecord{}
			continue
		}
		bySource[key] = r
	}
	if len(bySource) == 0 {
		return paths
	}
	result := slices.Clone(paths)
	for i, path := range paths {
		key := pathKey(path)
		r := bySource[key]
		if a.state.byPath[key] == "" && r.Version != "" && r.Identity.Index != 0 && r.Identity == identifyPath(path) {
			result[i] = r.path(a.statePath)
		}
	}
	return result
}

func (a *application) newAutoCopies(name string, paths []string) []string {
	i := a.state.tagIndex(name)
	if i < 0 || !a.state.Tags[i].KeepCopies {
		return nil
	}
	return mergeTagPaths(a.state.Tags[i].Paths, paths)[len(a.state.Tags[i].Paths):]
}

func (a *application) batchActions(batch uint64) []controls.ContextAction {
	var paths []string
	for _, e := range a.state.Entries {
		if e.Batch == batch {
			paths = append(paths, e.Path)
		}
	}
	return append(a.keepActions(paths), a.batchAction(batch))
}

func (a *application) keepActions(paths []string) []controls.ContextAction {
	var refs, saved []string
	for _, path := range paths {
		id := a.state.byPath[pathKey(path)]
		if id == "" || a.keeping[id] {
			continue
		}
		if a.state.Records[id].Version != "" {
			saved = append(saved, path)
		} else {
			refs = append(refs, path)
		}
	}
	var items []controls.ContextAction
	if len(refs) > 0 {
		items = append(items, controls.ContextAction{Label: tr("保留副本"), Run: func() { a.keepCopies(refs, false) }})
	}
	if len(saved) > 0 {
		items = append(items, controls.ContextAction{Label: tr("更新副本"), Disabled: a.cancel != nil || a.archiveCancel != nil, Run: func() { a.keepCopies(saved, true) }})
		if len(paths) == 1 {
			id := a.state.byPath[pathKey(saved[0])]
			items = append(items, controls.ContextAction{Label: tr("打开原件"), Run: func() { a.openOriginal(id) }})
		}
		items = append(items, controls.ContextAction{Label: tr("管理副本…"), Run: func() { a.openDetail("copies") }})
	}
	return items
}

func (a *application) relocationActions(entry shelfEntry, m fileMetadata) []controls.ContextAction {
	id := a.state.byPath[pathKey(entry.Path)]
	label := tr("重新定位…")
	saved := a.state.Records[id].Version != ""
	if saved {
		label = tr("重新定位原件…")
	}
	items := []controls.ContextAction{{Label: label, Disabled: a.keeping[id] || !saved && !m.missing, Run: func() { a.relocate(entry, m.directory) }}}
	if m.missing && !m.directory {
		items = append(items, controls.ContextAction{Label: tr("重新定位文件夹…"), Disabled: a.keeping[id], Run: func() { a.relocate(entry, true) }})
	}
	return items
}

func (a *application) openOriginal(id string) {
	r := a.state.Records[id]
	path := r.resolve()
	if path == "" {
		a.note(tr("原件不可用，请重新定位"))
		return
	}
	if path != r.Source {
		r.Previous, r.Source = r.Source, path
		r.Bookmark = sourceBookmark(path)
		a.replaceRecord(id, r)
		a.save()
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.note(tr("无法打开文件：") + err.Error())
	}
}

func (a *application) importCopies(directory bool) {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{Parent: a.window, Title: tr("保留副本"), Multiple: true, Directory: directory})
	if err != nil {
		a.note(err.Error())
		return
	}
	if len(paths) > 0 {
		a.add(paths)
		a.keepCopies(paths, false)
	}
}

func (a *application) drawCopies(kit desktopKit) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		glyphButton(kit, addTagFileIcon, tr("保留文件…"), false, false, headerButtonSize).OnClick(func() { a.importCopies(false) })
		glyphButton(kit, addTagFolderIcon, tr("保留文件夹…"), false, false, headerButtonSize).OnClick(func() { a.importCopies(true) })
		ui.Text(tr("打开和拖出均使用副本。更新时重新读取原件。")).Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	var ids []string
	for id, r := range a.state.Records {
		if r.Version != "" {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(x, y string) int {
		a, b := a.state.Records[x], a.state.Records[y]
		return cmp.Or(cmp.Compare(b.Saved, a.Saved), cmp.Compare(a.Name, b.Name), cmp.Compare(x, y))
	})
	if len(ids) == 0 {
		ui.Text(tr("暂无已保留的副本")).Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		for _, id := range ids {
			a.drawCopy(kit, id)
		}
	})
	if id := a.discardCopy; id != "" {
		open := ui.NewSignal(true)
		whenChanged(open, func(visible bool) {
			if !visible && a.discardCopy == id {
				a.discardCopy = ""
				a.invalidateShelf()
			}
		})
		kit.Dialogs().Confirmation(ui.Current(), open, patterns.ConfirmationOptions{
			DialogViewOptions: patterns.DialogViewOptions{Title: tr("删除副本"), CloseLabel: tr("取消")},
			Message:           fmt.Sprintf(tr("将「%s」的副本移入回收站？文件架和标签将重新关联原件。"), a.state.Records[id].Name),
			CancelLabel:       tr("取消"), ConfirmLabel: tr("移入回收站"),
			Confirm: func() { a.discardVersion(id) },
		})
	}
}

func (a *application) drawCopy(kit desktopKit, id string) {
	r := a.state.Records[id]
	path := r.path(a.statePath)
	paths := []string{path}
	meta := a.metadataFor(path)
	status := a.recordStatus(path)
	if meta.missing {
		status = tr("位置失效 · ") + status
	}
	busy := a.keeping[id] || a.cancel != nil || a.archiveCancel != nil || a.dragging
	card := kit.Cards().ItemCard(ui.Current(), patterns.ContentCardOptions{
		Summary: r.Name, ReadOnly: true, FlushHorizontal: true,
		Media: func(float32) {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				content := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(7), s.Cursor(s.CursorPointer)).Tooltip(a.recordTip(path))
				content.Children(func() {
					fileIcon(shelfEntry{Path: path}, meta, 30)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).PassThrough(true).Children(func() {
						ui.Text(r.Name).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(600)).PassThrough(true)
						color := s.Palette.TextMuted
						if meta.missing {
							color = s.Palette.Warning
						}
						ui.Text(status).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(10), s.TextColor(color)).PassThrough(true)
					})
				})
				if !meta.missing {
					content.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerRelease && ev.Button == 0 && ev.Clicks == 2 {
							a.openFile(path)
						}
					})
				}
				ui.Row().Style(s.NoShrink(true), s.Gap(4)).Children(func() {
					fileAction(kit, "open", tr("打开副本"), meta.missing).OnClick(func() { a.openFile(path) })
					glyphButton(kit, inboxIcon, tr("加入文件架"), false, meta.missing, 26).OnClick(func() { a.add(paths) })
					glyphButton(kit, updateCopyIcon, tr("更新副本"), false, busy, 26).OnClick(func() { a.keepCopies(paths, true) })
					fileAction(kit, "clear", tr("删除副本"), busy).OnClick(func() { a.discardCopy = id; a.invalidateShelf() })
				})
			})
			ui.Text(tr("原件")+" · "+r.Source).Style(s.Width(s.Fill), s.Margin(4, 0, 0, 0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Tooltip(r.Source)
		},
	}).Key(id).Style(s.Width(s.Fill), s.Padding(9, 10), s.Margin(0, 0, 6, 0))
	if !meta.missing {
		a.dragFiles(card, func() []string { return paths }, false)
	}
	attachMenu(kit, card, func() []controls.ContextAction {
		items := []controls.ContextAction{{Label: tr("打开原件"), Run: func() { a.openOriginal(id) }}}
		items = append(items, a.relocationActions(shelfEntry{Path: path}, meta)...)
		return append(items, controls.ContextAction{Label: tr("打开所在位置"), Disabled: meta.missing, Run: func() { a.revealFile(path) }})
	})
}
