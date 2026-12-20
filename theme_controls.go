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
	skin  desktop.Skin
	Modes map[string]menuRecipe
}

type themedControls struct {
	controls.Kit
	skin desktop.Skin
	mode string
	menu menuRecipe
}

// Load each bundled MIT recipe once, including the paint used by scrollable menus.
func controlTheme(name, skinSpec string) func() builtinControls {
	return sync.OnceValue(func() builtinControls {
		data, err := themes.Read(name)
		if err != nil {
			panic(err)
		}
		theme, err := controls.ReadCompiledTheme(bytes.NewReader(data))
		if err != nil {
			panic(err)
		}
		skin, err := desktop.CompileSkin(theme, []byte(skinSpec), nil)
		if err != nil {
			panic(err)
		}
		result := builtinControls{CompiledTheme: theme, skin: skin}
		if err := json.Unmarshal(data, &result); err != nil {
			panic(err)
		}
		return result
	})
}

var plainControls = controlTheme("macos", `{"material":"opaque","density":"compact"}`)
var glassControls = controlTheme("liquid-glass", `{"material":"liquid-glass","density":"compact"}`)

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
	return themedControls{Kit: kit.WithInterfaceFont(p.InterfaceFont), skin: preset.skin, mode: mode, menu: preset.Modes[mode]}
}

// Keep the Native patterns local to this window. Each group is built at most
// once per view, even when a list draws many rows and toolbar buttons.
type desktopKit struct {
	controls.Kit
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
	background := palette.Background
	host := desktop.Options{InterfaceFont: p.InterfaceFont}
	if p.Material == "liquid-glass" {
		opacity := int(p.SurfaceOpacity)
		host.Opacity = &opacity
		background = background.Alpha(float32(opacity) / 100)
	}
	styles, err := desktop.FromSkin(kit.skin, kit.mode, theme.Select(kit.mode), host, nil)
	if err != nil {
		panic(err)
	}
	return desktopKit{
		Kit:     kit.Kit,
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
