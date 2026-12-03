//go:build !windows

package main

func explorerEnabled() bool { return false }

func setExplorer(bool) error { return errWindowsCopy }
