package main

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

var tagActionGlyphs = map[string]*ui.SVG{
	"add":   fileGlyph("M12 5 V19 M5 12 H19"),
	"done":  fileGlyph("M4 12 L9 17 20 6"),
	"clear": fileGlyph("M3 6H21 M9 6V3H15V6 M6 6L7 21H17L18 6 M10 10V17 M14 10V17"),
}

var addTagFolderIcon = fileGlyph("M3 6 H9 L11 8 H20 V20 H3 Z M9 14 H14 M11.5 11.5 V16.5")
var addTagFileIcon = fileGlyph("M5 3 H13 L19 9 V21 H5 Z M13 3 V9 H19 M9 14 H15 M12 11 V17")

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
	a.tagList = ui.ListState{}
	a.tagSelected.Clear()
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

func (a *application) drawTags(c *ui.Context, kit uikit.Kit) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			options := make([]uikit.SelectOption, 0, len(a.state.Tags))
			for _, tag := range a.state.Tags {
				options = append(options, uikit.SelectOption{Value: tag.Name, Label: fmt.Sprintf(tr("%s · %d 项"), tag.Name, len(tag.Paths))})
			}
			if len(options) == 0 {
				ui.Text(c, tr("暂无标签")).Grow(1).TextColor(c.Theme().TextMuted)
			} else {
				choice := a.tagActive
				dropdown, changed := kit.WithSurfaceOpacity(100).SearchSelect(c, uikit.SearchSelectOptions{
					Label: tr("选择标签"), Placeholder: tr("选择标签"), NoMatches: tr("没有匹配的标签"),
					Value: &choice, Choices: options,
				})
				dropdown.Grow(1).MinWidth(0)
				if changed {
					a.selectTag(choice)
				}
			}
			tagAction(c, "add", tr("新建标签"), false).OnClick(func() { a.selectTag("") })
		})
		if count := len(a.tagPending); count > 0 {
			ui.Text(c, fmt.Sprintf(tr("待添加 %d 项。可选择现有标签或新建。"), count)).Wrap().TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			field := kit.TextField(c, &a.tagNameDraft, tr("标签名称")).Placeholder(tr("标签名称")).Height(32).Radius(8).Grow(1).MinWidth(0)
			label := tr("创建标签")
			if a.tagActive != "" {
				label = tr("保存标签")
			}
			tagAction(c, "done", label, true).OnClick(a.commitTag)
			if field.Submitted() {
				a.commitTag()
			}
		})
		index := a.state.tagIndex(a.tagActive)
		if index < 0 {
			return
		}
		tag := a.state.Tags[index]
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			full := glyphButton(c, dragAllIcon, tr("拖出整个标签"), true, !slices.ContainsFunc(tag.Paths, func(path string) bool {
				return !a.metadata[pathKey(path)].missing
			})).Size(32, 32).Radius(8).Border(1, c.Theme().Border).Tooltip(tr("按住并拖动以送出整个标签"))
			a.dragFiles(full, func() []string { return a.tagDragPaths(tag.Paths, false) }, false)
			glyphButton(c, inboxIcon, tr("加入文件架"), false, len(tag.Paths) == 0).Size(32, 32).Radius(8).Border(1, c.Theme().Border).OnClick(func() { a.add(tag.Paths) })
			glyphButton(c, addTagFileIcon, tr("添加文件…"), false, false).Size(32, 32).Radius(8).Border(1, c.Theme().Border).OnClick(func() { a.addTagFiles(tag.Name, false) })
			glyphButton(c, addTagFolderIcon, tr("添加文件夹…"), false, false).Size(32, 32).Radius(8).Border(1, c.Theme().Border).OnClick(func() { a.addTagFiles(tag.Name, true) })
			tagAction(c, "clear", tr("删除标签"), false).OnClick(func() { a.deleteTag(tag.Name) })
		})
		paths := tag.Paths
		if len(paths) == 0 {
			ui.Text(c, tr("此标签暂无文件")).TextColor(c.Theme().TextMuted)
			return
		}
		ui.List(c.Key("tag-files"), &a.tagList, len(paths)).FillWidth().Grow(1).MinHeight(0).
			ItemKey(func(i int) any { return pathKey(paths[i]) }).Selection(&a.tagSelected).Rows(func(row ui.ListRow) {
			a.drawTaggedFile(row, kit, tag.Name, paths)
		})
	})
}

func tagAction(c *ui.Context, icon, label string, active bool) ui.Element {
	return glyphControl(c, tagActionGlyphs[icon], label, active, false, 32, 17).Border(1, c.Theme().Border)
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
		if !a.metadata[key].missing && (!selectedOnly || a.tagSelected.Has(key)) {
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
	c, i := listRow.Context, listRow.Index
	path := paths[i]
	key := pathKey(path)
	metadata := a.metadataFor(path)
	selected := a.tagSelected.Has(key)
	row := ui.Row(c).FillWidth().Height(40).PaddingX(5).Gap(7).AlignItems(ui.Center).Radius(6).
		Label(filepath.Base(path)).Tooltip(path).Cursor(ui.CursorPointer).Selected(selected)
	if selected {
		row.Background(c.Theme().Selection)
	} else if row.Hovered() {
		row.Background(c.Theme().SurfaceHover)
	}
	if row.Clicked() {
		selectPathRow(&a.tagSelected, &a.tagAnchor, i, len(paths), row.ClickModifiers(), func(i int) string {
			return pathKey(paths[i])
		})
		a.invalidateShelf()
	}
	if !metadata.missing {
		a.dragFiles(row, func() []string {
			if a.tagSelected.Has(key) {
				return a.tagDragPaths(paths, true)
			}
			return a.tagDragPaths(paths[i:i+1], false)
		}, false)
	}
	row.Children(func() {
		fileIcon(c, shelfEntry{Path: path}, metadata, 24)
		ui.Column(c).Grow(1).MinWidth(0).PassThrough().Children(func() {
			ui.Text(c, filepath.Base(path)).SingleLine().Ellipsis("…").TextColor(c.Theme().Text).PassThrough()
			location := filepath.Dir(path)
			if metadata.missing {
				location = tr("位置失效 · ") + location
			}
			ui.Text(c, location).SingleLine().Ellipsis("…").FontSize(10).TextColor(c.Theme().TextMuted).PassThrough()
		})
		fileAction(c, kit, "clear", tr("从标签移除 · ")+filepath.Base(path), false).OnClick(func() {
			if index := a.state.tagIndex(name); index >= 0 {
				tag := &a.state.Tags[index]
				tag.Paths = slices.DeleteFunc(slices.Clone(tag.Paths), func(path string) bool { return pathKey(path) == key })
				a.state.tagLabels = nil
				a.tagSelected.Remove(key)
				a.tagAnchor = -1
				a.save()
				a.invalidateShelf()
			}
		})
	})
}
