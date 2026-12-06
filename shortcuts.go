package main

import (
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type shelfChord struct {
	Mods ui.Modifiers `json:"modifiers"`
	Key  ui.Key       `json:"key"`
}

type shortcutAction struct {
	id, label string
	binding   shelfChord
}

var shelfShortcuts = []shortcutAction{
	{"select-all", "全选", shelfChord{ui.Cmd, ui.KeyA}},
	{"paste", "粘贴文件", shelfChord{ui.Cmd, ui.KeyV}},
	{"copy", "复制文件", shelfChord{ui.Cmd, ui.KeyC}},
	{"copy-paths", "复制路径", shelfChord{ui.Cmd | ui.Shift, ui.KeyC}},
	{"remove", "移除所选", shelfChord{0, ui.KeyDelete}},
	{"remove-alt", "移除所选（备用）", shelfChord{0, ui.KeyBackspace}},
	{"undo", "撤销", shelfChord{ui.Cmd, ui.KeyZ}},
	{"preview", "预览", shelfChord{0, ui.KeySpace}},
	{"close", "返回或收起", shelfChord{0, ui.KeyEscape}},
	{"locate", "打开所在位置", shelfChord{0, ui.KeyEnter}},
	{"left", "选择左侧项目", shelfChord{0, ui.KeyLeft}},
	{"right", "选择右侧项目", shelfChord{0, ui.KeyRight}},
	{"up", "选择上方项目", shelfChord{0, ui.KeyUp}},
	{"down", "选择下方项目", shelfChord{0, ui.KeyDown}},
	{"range-left", "向左扩选", shelfChord{ui.Shift, ui.KeyLeft}},
	{"range-right", "向右扩选", shelfChord{ui.Shift, ui.KeyRight}},
	{"range-up", "向上扩选", shelfChord{ui.Shift, ui.KeyUp}},
	{"range-down", "向下扩选", shelfChord{ui.Shift, ui.KeyDown}},
}

func (p preferences) shelfBinding(action shortcutAction) shelfChord {
	if binding, exists := p.ShelfBindings[action.id]; exists && binding.label() != "" {
		return binding
	}
	return action.binding
}

func (ch shelfChord) label() string {
	return shortcutChord(ui.InputEvent{Key: ch.Key, Mods: ch.Mods})
}

func (a *application) setShelfBinding(action shortcutAction, chord shelfChord) {
	p := &a.state.Preferences
	for _, other := range shelfShortcuts {
		if other.id != action.id && p.shelfBinding(other) == chord {
			a.note(fmt.Sprintf(tr("该快捷键已用于「%s」"), tr(other.label)))
			return
		}
	}
	bindings := maps.Clone(p.ShelfBindings)
	if bindings == nil {
		bindings = make(map[string]shelfChord)
	}
	if chord == action.binding {
		delete(bindings, action.id)
	} else {
		bindings[action.id] = chord
	}
	p.ShelfBindings = bindings
	a.recordingShelf = ""
	a.save()
}

func (a *application) drawShelfBindings(c *ui.Context, kit uikit.Kit) {
	settingsCard(c, kit, tr("文件架快捷键"), &a.shelfBindingsOpen, func() {
		ui.Text(c, tr("点击键帽并按下新的快捷键，Esc 取消。")).Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		for _, action := range shelfShortcuts {
			kit.HotkeyRow(c.Key(action.id), tr(action.label), func() {
				recording := a.recordingShelf == action.id
				key := kit.HotkeyBinding(c, tr("录入：")+tr(action.label), a.state.Preferences.shelfBinding(action).label(), tr("按下组合键"), recording, false).
					OnClick(func() {
						a.recording = false
						if recording {
							a.recordingShelf = ""
						} else {
							a.recordingShelf = action.id
						}
					})
				if !recording {
					return
				}
				key.Focus().HandleInput(func(event ui.InputEvent) bool {
					if event.Kind != ui.InputKeyDown || event.Repeat {
						return false
					}
					if event.Key == ui.KeyEscape && event.Mods == 0 {
						a.recordingShelf = ""
						return true
					}
					chord := shelfChord{event.Mods & (ui.Ctrl | ui.Alt | ui.Shift | ui.Super), event.Key}
					if chord.Key == ui.KeyUnknown {
						chord.Key = event.PhysicalKey
					}
					if chord.label() != "" {
						if chord.Mods == 0 && chord.Key == ui.KeyTab {
							a.note(tr("Tab 保留用于键盘导航"))
						} else {
							a.setShelfBinding(action, chord)
						}
					}
					return true
				})
			})
		}
		if len(a.state.Preferences.ShelfBindings) != 0 {
			button(c, kit, tr("恢复默认文件架快捷键"), func() {
				a.state.Preferences.ShelfBindings = nil
				a.recordingShelf = ""
				a.save()
			}).FillWidth()
		}
	})
}

func (a *application) windowShortcuts(c *ui.Context) {
	if a.recording || a.recordingShelf != "" {
		return
	}
	stride := 1
	width, _ := c.Size()
	for _, layout := range layouts {
		if layout.id == a.state.Preferences.Layout && layout.cell > 0 {
			gap := c.Theme().Space(2)
			stride = max(1, int((width-22+gap)/(layout.cell+gap)))
			break
		}
	}
	for _, action := range shelfShortcuts {
		var run func()
		switch action.id {
		case "close":
			run = func() {
				if a.view == "" {
					a.hide()
				} else {
					a.closeDetail()
				}
			}
		case "preview":
			if a.view == "" || a.view == "preview" {
				run = a.togglePreview
			}
		default:
			if a.view == "" {
				run = a.shelfShortcutHandler(action.id, stride)
			}
		}
		if run != nil {
			chord := a.state.Preferences.shelfBinding(action)
			c.OnWindowShortcut(chord.Mods, chord.Key, run)
		}
	}
}

func (a *application) shelfShortcutHandler(id string, stride int) func() {
	switch id {
	case "select-all":
		return a.selectAll
	case "paste":
		return a.clipboardPaste
	case "copy", "copy-paths":
		return func() { a.clipboardCopy(a.selectedKeys(), id == "copy-paths") }
	case "remove", "remove-alt":
		return func() {
			if keys := a.selectedKeys(); len(keys) > 0 {
				a.remove(keys)
			}
		}
	case "undo":
		return a.restore
	case "locate":
		return a.locateCurrentFile

	}
	var direction int
	switch strings.TrimPrefix(id, "range-") {
	case "left":
		direction = -1
	case "right":
		direction = 1
	case "up":
		direction = -stride
	case "down":
		direction = stride
	default:
		return nil
	}
	var mods ui.Modifiers
	if strings.HasPrefix(id, "range-") {
		mods = ui.Shift
	}
	return func() { a.moveSelection(direction, mods) }
}
