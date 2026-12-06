package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/qiyuanhuakai/dezirotransito/internal/wincopy"
	"golang.org/x/sys/windows"
)

var (
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	moveFileEx = kernel32.NewProc("MoveFileExW")
)

// Query the destination volume itself so directories mounted below a drive root
// get their own storage policy. An unavailable property keeps the default budget.
func volumeSeekProfile(parent string) seekProfile {
	path, err := winPath(parent)
	if err != nil {
		return seekUnknown
	}
	mount := make([]uint16, 32768)
	var guid [64]uint16
	if windows.GetVolumePathName(path, &mount[0], uint32(len(mount))) != nil {
		return seekUnknown
	}
	if windows.GetDriveType(&mount[0]) == windows.DRIVE_REMOTE {
		return seekRemote
	}
	if windows.GetVolumeNameForVolumeMountPoint(&mount[0], &guid[0], uint32(len(guid))) != nil {
		return seekUnknown
	}
	name, err := windows.UTF16PtrFromString(strings.TrimSuffix(windows.UTF16ToString(guid[:]), string(filepath.Separator)))
	if err != nil {
		return seekUnknown
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return seekUnknown
	}
	defer windows.CloseHandle(h)
	query := [3]uint32{7, 0, 0} // StorageDeviceSeekPenaltyProperty, PropertyStandardQuery
	var out struct {
		Version, Size uint32
		Incurs        byte
		Padding       [3]byte
	}
	var n uint32
	err = windows.DeviceIoControl(h, 0x002d1400, (*byte)(unsafe.Pointer(&query[0])), uint32(unsafe.Sizeof(query)), (*byte)(unsafe.Pointer(&out)), uint32(unsafe.Sizeof(out)), &n, nil)
	if err != nil || n < 9 || out.Size < 9 {
		return seekUnknown
	}
	if out.Incurs != 0 {
		return seekRotational
	}
	return seekFast
}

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

func (b *transferBatch) copyIndependentEntry(ctx context.Context, source, dest string, directory bool, size int64) error {
	from, err := winPath(source)
	if err != nil {
		return err
	}
	to, err := winPath(dest)
	if err != nil {
		return err
	}
	var window *wincopy.StreamWindow
	if !directory {
		window = b.takeStreamWindow(size)
		if window != nil {
			defer b.wideStream.Store(false)
		}
	}
	method, err := wincopy.Copy(ctx, from, to, directory, true, size, progressFrom(ctx).add, nil, b.streamOptions(window))
	if err != nil {
		return &fs.PathError{Op: tr("传输"), Path: source, Err: err}
	}
	b.recordMethod(method)
	return nil
}

func (b *transferBatch) streamOptions(w *wincopy.StreamWindow) *wincopy.StreamWindow {
	if w == nil {
		if b.independentIO {
			return nil
		}
		w = &wincopy.StreamWindow{}
	}
	w.Kernel = !b.independentIO
	return w
}

// Give at most one stream per job the expanded budget. Other large files
// continue copying with the normal queue instead of waiting for the lease.
func (b *transferBatch) takeStreamWindow(size int64) *wincopy.StreamWindow {
	requests := windowRequests(b.windowMode)
	if b.independentIO || requests == 0 || size < 1<<30 || b.storage() != seekFast || !b.wideStream.CompareAndSwap(false, true) {
		return nil
	}
	return &wincopy.StreamWindow{Limit: requests, Adaptive: b.windowMode == "adaptive"}
}

func (b *transferBatch) copyLoose(ctx context.Context, source, name, conflict string, size int64) (string, string, error) {
	window := b.takeStreamWindow(size)
	if window != nil {
		defer b.wideStream.Store(false)
	}
	return b.copyLooseWithWindow(ctx, source, name, conflict, size, window)
}

// Publish through the handle that created this private sibling.
func (b *transferBatch) copyLooseWithWindow(ctx context.Context, source, name, conflict string, size int64, window *wincopy.StreamWindow) (dest, status string, err error) {
	progress := progressFrom(ctx)
	progress.include(size)
	progress.endEnumeration()
	from, e := winPath(source)
	if e != nil {
		return "", "", e
	}
	stage := filepath.Join(b.parent, ".dezirotransito-"+rand.Text())
	to, e := winPath(stage)
	if e != nil {
		return "", "", e
	}
	if b.independentIO && b.adaptiveIOCP && !b.multipleRoots && size >= 2<<30 && b.storage() == seekFast {
		if window == nil {
			window = &wincopy.StreamWindow{}
		}
		window.Adaptive = true
	}
	release, e := b.acquire(ctx, size)
	if e != nil {
		return "", "", e
	}
	var owned windows.Handle
	method, e := wincopy.Copy(ctx, from, to, false, b.multipleRoots, size, progress.add, &owned, b.streamOptions(window))
	turn, ordered := ctx.Value(nameTurnKey{}).(nameTurn)
	if ordered {
		release() // The earlier input may still need an I/O permit to finish.
	} else {
		defer release()
	}
	published := false
	defer func() {
		if owned == 0 {
			return
		}
		if !published {
			err = errors.Join(err, discardStagedFile(owned))
		}
		err = errors.Join(err, windows.CloseHandle(owned))
	}()
	if e != nil {
		return "", "", &fs.PathError{Op: tr("传输"), Path: source, Err: e}
	}
	if ordered {
		if e := turn.wait(ctx); e != nil {
			return "", "", e
		}
	}
	b.recordMethod(method)
	dest, status, err = b.publishSibling(ctx, stage, name, conflict, false, func(_, final string) error {
		return wincopy.Rename(owned, filepath.Base(final))
	})
	published = err == nil && status != "skipped"
	if published {
		status = "copied"
	}
	return
}

func discardStagedFile(h windows.Handle) error {
	flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE)
	err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&flags)), 4)
	if err == nil {
		return nil
	}
	remove := byte(1)
	err = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &remove, 1)
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return err
	}
	// Downlevel filesystems may require clearing our staging file's read-only bit.
	var basic struct {
		Times [4]int64
		Attr  uint32
		Pad   uint32
	}
	basic.Attr = windows.FILE_ATTRIBUTE_NORMAL
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))); err != nil {
		return err
	}
	return windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &remove, 1)
}

func (b *transferBatch) recordMethod(method uint32) {
	switch method {
	case 5:
		b.iocpFiles.Add(1)
	case 1, 2:
		b.chunkFiles.Add(1)
	case 3:
		b.zeroTailFiles.Add(1)
	}
}
