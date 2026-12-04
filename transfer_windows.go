package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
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
	Cancel   uintptr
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
	from, err := winPath(source)
	if err != nil {
		return err
	}
	to, err := winPath(dest)
	if err != nil {
		return err
	}
	id := uintptr(copyContextID.Add(1))
	counter := &fileCounter{ctx: ctx, meter: progressFrom(ctx)}
	copyContexts.Store(id, counter)
	defer copyContexts.Delete(id)
	params := copyFileParams{Flags: 1, Callback: copyProgress, Context: id}
	if directory {
		params.Flags |= 0x80 /* COPY_FILE_DIRECTORY */
	}
	params.Size = uint32(unsafe.Sizeof(params))
	result, _, _ := copyFile2.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(&params)))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if status := uint32(result); status != 0 {
		if status>>16 == 0x8007 {
			return &fs.PathError{Op: "CopyFile2", Path: source, Err: syscall.Errno(status & 0xffff)}
		}
		return fmt.Errorf("CopyFile2 返回 HRESULT 0x%08X", status)
	}
	return nil
}
