package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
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

func (a *application) drawShakeAppFilter(kit desktopKit) {
	c := ui.Current()
	p := &a.state.Preferences
	settingsCard(kit, tr("摇晃唤出的应用名单"), &a.shakeAppsExpanded, func() {
		mode := p.ShakeAppMode
		if mode == "" {
			mode = "off"
		}
		settingsChoices(kit, tr("应用名单模式"), mode, []patterns.SelectOption{
			{Value: "off", Label: tr("不限应用")}, {Value: "allow", Label: tr("白名单")}, {Value: "block", Label: tr("黑名单")},
		}, true, false, func(s string) { p.ShakeAppMode = s; a.save() })
		if mode == "off" {
			return
		}
		rules := p.shakeAppList()
		for _, app := range *rules {
			ui.Row().Key(app.ID).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(app.Name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…")).Tooltip(app.ID)
				kit.Form().RemoveButton(c, tr("移除规则 · ")+app.Name, true, false).OnClick(func() {
					*rules = slices.DeleteFunc(*rules, func(r shakeApp) bool { return r.ID == app.ID })
					a.save()
				})
			})
		}
		width := c.Size().Get().Width
		narrow := width < 412
		action := func(label string, run func()) {
			b := button(kit, label, run).Style(style.MinWidth(0)).Tooltip(label)
			if narrow {
				b.Style(style.Width(style.Fill))
			} else {
				b.Style(style.Grow(1))
			}
		}
		settingsActionLine(narrow).Children(func() {
			action(tr("刷新已打开的窗口"), func() { a.shakeAvailableApps = visibleShakeApps(); a.invalidateShelf() })
			action(tr("选择应用文件…"), a.chooseShakeApp)
		})
		settingsActionLine(narrow).Children(func() {
			label := tr("可执行文件路径或命令")
			if runtime.GOOS == "darwin" {
				label = tr("应用路径或 Bundle ID")
			}
			value := boundField(&a.shakeAppInput)
			field := a.themeControls().Field(c, value, controls.FieldOptions{Label: label, Placeholder: label})
			field.Style(style.MinWidth(0))
			if narrow {
				field.Style(style.Width(style.Fill))
			} else {
				field.Style(style.Grow(1))
			}
			submit := func() {
				if a.addShakeAppInput(value.Peek()) {
					a.shakeAppInput = ""
					value.Set("")
				}
			}
			action(tr("添加"), submit)
			field.OnKey(func(event ui.KeyEvent) bool {
				if event.Key != ui.KeyEnter || event.Mods != 0 || event.Repeat {
					return false
				}
				submit()
				return true
			})
		})
		if a.shakeAvailableApps == nil {
			return
		}
		options := make([]patterns.SelectOption, 0, len(a.shakeAvailableApps))
		for _, item := range a.shakeAvailableApps {
			if !slices.ContainsFunc(*rules, func(r shakeApp) bool { return r.ID == item.ID }) {
				options = append(options, patterns.SelectOption{Value: item.ID, Label: item.Name})
			}
		}
		kit.Inputs().SearchSelect(c, patterns.SearchSelectOptions{
			Label: tr("从系统窗口添加应用"), Placeholder: tr("从已打开的窗口添加"), NoMatches: tr("没有可添加的窗口"),
			Value: ui.NewSignal(""), Choices: options,
			OnChange: func(value string) {
				for _, app := range a.shakeAvailableApps {
					if value == app.ID {
						a.addShakeApp(app)
						break
					}
				}
			},
		})
	})
}

func settingsActionLine(narrow bool) ui.Element {
	if narrow {
		return ui.Column().Style(style.Width(style.Fill), style.Gap(6))
	}
	return ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center))
}

func (a *application) chooseShakeApp() {
	options := mygo.OpenDialogOptions{Parent: a.window, Title: tr("选择用于摇晃名单的应用")}
	switch runtime.GOOS {
	case "windows":
		options.Filters = []mygo.FileFilter{{Name: tr("Windows 应用"), Extensions: []string{"exe"}}}
	case "darwin":
		options.Filters = []mygo.FileFilter{{Name: tr("macOS 应用"), Extensions: []string{"app"}}}
		options.DefaultPath = "/Applications"
	}
	paths, err := a.openFileDialog(options)
	if err != nil {
		a.note(err.Error())
		return
	}
	if len(paths) > 0 {
		a.addShakeAppInput(paths[0])
	}
}

func (a *application) addShakeAppInput(input string) bool {
	app, err := shakeAppFromInput(input)
	if err != nil {
		a.note(err.Error())
		return false
	}
	a.addShakeApp(app)
	return true
}

func (a *application) addShakeApp(app shakeApp) {
	rules := a.state.Preferences.shakeAppList()
	if slices.ContainsFunc(*rules, func(rule shakeApp) bool { return rule.ID == app.ID }) {
		a.note(tr("该应用已在当前名单"))
		return
	}
	*rules = append(*rules, app)
	a.save()
	a.note(tr("已添加 ") + app.Name)
	a.invalidateShelf()
}

func shakeAppFromInput(input string) (shakeApp, error) {
	input = strings.Trim(strings.TrimSpace(input), "\"")
	if input == "" {
		return shakeApp{}, errors.New(tr("请输入应用路径"))
	}
	if runtime.GOOS == "darwin" && validBundleID(input) {
		return shakeApp{ID: input, Name: input}, nil
	}
	path := input
	if !filepath.IsAbs(path) {
		if strings.ContainsAny(path, "/\\") {
			return shakeApp{}, errors.New(tr("请输入完整的应用路径"))
		}
		resolved, err := exec.LookPath(path)
		if err != nil || !filepath.IsAbs(resolved) {
			return shakeApp{}, errors.New(tr("未找到该应用，请检查路径"))
		}
		path = resolved
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "darwin" && strings.EqualFold(filepath.Ext(path), ".app") {
		if id := shakeAppBundleID(path); id != "" {
			return shakeApp{ID: id, Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))}, nil
		}
		return shakeApp{}, errors.New(tr("无法读取该应用的 Bundle ID"))
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return shakeApp{}, errors.New(tr("未找到该可执行文件"))
	}
	name := filepath.Base(path)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Ext(path), ".exe") {
			return shakeApp{}, errors.New(tr("请选择 .exe 应用"))
		}
	} else if info.Mode().Perm()&0111 == 0 {
		return shakeApp{}, errors.New(tr("该文件没有可执行权限"))
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return shakeApp{ID: pathKey(path), Name: name}, nil
}

func validBundleID(id string) bool {
	if strings.Count(id, ".") < 1 {
		return false
	}
	parts := strings.Split(id, ".")
	for _, part := range parts {
		if part == "" || strings.ContainsFunc(part, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-')
		}) {
			return false
		}
	}
	return true
}
