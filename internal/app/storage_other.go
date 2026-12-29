//go:build !linux && !darwin && !windows

package app

import "os"

func allocatedSize(_ string, info os.FileInfo) (int64, bool) { return info.Size(), false }
