//go:build !darwin

package app

func shakeAppBundleID(string) string { return "" }
