package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/ebitengine/purego"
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
		return usableMacPath(objcText(objc.Send[objc.ID](url, objc.RegisterName("path"))))
	})
}

func usableMacPath(path string) string {
	if !filepath.IsAbs(path) || strings.Contains(path, "/.Trash/") || strings.Contains(path, "/.Trashes/") {
		return ""
	}
	return path
}

// A bookmark can resolve to a replacement at the previous path. Ask the
// original volume for the inode's current path, then recheck its identity.
func locateIdentity(path string, id diskIdentity) string {
	symbol, err := purego.Dlsym(purego.RTLD_DEFAULT, "fsgetpath")
	if err != nil || id.Index == 0 {
		return ""
	}
	var volume syscall.Statfs_t
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		err = syscall.Statfs(dir, &volume)
		if err == nil {
			break
		}
		if err != syscall.ENOENT || dir == filepath.Dir(dir) {
			return ""
		}
	}
	if uint64(volume.Fsid.Val[0]) != id.Volume {
		return ""
	}
	var getPath func(*byte, uintptr, *syscall.Fsid, uint64) int
	purego.RegisterFunc(&getPath, symbol)
	var buf [4096]byte
	n := getPath(&buf[0], uintptr(len(buf)), &volume.Fsid, id.Index)
	if n <= 0 || n > len(buf) {
		return ""
	}
	return usableMacPath(string(bytes.TrimRight(buf[:n], "\x00")))
}
