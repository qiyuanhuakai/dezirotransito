package app

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

var feedbackIcon = fileGlyph("M4 4 H20 V16 H10 L5 20 V16 H4 Z M8 9 H16 M8 12 H13")

func (a *application) drawSettings(kit desktopKit) {
	c := ui.Current()
	p := &a.state.Preferences
	tabs := []patterns.SelectOption{{Value: "entry", Label: tr("唤出")}, {Value: "shelf", Label: tr("文件架")}, {Value: "look", Label: tr("外观")}}
	if runtime.GOOS == "windows" {
		tabs = append(tabs, patterns.SelectOption{Value: "copy", Label: tr("复制")})
	}
	tabs = append(tabs, patterns.SelectOption{Value: "system", Label: tr("系统")})
	if a.settingsTab == "" {
		a.settingsTab = "entry"
	}
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(settingsCardWidth), s.AlignSelf(s.Center), s.Margin(0, 0, 3, 0)).Children(func() {
		width := c.Size().Get().Width
		selectTab := func(value string) {
			if value != "shelf" {
				a.storage.leave()
			}
			a.recording = false
			a.recordingShelf = ""
			a.settingsTab = value
			a.invalidateShelf()
		}
		if width < 380 || tr("设置") != "设置" {
			tab := ui.NewSignal(a.settingsTab)
			kit.Inputs().Select(c, tab, tr("设置分类"), tabs, false).Style(s.Width(s.Fill), s.MinWidth(0))
			whenChanged(tab, selectTab)
		} else {
			settingsChoices(kit, tr("设置分类"), a.settingsTab, tabs, true, false, selectTab)
		}
	})
	scroll := ui.ScrollView().Key(a.settingsTab).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	a.keepScroll(scroll, "settings-"+a.settingsTab)
	scroll.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(settingsCardWidth), s.AlignSelf(s.Center), s.Padding(4, 4, 10, 4), s.Gap(14)).Children(func() {
			switch a.settingsTab {
			case "look":
				settingsCard(kit, tr("外观"), nil, func() {
					a.drawLanguage(kit)
					settingsGroup(func() {
						kit.Form().Label(ui.Current(), tr("界面材质"))
						options := make([]patterns.SelectOption, 0, len(shelfThemes))
						for _, preset := range shelfThemes {
							options = append(options, patterns.SelectOption{Value: preset.id, Label: tr(preset.label)})
						}
						material := ui.NewSignal(themeByID(p.Material).id)
						kit.Inputs().Select(c, material, tr("界面材质"), options, false).Style(s.Width(s.Fill), s.MinWidth(0))
						whenChanged(material, func(value string) {
							p.Material = value
							a.applyMaterial()
							a.refreshEdgeAppearance()
							a.save()
						})
					})
					switch {
					case a.lowMemoryRenderer && (p.Material == "cove" || p.Material == "liquid-glass"):
						ui.Text(tr("低内存软件渲染已关闭窗口透明和磨砂效果。")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					case p.Material == "cove":
						settingsGroup(func() {
							percentSlider(kit, tr("背景不透明度"), kit.coveOpacity, &p.CoveOpacity, a.save)
							if kit.coveOpacity == nil {
								ui.Text(tr("当前使用不透明背景。系统允许模糊效果时，此设置生效。")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							}
						})
					case p.Material == "liquid-glass":
						settingsGroup(func() { percentSlider(kit, tr("玻璃底色不透明度"), nil, &p.SurfaceOpacity, a.save) })
						if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
							settingToggle(kit, &p.FrostedGlass, tr("磨砂背景"), "", tr("启用系统模糊效果。关闭后可透过玻璃看到桌面细节。"), false, func() {
								a.applyMaterial()
								a.save()
							})
						}
					}
					settingsGroup(func() {
						kit.Form().Label(ui.Current(), tr("明暗模式"))
						settingsChoices(kit, tr("明暗模式"), p.Mode, []patterns.SelectOption{
							{Value: "system", Label: tr("系统")}, {Value: "light", Label: tr("浅色")}, {Value: "dark", Label: tr("深色")},
						}, true, false, func(value string) { p.Mode = value; a.syncAppearanceMode(); a.refreshEdgeAppearance(); a.save() })
					})
				})
				settingsCard(kit, tr("字体"), nil, func() {
					settingsGroup(func() {
						kit.Form().Label(ui.Current(), tr("界面字体"))
						kit.Inputs().SearchSelect(c, patterns.SearchSelectOptions{
							Label: tr("选择界面字体"), Placeholder: tr("搜索本机字体"), NoMatches: tr("没有匹配的字体"),
							Value: ui.NewSignal(p.InterfaceFont), Choices: localizedFontChoices(),
							OnChange: func(value string) {
								p.InterfaceFont = value
								a.save()
								a.refreshEdgeAppearance()
							},
						})
					})
				})
			case "system":
				a.drawSystemSettings(kit)
			case "entry":
				settingsCard(kit, tr("唤出文件架"), nil, func() {
					settingToggle(kit, &p.Shake, tr("摇晃唤出"), "", a.shakeIssue, !a.canShake, func() {
						a.syncShake()
						a.save()
					})
					a.drawHotkey(kit)
				})
				if p.Shake && a.canShake {
					settingsCard(kit, tr("摇晃参数"), &a.shakeExpanded, func() {
						cfg := &p.ShakeGesture
						changed := func() { a.syncShake(); a.save() }
						gestureSlider(kit, tr("单程最小距离"), "px", &cfg.Leg, 12, 100, 1, changed)
						gestureSlider(kit, tr("最少折返次数"), tr("次"), &cfg.Turns, 2, 6, 1, changed)
						gestureSlider(kit, tr("识别时限"), "ms", &cfg.WindowMS, 250, 1800, 10, changed)
						gestureSlider(kit, tr("触发后冷却"), "ms", &cfg.CooldownMS, 0, 3000, 50, changed)
						button(kit, tr("恢复默认参数"), func() { *cfg = defaultShakeGesture(); changed() }).Style(s.AlignSelf(s.Start))
					})
				}
				if p.Shake && a.canShake && shakeAppFilteringAvailable() {
					a.drawShakeAppFilter(kit)
				}
				settingsCard(kit, tr("贴边接收"), nil, func() {
					a.edgePreview()
					hint := tr("选择浮球停靠的屏幕边缘。鼠标停留会展开浮球，拖入文件可直接暂存。")
					if !a.canEdge {
						hint = tr("当前桌面无法放置边缘浮球。")
					}
					ui.Text(hint).Style(s.FontSize(12), s.Margin(5, 0, 7, 0), s.TextColor(s.Palette.TextMuted))
					settingsChoices(kit, tr("浮球位置"), p.Edge, []patterns.SelectOption{
						{Value: "left", Label: tr("左侧")}, {Value: "right", Label: tr("右侧")}, {Value: "top", Label: tr("顶部")}, {Value: "bottom", Label: tr("底部")}, {Value: "off", Label: tr("关闭")},
					}, false, !a.canEdge, func(value string) { p.Edge = value; a.orbExpanded = false; a.trackOrb(false); a.placeEdge(); a.save() })
					if p.Edge != "off" && a.canEdge {
						showRing := !p.DisableOrbRing
						settingToggle(kit, &showRing, tr("悬停展开半环"), "", "", false, func() {
							p.DisableOrbRing = !showRing
							a.orbGeneration++
							a.orbExpanded, a.orbPointed = false, false
							a.placeEdge()
							a.save()
						})
						label := tr("沿边水平位置")
						if p.Edge == "left" || p.Edge == "right" {
							label = tr("沿边垂直位置")
						}
						percentSlider(kit, label, nil, &p.EdgeOffset, func() { a.placeEdge(); a.save() })
					}
				})

			case "shelf":
				settingsCard(kit, tr("启动与收起"), nil, func() {
					settingToggle(kit, &p.SilentStart, tr("静默启动"), "", tr("启动时先收起文件架，可从托盘、浮球或快捷键唤出。"), false, func() {
						a.save()
					})
					settingToggle(kit, &p.HideTray, tr("隐藏托盘图标"), "", "", false, func() {
						if err := a.syncTray(); err != nil {
							a.note(tr("当前桌面未显示托盘入口"))
						}
						a.save()
					})
					settingToggle(kit, &a.login, tr("登录时启动"), "", "", false, func() {
						if err := mygo.App.SetOpenAtLogin(a.login); err != nil {
							a.login = mygo.App.OpenAtLogin()
							a.note(tr("无法更新登录项：") + err.Error())
						}
					})
				})
				settingsCard(kit, tr("文件架"), nil, func() {
					settingToggle(kit, &p.CollectCopies, tr("复制文件时自动收纳"), "", tr("仅收纳新复制的本地文件和文件夹。"), false, func() {
						a.syncClipboard()
						a.save()
					})
					settingToggle(kit, &p.Batches, tr("显示拖入批次"), tr("关于批次"), tr("同一次拖入的项目会显示相同批次编号。"), false, func() {
						a.save()
					})
					settingToggle(kit, &p.HideAfterDrag, tr("成功拖出后收起"), "", "", false, func() {
						a.save()
					})
					settingToggle(kit, &p.RemoveAfterDrag, tr("成功拖出后移除引用"), tr("关于移除"), tr("从文件架移除后，原文件仍保留在磁盘上。"), false, func() {
						a.save()
					})
				})
				settingsCard(kit, tr("副本"), nil, func() {
					settingToggle(kit, &p.KeepOnAdd, tr("手动收纳时保留副本"), "", tr("新加入文件架的文件和文件夹会占用额外空间。剪贴板自动收纳仍只保存引用。"), false, a.save)
					settingToggle(kit, &p.KeepOnNewTag, tr("新标签默认保留副本"), "", tr("不改变已有标签。可在标签管理中为每个标签单独开关。"), false, a.save)
					a.drawCopyStorage(kit)
				})
				settingsCard(kit, tr("迷你文件架"), nil, func() {
					limit := p.miniIconLimit()
					gestureSlider(kit, tr("文件图标上限"), tr("个"), &limit, 1, maxMiniIconLimit, 1, func() {
						p.MiniIconLimit = limit
						a.save()
					})
				})
				a.drawShelfBindings(kit)
			case "copy":
				settingsCard(kit, tr("智能并行引擎"), nil, func() {
					mode := "iocp"
					if p.KernelChunks {
						mode = "chunk"
					}
					kit.Form().Label(ui.Current(), tr("数据通路"))
					settingsChoices(kit, tr("数据通路"), mode, []patterns.SelectOption{{Value: "iocp", Label: tr("独立 IOCP 读写")}, {Value: "chunk", Label: tr("内核分块")}}, true, false, func(v string) { p.KernelChunks = v == "chunk"; a.save() })
					if !p.KernelChunks {
						window := "fixed"
						if p.AdaptiveIOCP {
							window = "adaptive"
						}
						kit.Form().Label(ui.Current(), tr("单个大文件"))
						settingsChoices(kit, tr("单个大文件"), window, []patterns.SelectOption{
							{Value: "fixed", Label: tr("固定窗口")}, {Value: "adaptive", Label: tr("动态请求")},
						}, true, false, func(v string) { p.AdaptiveIOCP = v == "adaptive"; a.save() })
						ui.Text(tr("单独复制至少 2 GiB 的普通文件到快速本地 NTFS 卷时，动态请求会实测并调整请求大小。文件达到 8 GiB 时可试用 64 MiB 在途窗口。")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						return
					}
					settingsGroup(func() {
						kit.Form().Label(ui.Current(), tr("大文件在途窗口上限"))
						settingsChoices(kit, tr("大文件在途窗口上限"), p.WindowMode, []patterns.SelectOption{
							{Value: "64", Label: "64 MiB"}, {Value: "256", Label: "256 MiB"},
							{Value: "512", Label: "512 MiB"}, {Value: "1024", Label: "1 GiB"},
							{Value: "adaptive", Label: tr("自动上探")},
						}, false, false, func(value string) { p.WindowMode = value; a.save() })
						ui.Text(tr("快速本地盘复制 1 GiB 及以上文件时可扩宽。默认 64 MiB，实际窗口受文件大小和可用内存限制。自动上探最高 1 GiB。")).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
				})
				settingsCard(kit, tr("增强复制"), nil, func() {
					settingToggle(kit, &a.explorer, tr("资源管理器增强粘贴命令"), "", tr("在文件夹空白处打开右键菜单。"), false, func() {
						if err := setExplorer(a.explorer); err != nil {
							a.explorer = explorerEnabled()
							a.note(tr("无法更新资源管理器命令：") + err.Error())
						}
					})
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.PaddingEnd(8), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("v"+Version).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				if a.settingsTab == "system" {
					glyphButton(kit, feedbackIcon, tr("问题反馈"), false, false, 32).OnClick(func() {
						mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/issues/new")
					})
					glyphButton(kit, undoIcon, tr("恢复初始设置"), false, false, 32).OnClick(func() {
						a.restoreSettingsOpen = true
						a.invalidateShelf()
					})
				}
			})
		})
	})
}

func (a *application) edgePreview() {
	side := a.state.Preferences.Edge
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
		ui.Box().Style(s.Width(84), s.Height(46), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
			if side == "off" {
				return
			}
			orb := ui.Box().Style(s.Position(s.Absolute), s.Background(s.Palette.Accent), s.Radius(3))
			switch side {
			case "top":
				orb.Style(s.Width(14), s.Height(4), s.Left(float32(a.state.Preferences.EdgeOffset)*.70), s.Top(0))
			case "bottom":
				orb.Style(s.Width(14), s.Height(4), s.Left(float32(a.state.Preferences.EdgeOffset)*.70), s.Bottom(0))
			case "left":
				orb.Style(s.Width(4), s.Height(14), s.Left(0), s.Top(float32(a.state.Preferences.EdgeOffset)*.32))
			default:
				orb.Style(s.Width(4), s.Height(14), s.Right(0), s.Top(float32(a.state.Preferences.EdgeOffset)*.32))
			}
		})
		label := map[string]string{"left": tr("左侧浮球"), "right": tr("右侧浮球"), "top": tr("顶部浮球"), "bottom": tr("底部浮球"), "off": tr("浮球已关闭")}
		ui.Text(label[side]).Style(s.FontWeight(600), s.FontSize(13))
	})
}

