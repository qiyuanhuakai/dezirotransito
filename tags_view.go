package main

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

var addTagFileIcon = fileGlyph("M5 3 H13 L19 9 V21 H5 Z M13 3 V9 H19 M9 14 H15 M12 11 V17")

func (a *application) openTagManager(paths []string) {
	a.tagPending = paths
	a.tagNameDraft = ""
	a.tagActive = ""
	a.openDetail("tags")
}

func (a *application) selectTag(name string) {
	a.tagActive, a.tagNameDraft = name, name
	a.tagList = ui.ListState{}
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
	a.note("已保存标签")
}

func (a *application) drawTags(c *ui.Context, kit uikit.Kit) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			options := make([]uikit.SelectOption, 0, len(a.state.Tags))
			for _, tag := range a.state.Tags {
				options = append(options, uikit.SelectOption{Value: tag.Name, Label: fmt.Sprintf("%s · %d 项", tag.Name, len(tag.Paths))})
			}
			if len(options) == 0 {
				ui.Text(c, "暂无标签").Grow(1).TextColor(c.Theme().TextMuted)
			} else {
				choice := a.tagActive
				dropdown, changed := kit.WithSurfaceOpacity(100).SearchSelect(c, uikit.SearchSelectOptions{
					Label: "选择标签", Placeholder: "选择标签", NoMatches: "没有匹配的标签",
					Value: &choice, Choices: options,
				})
				dropdown.Grow(1).MinWidth(0)
				if changed {
					a.selectTag(choice)
				}
			}
			kit.IconButton(c, "add", "新建标签", false, false).OnClick(func() { a.selectTag("") })
		})
		if count := len(a.tagPending); count > 0 {
			ui.Text(c, fmt.Sprintf("待添加 %d 项。可选择现有标签或新建。", count)).Wrap().TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			field := kit.TextField(c, &a.tagNameDraft, "标签名称").Placeholder("标签名称").Grow(1).MinWidth(0)
			label := "创建标签"
			if a.tagActive != "" {
				label = "保存标签"
			}
			kit.IconButton(c, "done", label, true, false).OnClick(a.commitTag)
			if field.Submitted() {
				a.commitTag()
			}
		})
		index := a.state.tagIndex(a.tagActive)
		if index < 0 {
			return
		}
		tag := a.state.Tags[index]
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			glyphButton(c, inboxIcon, "加入文件架", false, len(tag.Paths) == 0).Size(32, 32).OnClick(func() { a.add(tag.Paths) })
			glyphButton(c, addTagFileIcon, "添加文件…", false, false).Size(32, 32).OnClick(func() { a.addTagFiles(tag.Name, false) })
			more := kit.IconButton(c, "more", "标签操作", false, false)
			more.PopoverMenuButton(func(m *ui.Menu) {
				if m.Item("添加文件夹…").Chosen() {
					a.addTagFiles(tag.Name, true)
				}
				if m.Item("删除标签").Chosen() {
					if current := a.state.tagIndex(tag.Name); current >= 0 {
						a.state.Tags = slices.Delete(a.state.Tags, current, current+1)
						a.selectTag("")
						a.save()
						a.note("已删除标签")
					}
				}
			})
		})
		paths := tag.Paths
		if len(paths) == 0 {
			ui.Text(c, "此标签暂无文件").TextColor(c.Theme().TextMuted)
			return
		}
		a.tagList.Key = func(i int) any { return pathKey(paths[i]) }
		ui.List(c.Key("tag-files"), &a.tagList, len(paths)).FillWidth().Grow(1).MinHeight(0).Rows(func(row ui.ListRow) {
			a.drawTaggedFile(row.Context, kit, tag.Name, paths[row.Index])
		})
	})
}

func (a *application) addTagFiles(name string, directory bool) {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{
		Parent: a.window, Title: "添加到标签 " + name, Directory: directory, Multiple: true,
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

func (a *application) drawTaggedFile(c *ui.Context, kit uikit.Kit, name, path string) {
	metadata := a.metadataFor(path)
	ui.Row(c).FillWidth().Height(40).Gap(7).AlignItems(ui.Center).Children(func() {
		fileIcon(c, shelfEntry{Path: path}, metadata, 24)
		ui.Column(c).Grow(1).MinWidth(0).Tooltip(path).Children(func() {
			ui.Text(c, filepath.Base(path)).SingleLine().Ellipsis("…")
			location := filepath.Dir(path)
			if metadata.missing {
				location = "位置失效 · " + location
			}
			ui.Text(c, location).SingleLine().Ellipsis("…").FontSize(10).TextColor(c.Theme().TextMuted)
		})
		fileAction(c, kit, "clear", "从标签移除 · "+filepath.Base(path), false).OnClick(func() {
			if index := a.state.tagIndex(name); index >= 0 {
				tag := &a.state.Tags[index]
				key := pathKey(path)
				tag.Paths = slices.DeleteFunc(slices.Clone(tag.Paths), func(path string) bool { return pathKey(path) == key })
				a.save()
				a.invalidateShelf()
			}
		})
	})
}
