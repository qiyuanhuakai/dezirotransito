package app

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/dezirotransito/locales"
)

func tr(message string) string { return locales.Translate(message) }
func setLanguage(tag string)   { locales.SetLanguage(tag) }

func (a *application) drawLanguage(kit desktopKit) {
	value := a.languageChoice
	options := []patterns.SelectOption{
		{Value: "", Label: tr("跟随系统")},
		{Value: "zh-Hans", Label: "简体中文"},
		{Value: "en", Label: "English"},
		{Value: "eo", Label: "Esperanto"},
	}
	settingsGroup(func() {
		kit.Form().Label(ui.Current(), tr("语言"))
		next := ui.NewSignal(value)
		kit.Inputs().Select(ui.Current(), next, tr("语言"), options, false).Style(style.Width(style.Fill), style.MinWidth(0))
		whenChanged(next, func(next string) {
			a.languageChoice = next
			mygo.App.SetLocale(next)
		})
	})
}

func (a *application) setMacAppMenu() {
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Label: appName, Submenu: []*mygo.MenuItem{{Label: tr("退出 ") + appName, Role: mygo.RoleQuit}}},
		}))
	}
}

func (a *application) newTrayMenu() *mygo.Menu {
	actions := a.trayActions()
	items := make([]*mygo.MenuItem, 0, len(actions))
	for _, action := range actions {
		items = append(items, &mygo.MenuItem{
			Label: action.Label, Click: func(*mygo.MenuItem, *mygo.Window) { action.Run() },
		})
	}
	return mygo.NewMenu(items)
}
