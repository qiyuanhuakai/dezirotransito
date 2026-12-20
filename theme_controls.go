package main

import (
	"bytes"
	"encoding/json"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/desktop"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themes"
)

// The scrollable layout and shelf menus need icons and persistent scrollbars
// that controls.Menu doesn't expose. Reuse the opaque menu paint from the
// same embedded recipe while MyGo handles placement and keyboard input.
type menuRecipe struct {
	Colors struct{ MenuBorder string }
	Tokens struct {
		PopupFallback string
		BorderWidth   float32
	}
	Recipes struct {
		Menu, MenuItem struct{ Default struct{ Radius float32 } }
	}
}

type builtinControls struct {
	controls.CompiledTheme
	Modes map[string]menuRecipe
}

type themedControls struct {
	controls.Kit
	mode string
	menu menuRecipe
}

// Keep the original recipe intact so Native can select its desktop design.
func controlTheme(name string) func() builtinControls {
	return sync.OnceValue(func() builtinControls {
		data, err := themes.Read(name)
		if err != nil {
			panic(err)
		}
		theme, err := controls.ReadCompiledTheme(bytes.NewReader(data))
		if err != nil {
			panic(err)
		}
		result := builtinControls{CompiledTheme: theme}
		if err := json.Unmarshal(data, &result); err != nil {
			panic(err)
		}
		return result
	})
}

var plainControls = controlTheme("macos")
var glassControls = controlTheme("liquid-glass")

func (a *application) themeControls() themedControls {
	p := &a.state.Preferences
	source := plainControls
	if p.Material == "liquid-glass" {
		source = glassControls
	}
	mode := "light"
	if a.appearanceMode() == "dark" {
		mode = "dark"
	}
	preset := source()
	kit, err := preset.Kit(mode)
	if err != nil {
		panic(err)
	}
	if p.Material == "liquid-glass" {
		kit = kit.WithSurfaceOpacity(int(p.SurfaceOpacity))
	}
	return themedControls{Kit: kit.WithInterfaceFont(p.InterfaceFont), mode: mode, menu: preset.Modes[mode]}
}

// Keep the Native patterns local to this window. Each group is built at most
// once per view, even when a list draws many rows and toolbar buttons.
type desktopKit struct {
	controls.Kit
	styles  desktop.Styles
	Form    func() *patterns.Form
	Inputs  func() *patterns.Inputs
	Cards   func() *patterns.Cards
	Dialogs func() *patterns.Dialogs
	Toolbar func() *patterns.Toolbar
}

func (a *application) appearance() (desktopKit, s.Color) {
	c := ui.Current()
	p := a.state.Preferences
	kit := a.themeControls()
	palette := kit.Theme(c)
	c.SetTheme(palette)
	prefs := c.Preferences()
	glass := p.Material == "liquid-glass" && !prefs.ReduceTransparency && !prefs.HighContrast
	// Native supplies the window tint and control blur. The host owns the
	// desktop blur switch and the user's independent window opacity.
	fill := kit.DesktopWindow(glass).Fill
	background := s.RGB(fill[0], fill[1], fill[2])
	if glass {
		background = background.Alpha(float32(p.SurfaceOpacity) / 100)
	} else if prefs.HighContrast {
		background = palette.Background
	}
	styles := desktop.FromRecipe(kit.Kit, theme.Select(kit.mode), desktop.Options{InterfaceFont: p.InterfaceFont}, nil)
	return desktopKit{
		Kit:     kit.Kit,
		styles:  styles,
		Form:    sync.OnceValue(styles.Form),
		Inputs:  sync.OnceValue(styles.Inputs),
		Cards:   sync.OnceValue(styles.Cards),
		Dialogs: sync.OnceValue(styles.Dialogs),
		Toolbar: sync.OnceValue(styles.Toolbar),
	}, background
}

func (k desktopKit) Shortcuts() patterns.Shortcuts { return k.Form().Shortcuts("") }

func (k desktopKit) shortcutBinding(c *ui.Context, label, value, placeholder string, recording, disabled bool) ui.Element {
	return k.Shortcuts().Binding(c, patterns.ShortcutBindingOptions{
		Label: label, Placeholder: placeholder, Value: func() string { return value },
		Recording: func() bool { return recording }, Disabled: func() bool { return disabled },
	})
}

var shelfGlyphs = map[string]*ui.SVG{
	"add": controls.Glyph("Plus"), "back": controls.Glyph("ChevronLeft"),
	"clear": controls.Glyph("Trash2"), "done": controls.Glyph("Check"),
	"hide": controls.Glyph("X"), "list": controls.Glyph("List"),
	"more": controls.Glyph("Ellipsis"), "open": controls.Glyph("ExternalLink"),
	"pin": controls.Glyph("Pin"), "settings": controls.Glyph("Settings"), "tag": controls.Glyph("Tag"),
}

func (a *application) themedAction(label string, primary, disabled bool) ui.Element {
	return a.themeControls().WithCompactControls().Button(ui.Current(), controls.ButtonOptions{
		Label: label, Primary: primary, Disabled: disabled,
	}).Style(s.Height(28), s.PaddingX(10))
}
