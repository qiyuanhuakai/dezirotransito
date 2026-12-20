package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

//go:embed locales/en.json
var englishCatalog []byte

//go:embed locales/eo.json
var esperantoCatalog []byte

var appLanguage atomic.Pointer[map[string]string]
var catalogs = map[string]map[string]string{
	"en": decodeCatalog(englishCatalog),
	"eo": decodeCatalog(esperantoCatalog),
}

// Simplified Chinese is the source catalog. Messages use the same formatting
// arguments in all three languages.
func decodeCatalog(data []byte) map[string]string {
	var catalog map[string]string
	if err := json.Unmarshal(data, &catalog); err != nil {
		panic(fmt.Errorf("decode translation catalog: %w", err))
	}
	return catalog
}

func setLanguage(tag string) {
	catalog := catalogs[tag]
	appLanguage.Store(&catalog)
}

func tr(message string) string {
	if catalog := appLanguage.Load(); catalog != nil {
		if replacement, exists := (*catalog)[message]; exists {
			return replacement
		}
	}
	return message
}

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
