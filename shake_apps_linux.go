package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

type shakeX11 struct {
	library    uintptr
	connection unsafe.Pointer
	root       uint32
	disconnect func(unsafe.Pointer)
	intern     func(unsafe.Pointer, uint8, uint16, string) uint32
	atomReply  func(unsafe.Pointer, uint32, unsafe.Pointer) unsafe.Pointer
	get        func(unsafe.Pointer, uint8, uint32, uint32, uint32, uint32, uint32) uint32
	reply      func(unsafe.Pointer, uint32, unsafe.Pointer) unsafe.Pointer
	value      func(unsafe.Pointer) unsafe.Pointer
	length     func(unsafe.Pointer) int32
	free       func(unsafe.Pointer)
}

type x11Screens struct {
	data             *uint32
	remaining, index int32
}

func shakeAppFilteringAvailable() bool { return !waylandSession() && os.Getenv("DISPLAY") != "" }

func openShakeX11() (shakeX11, bool) {
	var x shakeX11
	lib, err := purego.Dlopen("libxcb.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return x, false
	}
	x.library = lib
	var connect func(unsafe.Pointer, *int32) unsafe.Pointer
	var connectionError func(unsafe.Pointer) int32
	var setup func(unsafe.Pointer) unsafe.Pointer
	var roots func(unsafe.Pointer) x11Screens
	var next func(*x11Screens)
	purego.RegisterLibFunc(&connect, lib, "xcb_connect")
	purego.RegisterLibFunc(&connectionError, lib, "xcb_connection_has_error")
	purego.RegisterLibFunc(&setup, lib, "xcb_get_setup")
	purego.RegisterLibFunc(&roots, lib, "xcb_setup_roots_iterator")
	purego.RegisterLibFunc(&next, lib, "xcb_screen_next")
	purego.RegisterLibFunc(&x.disconnect, lib, "xcb_disconnect")
	purego.RegisterLibFunc(&x.intern, lib, "xcb_intern_atom")
	purego.RegisterLibFunc(&x.atomReply, lib, "xcb_intern_atom_reply")
	purego.RegisterLibFunc(&x.get, lib, "xcb_get_property")
	purego.RegisterLibFunc(&x.reply, lib, "xcb_get_property_reply")
	purego.RegisterLibFunc(&x.value, lib, "xcb_get_property_value")
	purego.RegisterLibFunc(&x.length, lib, "xcb_get_property_value_length")
	purego.RegisterLibFunc(&x.free, lib, "free")
	var screen int32
	x.connection = connect(nil, &screen)
	if x.connection == nil || connectionError(x.connection) != 0 {
		x.stop()
		return x, false
	}
	iterator := roots(setup(x.connection))
	for screen > 0 && iterator.remaining > 0 {
		next(&iterator)
		screen--
	}
	if iterator.remaining <= 0 || iterator.data == nil {
		x.stop()
		return x, false
	}
	x.root = *iterator.data
	return x, true
}
func (x shakeX11) stop() {
	if x.connection != nil {
		x.disconnect(x.connection)
	}
	_ = purego.Dlclose(x.library)
}
func (x shakeX11) property(window uint32, name string, format uint8) ([]byte, bool) {
	cookie := x.intern(x.connection, 1, uint16(len(name)), name)
	atomReply := x.atomReply(x.connection, cookie, nil)
	if atomReply == nil {
		return nil, false
	}
	atom := *(*uint32)(unsafe.Add(atomReply, 8))
	x.free(atomReply)
	if atom == 0 {
		return nil, false
	}
	// The checked reply consumes an X protocol error if the foreign window
	// has already closed. It doesn't reach the process-wide Xlib handler.
	cookie = x.get(x.connection, 0, window, atom, 0, 0, 4096)
	reply := x.reply(x.connection, cookie, nil)
	if reply == nil {
		return nil, false
	}
	defer x.free(reply)
	if got := *(*uint8)(unsafe.Add(reply, 1)); got != format {
		return nil, false
	}
	size := x.length(reply)
	if size <= 0 || size > 16384 {
		return nil, false
	}
	return append([]byte(nil), unsafe.Slice((*byte)(x.value(reply)), size)...), true
}
func (x shakeX11) numbers(window uint32, field string) []uint32 {
	p, ok := x.property(window, field, 32)
	if !ok || len(p)%4 != 0 {
		return nil
	}
	values := make([]uint32, len(p)/4)
	for i := range values {
		values[i] = binary.NativeEndian.Uint32(p[i*4 : i*4+4])
	}
	return values
}
func (x shakeX11) title(window uint32) string {
	p, _ := x.property(window, "_NET_WM_NAME", 8)
	return string(p)
}

func (x shakeX11) executable(window uint32) string {
	p := x.numbers(window, "_NET_WM_PID")
	if len(p) != 1 || p[0] == 0 || p[0] == uint32(os.Getpid()) {
		return ""
	}
	file, err := os.Readlink("/proc/" + strconv.FormatUint(uint64(p[0]), 10) + "/exe")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(file, " (deleted)")
}
func foregroundShakeApp() string {
	x, ok := openShakeX11()
	if !ok {
		return ""
	}
	defer x.stop()
	w := x.numbers(x.root, "_NET_ACTIVE_WINDOW")
	if len(w) != 1 || w[0] == 0 {
		return ""
	}
	return x.executable(w[0])
}
func visibleShakeApps() []shakeApp {
	apps := make([]shakeApp, 0)
	x, ok := openShakeX11()
	if !ok {
		return apps
	}
	defer x.stop()
	seen := map[string]bool{}
	for _, w := range x.numbers(x.root, "_NET_CLIENT_LIST") {
		exe := x.executable(w)
		if exe == "" || seen[exe] {
			continue
		}
		title := x.title(w)
		if title == "" {
			continue
		}
		apps = append(apps, shakeApp{ID: exe, Name: filepath.Base(exe) + " · " + title})
		seen[exe] = true
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name) })
	return apps
}
