package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	copyFile2  = kernel32.NewProc("CopyFile2")
	moveFileEx = kernel32.NewProc("MoveFileExW")
)

func copyable(info os.FileInfo, path string) bool {
	attrs, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 && (info.IsDir() || info.Mode().IsRegular())
}

func winPath(path string) (*uint16, error) {
	if strings.HasPrefix(path, `\\?\`) {
		return syscall.UTF16PtrFromString(path)
	}
	if strings.HasPrefix(path, `\\`) {
		return syscall.UTF16PtrFromString(`\\?\UNC\` + path[2:])
	}
	return syscall.UTF16PtrFromString(`\\?\` + path)
}

func publishCopy(source, dest string) error {
	from, err := winPath(source)
	if err != nil {
		return err
	}
	to, err := winPath(dest)
	if err != nil {
		return err
	}
	ok, _, failure := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0)
	if ok == 0 {
		return failure
	}
	return nil
}

type copyFileParams struct {
	Size     uint32
	Flags    uint32
	Cancel   *uint32
	Callback uintptr
	Context  uintptr
}

var (
	copyContexts  sync.Map
	copyContextID atomic.Uint64
)

type fileCounter struct {
	ctx   context.Context
	meter *itemProgress
	last  int64
}

// The common header is followed by the ChunkFinished union member (winbase.h).
type chunkFinished struct {
	Kind, Padding, Stream, Flags                             uint32
	Source, Destination                                      uintptr
	Number, Size, StreamSize, StreamDone, FileSize, FileDone uint64
}

var copyProgress = syscall.NewCallback(func(msg *chunkFinished, id uintptr) uintptr {
	if value, ok := copyContexts.Load(id); ok {
		file := value.(*fileCounter)
		if file.ctx.Err() != nil {
			return 1
		}
		if msg != nil && msg.Kind == 2 {
			n := int64(msg.FileDone)
			file.meter.add(n - file.last)
			file.last = max(n, file.last)
		}
	}
	return 0
})

func copyNativeFile(ctx context.Context, source, dest string, directory bool) error {
	return copyWindowsEntry(ctx, source, dest, directory, -1, false, 0)
}

func (b *transferBatch) copyRegular(ctx context.Context, source, dest string, info os.FileInfo) error {
	size := info.Size()
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	sparse := ok && attr.FileAttributes&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
	if b.smart && sparse && windows.RtlGetVersion().BuildNumber >= 22621 {
		const enableSparse = 0x20000000 // COPY_FILE_ENABLE_SPARSE_COPY
		err := copyWindowsEntry(ctx, source, dest, false, size, true, enableSparse)
		if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) && !errors.Is(err, windows.ERROR_NOT_SUPPORTED) && !errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
			return err
		}
		if _, statErr := os.Lstat(dest); !errors.Is(statErr, fs.ErrNotExist) {
			return err
		}
	}
	if b.smart && !sparse && size >= 512<<20 {
		if used, err := tryChunkCopy(ctx, source, dest, size); used || err != nil {
			if err == nil {
				b.chunkFiles.Add(1)
			}
			return err
		}
	}
	return copyWindowsEntry(ctx, source, dest, false, size, b.smart, 0)
}

func copyWindowsEntry(ctx context.Context, source, dest string, directory bool, size int64, smart bool, flags uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	from, err := winPath(source)
	if err != nil {
		return err
	}
	to, err := winPath(dest)
	if err != nil {
		return err
	}
	params := copyFileParams{}
	params.Size = uint32(unsafe.Sizeof(params))
	params.Flags = 1 | flags // COPY_FILE_FAIL_IF_EXISTS
	if directory {
		params.Flags |= 0x80
	}
	small := smart && !directory && size <= 1<<20
	if small {
		// Windows checks pfCancel during the call, including on named streams.
		// Publish logical bytes once per small file instead of entering Go per chunk.
		params.Cancel = new(uint32)
		flag := params.Cancel
		stop := context.AfterFunc(ctx, func() { atomic.StoreUint32(flag, 1) })
		defer stop()
	} else {
		id := uintptr(copyContextID.Add(1))
		copyContexts.Store(id, &fileCounter{ctx: ctx, meter: progressFrom(ctx)})
		defer copyContexts.Delete(id)
		params.Callback, params.Context = copyProgress, id
	}
	result, _, _ := copyFile2.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(&params)))
	status := uint32(result)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if status != 0 {
		if status>>16 == 0x8007 {
			return &fs.PathError{Op: "CopyFile2", Path: source, Err: syscall.Errno(status & 0xffff)}
		}
		return fmt.Errorf("CopyFile2 返回 HRESULT 0x%08X", status)
	}
	if small {
		progressFrom(ctx).add(size)
	}
	return nil
}
