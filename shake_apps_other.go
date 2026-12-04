//go:build !windows && !linux && !darwin

package main

func shakeAppFilteringAvailable() bool { return false }
func foregroundShakeApp() string       { return "" }
func visibleShakeApps() []shakeApp     { return nil }