func (a *application) drawHotkey(kit desktopKit) {
	kit.Shortcuts().Row(ui.Current(), tr("全局快捷键"), patterns.ShortcutRowOptions{
		Description: tr("点击键帽后按下新的组合键。Esc 取消录入。"), HelpLabel: tr("如何更改快捷键"),
		Error: a.shortcutIssue, ClearLabel: tr("清除绑定"), OnClear: func() {
			if a.bindShortcut("") {
				a.recording = false
				a.recordingShelf = ""
				a.save()
			}
		},
	}, func() {
		modifier := "Ctrl"
		if runtime.GOOS == "darwin" {
			modifier = "Cmd"
		}
		value := strings.ReplaceAll(a.state.Preferences.Shortcut, "CmdOrCtrl", modifier)
		key := kit.shortcutBinding(ui.Current(), tr("录入全局快捷键"), value, tr("按下组合键"), a.recording, false)
		key.OnClick(func() { a.recording = !a.recording; a.invalidateShelf() })
		if a.recording {
			key.AutoFocus().OnKey(func(ev ui.KeyEvent) bool {
				if ev.Repeat {
					return false
				}
				if ev.Key == ui.KeyEscape {
					a.recording = false
					a.recordingShelf = ""
					a.invalidateShelf()
					return true
				}
				next := shortcutChord(ev)
				if next != "" {
					if a.bindShortcut(next) {
						a.save()
					}
					a.recording = false
					a.recordingShelf = ""
					a.invalidateShelf()
				}
				return true
			})
		}
	})
	if a.shortcutKeys != "" {
		ui.Text(tr("系统绑定 ")+a.shortcutKeys).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	}
	if a.state.Preferences.Shortcut != "CmdOrCtrl+Shift+Space" {
		button(kit, tr("恢复默认快捷键"), func() {
			if a.bindShortcut("CmdOrCtrl+Shift+Space") {
				a.recording = false
				a.recordingShelf = ""
				a.save()
			}
		}).Style(s.AlignSelf(s.Start))
	}
}

