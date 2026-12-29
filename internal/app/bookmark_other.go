//go:build !darwin

package app

func sourceBookmark(string) string  { return "" }
func resolveBookmark(string) string { return "" }
