package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

const (
	miniMenuWidth = 220
	miniTipWidth  = 280
)

type miniTooltip struct {
	text   string
	anchor mygo.Rectangle
}

func (a *application) attachMiniMenu(c *ui.Context, kit uikit.Kit, target ui.Element) {
	if a.window == nil {
		attachMenu(c, kit, target, false, a.shelfActionsMenu)
		return
	}
	// Let MyGo handle a secondary click, Control-click and the menu key.
	// Use the request to open a native window without drawing an inline menu.
	requested := false
	if !ui.ContextMenuBase(c, target, &requested).Open() {
		return
	}
	anchor := target.Bounds()
	x, y := anchor.W/2, anchor.H/2
	if px, py, over := target.PointerPosition(); over {
		x, y = px, py
	}
	at := mygo.Rectangle{X: int(math.Round(float64(anchor.X + x))), Y: int(math.Round(float64(anchor.Y + y)))}
	parent := a.window
	time.AfterFunc(0, func() {
		mygo.RunOnMain(func() {
			if a.window == parent && a.miniMode && a.shelfVisible() {
				a.showMiniMenu(at)
			}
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

func (a *application) drawMiniMenu(c *ui.Context, open *bool, actions func() []uikit.MenuAction) {
	kit, _ := a.appearance(c)
	transparentFlyout(c, func() {
		anchor := ui.Box(c).Size(1, 1)
		kit.AttachContextMenu(c, anchor, open, actions)
	})
}

func (a *application) miniTooltipFor(c *ui.Context, target ui.Element, label string, next *miniTooltip) {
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
	ui.TooltipBase(c, target, func(tip ui.Element) {
		tip.Hidden(true)
		bounds := target.Bounds()
		_, height := c.Size()
		*next = miniTooltip{text: label, anchor: mygo.Rectangle{
			X: int(bounds.X), Width: max(1, int(bounds.W)), Height: int(height),
		}}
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
		Content: ui.View(func(c *ui.Context) { a.drawMiniTooltip(c, hint.text) }),
	})
	a.miniTipWindow = w
	w.OnClosed(func() {
		if a.miniTipWindow == w {
			a.miniTipWindow = nil
		}
	})
	w.ShowInactive()
}

func (a *application) drawMiniTooltip(c *ui.Context, label string) {
	a.appearance(c)
	transparentFlyout(c, func() {
		ui.Column(c).Padding(6, 10).Radius(6).Role(ui.RoleTooltip).Background(c.Theme().Text).
			Children(func() {
				ui.Text(c, label).MaxWidth(miniTipWidth - 20).Wrap().FontSize(12).TextColor(c.Theme().Background)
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
