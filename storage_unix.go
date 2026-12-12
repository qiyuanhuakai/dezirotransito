//go:build linux || darwin

package main

import (
	"os"
	"syscall"
)

func allocatedSize(_ string, info os.FileInfo) (int64, bool) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Blocks >= 0 {
		return st.Blocks * 512, true
	}
	return info.Size(), false
}
