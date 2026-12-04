package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	enumShakeWindows     = user32.NewProc("EnumWindows")
	enumShakeChildren    = user32.NewProc("EnumChildWindows")
	isShakeWindowVisible = user32.NewProc("IsWindowVisible")
	getShakeWindowTitle  = user32.NewProc("GetWindowTextW")
)

func shakeAppFilteringAvailable() bool { return true }

func shakeWindowExecutable(hwnd windows.HWND) string {
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	_, err := windows.GetWindowThreadProcessId(hwnd, &pid)
	if err != nil || pid == 0 || pid == uint32(os.Getpid()) {
		return ""
	}
	path := shakeProcessExecutable(pid)
	if !strings.EqualFold(filepath.Base(path), "ApplicationFrameHost.exe") {
		return path
	}
	// Packaged apps can put their content in a child of the frame host.
	// Use that process rather than mapping all hosted applications to one rule.
	shakeFrameChild = struct {
		host uint32
		path string
	}{host: pid}
	enumShakeChildren.Call(uintptr(hwnd), findShakeFrameChild, 0)
	child := shakeFrameChild.path
	shakeFrameChild = struct {
		host uint32
		path string
	}{}
	if child != "" {
		return child
	}
	return ""
}

var shakeFrameChild struct {
	host uint32
	path string
}
var findShakeFrameChild = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err == nil && pid != 0 && pid != shakeFrameChild.host {
		if path := shakeProcessExecutable(pid); path != "" {
			shakeFrameChild.path = path
			return 0
		}
	}
	return 1
})

func shakeProcessExecutable(pid uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	var buffer [32768]uint16
	n := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buffer[:n])
}

func foregroundShakeApp() string {
	return strings.ToLower(shakeWindowExecutable(windows.GetForegroundWindow()))
}

var shakeWindowEnumeration *[]shakeApp
var enumerateShakeWindow = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
	out := shakeWindowEnumeration
	if out == nil {
		return 0
	}
	if yes, _, _ := isShakeWindowVisible.Call(hwnd); yes == 0 {
		return 1
	}
	var title [512]uint16
	length, _, _ := getShakeWindowTitle.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if length == 0 {
		return 1
	}
	exe := shakeWindowExecutable(windows.HWND(hwnd))
	if exe == "" {
		return 1
	}
	id := strings.ToLower(exe)
	for _, app := range *out {
		if app.ID == id {
			return 1
		}
	}
	*out = append(*out, shakeApp{ID: id, Name: filepath.Base(exe) + " · " + windows.UTF16ToString(title[:length])})
	return 1
})

// Enumeration is invoked from the desktop application's main thread.
func visibleShakeApps() []shakeApp {
	apps := make([]shakeApp, 0)
	shakeWindowEnumeration = &apps
	enumShakeWindows.Call(enumerateShakeWindow, 0)
	shakeWindowEnumeration = nil
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Name) < strings.ToLower(apps[j].Name) })
	return apps
}
