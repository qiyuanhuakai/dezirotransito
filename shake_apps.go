package main

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type shakeApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (p *preferences) shakeAppList() *[]shakeApp {
	if p.ShakeAppMode == "allow" {
		return &p.ShakeAllow
	}
	return &p.ShakeBlock
}

func (a *application) shakeAppAllowed() bool {
	p := &a.state.Preferences
	if !shakeAppFilteringAvailable() || (p.ShakeAppMode != "allow" && p.ShakeAppMode != "block") {
		return true
	}
	return p.allowsShakeApp(foregroundShakeApp())
}

func (p *preferences) allowsShakeApp(id string) bool {
	if p.ShakeAppMode != "allow" && p.ShakeAppMode != "block" {
		return true
	}
	found := id != "" && slices.ContainsFunc(*p.shakeAppList(), func(app shakeApp) bool { return app.ID == id })
	if p.ShakeAppMode == "allow" {
		return found
	}
	return !found
}

func (a *application) drawShakeAppFilter(c *ui.Context, kit uikit.Kit) {
	p := &a.state.Preferences
	settingsCard(c, kit, "摇晃唤出的应用名单", &a.shakeAppsExpanded, func() {
		mode := p.ShakeAppMode
		if mode == "" {
			mode = "off"
		}
		kit.SettingsChoices(c, "应用名单模式", mode, []uikit.SelectOption{
			{Value: "off", Label: "不限应用"}, {Value: "allow", Label: "白名单"}, {Value: "block", Label: "黑名单"},
		}, true, false, func(s string) { p.ShakeAppMode = s; a.save() })
		if mode == "off" {
			return
		}
		rules := p.shakeAppList()
		for _, app := range *rules {
			ui.Row(c.Key(app.ID)).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, app.Name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(app.ID)
				kit.IconButton(c, "clear", "移除规则 · "+app.Name, false, false).OnClick(func() {
					*rules = slices.DeleteFunc(*rules, func(r shakeApp) bool { return r.ID == app.ID })
					a.save()
				})
			})
		}
		button(c, kit, "刷新已打开的窗口", func() { a.shakeAvailableApps = visibleShakeApps() }).AlignSelf(ui.Start)
		if a.shakeAvailableApps == nil {
			return
		}
		options := make([]uikit.SelectOption, 0, len(a.shakeAvailableApps))
		for _, item := range a.shakeAvailableApps {
			if !slices.ContainsFunc(*rules, func(r shakeApp) bool { return r.ID == item.ID }) {
				options = append(options, uikit.SelectOption{Value: item.ID, Label: item.Name})
			}
		}
		if _, changed := kit.WithSurfaceOpacity(100).SearchSelect(c, uikit.SearchSelectOptions{
			Label: "从系统窗口添加应用", Placeholder: "从已打开的窗口添加", NoMatches: "没有可添加的窗口",
			Value: &a.shakeAppChoice, Choices: options,
		}); changed {
			for _, app := range a.shakeAvailableApps {
				if a.shakeAppChoice == app.ID {
					committed := append(*rules, app)
					*rules = committed
					a.save()
					break
				}
			}
			a.shakeAppChoice = ""
		}
	})
}