func shortcutChord(e ui.KeyEvent) string {
	k := e.Key
	if k == ui.KeyUnknown {
		k = e.Physical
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
		name = map[ui.Key]string{ui.KeyEscape: "Esc", ui.KeySpace: "Space", ui.KeyTab: "Tab", ui.KeyEnter: "Enter", ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete", ui.KeyInsert: "Insert", ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown", ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down", ui.KeyPeriod: ".", ui.KeyComma: ",", ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeySlash: "/", ui.KeyBackslash: "\\", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeySemicolon: ";", ui.KeyQuote: "'", ui.KeyBackquote: "`"}[k]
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

func percentSlider(kit desktopKit, label string, level *ui.Signal[float64], value *float64, changed func()) {
	if level == nil {
		level = ui.NewSignal(*value)
	}
	ui.Text(func() string { return fmt.Sprintf("%s · %.0f%%", label, level.Get()) })
	settingsSlider(kit, level, label, 0, 100, 1, func(next float64) { *value = next; changed() })
}

const settingsCardWidth = 412

func settingsCard(kit desktopKit, title string, open *bool, content func()) {
	var expanded *ui.Signal[bool]
	if open != nil {
		expanded = boundField(open)
	}
	kit.Form().Section(ui.Current(), title, expanded, nil, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(14), s.Padding(3, 0, 4, 0)).Children(content)
	})
}

func settingsGroup(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(content)
}

func gestureSlider(kit desktopKit, label, unit string, target *int, low, high, step float64, changed func()) {
	settingsGroup(func() {
		level := ui.NewSignal(float64(*target))
		ui.Text(func() string { return fmt.Sprintf("%s · %d %s", label, int(level.Get()), unit) })
		settingsSlider(kit, level, label, low, high, step, func(next float64) { *target = int(next); changed() })
	})
}

func settingsSlider(kit desktopKit, level *ui.Signal[float64], label string, low, high, step float64, commit func(float64)) {
	initial, held := level.Peek(), false
	apply := func() {
		if next := level.Peek(); next != initial {
			initial = next
			commit(next)
		}
	}
	kit.Inputs().Slider(level, low, high, step, label).Style(s.Width(s.Fill)).OnPress(func(down bool) {
		held = down
		if !held {
			apply()
		}
	})
	ui.Watch(level.Get, func(_, _ float64) {
		if !held {
			apply()
		}
	})
}

func settingsChoices(kit desktopKit, label, active string, options []patterns.SelectOption, segmented, disabled bool, choose func(string)) {
	choices := make([]controls.RadioOption, len(options))
	for i, opt := range options {
		choices[i] = controls.RadioOption{Value: opt.Value, Label: opt.Label, Disabled: opt.Disabled}
	}
	kit.Form().Choices(ui.Current(), label, func() string { return active }, choices, segmented, func() bool { return disabled }, choose)
}

func settingToggle(kit desktopKit, value *bool, label, help, description string, disabled bool, changed func()) {
	on := ui.NewSignal(*value)
	kit.Form().ToggleField(ui.Current(), patterns.FormRowOptions{Last: true}, on, label, help, description, func() bool { return disabled })
	whenChanged(on, func(next bool) {
		*value = next
		changed()
	})
}

var interfaceFontChoices = sync.OnceValue(func() []patterns.SelectOption {
	choices := []patterns.SelectOption{{Value: "", Label: "跟随主题"}}
	for _, f := range ui.FontFamilies() {
		choices = append(choices, patterns.SelectOption{Value: f.Name, Label: f.Name, FontFamily: f.Name})
	}
	return choices
})

func localizedFontChoices() []patterns.SelectOption {
	choices := interfaceFontChoices()
	label := tr(choices[0].Label)
	if label == choices[0].Label {
		return choices
	}
	localized := slices.Clone(choices)
	localized[0].Label = label
	return localized
}

func (a *application) drawRestoreConfirmation(kit desktopKit) {
	kit.Dialogs().Confirmation(ui.Current(), boundField(&a.restoreSettingsOpen), patterns.ConfirmationOptions{
		DialogViewOptions: patterns.DialogViewOptions{Title: tr("恢复初始设置"), CloseLabel: tr("取消")},
		Message:           tr("要恢复初始设置吗？") + "\n" + tr("文件架、文件标签与复制记录会保留。"),
		CancelLabel:       tr("取消"),
		ConfirmLabel:      tr("恢复"),
		Confirm: func() {
			a.restoreSettingsOpen = false
			a.restoreSettings()
		},
	})
}

func (a *application) restoreSettings() {
	previousChannel := a.state.Preferences.updateChannel(Version)
	a.state.Preferences = defaultPreferences()
	a.idleSecondsDraft = strconv.Itoa(defaultIdleSeconds)
	a.recording = false
	a.shakeExpanded, a.shakeAppsExpanded = false, false
	a.shakeAppInput, a.shakeAppChoice = "", ""
	a.shakeAvailableApps = nil
	a.syncShake()
	a.syncClipboard()
	if a.state.Preferences.updateChannel(Version) != previousChannel {
		a.updateChannelChanged()
	} else {
		a.scheduleUpdates()
	}

	var issues []string
	if a.started {
		if err := a.syncTray(); err != nil {
			issues = append(issues, tr("当前桌面未显示托盘入口"))
		}
	}
	if a.login {
		if err := mygo.App.SetOpenAtLogin(false); err != nil {
			a.login = mygo.App.OpenAtLogin()
			issues = append(issues, tr("无法关闭登录启动：")+err.Error())
		} else {
			a.login = false
		}
	}
	if a.explorer {
		if err := setExplorer(false); err != nil {
			a.explorer = explorerEnabled()
			issues = append(issues, tr("无法关闭资源管理器命令：")+err.Error())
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
		a.note(tr("已恢复初始设置"))
	} else {
		a.note(tr("已恢复其余设置。") + strings.Join(issues, " · "))
	}
	a.invalidateShelf()
}
