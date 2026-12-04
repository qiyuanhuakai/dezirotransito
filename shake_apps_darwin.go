package main

import (
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func shakeAppFilteringAvailable() bool { return true }

func objcText(object objc.ID) string {
	if object == 0 {
		return ""
	}
	return objc.Send[string](object, objc.RegisterName("UTF8String"))
}

func describeDarwinApp(app objc.ID) shakeApp {
	if app == 0 {
		return shakeApp{}
	}
	if int(objc.Send[int32](app, objc.RegisterName("processIdentifier"))) == os.Getpid() {
		return shakeApp{}
	}
	id := objcText(objc.Send[objc.ID](app, objc.RegisterName("bundleIdentifier")))
	if id == "" {
		url := objc.Send[objc.ID](app, objc.RegisterName("executableURL"))
		id = objcText(objc.Send[objc.ID](url, objc.RegisterName("path")))
	}
	name := objcText(objc.Send[objc.ID](app, objc.RegisterName("localizedName")))
	return shakeApp{ID: id, Name: name}
}

func foregroundShakeApp() string {
	workspace := objc.Send[objc.ID](objc.ID(objc.GetClass("NSWorkspace")), objc.RegisterName("sharedWorkspace"))
	return describeDarwinApp(objc.Send[objc.ID](workspace, objc.RegisterName("frontmostApplication"))).ID
}

var darwinWindowInfo = sync.OnceValue(func() func(uint32, uint32) objc.ID {
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	var copyList func(uint32, uint32) objc.ID
	purego.RegisterLibFunc(&copyList, lib, "CGWindowListCopyWindowInfo")
	return copyList
})

func visibleShakeApps() []shakeApp {
	apps := make([]shakeApp, 0)
	windowInfo := darwinWindowInfo()
	if windowInfo == nil {
		return apps
	}
	pool := objc.Send[objc.ID](objc.ID(objc.GetClass("NSAutoreleasePool")), objc.RegisterName("new"))
	defer objc.Send[uintptr](pool, objc.RegisterName("drain"))
	const excludeDesktop = 1 << 4
	list := windowInfo(excludeDesktop, 0)
	if list == 0 {
		return apps
	}
	defer objc.Send[uintptr](list, objc.RegisterName("release"))
	name := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), "kCGWindowOwnerPID")
	layerKey := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), "kCGWindowLayer")
	count := objc.Send[uintptr](list, objc.RegisterName("count"))
	seen := map[string]bool{}
	for i := uintptr(0); i < count; i++ {
		item := objc.Send[objc.ID](list, objc.RegisterName("objectAtIndex:"), i)
		layer := objc.Send[objc.ID](item, objc.RegisterName("objectForKey:"), layerKey)
		if layer != 0 && objc.Send[int32](layer, objc.RegisterName("intValue")) != 0 {
			continue
		}
		number := objc.Send[objc.ID](item, objc.RegisterName("objectForKey:"), name)
		pid := objc.Send[int32](number, objc.RegisterName("intValue"))
		if pid == 0 {
			continue
		}
		app := objc.Send[objc.ID](objc.ID(objc.GetClass("NSRunningApplication")), objc.RegisterName("runningApplicationWithProcessIdentifier:"), pid)
		entry := describeDarwinApp(app)
		if entry.ID == "" || seen[entry.ID] {
			continue
		}
		if entry.Name == "" {
			entry.Name = entry.ID
		}
		seen[entry.ID] = true
		apps = append(apps, entry)
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name) })
	return apps
}

func shakeAppBundleID(path string) string {
	pool := objc.Send[objc.ID](objc.ID(objc.GetClass("NSAutoreleasePool")), objc.RegisterName("new"))
	defer objc.Send[uintptr](pool, objc.RegisterName("drain"))
	name := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), path)
	bundle := objc.Send[objc.ID](objc.ID(objc.GetClass("NSBundle")), objc.RegisterName("bundleWithPath:"), name)
	return objcText(objc.Send[objc.ID](bundle, objc.RegisterName("bundleIdentifier")))
}
