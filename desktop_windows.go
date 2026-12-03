package main

import (
	"image"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	user32         = syscall.NewLazyDLL("user32.dll")
	cursorPosition = user32.NewProc("GetCursorPos")
	asyncKeyState  = user32.NewProc("GetAsyncKeyState")
)

func openPointer() (func() (image.Point, bool), func(), string) {
	return func() (image.Point, bool) {
		var point struct{ X, Y int32 }
		ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&point)))
		held, _, _ := asyncKeyState.Call(1)
		return image.Pt(int(point.X), int(point.Y)), ok != 0 && held&0x8000 != 0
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
