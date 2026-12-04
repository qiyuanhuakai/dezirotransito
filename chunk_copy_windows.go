package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ntCopyFileChunk = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtCopyFileChunk")

type fileBasicInfo struct {
	creation, access, write, change int64
	attributes                      uint32
	padding                         uint32
}

func readBasic(h windows.Handle) (fileBasicInfo, error) {
	var info fileBasicInfo
	err := windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	return info, err
}

func localNTFS(h windows.Handle) (uint32, bool) {
	var serial uint32
	var fsName [32]uint16
	err := windows.GetVolumeInformationByHandle(h, nil, 0, &serial, nil, nil, &fsName[0], uint32(len(fsName)))
	return serial, err == nil && windows.UTF16ToString(fsName[:]) == "NTFS"
}

// Decline before publishing if the filesystem or metadata needs the native
// whole-file copier. The synchronous guard denies writes and renames while
// the overlapped handles work on the unnamed data stream.
func tryChunkCopy(ctx context.Context, source, dest string, size int64) (used bool, err error) {
	vol := filepath.VolumeName(source)
	if len(vol) != 2 || !strings.EqualFold(vol, filepath.VolumeName(dest)) || ntCopyFileChunk.Find() != nil {
		return false, nil
	}
	root, _ := windows.UTF16PtrFromString(vol + `\`)
	if windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return false, nil
	}
	guard, err := openMoveFile(source, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	if err != nil {
		return false, nil
	}
	defer guard.Close()
	h := windows.Handle(guard.Fd())
	volume, ok := localNTFS(h)
	if !ok {
		return false, nil
	}
	basic, err := readBasic(h)
	const ordinary = windows.FILE_ATTRIBUTE_NORMAL | windows.FILE_ATTRIBUTE_ARCHIVE | windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM | windows.FILE_ATTRIBUTE_NOT_CONTENT_INDEXED
	if err == nil && basic.attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return true, fmt.Errorf("源路径已变为重解析点：%s", source)
	}
	if err != nil || basic.attributes&^ordinary != 0 {
		return false, nil
	}
	var ea uint32
	if windows.NtQueryInformationFile(h, &windows.IO_STATUS_BLOCK{}, (*byte)(unsafe.Pointer(&ea)), 4, windows.FileEaInformation) != nil || ea != 0 {
		return false, nil
	}
	streams, err := namedStreams(guard)
	if err != nil || len(streams) != 0 {
		return false, nil
	}
	var original windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &original); err != nil || int64(original.FileSizeHigh)<<32|int64(original.FileSizeLow) != size {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	from, err := winPath(source)
	if err != nil {
		return true, err
	}
	src, err := windows.CreateFile(from, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return false, nil
	}
	defer windows.CloseHandle(src)
	var opened windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(src, &opened); err != nil || opened.VolumeSerialNumber != original.VolumeSerialNumber || opened.FileIndexHigh != original.FileIndexHigh || opened.FileIndexLow != original.FileIndexLow {
		return true, fmt.Errorf("源文件已更改：%s", source)
	}
	to, err := winPath(dest)
	if err != nil {
		return true, err
	}
	dst, err := windows.CreateFile(to, windows.GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES|windows.DELETE, 0, nil, windows.CREATE_NEW, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return false, nil
	}
	// Remove only the handle we created. A fallback must see a fresh staging name.
	defer func() {
		if !used || err != nil {
			remove := byte(1)
			cleanErr := windows.SetFileInformationByHandle(dst, windows.FileDispositionInfo, &remove, 1)
			if cleanErr != nil {
				used = true
				err = errors.Join(err, cleanErr)
			}
		}
		if closeErr := windows.CloseHandle(dst); closeErr != nil {
			used = true
			err = errors.Join(err, closeErr)
		}
	}()
	dstVolume, ok := localNTFS(dst)
	attrs, err := readBasic(dst)
	if !ok || dstVolume != volume || err != nil || attrs.attributes&^ordinary != 0 {
		return false, nil
	}
	if err = windows.Ftruncate(dst, size); err != nil {
		return true, err
	}
	copied, err := copyChunks(ctx, src, dst, size, progressFrom(ctx).add)
	if err != nil {
		if copied == 0 && (errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_PARAMETER)) {
			return false, nil
		}
		return true, err
	}
	after, err := readBasic(h)
	if err != nil {
		return true, err
	}
	if after.change != basic.change {
		return true, fmt.Errorf("复制期间源文件已更改：%s", source)
	}
	// CopyFile2 gives the destination fresh creation/access times and marks it archived.
	basic.creation, basic.access = 0, 0
	basic.attributes = (basic.attributes &^ windows.FILE_ATTRIBUTE_NORMAL) | windows.FILE_ATTRIBUTE_ARCHIVE
	err = windows.SetFileInformationByHandle(dst, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	return true, err
}

type chunkSlot struct {
	event   windows.Handle
	result  windows.IO_STATUS_BLOCK
	offset  int64
	length  uint32
	pending bool
}

func (s *chunkSlot) complete(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if s.length == 0 {
		return 0, nil
	}
	for s.pending {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		status, err := windows.WaitForSingleObject(s.event, 50)
		if err != nil {
			return 0, err
		}
		if status == windows.WAIT_OBJECT_0 {
			s.pending = false
		}
	}
	if s.result.Status != 0 {
		return 0, s.result.Status.Errno()
	}
	if s.result.Information != uintptr(s.length) {
		return 0, io.ErrShortWrite
	}
	n := s.length
	s.length = 0
	return int64(n), nil
}

func copyChunks(ctx context.Context, src, dst windows.Handle, size int64, advance func(int64)) (int64, error) {
	const chunk int64 = 16 << 20
	var slots [4]chunkSlot
	var pin runtime.Pinner
	pin.Pin(&slots[0])
	defer pin.Unpin()
	defer func() {
		for i := range slots {
			if slots[i].pending {
				windows.CancelIoEx(src, nil)
				windows.CancelIoEx(dst, nil)
				break
			}
		}
		for i := range slots {
			if slots[i].pending {
				windows.WaitForSingleObject(slots[i].event, windows.INFINITE)
			}
			if slots[i].event != 0 {
				windows.CloseHandle(slots[i].event)
			}
		}
	}()
	for i := range slots {
		event, err := windows.CreateEvent(nil, 0, 0, nil)
		if err != nil {
			return 0, err
		}
		slots[i].event = event
	}
	var copied int64
	finish := func(s *chunkSlot) error {
		n, err := s.complete(ctx)
		if n > 0 {
			copied += n
			advance(n)
		}
		return err
	}
	index := 0
	for off := int64(0); off < size; {
		s := &slots[index]
		if err := finish(s); err != nil {
			return copied, err
		}
		if err := ctx.Err(); err != nil {
			return copied, err
		}
		s.offset = off
		s.length = uint32(min(size-off, chunk))
		s.result = windows.IO_STATUS_BLOCK{}
		if err := windows.ResetEvent(s.event); err != nil {
			return copied, err
		}
		status, _, _ := ntCopyFileChunk.Call(uintptr(src), uintptr(dst), uintptr(s.event), uintptr(unsafe.Pointer(&s.result)), uintptr(s.length), uintptr(unsafe.Pointer(&s.offset)), uintptr(unsafe.Pointer(&s.offset)), 0, 0, 0)
		switch v := windows.NTStatus(status); v {
		case 0:
		case windows.STATUS_PENDING:
			s.pending = true
		default:
			return copied, v.Errno()
		}
		off += int64(s.length)
		index = (index + 1) % len(slots)
	}
	for i := range slots {
		if err := finish(&slots[i]); err != nil {
			return copied, err
		}
	}
	return copied, ctx.Err()
}
