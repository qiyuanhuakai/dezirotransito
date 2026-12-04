package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func crossDevice(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }

func openMoveFile(path string, access, share uint32) (*os.File, error) {
	name, err := winPath(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func identityOf(f *os.File) (fileIdentity, bool, error) {
	var i windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &i); err != nil {
		return fileIdentity{}, false, err
	}
	if i.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fileIdentity{}, false, fmt.Errorf("路径已变为重解析点：%s", f.Name())
	}
	return fileIdentity{i.VolumeSerialNumber, i.FileIndexHigh, i.FileIndexLow, i.LastWriteTime.Nanoseconds(), int64(i.FileSizeHigh)<<32 | int64(i.FileSizeLow)}, i.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0, nil
}
func sourceIdentity(path string) (fileIdentity, error) {
	f, err := openMoveFile(path, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	if err != nil {
		return fileIdentity{}, err
	}
	defer f.Close()
	id, _, err := identityOf(f)
	return id, err
}

// Keep both objects open during comparison and mark only the verified source
// handle for deletion. A newly added directory child makes disposition fail.
func (batch *transferBatch) cleanMovedTree(ctx context.Context, source, dest string, manifest map[string]fileIdentity) error {
	children := make(map[string][]string)
	for rel := range manifest {
		if rel != "." {
			p := filepath.Dir(rel)
			children[p] = append(children[p], rel)
		}
	}
	left, right := make([]byte, 128<<10), make([]byte, 128<<10)
	var clean func(string) error
	clean = func(rel string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		src, err := openMoveFile(filepath.Join(source, rel), windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ)
		if err != nil {
			return err
		}
		defer src.Close()
		id, isDir, err := identityOf(src)
		if err != nil {
			return err
		}
		if id != manifest[rel] {
			return fmt.Errorf("源已更改：%s", src.Name())
		}
		dst, err := openMoveFile(filepath.Join(dest, rel), windows.GENERIC_READ, windows.FILE_SHARE_READ)
		if err != nil {
			return err
		}
		defer dst.Close()
		_, destDir, err := identityOf(dst)
		if err != nil {
			return err
		}
		if destDir != isDir {
			return fmt.Errorf("目标类型已更改：%s", dst.Name())
		}
		if !isDir {
			release, err := batch.acquire(ctx, id.size)
			if err != nil {
				return err
			}
			defer release()
			if err := equalData(ctx, src, dst, left, right); err != nil {
				return err
			}
		}
		streams, err := namedStreams(src)
		if err != nil {
			return err
		}
		for _, stream := range streams {
			a, err := openMoveFile(src.Name()+stream, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
			if err != nil {
				return err
			}
			defer a.Close()
			b, err := openMoveFile(dst.Name()+stream, windows.GENERIC_READ, windows.FILE_SHARE_READ)
			if err != nil {
				return err
			}
			defer b.Close()
			if err := equalData(ctx, a, b, left, right); err != nil {
				return err
			}
		}
		for _, child := range children[rel] {
			if err := clean(child); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		remove := byte(1)
		handle := windows.Handle(src.Fd())
		err = windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, &remove, 1)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			// Delete through the pinned handle without changing read-only attributes
			// on this file or on any sibling hard links.
			flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE)
			err = windows.SetFileInformationByHandle(handle, windows.FileDispositionInfoEx, (*byte)(unsafe.Pointer(&flags)), 4)
		}
		if err != nil {
			return &os.PathError{Op: "remove", Path: src.Name(), Err: err}
		}
		return nil
	}
	return clean(".")
}

func equalData(ctx context.Context, a, b *os.File, left, right []byte) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, errA := io.ReadFull(a, left)
		m, errB := io.ReadFull(b, right)
		eof := func(err error) bool { return err == io.EOF || err == io.ErrUnexpectedEOF }
		if errA != nil && !eof(errA) {
			return errA
		}
		if errB != nil && !eof(errB) {
			return errB
		}
		if n != m || !bytes.Equal(left[:n], right[:m]) {
			return fmt.Errorf("源与目标内容不同：%s", a.Name())
		}
		if eof(errA) {
			return nil
		}
	}
}

// FILE_STREAM_INFO is a chain of variable-length UTF-16 names. Enumerating on
// the pinned source handle also works for streams attached to directories.
func namedStreams(f *os.File) ([]string, error) {
	h := windows.Handle(f.Fd())
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return nil, err
	}
	if flags&windows.FILE_NAMED_STREAMS == 0 {
		return nil, nil
	}
	for size := 4096; size <= 16<<20; size *= 2 {
		buf := make([]byte, size)
		err := windows.GetFileInformationByHandleEx(h, windows.FileStreamInfo, &buf[0], uint32(size))
		if errors.Is(err, windows.ERROR_MORE_DATA) || errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			continue
		}
		if errors.Is(err, windows.ERROR_HANDLE_EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var streams []string
		for len(buf) >= 24 {
			next, n := int(binary.LittleEndian.Uint32(buf)), int(binary.LittleEndian.Uint32(buf[4:]))
			if n < 0 || n > len(buf)-24 || n%2 != 0 {
				break
			}
			if n > 0 {
				name := string(utf16.Decode(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[24])), n/2)))
				if name != "::$DATA" {
					streams = append(streams, name)
				}
			}
			if next == 0 {
				return streams, nil
			}
			if next < 24+n || next > len(buf) {
				break
			}
			buf = buf[next:]
		}
		return nil, fmt.Errorf("无效的数据流信息：%s", f.Name())
	}
	return nil, fmt.Errorf("无法枚举全部数据流：%s", f.Name())
}
