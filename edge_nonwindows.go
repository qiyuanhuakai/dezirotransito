//go:build !windows

package main

import "github.com/egoist/mygo"

func fitNativeEdge(_ *mygo.Window, _ mygo.Rectangle, _ string, _ float64) {}

func setBackdropDark(_ *mygo.Window, _ bool) {}

func trimIdleWorkingSet() {}
