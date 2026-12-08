package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

const (
	miniMenuWidth = 280
	miniTipWidth  = 280
)

type miniTooltip struct {
	text   string
	anchor mygo.Rectangle
}

func (a *application) attachMiniMenu(kit uikit.Kit, target ui.Element) {
	if a.window == nil {
		attachMenu(kit, target, a.shelfActionsMenu)
		return
	}
	// Let MyGo handle a secondary click, Control-click and the menu key.
	// Use the request to open a native window without drawing an inline menu.
	requested := ui.NewSignal(false)
	ui.ContextMenuBase(target, requested)
	var at ui.Point
	var pointer bool
	target.OnPointer(func(ev ui.PointerEvent) {
		pointer = ev.Button == 1 || ev.Button == 0 && ev.Mods&ui.Ctrl != 0
		at = ev.Window
	})
	parent := a.window
	ui.Watch(requested.Get, func(open, _ bool) {
		if !open {
			return
		}
		requested.Set(false)
		if !pointer {
			bounds := target.Bounds()
			at = ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2}
		}
		pointer = false
		anchor := mygo.Rectangle{X: int(math.Round(float64(at.X))), Y: int(math.Round(float64(at.Y)))}
		time.AfterFunc(0, func() {
			mygo.RunOnMain(func() {
				if a.window == parent && a.miniMode && a.shelfVisible() {
					a.showMiniMenu(anchor)
				}
			})
		})
	})
}

func (a *application) showMiniMenu(anchor mygo.Rectangle) {
	a.closeMiniTooltip()
	showMenuFlyout(&a.miniMenuWindow, mygo.FlyoutOptions{
		Parent: a.window, Anchor: anchor, Placement: mygo.PlacementBottomStart, Gap: 3,
		Width: miniMenuWidth, Height: min(580, 40*len(a.shelfActionsMenu())+16),
	}, a.drawMiniMenu, a.shelfActionsMenu, func() {
		if !a.closingApp && a.shelfVisible() {
			a.invalidateShelf()
			a.armBlur()
		}
	})
}

func (a *application) drawMiniMenu(open *ui.Signal[bool], actions func() []uikit.MenuAction) {
	a.drawFloatingMenu(open, actions, ui.Point{})
}

func (a *application) miniTooltipFor(target ui.Element, label string) {
	c := ui.Current()
	target.Description(label)
	if a.window == nil {
		target.Tooltip(label)
		return
	}
	if a.dragging || a.miniMenuWindow != nil {
		return
	}
	// Reuse the UI's hover delay, keyboard focus and Escape handling.
	// The tip's content goes into the floating window, outside the shelf.
	ui.TooltipBase(target, label, func(tip ui.Element) {
		tip.Style(s.Opacity(0)).Children(func() { ui.Box().Style(s.Width(1), s.Height(1)) })
		bounds := target.Bounds()
		height := c.Size().Peek().Height
		hint := miniTooltip{text: label, anchor: mygo.Rectangle{
			X: int(bounds.X), Width: max(1, int(bounds.W)), Height: int(height),
		}}
		a.syncMiniTooltip(hint)
		ui.OnCleanup(func() {
			if a.miniHint == hint {
				a.syncMiniTooltip(miniTooltip{})
			}
		})
	})
}

func (a *application) syncMiniTooltip(hint miniTooltip) {
	if hint == a.miniHint || a.window == nil {
		return
	}
	a.miniHint = hint
	parent := a.window
	time.AfterFunc(0, func() {
		mygo.RunOnMain(func() {
			if a.window != parent || a.miniHint != hint {
				return
			}
			if a.miniTipWindow != nil {
				a.miniTipWindow.Destroy()
				a.miniTipWindow = nil
			}
			if hint.text != "" && a.miniMode && a.shelfVisible() && a.miniMenuWindow == nil && !a.dragging {
				a.showMiniTooltip(hint)
			}
		})
	})
}

func (a *application) showMiniTooltip(hint miniTooltip) {
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Parent: a.window, Anchor: hint.anchor, Placement: mygo.PlacementTop, Gap: 6,
		Width: miniTipWidth, Height: 32, MaxWidth: miniTipWidth, FitContent: true, Hidden: true,
		Content: ui.View(func() { a.drawMiniTooltip(hint.text) }),
	})
	a.miniTipWindow = w
	w.OnClosed(func() {
		if a.miniTipWindow == w {
			a.miniTipWindow = nil
		}
	})
	w.ShowInactive()
}

func (a *application) drawMiniTooltip(label string) {
	a.appearance()
	transparentFlyout(func() {
		ui.Column().Style(s.Padding(6, 10), s.Radius(6), s.Background(s.Palette.Text)).Role(ui.RoleTooltip).
			Children(func() {
				ui.Text(label).Style(s.MaxWidth(miniTipWidth-20), s.FontSize(12), s.TextColor(s.Palette.Background))
			})
	})
}

func (a *application) closeMiniTooltip() {
	a.miniHint = miniTooltip{}
	if w := a.miniTipWindow; w != nil {
		a.miniTipWindow = nil
		w.Destroy()
	}
}

func (a *application) closeMiniPopups() {
	a.miniMode = false
	a.closeMiniTooltip()
	if w := a.miniMenuWindow; w != nil {
		a.miniMenuWindow = nil
		w.Destroy()
	}
}
