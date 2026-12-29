package main

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

var addTagFolderIcon = fileGlyph("M3 6 H9 L11 8 H20 V20 H3 Z M9 14 H14 M11.5 11.5 V16.5")
var addTagFileIcon = fileGlyph("M5 3 H13 L19 9 V21 H5 Z M13 3 V9 H19 M9 14 H15 M12 11 V17")

const tagButtonSize = 32

type tagRemoval struct {
	name string
	keys map[string]bool
}

func (a *application) openTagManager(paths []string) {
	a.tagPending = paths
	name := ""
	if len(a.state.Tags) > 0 {
		name = a.state.Tags[0].Name
	}
	a.selectTag(name)
	a.openDetail("tags")
}

func (a *application) selectTag(name string) {
	a.tagActive, a.tagNameDraft = name, name
	a.tagSelection().Clear()
	a.tagRow, a.tagAnchor = -1, -1
	a.invalidateShelf()
}

func (a *application) commitTag() {
	creating := a.state.tagIndex(a.tagActive) < 0
	added := a.newAutoCopies(a.tagActive, a.tagPending)
	if err := a.state.saveTag(a.tagActive, a.tagNameDraft, a.tagPending); err != nil {
		a.note(err.Error())
		return
	}
	index := a.state.tagIndex(a.tagNameDraft)
	if creating && a.state.Preferences.KeepOnNewTag {
		a.state.Tags[index].KeepCopies = true
		added = a.state.Tags[index].Paths
	}
	a.selectTag(a.state.Tags[index].Name)
	a.tagPending = nil
	a.save()
	a.note(tr("已保存标签"))
	if len(added) > 0 {
		a.keepCopies(added, false)
	}
}

func (a *application) drawTags(kit desktopKit) {
	a.tagList = nil
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fixed(tagButtonSize))), s.GapX(6), s.GapY(8), s.Align(s.Center)).Children(func() {
			options := make([]patterns.SelectOption, 0, len(a.state.Tags))
			for _, tag := range a.state.Tags {
				options = append(options, patterns.SelectOption{Value: tag.Name, Label: fmt.Sprintf(tr("%s · %d 项"), tag.Name, len(tag.Paths))})
			}
			if len(options) == 0 {
				ui.Text(tr("暂无标签")).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			} else {
				dropdown := kit.Inputs().SearchSelect(ui.Current(), patterns.SearchSelectOptions{
					Label: tr("选择标签"), Placeholder: tr("选择标签"), NoMatches: tr("没有匹配的标签"),
					Value: ui.NewSignal(a.tagActive), Choices: options, OnChange: a.selectTag,
				})
				dropdown.Style(s.Width(s.Fill), s.MinWidth(0))
			}
			buttonIcon(kit, "add", tr("新建标签"), false, false, tagButtonSize).OnClick(func() { a.selectTag("") })
			if count := len(a.tagPending); count > 0 {
				ui.Textf(tr("待添加 %d 项。可选择现有标签或新建。"), count).
					Style(s.ColumnSpan(2), s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			}
			field := kit.Dialogs().NameField(ui.Current(), boundField(&a.tagNameDraft), tr("标签名称"), nil)
			label := tr("创建标签")
			if a.tagActive != "" {
				label = tr("保存标签")
			}
			// Align to the editor inside TagNameField, below its caption.
			buttonIcon(kit, "done", label, true, false, tagButtonSize).Style(s.AlignSelf(s.End), s.MarginBottom(18)).OnClick(a.commitTag)
			field.OnSubmit(a.commitTag)
		})
		index := a.state.tagIndex(a.tagActive)
		if index < 0 {
			return
		}
		tag := a.state.Tags[index]
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
			canDrag := slices.ContainsFunc(tag.Paths, func(path string) bool {
				return !a.metadata[pathKey(path)].missing
			})
			full := glyphButton(kit, dragAllIcon, tr("拖出整个标签"), true, !canDrag, tagButtonSize).
				Tooltip(tr("按住并拖动以送出整个标签"))
			a.dragFiles(full, func() []string { return a.tagDragPaths(tag.Paths, false) }, false)
			glyphButton(kit, inboxIcon, tr("加入文件架"), false, len(tag.Paths) == 0, tagButtonSize).
				OnClick(func() { a.add(tag.Paths) })
			glyphButton(kit, addTagFileIcon, tr("添加文件…"), false, false, tagButtonSize).OnClick(func() { a.addTagFiles(tag.Name, false) })
			glyphButton(kit, addTagFolderIcon, tr("添加文件夹…"), false, false, tagButtonSize).OnClick(func() { a.addTagFiles(tag.Name, true) })
			buttonIcon(kit, "pin", tr("自动保留新加入项的副本"), tag.KeepCopies, false, tagButtonSize).OnClick(func() {
				a.state.Tags[index].KeepCopies = !tag.KeepCopies
				a.save()
				if !tag.KeepCopies {
					a.note(tr("自动保留新加入项的副本"))
				} else {
					a.note(tr("已关闭自动保留"))
				}
			})
			buttonIcon(kit, "clear", tr("删除标签"), false, false, tagButtonSize).
				OnClick(func() { a.requestTagRemoval(tag.Name, nil) })
		})
		paths := tag.Paths
		if len(paths) == 0 {
			ui.Text(tr("此标签暂无文件")).Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		selection := a.tagSelection()
		kit.Toolbar().SelectionToolbar(ui.Current(), controls.BatchToolbarOptions{
			SelectLabel: tr("全选"), ActionLabel: tr("移除所选"),
			CountLabel:     func() string { return fmt.Sprintf(tr("已选 %d 项"), selection.Len()) },
			AllSelected:    func() bool { return selection.Len() == len(paths) },
			ActionDisabled: func() bool { return selection.Len() == 0 },
			OnSelect: func() {
				if selection.Len() == len(paths) {
					selection.Clear()
				} else {
					a.selectAllTagPaths(paths)
				}
			},
			OnAction: func() { a.requestTagRemoval(tag.Name, a.selectedTagKeys(paths)) },
		})
		list := ui.List(paths, pathKey, func(_ string, row ui.ListRow) {
			a.drawTaggedFile(row, kit, tag.Name, paths)
		}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		list.Element.Label(tr("标签内的文件")).Multiselectable(true).Focusable().OnKey(a.tagListKey)
		a.tagList = list
		ui.OnCleanup(func() {
			if a.tagList == list {
				a.tagList = nil
			}
		})
		if a.tagReturnFocus {
			a.tagReturnFocus = false
			list.Element.AutoFocus()
			if a.tagRow >= 0 && a.tagRow < len(paths) {
				list.ScrollTo(a.tagRow, s.Center)
			}
		}
	})
	if request := a.tagRemoval; request != nil {
		a.drawTagRemoval(kit, request)
	}
}

