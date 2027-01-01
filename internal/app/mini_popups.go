package app

import (
	"math"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const miniTipWidth = 280

type miniTooltip struct {
	text          string
	anchor        mygo.Rectangle
	width, height int
}

// MyGo's Windows flyouts always create a DirectComposition device, even
// with an opaque background. A frameless panel can use the GDI surface.
func (a *application) newPopup(o mygo.FlyoutOptions) *mygo.Window {
	if !a.lowMemoryRenderer {
		return mygo.NewFlyout(o)
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Parent: o.Parent, Panel: true, Hidden: true, Frameless: true, DisableShadow: true,
		DisableResize: true, DisableFocus: !o.Focusable, SkipTaskbar: true, AlwaysOnTop: true,
		Width: o.Width, Height: o.Height, UseContentSize: true,
		BackgroundColor: a.windowBackground(), Content: o.Content,
	})
	place := func() {
		anchor := o.Anchor
		if o.Parent != nil {
			parent := o.Parent.ContentBounds()
			anchor.X += parent.X
			anchor.Y += parent.Y
		} else {
			anchor = o.Tray.Bounds()
			if anchor.Width <= 0 || anchor.Height <= 0 {
				p := mygo.Screen.CursorScreenPoint()
				anchor = mygo.Rectangle{X: p.X, Y: p.Y}
			}
		}
		work := mygo.Screen.DisplayNearestPoint(mygo.Point{X: anchor.X + anchor.Width/2, Y: anchor.Y + anchor.Height/2}).WorkArea
		w.SetContentBounds(panelBounds(o, anchor, work))
	}
	place()
	if o.Parent != nil {
		stopFollowing := o.Parent.OnMove(place)
		w.OnClosed(stopFollowing)
	}
	return w
}

func panelBounds(o mygo.FlyoutOptions, anchor, work mygo.Rectangle) mygo.Rectangle {
	w, h := min(o.Width, work.Width), min(o.Height, work.Height)
	x := anchor.X
	switch o.Placement {
	case mygo.PlacementTopEnd:
		x += anchor.Width - w
	case mygo.PlacementTop:
		x += (anchor.Width - w) / 2
	}
	above, below := anchor.Y-o.Gap-h, anchor.Y+anchor.Height+o.Gap
	top := o.Placement == mygo.PlacementTopEnd || o.Placement == mygo.PlacementTop
	y := below
	if (top && above >= work.Y) || below+h > work.Y+work.Height {
		y = above
	}
	return mygo.Rectangle{X: max(work.X, min(x, work.X+work.Width-w)), Y: max(work.Y, min(y, work.Y+work.Height-h)), Width: w, Height: h}
}

func (a *application) attachMiniMenu(kit desktopKit, target ui.Element) {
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
					a.showShelfMenu(anchor, mygo.PlacementBottomStart, a.shelfActionsMenu)
				}
			})
		})
	})
}

func (a *application) miniTooltipFor(target ui.Element, label string) {
	c := ui.Current()
	target.Description(label)
	if a.window == nil {
		target.Tooltip(label)
		return
	}
	if a.dragging || a.shelfMenuWindow != nil {
		return
	}
	// Reuse the UI's hover delay, keyboard focus and Escape handling.
	// The tip's content goes into the floating window, outside the shelf.
	ui.TooltipBase(target, label, func(tip ui.Element) {
		tip.Style(s.Opacity(0)).Children(func() { ui.Box().Style(s.Width(1), s.Height(1)) })
		bounds := target.Bounds()
		height := c.Size().Peek().Height
		hint := miniTooltip{text: label, width: miniTipWidth, height: 32, anchor: mygo.Rectangle{
			X: int(bounds.X), Width: max(1, int(bounds.W)), Height: int(height),
		}}
		if a.lowMemoryRenderer {
			layout := ui.ShapeText(label, s.Of(s.Font(c.Theme().Font), s.FontSize(12)), miniTipWidth-20)
			hint.width = min(miniTipWidth, int(math.Ceil(float64(layout.Width)))+22)
			hint.height = int(math.Ceil(float64(layout.Height))) + 14
		}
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
			if hint.text != "" && a.miniMode && a.shelfVisible() && a.shelfMenuWindow == nil && !a.dragging {
				a.showMiniTooltip(hint)
			}
		})
	})
}

func (a *application) showMiniTooltip(hint miniTooltip) {
	w := a.newPopup(mygo.FlyoutOptions{
		Parent: a.window, Anchor: hint.anchor, Placement: mygo.PlacementTop, Gap: 6,
		Width: hint.width, Height: hint.height, MaxWidth: miniTipWidth, FitContent: true, Hidden: true,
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
	if a.lowMemoryRenderer {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(6, 10), s.Background(s.Palette.Text)).Role(ui.RoleTooltip).Children(func() {
			ui.Text(label).Style(s.Width(s.Fill), s.Wrap(true), s.FontSize(12), s.TextColor(s.Palette.Background))
		})
		return
	}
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

func (a *application) dismissShelfPopups() {
	a.closeMiniTooltip()
	if w := a.shelfMenuWindow; w != nil {
		a.shelfMenuWindow = nil
		w.Destroy()
	}
}
