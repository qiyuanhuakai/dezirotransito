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
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			button(c, kit, "刷新已打开的窗口", func() { a.shakeAvailableApps = visibleShakeApps() })
			button(c, kit, "选择应用文件…", a.chooseShakeApp)
		})
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			label := "可执行文件路径或命令"
			if runtime.GOOS == "darwin" {
				label = "应用路径或 Bundle ID"
			}
			field := kit.TextField(c, &a.shakeAppInput, label).Placeholder(label).Grow(1).MinWidth(0)
			submit := func() {
				if a.addShakeAppInput(a.shakeAppInput) {
					a.shakeAppInput = ""
				}
			}
			button(c, kit, "添加", submit)
			if field.Submitted() {
				submit()
			}
		})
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
					a.addShakeApp(app)
					break
				}
			}
			a.shakeAppChoice = ""
		}
	})
}

func (a *application) chooseShakeApp() {
	options := mygo.OpenDialogOptions{Parent: a.window, Title: "选择用于摇晃名单的应用"}
	switch runtime.GOOS {
	case "windows":
		options.Filters = []mygo.FileFilter{{Name: "Windows 应用", Extensions: []string{"exe"}}}
	case "darwin":
		options.Filters = []mygo.FileFilter{{Name: "macOS 应用", Extensions: []string{"app"}}}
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
		a.note("该应用已在当前名单")
		return
	}
	*rules = append(*rules, app)
	a.save()
	a.note("已添加 " + app.Name)
	a.invalidateShelf()
}

func shakeAppFromInput(input string) (shakeApp, error) {
	input = strings.Trim(strings.TrimSpace(input), "\"")
	if input == "" {
		return shakeApp{}, errors.New("请输入应用路径")
	}
	if runtime.GOOS == "darwin" && validBundleID(input) {
		return shakeApp{ID: input, Name: input}, nil
	}
	path := input
	if !filepath.IsAbs(path) {
		if strings.ContainsAny(path, "/\\") {
			return shakeApp{}, errors.New("请输入完整的应用路径")
		}
		resolved, err := exec.LookPath(path)
		if err != nil || !filepath.IsAbs(resolved) {
			return shakeApp{}, errors.New("未找到该应用，请检查路径")
		}
		path = resolved
	}
	path = filepath.Clean(path)
	if runtime.GOOS == "darwin" && strings.EqualFold(filepath.Ext(path), ".app") {
		if id := shakeAppBundleID(path); id != "" {
			return shakeApp{ID: id, Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))}, nil
		}
		return shakeApp{}, errors.New("无法读取该应用的 Bundle ID")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return shakeApp{}, errors.New("未找到该可执行文件")
	}
	name := filepath.Base(path)
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Ext(path), ".exe") {
			return shakeApp{}, errors.New("请选择 .exe 应用")
		}
	} else if info.Mode().Perm()&0111 == 0 {
		return shakeApp{}, errors.New("该文件没有可执行权限")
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
