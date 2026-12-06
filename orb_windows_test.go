package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsOrbRegionMatchesVisibleSemicircle(t *testing.T) {
	getRegion := user32.NewProc("GetWindowRgn")
	contains := gdi.NewProc("PtInRegion")
	class := windows.StringToUTF16Ptr("STATIC")
	for _, side := range []orbGeometry{"left", "right", "top", "bottom"} {
		t.Run(string(side), func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			width, height := side.size()
			hwnd, _, err := edgeCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000,
				0, 0, uintptr(width), uintptr(height), 0, 0, 0, 0)
			if hwnd == 0 {
				t.Fatal(err)
			}
			defer edgeDestroyWindow.Call(hwnd)
			var r edgeRect
			edgeGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if int(r.right) != width || int(r.bottom) != height {
				t.Fatalf("unexpected client dimensions %+v", r)
			}
			fitOrbRegion(hwnd, string(side))
			region, _, _ := rectRegion.Call(0, 0, 0, 0)
			if region == 0 {
				t.Fatal("could not allocate a region")
			}
			defer deleteGDI.Call(region)
			if ok, _, err := getRegion.Call(hwnd, region); ok == 0 {
				t.Fatal(err)
			}
			for _, sample := range []struct {
				depth, along float32
				visible      bool
			}{{191, 0, true}, {2, 175, true}, {orbRadius - 1, orbRadius - 1, false}, {orbRadius - 1, 1 - orbRadius, false}} {
				x, y := side.project(sample.depth, sample.along)
				hit, _, _ := contains.Call(region, uintptr(x), uintptr(y))
				if (hit != 0) != sample.visible {
					t.Fatalf("point (%v, %v): visible=%t, want %t", x, y, hit != 0, sample.visible)
				}
			}
		})
	}
}
