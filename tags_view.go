package main

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

var addTagFolderIcon = fileGlyph("M3 6 H9 L11 8 H20 V20 H3 Z M9 14 H14 M11.5 11.5 V16.5")
var addTagFileIcon = fileGlyph("M5 3 H13 L19 9 V21 H5 Z M13 3 V9 H19 M9 14 H15 M12 11 V17")

const tagButtonSize = 32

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
	a.tagAnchor = -1
	a.invalidateShelf()
}

func (a *application) commitTag() {
	if err := a.state.saveTag(a.tagActive, a.tagNameDraft, a.tagPending); err != nil {
		a.note(err.Error())
		return
	}
	index := a.state.tagIndex(a.tagNameDraft)
	a.selectTag(a.state.Tags[index].Name)
	a.tagPending = nil
	a.save()
	a.note(tr("已保存标签"))
}

func (a *application) drawTags(kit uikit.Kit) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fixed(tagButtonSize))), s.GapX(6), s.GapY(8), s.Align(s.Center)).Children(func() {
			options := make([]uikit.SelectOption, 0, len(a.state.Tags))
			for _, tag := range a.state.Tags {
				options = append(options, uikit.SelectOption{Value: tag.Name, Label: fmt.Sprintf(tr("%s · %d 项"), tag.Name, len(tag.Paths))})
			}
			if len(options) == 0 {
				ui.Text(tr("暂无标签")).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			} else {
				dropdown := kit.WithSurfaceOpacity(100).SearchSelect(ui.Current(), uikit.SearchSelectOptions{
					Label: tr("选择标签"), Placeholder: tr("选择标签"), NoMatches: tr("没有匹配的标签"),
					Value: ui.NewSignal(a.tagActive), Choices: options, OnChange: a.selectTag,
				})
				dropdown.Style(s.Width(s.Fill), s.MinWidth(0))
			}
			// Keep the two field actions in the same column even when the
			// theme offsets a hovered or active icon button.
			buttonIcon(kit, "add", tr("新建标签"), false, false, tagButtonSize).
				Style(s.Pose(s.Transform{})).OnClick(func() { a.selectTag("") })
			if count := len(a.tagPending); count > 0 {
				ui.Textf(tr("待添加 %d 项。可选择现有标签或新建。"), count).
					Style(s.ColumnSpan(2), s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			}
			field := kit.TextField(ui.Current(), boundField(&a.tagNameDraft), tr("标签名称")).Placeholder(tr("标签名称"))
			field.Style(s.Width(s.Fill), s.MinWidth(0))
			label := tr("创建标签")
			if a.tagActive != "" {
				label = tr("保存标签")
			}
			buttonIcon(kit, "done", label, true, false, tagButtonSize).Style(s.Pose(s.Transform{})).OnClick(a.commitTag)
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
			full := a.glyphButton(kit, dragAllIcon, tr("拖出整个标签"), true, !canDrag, tagButtonSize).
				Tooltip(tr("按住并拖动以送出整个标签"))
			a.dragFiles(full, func() []string { return a.tagDragPaths(tag.Paths, false) }, false)
			a.glyphButton(kit, inboxIcon, tr("加入文件架"), false, len(tag.Paths) == 0, tagButtonSize).
				OnClick(func() { a.add(tag.Paths) })
			a.glyphButton(kit, addTagFileIcon, tr("添加文件…"), false, false, tagButtonSize).OnClick(func() { a.addTagFiles(tag.Name, false) })
			a.glyphButton(kit, addTagFolderIcon, tr("添加文件夹…"), false, false, tagButtonSize).OnClick(func() { a.addTagFiles(tag.Name, true) })
			buttonIcon(kit, "clear", tr("删除标签"), false, false, tagButtonSize).
				OnClick(func() { a.deleteTag(tag.Name) })
		})
		paths := tag.Paths
		if len(paths) == 0 {
			ui.Text(tr("此标签暂无文件")).Style(s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.List(paths, pathKey, func(_ string, row ui.ListRow) {
			a.drawTaggedFile(row, kit, tag.Name, paths)
		}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}

func (a *application) deleteTag(name string) {
	if current := a.state.tagIndex(name); current >= 0 {
		a.state.Tags = slices.Delete(a.state.Tags, current, current+1)
		a.state.tagLabels = nil
		a.selectTag("")
		a.save()
		a.note(tr("已删除标签"))
	}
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
		if err := a.state.saveTag(name, name, paths); err != nil {
			a.note(err.Error())
			return
		}
		a.save()
		a.invalidateShelf()
	}
}

func (a *application) drawTaggedFile(listRow ui.ListRow, kit uikit.Kit, name string, paths []string) {
	c, i := ui.Current(), listRow.Index()
	path := paths[i]
	key := pathKey(path)
	metadata := a.metadataFor(path)
	selected := a.tagSelection().Has(key)
	basename := filepath.Base(path)
	row := kit.ItemCard(c, uikit.ItemCardOptions{
		Summary: basename, Selected: selected, FlushHorizontal: true,
		Media: func(float32) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
				fileIcon(shelfEntry{Path: path}, metadata, 24)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).PassThrough(true).Children(func() {
					ui.Text(basename).Style(s.SingleLine(true), s.Ellipsis("…")).PassThrough(true)
					location := filepath.Dir(path)
					if metadata.missing {
						location = tr("位置失效 · ") + location
					}
					ui.Text(location).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(10), s.TextColor(c.Theme().TextMuted)).PassThrough(true)
				})
				fileAction(kit, "clear", tr("从标签移除 · ")+basename, false).OnClick(func() {
					if index := a.state.tagIndex(name); index >= 0 {
						tag := &a.state.Tags[index]
						tag.Paths = slices.DeleteFunc(slices.Clone(tag.Paths), func(path string) bool { return pathKey(path) == key })
						a.state.tagLabels = nil
						a.tagSelection().Delete(key)
						a.tagAnchor = -1
						a.save()
						a.invalidateShelf()
					}
				})
			})
		},
	}).Style(s.Width(s.Fill), s.Height(40), s.Margin(0), s.Padding(4, 5)).Tooltip(path).Selected(func() bool { return a.tagSelection().Has(key) })
	var mods ui.Modifiers
	row.OnPointer(func(e ui.PointerEvent) { mods = e.Mods }).OnClick(func() {
		selectPathRow(a.tagSelection(), &a.tagAnchor, i, len(paths), mods, func(i int) string {
			return pathKey(paths[i])
		})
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
