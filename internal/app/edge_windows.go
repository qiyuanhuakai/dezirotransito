package app

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/theme"
	"golang.org/x/sys/windows"
)

var (
	edgeClassName       = windows.StringToUTF16Ptr("DeziroTransito.Edge")
	edgeRegisterClass   = user32.NewProc("RegisterClassExW")
	edgeCreateWindow    = user32.NewProc("CreateWindowExW")
	edgeDefWindowProc   = user32.NewProc("DefWindowProcW")
	edgeShowWindow      = user32.NewProc("ShowWindow")
	edgeIsWindowVisible = user32.NewProc("IsWindowVisible")
	edgeIsIconic        = user32.NewProc("IsIconic")
	edgeWindowStyle     = user32.NewProc("GetWindowLongW")
	edgeDestroyWindow   = user32.NewProc("DestroyWindow")
	edgeInvalidateRect  = user32.NewProc("InvalidateRect")
	edgeSetOpacity      = user32.NewProc("SetLayeredWindowAttributes")
	edgeBeginPaint      = user32.NewProc("BeginPaint")
	edgeEndPaint        = user32.NewProc("EndPaint")
	edgeGetClientRect   = user32.NewProc("GetClientRect")
	edgeFillRect        = user32.NewProc("FillRect")
	edgeFrameRect       = user32.NewProc("FrameRect")
	edgeCreateBrush     = gdi.NewProc("CreateSolidBrush")
	edgeLoadCursor      = user32.NewProc("LoadCursorW")
	edgeTrackMouse      = user32.NewProc("TrackMouseEvent")
	edgeCreateIcon      = user32.NewProc("CreateIconFromResourceEx")
	edgeDrawIcon        = user32.NewProc("DrawIconEx")
	edgeDestroyIcon     = user32.NewProc("DestroyIcon")

	// Window state and OLE callbacks belong to the MyGo UI thread.
	nativeEdges        = map[uintptr]*windowsEdge{}
	edgeClassOnce      sync.Once
	edgeClassInstance  uintptr
	edgeTaskbarCreated uintptr
)

type edgeRect struct{ left, top, right, bottom int32 }

type windowsEdge struct {
	hwnd, icon        uintptr
	drop              *edgeDropTarget
	app               *application
	bounds            mygo.Rectangle
	fill, border      s.Color
	pressed, tracking bool
}

func registerWindowsEdgeClass() uintptr {
	edgeTaskbarCreated, _, _ = user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := edgeLoadCursor.Call(0, 32649) // IDC_HAND
	class := struct {
		size, style                 uint32
		proc                        uintptr
		classExtra, wndExtra        int32
		module, icon, cursor, brush uintptr
		menu, name                  *uint16
		smallIcon                   uintptr
	}{
		proc: syscall.NewCallback(windowsEdgeProc), module: module,
		cursor: cursor, name: edgeClassName,
	}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, _ := edgeRegisterClass.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return 0
	}
	return module
}

func createEdgeWindow(a *application, options mygo.WindowOptions) edgeWindow {
	// The dock stays mapped when the shelf is destroyed. A small GDI window
	// keeps the drop target available without holding the shelf's D3D device.
	if edge := newWindowsEdge(a, options); edge != nil {
		return edge
	}
	return mygo.NewWindow(options)
}

func newWindowsEdge(a *application, options mygo.WindowOptions) *windowsEdge {
	edgeClassOnce.Do(func() { edgeClassInstance = registerWindowsEdgeClass() })
	module := edgeClassInstance
	if module == 0 {
		return nil
	}
	const exTopmost, exToolWindow, exLayered, exNoActivate = 0x8, 0x80, 0x80000, 0x8000000
	const popup = 0x80000000
	title := windows.StringToUTF16Ptr(options.Title)
	ex := uintptr(exTopmost | exToolWindow | exNoActivate)
	if !a.lowMemoryRenderer {
		ex |= exLayered
	}
	hwnd, _, _ := edgeCreateWindow.Call(ex,
		uintptr(unsafe.Pointer(edgeClassName)), uintptr(unsafe.Pointer(title)), popup,
		0, 0, 1, 1, 0, 0, module, 0)
	if hwnd == 0 {
		return nil
	}
	edge := &windowsEdge{hwnd: hwnd, app: a}
	nativeEdges[hwnd] = edge
	zone := &fileDropZone{importFiles: true, receive: a.receiveEdgeFiles, hover: func(active bool) {
		a.setEdgeHover(active)
		edge.Invalidate()
	}}
	edge.drop = registerEdgeDropTarget(hwnd, a, func(ui.Point) *fileDropZone { return zone }, false)
	if edge.drop == nil {
		edge.Destroy()
		return nil
	}
	return edge
}

func (e *windowsEdge) NativeHandle() uintptr      { return e.hwnd }
func (e *windowsEdge) Bounds() mygo.Rectangle     { return e.bounds }
func (e *windowsEdge) SetBounds(b mygo.Rectangle) { e.bounds = b }
func (e *windowsEdge) ShowInactive()              { edgeShowWindow.Call(e.hwnd, 4) }
func (e *windowsEdge) Hide()                      { edgeShowWindow.Call(e.hwnd, 0) }
func (e *windowsEdge) IsDestroyed() bool          { return e.hwnd == 0 }
func (e *windowsEdge) IsMinimized() bool {
	iconic, _, _ := edgeIsIconic.Call(e.hwnd)
	return iconic != 0
}
func (e *windowsEdge) IsVisible() bool {
	visible, _, _ := edgeIsWindowVisible.Call(e.hwnd)
	return visible != 0
}
func (e *windowsEdge) Invalidate() {
	if e.hwnd == 0 {
		return // InvalidateRect(NULL, ...) would invalidate every desktop window.
	}
	tokens := e.app.themeControls().DesktopTokens(theme.Select(e.app.appearanceMode()))
	e.fill, e.border = s.Hex(tokens.Accent).Alpha(.5), s.Transparent
	switch {
	case e.app.orbExpanded:
		e.fill, e.border = s.Hex(tokens.Panel), s.Hex(tokens.Border)
	case e.app.edgeHover:
		e.fill, e.border = s.Hex(tokens.Selected), s.Hex(tokens.Accent)
	}
	if !e.app.lowMemoryRenderer {
		edgeSetOpacity.Call(e.hwnd, 0, uintptr(e.fill.A), 2) // LWA_ALPHA
	}
	edgeInvalidateRect.Call(e.hwnd, 0, 0)
}

