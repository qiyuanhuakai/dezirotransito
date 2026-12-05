package main

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

var feedbackIcon = fileGlyph("M4 4 H20 V16 H10 L5 20 V16 H4 Z M8 9 H16 M8 12 H13")

func (a *application) drawSettings(c *ui.Context, kit uikit.Kit) {
	p := &a.state.Preferences
	tabs := []uikit.SelectOption{{Value: "entry", Label: "唤出"}, {Value: "shelf", Label: "文件架"}, {Value: "look", Label: "外观"}}
	if runtime.GOOS == "windows" {
		tabs = append(tabs, uikit.SelectOption{Value: "copy", Label: "复制"})
	}
	tabs = append(tabs, uikit.SelectOption{Value: "system", Label: "系统"})
	if a.settingsTab == "" {
		a.settingsTab = "entry"
	}
	ui.Column(c).FillWidth().MaxWidth(settingsCardWidth).AlignSelf(ui.Center).Margin(0, 0, 3, 0).Children(func() {
		kit.SettingsChoices(c, "设置分类", a.settingsTab, tabs, true, false, func(value string) { a.recording = false; a.settingsTab = value })
	})
	ui.Scroll(c.Key(a.settingsTab)).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(settingsCardWidth).AlignSelf(ui.Center).Padding(4, 4, 10, 4).Gap(14).Children(func() {
			switch a.settingsTab {
			case "look":
				settingsCard(c, kit, "外观", nil, func() {
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "界面材质")
						kit.SettingsChoices(c, "界面材质", p.Material, []uikit.SelectOption{
							{Value: "macos", Label: "平白"}, {Value: "liquid-glass", Label: "液态玻璃"},
						}, true, false, func(value string) { p.Material = value; a.applyMaterial(); a.save() })
					})
					if p.Material == "liquid-glass" {
						settingsGroup(c, func() { rangePercent(c, kit, "玻璃底色不透明度", &p.SurfaceOpacity, a.save) })
						if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
							if kit.SettingsToggleField(c, &p.FrostedGlass, "磨砂背景", "", "启用系统模糊效果。关闭后可透过玻璃看到桌面细节。", false) {
								a.applyMaterial()
								a.save()
							}
						}
					}
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "明暗模式")
						kit.SettingsChoices(c, "明暗模式", p.Mode, []uikit.SelectOption{
							{Value: "system", Label: "跟随系统"}, {Value: "light", Label: "浅色"}, {Value: "dark", Label: "深色"},
						}, true, false, func(value string) { p.Mode = value; a.syncAppearanceMode(); a.save() })
					})
				})
				settingsCard(c, kit, "字体", nil, func() {
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "界面字体")
						if _, changed := kit.WithSurfaceOpacity(100).SearchSelect(c, uikit.SearchSelectOptions{
							Label: "选择界面字体", Placeholder: "搜索本机字体", NoMatches: "没有匹配的字体", Value: &p.InterfaceFont, Choices: interfaceFontChoices(),
						}); changed {
							a.save()
							if a.edge != nil {
								a.edge.Invalidate()
							}
						}
					})
				})
			case "system":
				a.drawSystemSettings(c, kit)
			case "entry":
				settingsCard(c, kit, "唤出文件架", nil, func() {
					if kit.SettingsToggleField(c, &p.Shake, "摇晃唤出", "", a.shakeIssue, !a.canShake) {
						a.syncShake()
						a.save()
					}
					a.drawHotkey(c, kit)
				})
				if p.Shake && a.canShake {
					settingsCard(c, kit, "摇晃参数", &a.shakeExpanded, func() {
						cfg := &p.ShakeGesture
						changed := func() { a.syncShake(); a.save() }
						gestureSlider(c, kit, "单程最小距离", "px", &cfg.Leg, 12, 100, 1, changed)
						gestureSlider(c, kit, "最少折返次数", "次", &cfg.Turns, 2, 6, 1, changed)
						gestureSlider(c, kit, "识别时限", "ms", &cfg.WindowMS, 250, 1800, 10, changed)
						gestureSlider(c, kit, "触发后冷却", "ms", &cfg.CooldownMS, 0, 3000, 50, changed)
						button(c, kit, "恢复默认参数", func() { *cfg = defaultShakeGesture(); changed() }).AlignSelf(ui.Start)
					})
				}
				if p.Shake && a.canShake && shakeAppFilteringAvailable() {
					a.drawShakeAppFilter(c, kit)
				}
				settingsCard(c, kit, "贴边接收", nil, func() {
					a.edgePreview(c)
					hint := "选择浮球停靠的屏幕边缘。鼠标停留会展开浮球，拖入文件可直接暂存。"
					if !a.canEdge {
						hint = "当前桌面无法放置边缘浮球。"
					}
					ui.Text(c, hint).FontSize(12).Margin(5, 0, 7, 0).Wrap().TextColor(c.Theme().TextMuted)
					kit.SettingsChoices(c, "浮球位置", p.Edge, []uikit.SelectOption{
						{Value: "left", Label: "左侧"}, {Value: "right", Label: "右侧"}, {Value: "top", Label: "顶部"}, {Value: "bottom", Label: "底部"}, {Value: "off", Label: "关闭"},
					}, false, !a.canEdge, func(value string) { p.Edge = value; a.orbExpanded = false; a.trackOrb(false); a.placeEdge(); a.save() })
					if p.Edge != "off" && a.canEdge {
						label := "沿边水平位置"
						if p.Edge == "left" || p.Edge == "right" {
							label = "沿边垂直位置"
						}
						rangePercent(c, kit, label, &p.EdgeOffset, func() { a.placeEdge(); a.save() })
					}
				})

			case "shelf":
				settingsCard(c, kit, "启动与收起", nil, func() {
					if kit.SettingsToggleField(c, &a.login, "登录时启动", "", "", false) {
						if err := mygo.App.SetOpenAtLogin(a.login); err != nil {
							a.login = mygo.App.OpenAtLogin()
							a.note("无法更新登录项：" + err.Error())
						}
					}
				})
				settingsCard(c, kit, "文件架", nil, func() {
					if kit.SettingsToggleField(c, &p.CollectCopies, "复制文件时自动收纳", "", "仅收纳新复制的本地文件和文件夹。", false) {
						a.syncClipboard()
						a.save()
					}
					if kit.SettingsToggleField(c, &p.Batches, "显示拖入批次", "关于批次", "同一次拖入的项目会显示相同批次编号。", false) {
						a.save()
					}
					if kit.SettingsToggleField(c, &p.HideAfterDrag, "成功拖出后收起", "", "", false) {
						a.save()
					}
					if kit.SettingsToggleField(c, &p.RemoveAfterDrag, "成功拖出后移除引用", "关于移除", "从文件架移除后，原文件仍保留在磁盘上。", false) {
						a.save()
					}
				})
			case "copy":
				settingsCard(c, kit, "智能并行引擎", nil, func() {
					mode := "iocp"
					if p.KernelChunks {
						mode = "chunk"
					}
					kit.SettingsLabel(c, "数据通路")
					kit.SettingsChoices(c, "数据通路", mode, []uikit.SelectOption{{Value: "iocp", Label: "独立 IOCP 读写"}, {Value: "chunk", Label: "内核分块"}}, true, false, func(v string) { p.KernelChunks = v == "chunk"; a.save() })
					if !p.KernelChunks {
						window := "fixed"
						if p.AdaptiveIOCP {
							window = "adaptive"
						}
						kit.SettingsLabel(c, "单个大文件")
						kit.SettingsChoices(c, "单个大文件", window, []uikit.SelectOption{
							{Value: "fixed", Label: "固定窗口"}, {Value: "adaptive", Label: "动态请求"},
						}, true, false, func(v string) { p.AdaptiveIOCP = v == "adaptive"; a.save() })
						ui.Text(c, "单独复制至少 2 GiB 的普通文件到快速本地 NTFS 卷时，动态请求会实测并调整请求大小。文件达到 8 GiB 时可试用 64 MiB 在途窗口。").FillWidth().Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
						return
					}
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "大文件在途窗口上限")
						kit.SettingsChoices(c, "大文件在途窗口上限", p.WindowMode, []uikit.SelectOption{
							{Value: "64", Label: "64 MiB"}, {Value: "256", Label: "256 MiB"},
							{Value: "512", Label: "512 MiB"}, {Value: "1024", Label: "1 GiB"},
							{Value: "adaptive", Label: "自动上探"},
						}, false, false, func(value string) { p.WindowMode = value; a.save() })
						ui.Text(c, "快速本地盘复制 1 GiB 及以上文件时可扩宽。默认 64 MiB，实际窗口受文件大小和可用内存限制。自动上探最高 1 GiB。").FillWidth().Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
					})
				})
				settingsCard(c, kit, "增强复制", nil, func() {
					if kit.SettingsToggleField(c, &a.explorer, "资源管理器增强粘贴命令", "", "在文件夹空白处打开右键菜单。", false) {
						if err := setExplorer(a.explorer); err != nil {
							a.explorer = explorerEnabled()
							a.note("无法更新资源管理器命令：" + err.Error())
						}
					}
				})
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "v"+version).FontSize(11).TextColor(c.Theme().TextMuted).Grow(1)
				if a.settingsTab == "system" {
					glyphButton(c, feedbackIcon, "问题反馈", false, false).Size(32, 32).OnClick(func() {
						mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/issues/new")
					})
					glyphButton(c, undoIcon, "恢复初始设置", false, false).Size(32, 32).OnClick(a.confirmRestoreSettings)
				}
			})
		})
	})
}