func (a *application) requestTagRemoval(name string, keys map[string]bool) {
	if a.tagRemoval == nil && (keys == nil || len(keys) > 0) {
		a.tagRemoval = &tagRemoval{name: name, keys: keys}
		a.invalidateShelf()
	}
}

func (a *application) drawTagRemoval(kit desktopKit, request *tagRemoval) {
	open := ui.NewSignal(true)
	whenChanged(open, func(visible bool) {
		if !visible && a.tagRemoval == request {
			a.tagRemoval = nil
			a.invalidateShelf()
		}
	})
	title, action := tr("删除标签"), tr("删除")
	message := fmt.Sprintf(tr("确定删除标签「%s」？"), request.name)
	if request.keys != nil {
		title, action = tr("移除标签项"), tr("移除")
		message = fmt.Sprintf(tr("确定从「%s」移除 %d 项？"), request.name, len(request.keys))
	}
	kit.Dialogs().Confirmation(ui.Current(), open, patterns.ConfirmationOptions{
		DialogViewOptions: patterns.DialogViewOptions{Title: title, CloseLabel: tr("取消")},
		Message:           message + "\n" + tr("磁盘上的文件会保留。"),
		CancelLabel:       tr("取消"), ConfirmLabel: action,
		Confirm: func() { a.confirmTagRemoval(request) },
	})
}

func (a *application) confirmTagRemoval(request *tagRemoval) {
	if a.tagRemoval != request {
		return
	}
	a.tagRemoval = nil
	index := a.state.tagIndex(request.name)
	if index < 0 {
		a.invalidateShelf()
		return
	}
	if request.keys == nil {
		a.state.Tags = slices.Delete(a.state.Tags, index, index+1)
		a.state.tagLabels = nil
		name := ""
		if len(a.state.Tags) > 0 {
			name = a.state.Tags[min(index, len(a.state.Tags)-1)].Name
		}
		a.selectTag(name)
		a.save()
		a.note(tr("已删除标签"))
		return
	}
	tag := &a.state.Tags[index]
	selection := a.tagSelection()
	current := ""
	if a.tagRow >= 0 && a.tagRow < len(tag.Paths) {
		current = tag.Paths[a.tagRow]
	}
	oldCount := len(tag.Paths)
	tag.Paths = slices.DeleteFunc(slices.Clone(tag.Paths), func(path string) bool {
		key := pathKey(path)
		if request.keys[key] {
			selection.Delete(key)
			return true
		}
		return false
	})
	a.state.tagLabels = nil
	a.tagRow = slices.Index(tag.Paths, current)
	a.tagAnchor = a.tagRow
	a.save()
	a.note(fmt.Sprintf(tr("已移除 %d 个标签项"), oldCount-len(tag.Paths)))
}

