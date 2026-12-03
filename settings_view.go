package main

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) drawSettings(c *ui.Context, kit uikit.Kit) {
	p := &a.state.Preferences
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(0, 5, 0, 0).Gap(12).Children(func() {
			kit.SettingsSectionCard(c, "外观", nil, func() {
				kit.SettingsChoices(c, "界面材质", p.Material, []uikit.SelectOption{
					{Value: "macos", Label: "平白"}, {Value: "liquid-glass", Label: "液态玻璃"},
				}, true, false, func(value string) { p.Material = value; a.save() })
				kit.SettingsChoices(c, "明暗模式", p.Mode, []uikit.SelectOption{
					{Value: "system", Label: "跟随系统"}, {Value: "light", Label: "浅色"}, {Value: "dark", Label: "深色"},
				}, true, false, func(value string) { p.Mode = value; a.save() })
			})
			kit.SettingsSectionCard(c, "唤出方式", nil, func() {
				if kit.SettingsToggleField(c, &p.Shake, "摇晃唤出", "", a.shakeIssue, !a.canShake) {
					a.shakeOn.Store(p.Shake)
					a.save()
				}
				edgeLabel := "贴边接收"
				if !a.canEdge {
					edgeLabel = "贴边接收 · 当前桌面不可用"
				}
				kit.SettingsChoices(c, edgeLabel, p.Edge, []uikit.SelectOption{
					{Value: "left", Label: "左"}, {Value: "right", Label: "右"},
					{Value: "top", Label: "上"}, {Value: "bottom", Label: "下"}, {Value: "off", Label: "停用"},
				}, true, !a.canEdge, func(value string) {
					p.Edge = value
					a.placeEdge()
					a.save()
				})
				kit.SettingsFieldLabel(c, "全局快捷键", "", "")
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					kit.TextField(c, &a.shortcutDraft, "全局快捷键").Grow(1).MinWidth(50)
					button(c, kit, "应用", func() {
						if a.bindShortcut(a.shortcutDraft) {
							a.save()
						}
					})
					button(c, kit, "恢复默认", func() {
						a.shortcutDraft = "CmdOrCtrl+Shift+Space"
						if a.bindShortcut(a.shortcutDraft) {
							a.save()
						}
					})
				})
				if a.shortcutIssue != "" {
					ui.Text(c, a.shortcutIssue).FontSize(11).TextColor(c.Theme().Warning)
				} else if a.shortcutKeys != "" {
					ui.Text(c, "系统绑定 "+a.shortcutKeys).FontSize(11).TextColor(c.Theme().TextMuted)
				}
				if kit.SettingsToggleField(c, &a.login, "登录时启动", "", "", false) {
					if err := mygo.App.SetOpenAtLogin(a.login); err != nil {
						a.login = mygo.App.OpenAtLogin()
						a.note("无法更新登录项：" + err.Error())
					}
				}
			})
			kit.SettingsSectionCard(c, "文件架", nil, func() {
				if kit.SettingsToggleField(c, &p.Batches, "显示拖入批次", "", "", false) {
					a.save()
				}
				if kit.SettingsToggleField(c, &p.HideAfterDrag, "成功拖出后收起", "", "", false) {
					a.save()
				}
				if kit.SettingsToggleField(c, &p.RemoveAfterDrag, "成功拖出后移除引用", "", "", false) {
					a.save()
				}
			})
			if runtime.GOOS == "windows" {
				kit.SettingsSectionCard(c, "增强复制", nil, func() {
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
				button(c, kit, "退出应用", mygo.App.Quit)
			})
		})
	})
}
