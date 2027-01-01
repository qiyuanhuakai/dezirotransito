package app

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
	Tokens struct {
		PopupFallback string
		BorderWidth   float32
	}
	Recipes struct {
		Menu, MenuItem struct {
			Default struct {
				Radius float32
				Border string
			}
		}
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

type shelfTheme struct {
	id, label string
	load      func() builtinControls
}

func nativeTheme(id, label string) shelfTheme {
	return shelfTheme{id, label, controlTheme(id)}
}

var shelfThemes = []shelfTheme{
	nativeTheme("macos", "平白"),
	nativeTheme("liquid-glass", "液态玻璃"),
	nativeTheme("cove", "澄湾"),
	nativeTheme("folio", "折页"),
	nativeTheme("scifi", "科幻"),
}

func themeByID(id string) shelfTheme {
	for _, preset := range shelfThemes {
		if preset.id == id {
			return preset
		}
	}
	return shelfThemes[0]
}

func (a *application) themeControls() themedControls {
	p := &a.state.Preferences
	mode := "light"
	if a.appearanceMode() == "dark" {
		mode = "dark"
	}
	preset := themeByID(p.Material).load()
	kit, err := preset.Kit(mode)
	if err != nil {
		panic(err)
	}
	if a.lowMemoryRenderer {
		kit = kit.WithOpaqueOverlays()
	} else if p.Material == "liquid-glass" {
		kit = kit.WithSurfaceOpacity(int(p.SurfaceOpacity))
	}
	return themedControls{Kit: kit.WithInterfaceFont(p.InterfaceFont), mode: mode, menu: preset.Modes[mode]}
}

// Keep the Native patterns local to this window. Each group is built at most
// once per view, even when a list draws many rows and toolbar buttons.
type desktopKit struct {
	controls.Kit
	coveOpacity *ui.Signal[float64]
	styles      desktop.Styles
	Form        func() *patterns.Form
	Inputs      func() *patterns.Inputs
	Cards       func() *patterns.Cards
	Dialogs     func() *patterns.Dialogs
	Toolbar     func() *patterns.Toolbar
}

func (a *application) appearance() (desktopKit, s.Color) {
	c := ui.Current()
	p := a.state.Preferences
	kit := a.themeControls()
	palette := kit.Theme(c)
	c.SetTheme(palette)
	prefs := c.Preferences()
	// Cove uses its authored tint only over a working system material.
	// Liquid Glass also supports a clear desktop with system blur off.
	composited := !a.lowMemoryRenderer && !prefs.ReduceTransparency && !prefs.HighContrast &&
		(p.Material == "liquid-glass" || p.Material == "cove" && c.Vibrancy().Get())
	fill := kit.DesktopWindow(composited).Fill
	opacity := float32(fill[3]) / 255
	var coveOpacity *ui.Signal[float64]
	if composited && p.Material == "cove" {
		coveOpacity = ui.NewSignal(p.CoveOpacity)
	}
	if composited && p.Material == "liquid-glass" {
		opacity = float32(p.SurfaceOpacity) / 100
	}
	background := s.RGBA(fill[0], fill[1], fill[2], opacity)
	if prefs.HighContrast {
		background = palette.Background
	}
	styles := desktop.FromRecipe(kit.Kit, theme.Select(kit.mode), desktop.Options{
		InterfaceFont: p.InterfaceFont,
		// The OS supplies the pixels behind our glass, even with blur off.
		TransparentCanvas: func() bool { return composited },
	}, nil)
	return desktopKit{
		Kit:         kit.Kit,
		coveOpacity: coveOpacity,
		styles:      styles,
		Form:        sync.OnceValue(styles.Form),
		Inputs:      sync.OnceValue(styles.Inputs),
		Cards:       sync.OnceValue(styles.Cards),
		Dialogs:     sync.OnceValue(styles.Dialogs),
		Toolbar:     sync.OnceValue(styles.Toolbar),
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
