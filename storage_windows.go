package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func allocatedSize(path string, info os.FileInfo) (int64, bool) {
	f, err := openMoveFile(path, windows.FILE_READ_ATTRIBUTES, recordSharing)
	if err != nil {
		return info.Size(), false
	}
	defer f.Close()
	var standard struct {
		Allocation, End   int64
		Links             uint32
		Delete, Directory byte
		Padding           [2]byte
	}
	if windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileStandardInfo, (*byte)(unsafe.Pointer(&standard)), uint32(unsafe.Sizeof(standard))) != nil || standard.Allocation < 0 {
		return info.Size(), false
	}
	return standard.Allocation, true
}
