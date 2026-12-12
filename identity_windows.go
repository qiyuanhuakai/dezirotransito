package main

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var openRecordedFile = kernel32.NewProc("OpenFileById")

const recordSharing = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

func localVolumeRoot(path string) string {
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || volume[1] != ':' {
		return ""
	}
	root := volume + "\\"
	ptr, err := windows.UTF16PtrFromString(root)
	if err != nil || windows.GetDriveType(ptr) != windows.DRIVE_FIXED {
		return ""
	}
	return root
}

func identifyPath(path string) diskIdentity {
	if localVolumeRoot(path) == "" {
		return diskIdentity{}
	}
	f, err := openMoveFile(path, windows.FILE_READ_ATTRIBUTES, recordSharing)
	if err != nil {
		return diskIdentity{}
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	h := windows.Handle(f.Fd())
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return diskIdentity{}
	}
	var fs [16]uint16
	if windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, nil, &fs[0], uint32(len(fs))) != nil || windows.UTF16ToString(fs[:]) != "NTFS" {
		return diskIdentity{}
	}
	return diskIdentity{Volume: uint64(info.VolumeSerialNumber), Index: uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow), Created: info.CreationTime.Nanoseconds()}
}

func locateIdentity(path string, id diskIdentity) string {
	root := localVolumeRoot(path)
	if root == "" || id.Index == 0 || openRecordedFile.Find() != nil {
		return ""
	}
	hint, err := openMoveFile(root, windows.FILE_READ_ATTRIBUTES, recordSharing)
	if err != nil {
		return ""
	}
	defer hint.Close()
	desc := struct {
		Size, Kind   uint32
		ID, Reserved uint64
	}{Size: 24, ID: id.Index}
	handle, _, _ := openRecordedFile.Call(hint.Fd(), uintptr(unsafe.Pointer(&desc)), windows.FILE_READ_ATTRIBUTES, recordSharing, 0, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT)
	h := windows.Handle(handle)
	if h == windows.InvalidHandle {
		return ""
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.NumberOfLinks > 1 && info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return ""
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return ""
	}
	candidate := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
	if strings.Contains(strings.ToLower(candidate), `\$recycle.bin\`) {
		return ""
	}
	return candidate
}
