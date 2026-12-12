package main

import (
	"os"
	"runtime"
	"strings"
	"syscall"

	"github.com/ebitengine/purego/objc"
)

func identifyPath(path string) diskIdentity {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return diskIdentity{}
	}
	st := info.Sys().(*syscall.Stat_t)
	return diskIdentity{Volume: uint64(st.Dev), Index: st.Ino, Created: st.Birthtimespec.Nano()}
}

func withBookmarkPool(fn func() string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.Send[objc.ID](objc.ID(objc.GetClass("NSAutoreleasePool")), objc.RegisterName("new"))
	defer objc.Send[uintptr](pool, objc.RegisterName("drain"))
	return fn()
}
func bookmarkString(s string) objc.ID {
	return objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), s)
}
func sourceBookmark(path string) string {
	return withBookmarkPool(func() string {
		url := objc.Send[objc.ID](objc.ID(objc.GetClass("NSURL")), objc.RegisterName("fileURLWithPath:"), bookmarkString(path))
		data := objc.Send[objc.ID](url, objc.RegisterName("bookmarkDataWithOptions:includingResourceValuesForKeys:relativeToURL:error:"), uintptr(0), uintptr(0), uintptr(0), uintptr(0))
		return objcText(objc.Send[objc.ID](data, objc.RegisterName("base64EncodedStringWithOptions:"), uintptr(0)))
	})
}

func resolveBookmark(encoded string) string {
	if encoded == "" {
		return ""
	}
	return withBookmarkPool(func() string {
		data := objc.Send[objc.ID](objc.ID(objc.GetClass("NSData")), objc.RegisterName("alloc"))
		data = objc.Send[objc.ID](data, objc.RegisterName("initWithBase64EncodedString:options:"), bookmarkString(encoded), uintptr(0))
		if data == 0 {
			return ""
		}
		defer objc.Send[uintptr](data, objc.RegisterName("release"))
		const noUIOrMount = uintptr(1<<8 | 1<<9)
		url := objc.Send[objc.ID](objc.ID(objc.GetClass("NSURL")), objc.RegisterName("URLByResolvingBookmarkData:options:relativeToURL:bookmarkDataIsStale:error:"), data, noUIOrMount, uintptr(0), uintptr(0), uintptr(0))
		path := objcText(objc.Send[objc.ID](url, objc.RegisterName("path")))
		if strings.Contains(path, "/.Trash/") || strings.Contains(path, "/.Trashes/") {
			return ""
		}
		return path
	})
}

func locateIdentity(_ string, _ diskIdentity) string { return "" }
