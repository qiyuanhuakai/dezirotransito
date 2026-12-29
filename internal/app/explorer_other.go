//go:build !windows

package app

func explorerEnabled() bool { return false }

func setExplorer(bool) error { return errWindowsCopy }