func (a *application) edgePreview(c *ui.Context) {
	side := a.state.Preferences.Edge
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
		ui.Box(c).Size(84, 46).Border(1, c.Theme().Border).Radius(6).Background(c.Theme().Surface).Children(func() {
			if side == "off" {
				return
			}
			orb := ui.Box(c).Absolute().Background(c.Theme().Accent).Radius(3)
			switch side {
			case "top":
				orb.Size(14, 4).Left(float32(a.state.Preferences.EdgeOffset) * .70).Top(0)
			case "bottom":
				orb.Size(14, 4).Left(float32(a.state.Preferences.EdgeOffset) * .70).Bottom(0)
			case "left":
				orb.Size(4, 14).Left(0).Top(float32(a.state.Preferences.EdgeOffset) * .32)
			default:
				orb.Size(4, 14).Right(0).Top(float32(a.state.Preferences.EdgeOffset) * .32)
			}
		})
		label := map[string]string{"left": "左侧浮球", "right": "右侧浮球", "top": "顶部浮球", "bottom": "底部浮球", "off": "浮球已关闭"}
		ui.Text(c, label[side]).FontWeight(600).FontSize(13)
	})
}

func (a *application) drawHotkey(c *ui.Context, kit uikit.Kit) {
	kit.HotkeyRowWithOptions(c, "全局快捷键", uikit.HotkeyRowOptions{
		Description: "点击键帽后按下新的组合键。Esc 取消录入。", HelpLabel: "如何更改快捷键",
		Error: a.shortcutIssue, ClearLabel: "清除绑定", OnClear: func() {
			if a.bindShortcut("") {
				a.recording = false
				a.save()
			}
		},
	}, func() {
		modifier := "Ctrl"
		if runtime.GOOS == "darwin" {
			modifier = "Cmd"
		}
		value := strings.ReplaceAll(a.state.Preferences.Shortcut, "CmdOrCtrl", modifier)
		key := kit.HotkeyBinding(c, "录入全局快捷键", value, "按下组合键", a.recording, false)
		key.OnClick(func() { a.recording = !a.recording })
		if a.recording {
			key.Focus().HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Repeat {
					return false
				}
				if ev.Key == ui.KeyEscape {
					a.recording = false
					return true
				}
				next := shortcutChord(ev)
				if next != "" {
					if a.bindShortcut(next) {
						a.save()
					}
					a.recording = false
				}
				return true
			})
		}
	})
	if a.shortcutKeys != "" {
		ui.Text(c, "系统绑定 "+a.shortcutKeys).FontSize(11).TextColor(c.Theme().TextMuted)
	}
	if a.state.Preferences.Shortcut != "CmdOrCtrl+Shift+Space" {
		button(c, kit, "恢复默认快捷键", func() {
			if a.bindShortcut("CmdOrCtrl+Shift+Space") {
				a.recording = false
				a.save()
			}
		}).AlignSelf(ui.Start).Height(27)
	}
}

