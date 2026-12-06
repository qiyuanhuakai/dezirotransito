//go:build !windows && !linux && !darwin

package main

import "image"

func openPointer() (func() (image.Point, bool), func(), string) {
	return nil, func() {}, tr("此平台不提供全局摇晃检测")
}

func edgeAvailable() bool { return false }

func keyboardPanel() bool { return false }

func desktopLaunchArgs(args []string) []string { return args }

func (a *application) registerDesktopActions() error { return nil }
