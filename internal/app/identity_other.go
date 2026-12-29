//go:build !linux && !windows && !darwin

package app

func identifyPath(string) diskIdentity           { return diskIdentity{} }
func locateIdentity(string, diskIdentity) string { return "" }