func shortcutChord(e ui.InputEvent) string {
	k := e.Key
	if k == ui.KeyUnknown {
		k = e.PhysicalKey
	}
	var name string
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		name = string(rune('A' + k - ui.KeyA))
	case k >= ui.Key0 && k <= ui.Key9:
		name = string(rune('0' + k - ui.Key0))
	case k >= ui.KeyF1 && k <= ui.KeyF12:
		name = fmt.Sprintf("F%d", k-ui.KeyF1+1)
	case e.Code >= ui.CodeF13 && e.Code <= ui.CodeF24:
		name = fmt.Sprintf("F%d", e.Code-ui.CodeF13+13)
	default:
		name = map[ui.Key]string{ui.KeySpace: "Space", ui.KeyTab: "Tab", ui.KeyEnter: "Enter", ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete", ui.KeyInsert: "Insert", ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown", ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down", ui.KeyPeriod: ".", ui.KeyComma: ",", ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeySlash: "/", ui.KeyBackslash: "\\", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeySemicolon: ";", ui.KeyQuote: "'", ui.KeyBackquote: "`"}[k]
	}
	if name == "" {
		return ""
	}
	var parts []string
	for _, m := range []struct {
		mod   ui.Modifiers
		label string
	}{{ui.Ctrl, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}, {ui.Super, "Super"}} {
		if e.Mods&m.mod != 0 {
			parts = append(parts, m.label)
		}
	}
	return strings.Join(append(parts, name), "+")
}

