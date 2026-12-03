package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
	name, err := winPath(path)
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(name)
	return err == nil && attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 &&
		(info.IsDir() || info.Mode().IsRegular())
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

var copyProgress = syscall.NewCallback(func(_, id uintptr) uintptr {
	ctx, ok := copyContexts.Load(id)
	if ok && ctx.(context.Context).Err() != nil {
		return 1 // COPYFILE2_PROGRESS_CANCEL
	}
	return 0
})

func copyNativeFile(ctx context.Context, source, dest string) error {
	from, err := winPath(source)
	if err != nil {
		return err
	}
	to, err := winPath(dest)
	if err != nil {
		return err
	}
	id := uintptr(copyContextID.Add(1))
	copyContexts.Store(id, ctx)
	defer copyContexts.Delete(id)
	params := copyFileParams{Flags: 1, Callback: copyProgress, Context: id}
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

func copyToStage(ctx context.Context, source, dest string, directory bool, engine string) error {
	if engine == "robocopy" {
		return copyRobocopy(ctx, source, dest, directory)
	}
	if !directory {
		return copyNativeFile(ctx, source, dest)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type filePair struct{ source, dest string }
	pairs := make(chan filePair)
	var workers sync.WaitGroup
	var firstError error
	var once sync.Once
	for range 4 {
		workers.Go(func() {
			for pair := range pairs {
				if err := copyNativeFile(ctx, pair.source, pair.dest); err != nil {
					once.Do(func() {
						firstError = err
						cancel()
					})
					return
				}
			}
		})
	}
	walkErr := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !copyable(info, path) {
			return fmt.Errorf("不支持复制此链接或特殊文件：%s", path)
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, relative)
		if entry.IsDir() {
			return os.Mkdir(target, 0700)
		}
		select {
		case pairs <- filePair{path, target}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	close(pairs)
	workers.Wait()
	if firstError != nil {
		return firstError
	}
	return walkErr
}

func copyRobocopy(ctx context.Context, source, dest string, directory bool) error {
	args := []string{filepath.Dir(source), filepath.Dir(dest), filepath.Base(source)}
	if directory {
		if err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !copyable(info, path) {
				return fmt.Errorf("不支持复制此链接或特殊文件：%s", path)
			}
			return nil
		}); err != nil {
			return err
		}
		args = []string{source, dest, "/E", "/MT:8"}
	}
	args = append(args, "/XJ", "/SL", "/R:1", "/W:1", "/COPY:DAT", "/DCOPY:DAT", "/NP", "/NFL", "/NDL", "/NJH", "/NJS")
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "robocopy.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return err
		}
		if code := exit.ExitCode(); code >= 8 || code < 0 {
			return fmt.Errorf("Robocopy 返回 %d：%s", code, strings.TrimSpace(strings.ToValidUTF8(string(output), "")))
		}
	}
	_, err = os.Lstat(dest)
	return err
}
