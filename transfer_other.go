//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
)

var errWindowsCopy = errors.New("增强复制仅在 Windows 上可用")

func copyable(_ os.FileInfo, _ string) bool { return false }

func copyNativeEntry(context.Context, string, string, os.FileInfo) error { return errWindowsCopy }

func publishCopy(string, string) error { return errWindowsCopy }

func crossDevice(error) bool                      { return false }
func sourceIdentity(string) (fileIdentity, error) { return fileIdentity{}, errWindowsCopy }
func (*transferBatch) cleanMovedTree(context.Context, string, string, map[string]fileIdentity) error {
	return errWindowsCopy
}

func (*transferBatch) copyIndependentEntry(context.Context, string, string, bool, int64) error {
	return errWindowsCopy
}

func (*transferBatch) copyLoose(context.Context, string, string, string, int64) (string, string, error) {
	return "", "", errWindowsCopy
}

func volumeSeekProfile(string) seekProfile { return seekUnknown }
