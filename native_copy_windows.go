package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Used only by the explicitly selected Windows CopyFile2 engine.
var copyFile2 = kernel32.NewProc("CopyFile2")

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

var nativeSparseFlag = sync.OnceValue(func() uint32 {
	if windows.RtlGetVersion().BuildNumber >= 22621 {
		return 0x20000000 // COPY_FILE_ENABLE_SPARSE_COPY
	}
	return 0
})

func copyNativeEntry(ctx context.Context, source, dest string, info os.FileInfo) error {
	var flags uint32
	if !info.IsDir() && sparseSource(info) {
		flags = nativeSparseFlag()
	}
	return copyNativeFileWithFlags(ctx, source, dest, info.IsDir(), flags, info.Size())
}

func copyNativeFileWithFlags(ctx context.Context, source, dest string, directory bool, flags uint32, size int64) error {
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
	tiny := !directory && size >= 0 && size <= 256<<10
	if tiny {
		// A complete small file is one progress update. Windows still polls
		// the cancel flag when an alternate stream or a remote read takes time.
		var canceled uint32
		params.Cancel = &canceled
		stop := context.AfterFunc(ctx, func() { atomic.StoreUint32(&canceled, 1) })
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
		return fmt.Errorf(tr("CopyFile2 返回 HRESULT 0x%08X"), status)
	}
	if tiny {
		progressFrom(ctx).add(size)
	}
	return nil
}
