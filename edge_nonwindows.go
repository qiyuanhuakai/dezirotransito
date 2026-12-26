//go:build !windows

package main

import "github.com/egoist/mygo"

func createEdgeWindow(_ *application, options mygo.WindowOptions) edgeWindow {
	return mygo.NewWindow(options)
}

func fitNativeEdge(_ edgeWindow, _ mygo.Rectangle, _ string, _ float64) bool { return true }

func setBackdropDark(_ *mygo.Window, _ bool) {}

func trimIdleWorkingSet() bool { return false }

func sessionInputStamp() (uint32, bool) { return 0, false }
