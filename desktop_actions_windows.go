package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func desktopLaunchArgs(args []string) []string { return args }

func (a *application) registerDesktopActions() error {
	exe, err := executablePath()
	if err != nil {
		return err
	}
	var iconErr error
	if a.explorer {
		iconErr = updateExplorerIcon(exe)
	}
	// The installer creates the shortcut. Repair it for existing installations
	// that received this version through the in-app updater.
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "Uninstall.exe")); err != nil {
		return iconErr
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_SendTo, windows.KF_FLAG_CREATE)
	if err != nil {
		return errors.Join(iconErr, err)
	}
	shortcut := filepath.Join(dir, appName+".lnk")
	if _, err := os.Lstat(shortcut); !errors.Is(err, os.ErrNotExist) {
		return errors.Join(iconErr, err)
	}
	return errors.Join(iconErr, createSendToShortcut(shortcut, exe))
}

func updateExplorerIcon(exe string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, explorerKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue("Icon", explorerIcon(exe))
}

func explorerIcon(exe string) string { return `"` + exe + `",0` }

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	coInitializeEx       = ole32.NewProc("CoInitializeEx")
	coUninitialize       = ole32.NewProc("CoUninitialize")
	coCreateInstance     = ole32.NewProc("CoCreateInstance")
	classShellLink       = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	interfaceShellLinkW  = windows.GUID{Data1: 0x000214f9, Data4: classShellLink.Data4}
	interfacePersistFile = windows.GUID{Data1: 0x0000010b, Data4: classShellLink.Data4}
)

func createSendToShortcut(path, exe string) error {
	filename, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	args, _ := windows.UTF16PtrFromString("--collect")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartmentThreaded = 2
	hr, _, _ := coInitializeEx.Call(0, apartmentThreaded)
	if int32(hr) >= 0 {
		defer coUninitialize.Call()
	} else if uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE: this thread already has COM.
		return comError("CoInitializeEx", hr)
	}

	const inprocServer = 1
	const queryInterface, release = 0, 2
	const setArguments, setPath, save = 11, 20, 6
	var link **[21]uintptr // IShellLinkW vtable
	hr, _, _ = coCreateInstance.Call(uintptr(unsafe.Pointer(&classShellLink)), 0, inprocServer,
		uintptr(unsafe.Pointer(&interfaceShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if err := comError("CoCreateInstance(IShellLinkW)", hr); err != nil {
		return err
	}
	defer syscall.SyscallN((*link)[release], uintptr(unsafe.Pointer(link)))
	hr, _, _ = syscall.SyscallN((*link)[setPath], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(target)))
	if err := comError("IShellLinkW.SetPath", hr); err != nil {
		return err
	}
	hr, _, _ = syscall.SyscallN((*link)[setArguments], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(args)))
	if err := comError("IShellLinkW.SetArguments", hr); err != nil {
		return err
	}

	var file **[9]uintptr // IPersistFile vtable
	hr, _, _ = syscall.SyscallN((*link)[queryInterface], uintptr(unsafe.Pointer(link)),
		uintptr(unsafe.Pointer(&interfacePersistFile)), uintptr(unsafe.Pointer(&file)))
	if err := comError("QueryInterface(IPersistFile)", hr); err != nil {
		return err
	}
	defer syscall.SyscallN((*file)[release], uintptr(unsafe.Pointer(file)))
	hr, _, _ = syscall.SyscallN((*file)[save], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(filename)), 1)
	return comError("IPersistFile.Save", hr)
}

func comError(action string, hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return fmt.Errorf("%s: HRESULT %#08x", action, uint32(hr))
}
