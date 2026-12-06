package main

import (
	"image"
	"os"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
)

func waylandSession() bool {
	if selected := os.Getenv("GDK_BACKEND"); selected != "" {
		return strings.Split(selected, ",")[0] == "wayland"
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
}

func openPointer() (func() (image.Point, bool), func(), string) {
	if waylandSession() {
		return nil, func() {}, tr("当前 Wayland 会话未提供全局摇晃检测")
	}
	lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, func() {}, tr("无法加载 X11 指针接口")
	}
	var open func(uintptr) uintptr
	var closeDisplay func(uintptr) int32
	var rootWindow func(uintptr) uintptr
	var query func(uintptr, uintptr, *uintptr, *uintptr, *int32, *int32, *int32, *int32, *uint32) int32
	purego.RegisterLibFunc(&open, lib, "XOpenDisplay")
	purego.RegisterLibFunc(&closeDisplay, lib, "XCloseDisplay")
	purego.RegisterLibFunc(&rootWindow, lib, "XDefaultRootWindow")
	purego.RegisterLibFunc(&query, lib, "XQueryPointer")
	display := open(0)
	if display == 0 {
		purego.Dlclose(lib)
		return nil, func() {}, tr("无法连接 X11 显示服务器")
	}
	root := rootWindow(display)
	return func() (image.Point, bool) {
			var actual, child uintptr
			var x, y, localX, localY int32
			var mask uint32
			same := query(display, root, &actual, &child, &x, &y, &localX, &localY, &mask)
			return image.Pt(int(x), int(y)), same != 0 && mask&(1<<8) != 0
		}, func() {
			closeDisplay(display)
			purego.Dlclose(lib)
		}, ""
}

func edgeAvailable() bool {
	if !waylandSession() {
		return true
	}
	return waylandLayer(false)
}

func keyboardPanel() bool { return waylandSession() && waylandLayer(true) }

// The availability probe can register Wayland listeners. GTK may dispatch
// them as a surface is mapped, so retain the library for the GTK lifetime.
var openLayerShell = sync.OnceValues(func() (uintptr, error) {
	return purego.Dlopen("libgtk-layer-shell.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
})

func waylandLayer(requireKeyboardMode bool) bool {
	lib, err := openLayerShell()
	if err != nil {
		return false
	}
	if requireKeyboardMode {
		if _, err := purego.Dlsym(lib, "gtk_layer_set_keyboard_mode"); err != nil {
			return false
		}
	}
	var supported func() bool
	purego.RegisterLibFunc(&supported, lib, "gtk_layer_is_supported")
	return supported()
}