func (a *application) selectedTagKeys(paths []string) map[string]bool {
	selection := a.tagSelection()
	keys := make(map[string]bool, selection.Len())
	for _, path := range paths {
		if key := pathKey(path); selection.Has(key) {
			keys[key] = true
		}
	}
	return keys
}

func (a *application) selectAllTagPaths(paths []string) {
	keys := make([]string, len(paths))
	for i, path := range paths {
		keys[i] = pathKey(path)
	}
	a.tagSelection().Replace(keys...)
	if len(paths) > 0 && a.tagRow < 0 {
		a.tagRow, a.tagAnchor = 0, 0
	}
}

func (a *application) selectTagPath(paths []string, index int, mods ui.Modifiers) {
	selectPathRow(a.tagSelection(), &a.tagAnchor, index, len(paths), mods, func(i int) string { return pathKey(paths[i]) })
	a.tagRow = index
}

func (a *application) currentTagPath(paths []string) string {
	valid := a.tagDragPaths(paths, true)
	if a.tagRow >= 0 && a.tagRow < len(paths) && slices.Contains(valid, paths[a.tagRow]) {
		return paths[a.tagRow]
	}
	if len(valid) > 0 {
		return valid[0]
	}
	return ""
}

func (a *application) tagDragPaths(paths []string, selectedOnly bool) []string {
	var valid []string
	for _, path := range paths {
		key := pathKey(path)
		if !a.metadata[key].missing && (!selectedOnly || a.tagSelection().Has(key)) {
			valid = append(valid, path)
		}
	}
	return valid
}

func (a *application) addTagFiles(name string, directory bool) {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{
		Parent: a.window, Title: tr("添加到标签 ") + name, Directory: directory, Multiple: true,
	})
	if err != nil {
		a.note(err.Error())
		return
	}
	if len(paths) > 0 {
		paths = a.pathsWithSavedCopies(paths)
		added := a.newAutoCopies(name, paths)
		if err := a.state.saveTag(name, name, paths); err != nil {
			a.note(err.Error())
			return
		}
		a.save()
		if len(added) > 0 {
			a.keepCopies(added, false)
		}
		a.invalidateShelf()
	}
}

func (a *application) drawTaggedFile(listRow ui.ListRow, kit desktopKit, name string, paths []string) {
	c, i := ui.Current(), listRow.Index()
	path := paths[i]
	key := pathKey(path)
	metadata := a.metadataFor(path)
	basename := filepath.Base(path)
	selected := func() bool { return a.tagSelection().Has(key) }
	row := kit.Cards().ItemCard(c, patterns.ContentCardOptions{
		Summary: basename, ReadOnly: true, FlushHorizontal: true,
		Media: func(float32) {
			// Native materials paint over the card background. Put selection
			// inside the frame so it stays visible on glass and chamfered cards.
			content := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(7), s.Align(s.Center), s.Radius(c.Theme().Radius), s.Padding(3, 4))
			styleFileSelection(content, selected)
			content.Children(func() {
				fileIcon(shelfEntry{Path: path}, metadata, 24)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).PassThrough(true).Children(func() {
					ui.Text(basename).Style(s.SingleLine(true), s.Ellipsis("…")).PassThrough(true)
					location := a.locationLabel(path, filepath.Dir(path))
					if metadata.missing {
						location = tr("位置失效 · ") + location
					}
					ui.Text(location).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(10), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
				})
				fileAction(kit, "clear", tr("从标签移除 · ")+basename, false).OnClick(func() {
					a.requestTagRemoval(name, map[string]bool{key: true})
				})
			})
		},
	}).Style(s.Width(s.Fill), s.Height(40), s.Margin(0), s.Padding(1), s.Cursor(s.CursorPointer)).Tooltip(a.recordTip(path))
	attachMenu(kit, row, func() []controls.ContextAction {
		selected := []string{path}
		if a.tagSelection().Has(key) {
			selected = nil
			for _, p := range paths {
				if a.tagSelection().Has(pathKey(p)) {
					selected = append(selected, p)
				}
			}
		}
		items := a.keepActions(selected)
		items = append(items, a.relocationActions(shelfEntry{Path: path}, metadata)...)
		return items
	})
	row.Focusable().FocusRing(true).AccessSelected(selected)
	var mods ui.Modifiers
	row.OnPointer(func(e ui.PointerEvent) { mods = e.Mods }).OnClick(func() {
		a.selectTagPath(paths, i, mods)
	})
	if !metadata.missing {
		a.dragFiles(row, func() []string {
			if a.tagSelection().Has(key) {
				return a.tagDragPaths(paths, true)
			}
			return a.tagDragPaths(paths[i:i+1], false)
		}, false)
	}
}
