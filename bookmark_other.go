//go:build !darwin

package main

func sourceBookmark(string) string  { return "" }
func resolveBookmark(string) string { return "" }
