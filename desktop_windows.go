package main

import (
	"image"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	cursorPosition = user32.NewProc("GetCursorPos")
	asyncKeyState  = user32.NewProc("GetAsyncKeyState")
)

func openPointer() (func() (image.Point, bool), func(), string) {
	return func() (image.Point, bool) {
		held, _, _ := asyncKeyState.Call(1)
		if held&0x8000 == 0 {
			return image.Point{}, false
		}
		var point struct{ X, Y int32 }
		ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&point)))
		return image.Pt(int(point.X), int(point.Y)), ok != 0
	}, func() {}, ""
}

func edgeAvailable() bool { return true }

func keyboardPanel() bool { return false }

const explorerKey = `Software\Classes\Directory\Background\shell\dezirotransitoPaste`

func explorerEnabled() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, explorerKey+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetStringValue("")
	return err == nil && value == explorerCommand()
}

func explorerCommand() string {
	path, _ := executablePath()
	// The suffix keeps a trailing root-drive backslash away from the quote.
	return `"` + path + `" --paste-to "%V\."`
}

func setExplorer(enabled bool) error {
	if !enabled {
		if err := registry.DeleteKey(registry.CURRENT_USER, explorerKey+`\command`); err != nil && err != registry.ErrNotExist {
			return err
		}
		if err := registry.DeleteKey(registry.CURRENT_USER, explorerKey); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, explorerKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("", "通过 dezirotransito 增强粘贴"); err != nil {
		return err
	}
	command, _, err := registry.CreateKey(registry.CURRENT_USER, explorerKey+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer command.Close()
	return command.SetStringValue("", explorerCommand())
}

var (
	monitorForWindow = user32.NewProc("MonitorFromWindow")
	getMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	dpiForWindow     = user32.NewProc("GetDpiForWindow")
	positionWindow   = user32.NewProc("SetWindowPos")
	setWindowRegion  = user32.NewProc("SetWindowRgn")
	gdi              = syscall.NewLazyDLL("gdi32.dll")
	roundRegion      = gdi.NewProc("CreateRoundRectRgn")
	deleteGDI        = gdi.NewProc("DeleteObject")
)

// Windows can clamp a mapped top-level HWND to its system tracking size,
// even when the frameless surface requested a six-DIP input area.
func fitNativeEdge(window edgeWindow, b mygo.Rectangle, side string, offset float64) {
	hwnd := window.NativeHandle()
	if hwnd == 0 {
		return
	}
	type rect struct{ left, top, right, bottom int32 }
	var info struct {
		size          uint32
		monitor, work rect
		flags         uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	monitor, _, _ := monitorForWindow.Call(hwnd, 2)
	ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return
	}
	dpi, _, _ := dpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	pixels := func(dip int) int { return (dip*int(dpi) + 48) / 96 }
	work := mygo.Rectangle{X: int(info.work.left), Y: int(info.work.top), Width: int(info.work.right - info.work.left), Height: int(info.work.bottom - info.work.top)}
	frame := dockRect(work, side, pixels(b.Width), pixels(b.Height), offset)
	const noZOrder = 0x0004
	const noActivate = 0x0010
	const noSendChanging = 0x0400
	positionWindow.Call(hwnd, 0, uintptr(frame.X), uintptr(frame.Y), uintptr(frame.Width), uintptr(frame.Height), noZOrder|noActivate|noSendChanging)
	diameter := uintptr(min(frame.Width, frame.Height))
	region, _, _ := roundRegion.Call(0, 0, uintptr(frame.Width+1), uintptr(frame.Height+1), diameter, diameter)
	if region != 0 {
		// SetWindowRgn transfers ownership to the window on success.
		if ok, _, _ := setWindowRegion.Call(hwnd, region, 1); ok == 0 {
			deleteGDI.Call(region)
		}
	}
}

func setBackdropDark(w *mygo.Window, dark bool) {
	var value uint32
	if dark {
		value = 1
	}
	_ = windows.DwmSetWindowAttribute(windows.HWND(w.NativeHandle()), windows.DWMWA_USE_IMMERSIVE_DARK_MODE, unsafe.Pointer(&value), 4)
}

func trimIdleWorkingSet() bool {
	proc := windows.NewLazySystemDLL("psapi.dll").NewProc("EmptyWorkingSet")
	if proc.Find() != nil {
		return false
	}
	ok, _, _ := proc.Call(uintptr(windows.CurrentProcess()))
	return ok != 0
}