func rangePercent(c *ui.Context, kit uikit.Kit, label string, value *float64, changed func()) {
	kit.SettingsLabel(c, fmt.Sprintf("%s · %.0f%%", label, *value))
	kit.Slider(c, value, 0, 100, label).FillWidth().Step(1).OnChange(changed)
}

const settingsCardWidth = 412

func settingsCard(c *ui.Context, kit uikit.Kit, title string, open *bool, content func()) {
	kit.SettingsSectionCard(c, title, open, func() {
		ui.Column(c).FillWidth().Gap(14).Padding(3, 0, 4, 0).Children(content)
	})
}

func settingsGroup(c *ui.Context, content func()) {
	ui.Column(c).FillWidth().Gap(6).Children(content)
}

func gestureSlider(c *ui.Context, kit uikit.Kit, label, unit string, target *int, low, high, step float64, changed func()) {
	settingsGroup(c, func() {
		kit.SettingsLabel(c, fmt.Sprintf("%s · %d %s", label, *target, unit))
		value := float64(*target)
		if kit.Slider(c, &value, low, high, label).FillWidth().Step(step).Changed() {
			*target = int(value)
			changed()
		}
	})
}

var interfaceFontChoices = sync.OnceValue(func() []uikit.SelectOption {
	choices := []uikit.SelectOption{{Value: "", Label: "跟随主题"}}
	for _, f := range ui.FontFamilies() {
		choices = append(choices, uikit.SelectOption{Value: f.Name, Label: f.Name, FontFamily: f.Name})
	}
	return choices
})

func (a *application) confirmRestoreSettings() {
	if a.dialogOpen {
		return
	}
	a.dialogOpen = true
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.window, Type: mygo.MessageQuestion, Title: "恢复初始设置",
		Message: "要恢复初始设置吗？", Detail: "文件架、文件标签与复制记录会保留。",
		Buttons: []string{"恢复", "取消"}, DefaultButton: 1, CancelButton: 1, DestructiveButtons: []int{0},
	})
	a.dialogOpen = false
	if err != nil {
		a.note(err.Error())
		return
	}
	if result.Button == 0 {
		a.restoreSettings()
	}
}

func (a *application) restoreSettings() {
	a.state.Preferences = defaultPreferences()
	a.idleSecondsDraft = strconv.Itoa(defaultIdleSeconds)
	a.recording = false
	a.shakeExpanded, a.shakeAppsExpanded = false, false
	a.shakeAppInput, a.shakeAppChoice = "", ""
	a.shakeAvailableApps = nil
	a.syncShake()
	a.syncClipboard()

	var issues []string
	if a.login {
		if err := mygo.App.SetOpenAtLogin(false); err != nil {
			a.login = mygo.App.OpenAtLogin()
			issues = append(issues, "无法关闭登录启动："+err.Error())
		} else {
			a.login = false
		}
	}
	if a.explorer {
		if err := setExplorer(false); err != nil {
			a.explorer = explorerEnabled()
			issues = append(issues, "无法关闭资源管理器命令："+err.Error())
		} else {
			a.explorer = false
		}
	}
	if a.window != nil {
		if !a.bindShortcut(a.state.Preferences.Shortcut) {
			a.state.Preferences.Shortcut = a.shortcut
			issues = append(issues, a.shortcutIssue)
		}
		a.applyMaterial()
		a.orbExpanded = false
		a.trackOrb(false)
		a.placeEdge()
	}
	a.save()
	if len(issues) == 0 {
		a.note("已恢复初始设置")
	} else {
		a.note("已恢复其余设置。" + strings.Join(issues, " · "))
	}
	a.invalidateShelf()
}