func (e *windowsEdge) Destroy() {
	if hwnd := e.hwnd; hwnd != 0 {
		e.detach()
		edgeDestroyWindow.Call(hwnd)
	}
}

func (e *windowsEdge) detach() {
	delete(nativeEdges, e.hwnd)
	e.drop.revoke(e.hwnd)
	e.drop = nil
	if e.icon != 0 {
		edgeDestroyIcon.Call(e.icon)
		e.icon = 0
	}
	e.hwnd = 0
}

func windowsEdgeProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if e := nativeEdges[hwnd]; e != nil {
		// Never move a window from inside a shell notification. Explorer can
		// still be laying out the taskbar and updating the monitor work area.
		if msg == edgeTaskbarCreated && msg != 0 {
			e.app.requestEdgeRepair()
		}
		switch msg {
		case 0x0002: // WM_DESTROY from outside the normal Destroy path
			e.detach()
			if e.app.edge == e {
				e.app.requestEdgeRepair()
			}
		case 0x001a: // WM_SETTINGCHANGE
			if wparam == 0x002f { // SPI_SETWORKAREA
				e.app.requestEdgeRepair()
			}
		case 0x02e0, 0x031e: // WM_DPICHANGED, WM_DWMCOMPOSITIONCHANGED
			e.app.requestEdgeRepair()
		case 0x0047: // WM_WINDOWPOSCHANGED
			if e.app.edge == e {
				style, _, _ := edgeWindowStyle.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE
				if style&0x8 == 0 || e.IsMinimized() || !e.IsVisible() {
					e.app.requestEdgeRepair()
				}
			}
		case 0x000f: // WM_PAINT
			e.paint()
			return 0
		case 0x0014: // WM_ERASEBKGND
			return 1
		case 0x0021: // WM_MOUSEACTIVATE
			return 3 // MA_NOACTIVATE
		case 0x0200: // WM_MOUSEMOVE
			e.onMouseMove()
			return 0
		case 0x0201: // WM_LBUTTONDOWN
			e.pressed = true
			return 0
		case 0x0202: // WM_LBUTTONUP
			if e.pressed {
				e.pressed = false
				e.app.closeDetail()
				e.app.show("")
			}
			return 0
		case 0x02a3: // WM_MOUSELEAVE
			e.tracking, e.pressed = false, false
			if e.app.edge == e {
				e.app.trackOrb(false)
			}
			return 0
		}
	}
	result, _, _ := edgeDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return result
}

func (e *windowsEdge) onMouseMove() {
	if !e.tracking {
		event := struct {
			size, flags uint32
			hwnd        uintptr
			hoverTime   uint32
		}{flags: 2, hwnd: e.hwnd} // TME_LEAVE
		event.size = uint32(unsafe.Sizeof(event))
		ok, _, _ := edgeTrackMouse.Call(uintptr(unsafe.Pointer(&event)))
		e.tracking = ok != 0
	}
	if !e.app.edgeHover {
		if !e.app.orbExpanded && e.app.orbPointed {
			e.app.orbPointed = false
		}
		e.app.trackOrb(true)
	}
}

func (e *windowsEdge) paint() {
	var paint struct {
		dc              uintptr
		erase           int32
		rect            edgeRect
		restore, update int32
		reserved        [32]byte
	}
	dc, _, _ := edgeBeginPaint.Call(e.hwnd, uintptr(unsafe.Pointer(&paint)))
	defer func() { edgeEndPaint.Call(e.hwnd, uintptr(unsafe.Pointer(&paint))) }()
	if dc == 0 {
		return
	}

	var r edgeRect
	edgeGetClientRect.Call(e.hwnd, uintptr(unsafe.Pointer(&r)))
	brush := edgeBrush(e.fill)
	edgeFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
	deleteGDI.Call(brush)
	if e.border.A != 0 {
		brush = edgeBrush(e.border)
		edgeFrameRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
		deleteGDI.Call(brush)
	}
	if !e.app.orbExpanded {
		return
	}
	if e.icon == 0 {
		e.icon, _, _ = edgeCreateIcon.Call(uintptr(unsafe.Pointer(&iconPNG[0])),
			uintptr(len(iconPNG)), 1, 0x00030000, 64, 64, 0)
	}
	if e.icon != 0 {
		size := min(r.right, r.bottom) * 25 / orbSize
		edgeDrawIcon.Call(dc, uintptr((r.right-size)/2), uintptr((r.bottom-size)/2),
			e.icon, uintptr(size), uintptr(size), 0, 0, 3) // DI_NORMAL
	}
}

func edgeBrush(c s.Color) uintptr {
	brush, _, _ := edgeCreateBrush.Call(uintptr(c.R) | uintptr(c.G)<<8 | uintptr(c.B)<<16)
	return brush
}
