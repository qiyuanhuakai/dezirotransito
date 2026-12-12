package main

import (
	"bytes"
	"encoding/json"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	presets "github.com/qiyuanhuakai/deziro-ui/packages/ui-presets"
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
	menu menuRecipe
}

// Controls such as TabStrip use the compiled recipe, independently of
// uikit.Kit.Apply. Resolve it only when a view first needs these controls.
func controlTheme(name string) func() builtinControls {
	return sync.OnceValue(func() builtinControls {
		data, err := presets.ReadRecipe(name)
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
	return themedControls{kit.WithInterfaceFont(p.InterfaceFont), preset.Modes[mode]}
}

func (a *application) themedAction(label string, primary, disabled bool) ui.Element {
	return a.themeControls().WithCompactControls().Button(ui.Current(), controls.ButtonOptions{
		Label: label, Primary: primary, Disabled: disabled,
	}).Style(s.Height(28), s.PaddingX(10))
}
