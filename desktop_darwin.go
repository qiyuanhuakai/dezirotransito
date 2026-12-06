package main

import (
	"image"

	"github.com/ebitengine/purego"
)

type cgPoint struct{ X, Y float64 }

func openPointer() (func() (image.Point, bool), func(), string) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, func() {}, tr("无法加载 CoreGraphics 指针接口")
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		purego.Dlclose(lib)
		return nil, func() {}, tr("无法加载 CoreFoundation 指针接口")
	}
	var button func(int32, uint32) bool
	var event func(uintptr) uintptr
	var location func(uintptr) cgPoint
	var release func(uintptr)
	purego.RegisterLibFunc(&button, lib, "CGEventSourceButtonState")
	purego.RegisterLibFunc(&event, lib, "CGEventCreate")
	purego.RegisterLibFunc(&location, lib, "CGEventGetLocation")
	purego.RegisterLibFunc(&release, cf, "CFRelease")
	return func() (image.Point, bool) {
			if !button(1, 0) { // Combined session state, primary mouse button.
				return image.Point{}, false
			}
			value := event(0)
			if value == 0 {
				return image.Point{}, false
			}
			point := location(value)
			release(value)
			return image.Pt(int(point.X), int(point.Y)), true
		}, func() {
			purego.Dlclose(cf)
			purego.Dlclose(lib)
		}, ""
}

func edgeAvailable() bool { return true }

func keyboardPanel() bool { return true }
