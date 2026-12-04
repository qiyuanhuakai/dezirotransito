package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func chunkTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, ok := localNTFS(windows.Handle(f.Fd())); !ok || ntCopyFileChunk.Find() != nil {
		t.Skip("requires local NTFS and NtCopyFileChunk")
	}
	return dir
}
func TestKernelChunksTailAndMetadata(t *testing.T) {
	dir := chunkTestDir(t)
	src := filepath.Join(dir, "source")
	const size = 65<<20 + 53 // exercises slot reuse and a non-sector-aligned tail
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	expected := sha256.New()
	_, err = io.CopyN(io.MultiWriter(f, expected), rand.New(rand.NewSource(97)), size)
	if err = errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1_500_000_000, 0)
	if err := os.Chtimes(src, when, when); err != nil {
		t.Fatal(err)
	}
	name, _ := winPath(src)
	if err := windows.SetFileAttributes(name, windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(dir, "native")
	out := filepath.Join(dir, "chunked")
	if err := copyNativeFile(t.Context(), src, native, false); err != nil {
		t.Fatal(err)
	}
	meter := &copyMeter{}
	progress := &itemProgress{meter: meter, size: size}
	ctx := context.WithValue(t.Context(), itemProgressKey{}, progress)
	if used, err := tryChunkCopy(ctx, src, out, size); !used || err != nil {
		t.Fatalf("used=%v err=%v", used, err)
	}
	if meter.written != size {
		t.Fatal("completed bytes", meter.written)
	}
	attrs := func(path string) fileBasicInfo {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		info, err := readBasic(windows.Handle(f.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	want, got := attrs(native), attrs(out)
	if got.write != want.write || got.attributes != want.attributes {
		t.Fatalf("native=%+v chunked=%+v", want, got)
	}
	f, err = os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	actual := sha256.New()
	if _, err := io.Copy(actual, f); err != nil || !bytes.Equal(actual.Sum(nil), expected.Sum(nil)) {
		t.Fatal("data mismatch", err)
	}
}
func TestKernelChunksDeclineSpecialMetadata(t *testing.T) {
	for _, kind := range []string{"stream", "ea", "sparse", "existing"} {
		t.Run(kind, func(t *testing.T) {
			dir := chunkTestDir(t)
			src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "dest")
			writeFile(t, src, "data")
			switch kind {
			case "stream":
				writeFile(t, src+":note", "metadata")
			case "existing":
				writeFile(t, dst, "untouched")
			case "ea", "sparse":
				f, err := os.OpenFile(src, os.O_RDWR, 0)
				if err != nil {
					t.Fatal(err)
				}
				h := windows.Handle(f.Fd())
				if kind == "ea" { // FILE_FULL_EA_INFORMATION for KEY=value.
					data := []byte{0, 0, 0, 0, 0, 3, 5, 0, 'K', 'E', 'Y', 0, 'v', 'a', 'l', 'u', 'e'}
					var aligned [5]uint32
					buffer := unsafe.Slice((*byte)(unsafe.Pointer(&aligned[0])), 20)
					copy(buffer, data)
					err = windows.NtSetEaFile(h, &windows.IO_STATUS_BLOCK{}, &buffer[0], uint32(len(data)))
				} else {
					var n uint32
					err = windows.DeviceIoControl(h, windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil)
				}
				if err = errors.Join(err, f.Close()); err != nil {
					t.Fatal(err)
				}
			}
			if used, err := tryChunkCopy(t.Context(), src, dst, 4); used || err != nil {
				t.Fatal(used, err)
			}
			if kind == "existing" {
				checkFile(t, dst, "untouched")
			} else if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected target", err)
			}
		})
	}
}
func TestKernelChunksDrainOnCancel(t *testing.T) {
	dir := chunkTestDir(t)
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	const size = 80 << 20
	if err = errors.Join(f.Truncate(size), f.Close()); err != nil {
		t.Fatal(err)
	}
	open := func(path string, access, creation uint32) windows.Handle {
		n, _ := winPath(path)
		h, err := windows.CreateFile(n, access, 0, nil, creation, windows.FILE_FLAG_OVERLAPPED, 0)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	in := open(src, windows.GENERIC_READ, windows.OPEN_EXISTING)
	out := open(dst, windows.GENERIC_WRITE, windows.CREATE_NEW)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	copied, err := copyChunks(ctx, in, out, size, func(int64) { cancel() })
	windows.CloseHandle(out)
	windows.CloseHandle(in)
	if !errors.Is(err, context.Canceled) || copied == 0 || copied >= size {
		t.Fatalf("copied=%d err=%v", copied, err)
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
}

func writeSparseFixture(t *testing.T, f *os.File, size int64, data io.Reader) {
	t.Helper()
	var n uint32
	if err := windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		if _, err := f.Seek(int64(i)*(size/8), io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if _, err := io.CopyN(f, data, 1<<20); err != nil {
			t.Fatal(err)
		}
	}
}
func TestSparseFileCopiesHolesAndData(t *testing.T) {
	root := chunkTestDir(t)
	for _, empty := range []bool{false, true} {
		src := filepath.Join(t.TempDir(), "sparse")
		f, err := os.Create(src)
		if err != nil {
			t.Fatal(err)
		}
		const size = 80<<20 + 17
		if empty {
			var n uint32
			if err := windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil); err != nil {
				t.Fatal(err)
			}
			if err := f.Truncate(size); err != nil {
				t.Fatal(err)
			}
		} else {
			writeSparseFixture(t, f, size, rand.New(rand.NewSource(4)))
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		job := runTestTransfer(t, []string{src}, root, "rename", false)
		item := job.Items[0]
		if item.Status != "copied" || job.ChunkFiles != 0 || job.BytesDone != size {
			t.Fatal(item, job)
		}
		var hashes [2][32]byte
		for i, path := range []string{src, item.Destination} {
			h, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			var storage struct {
				Allocation, End   int64
				Links             uint32
				Delete, Directory byte
				Padding           [2]byte
			}
			err = windows.GetFileInformationByHandleEx(windows.Handle(h.Fd()), windows.FileStandardInfo, (*byte)(unsafe.Pointer(&storage)), uint32(unsafe.Sizeof(storage)))
			if err != nil || storage.End != size || storage.Allocation > 10<<20 || empty && storage.Allocation != 0 {
				t.Fatal("holes not preserved", path, storage, err)
			}
			attrs, err := readBasic(windows.Handle(h.Fd()))
			if err != nil || attrs.attributes&windows.FILE_ATTRIBUTE_SPARSE_FILE == 0 {
				t.Fatal("lost sparse attribute", err)
			}
			sum := sha256.New()
			n, err := io.Copy(sum, h)
			if err = errors.Join(err, h.Close()); err != nil || n != size {
				t.Fatal(n, err)
			}
			hashes[i] = [32]byte(sum.Sum(nil))
		}
		if hashes[0] != hashes[1] {
			t.Fatal("sparse contents differ")
		}
	}
}
