//go:build !linux && !windows && !darwin

package main

func identifyPath(string) diskIdentity           { return diskIdentity{} }
func locateIdentity(string, diskIdentity) string { return "" }
