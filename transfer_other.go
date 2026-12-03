//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
)

var errWindowsCopy = errors.New("增强复制仅在 Windows 上可用")

func copyable(_ os.FileInfo, _ string) bool { return false }

func copyToStage(context.Context, string, string, bool, string) error { return errWindowsCopy }

func publishCopy(string, string) error { return errWindowsCopy }
