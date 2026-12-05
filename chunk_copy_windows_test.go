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
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/qiyuanhuakai/dezirotransito/internal/wincopy"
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
	if err := copyNativeFileWithFlags(t.Context(), src, native, false, 0, -1); err != nil {
		t.Fatal(err)
	}
	meter := &copyMeter{}
	progress := &itemProgress{meter: meter, size: size}
	ctx := context.WithValue(t.Context(), itemProgressKey{}, progress)
	b := newTransferBatch(dir, "parallel")
	if err := b.copyIndependentEntry(ctx, src, out, false, size); err != nil {
		t.Fatal(err)
	}
	if b.chunkFiles.Load() == 0 {
		t.Fatal("expected native large-file strategy")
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
func TestIndependentCopySpecialMetadata(t *testing.T) {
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
			b := newTransferBatch(dir, "parallel")
			err := b.copyIndependentEntry(t.Context(), src, dst, false, 4)
			if kind == "existing" {
				if !errors.Is(err, os.ErrExist) {
					t.Fatal(err)
				}
				checkFile(t, dst, "untouched")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			checkFile(t, dst, "data")
			if kind == "stream" {
				checkFile(t, dst+":note", "metadata")
			}
			if kind == "ea" {
				f, err := os.Open(dst)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				var buf [32]uint32
				ioStatus := windows.IO_STATUS_BLOCK{}
				err = windows.NtQueryEaFile(windows.Handle(f.Fd()), &ioStatus, (*byte)(unsafe.Pointer(&buf[0])), uint32(unsafe.Sizeof(buf)), false, nil, 0, nil, true)
				raw := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), int(unsafe.Sizeof(buf)))
				if err != nil || !bytes.Contains(raw, []byte("KEY\x00value")) {
					t.Fatal("lost EA", err, raw)
				}
			}

		})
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

func TestSparseAlternateStreamContents(t *testing.T) {
	dir := chunkTestDir(t)
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	writeFile(t, src, "base")
	f, err := os.Create(src + ":holes")
	if err != nil {
		t.Fatal(err)
	}
	const size = 32 << 20
	writeSparseFixture(t, f, size, rand.New(rand.NewSource(19)))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b := newTransferBatch(dir, "parallel")
	if err := b.copyIndependentEntry(t.Context(), src, dst, false, 4); err != nil {
		t.Fatal(err)
	}
	var sums [2][32]byte
	for i, name := range []string{src, dst} {
		f, err := os.Open(name + ":holes")
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.New()
		n, err := io.Copy(sum, f)
		if err = errors.Join(err, f.Close()); err != nil || n != size {
			t.Fatal(n, err)
		}
		sums[i] = [32]byte(sum.Sum(nil))
	}
	if sums[0] != sums[1] {
		t.Fatal("sparse alternate stream differs")
	}
}

func TestIndependentBackendWithCopyFile2Unavailable(t *testing.T) {
	original := copyFile2
	copyFile2 = kernel32.NewProc("DeziroMissingCopyPrimitiveForTest")
	defer func() { copyFile2 = original }()
	src, dst := t.TempDir(), t.TempDir()
	deep := dst
	for len(deep) < 285 {
		deep = filepath.Join(deep, strings.Repeat("z", 35))
	}
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(src, "folder")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "child"), "inside")
	loose := filepath.Join(src, "loose")
	writeFile(t, loose, "data")
	writeFile(t, loose+":metadata", "keep")
	paths := []string{root, loose}
	job := runTestTransfer(t, paths, deep, "rename", false)
	for _, item := range job.Items {
		if item.Status != "copied" {
			t.Fatal(item)
		}
	}
	checkFile(t, filepath.Join(deep, "folder", "child"), "inside")
	checkFile(t, filepath.Join(deep, "loose")+":metadata", "keep")
	attrs, err := syscall.UTF16PtrFromString(loose)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(attrs, windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatal(err)
	}
	job = runTestTransfer(t, []string{loose}, deep, "rename", false)
	if job.Items[0].Status != "copied" {
		t.Fatal(job.Items)
	}
	checkFile(t, job.Items[0].Destination, "data")
}

func TestVerifiedZeroTailPreservesUnprobedBytes(t *testing.T) {
	dir := chunkTestDir(t)
	const size = 80<<20 + 139
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int64{0, 17<<20 + 87, 57<<20 + 3, 61<<20 + 971} {
		if _, err := f.WriteAt([]byte{17, 28, 39}, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b := newTransferBatch(dir, "parallel")
	if err := b.copyIndependentEntry(t.Context(), src, dst, false, size); err != nil {
		t.Fatal(err)
	}
	if b.zeroTailFiles.Load() != 1 {
		t.Fatal("expected verified zero tail")
	}
	a, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	z, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	info, err := readBasic(windows.Handle(z.Fd()))
	if err != nil || info.attributes&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0 {
		t.Fatal("expected ordinary file", info, err)
	}
	if err := equalData(t.Context(), a, z, make([]byte, 128<<10), make([]byte, 128<<10)); err != nil {
		t.Fatal(err)
	}
}

func TestSparseCopyToSecondFilesystem(t *testing.T) {
	other := os.Getenv("DEZIRO_TRANSFER_TEST_VOLUME")
	if other == "" {
		t.Skip("set DEZIRO_TRANSFER_TEST_VOLUME to a second writable filesystem")
	}
	dst, err := os.MkdirTemp(other, "deziro-sparse-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dst); err != nil {
			t.Error(err)
		}
	})
	src := filepath.Join(chunkTestDir(t), "disk")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	const size = 32<<20 + 19
	writeSparseFixture(t, f, size, rand.New(rand.NewSource(21)))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	job := runTestTransfer(t, []string{src}, dst, "rename", false)
	item := job.Items[0]
	if item.Status != "copied" {
		t.Fatal(item)
	}
	a, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := os.Open(item.Destination)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := equalData(t.Context(), a, b, make([]byte, 128<<10), make([]byte, 128<<10)); err != nil {
		t.Fatal(err)
	}
}

func TestParallelZeroScanPreservesDataAcrossStripes(t *testing.T) {
	dir := chunkTestDir(t)
	src, dst := filepath.Join(dir, "written"), filepath.Join(dir, "copy")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	const size = 160<<20 + 37
	zeros := make([]byte, 1<<20)
	for pos := 0; pos < size; pos += len(zeros) {
		if _, err := f.Write(zeros[:min(size-pos, len(zeros))]); err != nil {
			t.Fatal(err)
		}
	}
	for _, at := range []int64{0, 11<<20 + 77, 51<<20 + 9, 87<<20 + 111, 121<<20 + 7} {
		if _, err := f.WriteAt([]byte{1, 3, 5}, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b := newTransferBatch(dir, "parallel")
	if err := b.copyIndependentEntry(t.Context(), src, dst, false, size); err != nil || b.zeroTailFiles.Load() != 1 {
		t.Fatal(err, b.zeroTailFiles.Load())
	}
	a, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	z, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if err := equalData(t.Context(), a, z, make([]byte, 128<<10), make([]byte, 128<<10)); err != nil {
		t.Fatal(err)
	}
}

func TestInteriorZerosPreserveUnprobedBytes(t *testing.T) {
	dir := chunkTestDir(t)
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "copy")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	const size = 192 << 20
	zeros := make([]byte, 1<<20)
	for range 192 {
		if _, err = f.Write(zeros); err != nil {
			t.Fatal(err)
		}
	}
	for _, offset := range []int64{37, 55<<20 + 913, size - 37} {
		if _, err = f.WriteAt([]byte("live bytes"), offset); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	from, _ := winPath(src)
	to, _ := winPath(dst)
	method, err := wincopy.Copy(t.Context(), from, to, false, false, size, func(int64) {}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err = equalData(t.Context(), in, out, make([]byte, 128<<10), make([]byte, 128<<10)); err != nil {
		t.Fatal(err)
	}
	if info, e := out.Stat(); e != nil || sparseSource(info) {
		t.Fatal("ordinary file expected", e)
	}
	if method != 4 && method != 2 {
		t.Fatal("expected verified interior or block clone", method)
	}
}

func TestSparseQueueSpansMultipleRangePages(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "fragmented")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := localNTFS(windows.Handle(f.Fd())); !ok {
		f.Close()
		t.Skip("requires local NTFS sparse files")
	}
	var n uint32
	if err = windows.DeviceIoControl(windows.Handle(f.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil); err != nil {
		t.Fatal(err)
	}
	const high = (4 << 30) - (1 << 20)
	const size = high + (3 << 20) + 217
	if err = f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	for i := range 95 {
		if _, err = f.WriteAt([]byte{byte(i + 1)}, int64(i)<<20+113); err != nil {
			t.Fatal(err)
		}
	}
	// The last extent spans both the 32-bit offset boundary and several IOCP slots.
	tail := make([]byte, size-high)
	rand.New(rand.NewSource(37)).Read(tail)
	if _, err = f.WriteAt(tail, high); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"independent", "kernel"} {
		t.Run(mode, func(t *testing.T) {
			job := newTransferJob([]string{source}, t.TempDir(), "parallel", "rename")
			job.IndependentIO = mode == "independent"
			job.run(context.WithValue(t.Context(), progressKey{}, &copyMeter{}), func(j *transferJob) { job = *j })
			if job.Items[0].Status != "copied" || (mode == "independent" && job.IOCPFiles != 1) || job.BytesDone != size {
				t.Fatalf("items %v, IOCP files %d, bytes %d", job.Items, job.IOCPFiles, job.BytesDone)
			}
			in, err := os.Open(source)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			out, err := os.Open(job.Items[0].Destination)
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			meta, err := readBasic(windows.Handle(out.Fd()))
			if err != nil || meta.attributes&windows.FILE_ATTRIBUTE_SPARSE_FILE == 0 {
				t.Fatal("missing sparse attribute", err)
			}
			// Hash the fragmented prefix and sample the large hole. Verify every byte of
			// the final extent, including the nonaligned tail, without reading 4 GiB of zeros.
			for _, span := range []struct{ at, length int64 }{{0, 95 << 20}, {high - (64 << 10), (64 << 10) + int64(len(tail))}} {
				want, got := sha256.New(), sha256.New()
				for _, part := range []struct {
					file *os.File
					hash io.Writer
				}{{in, want}, {out, got}} {
					n, err := io.Copy(part.hash, io.NewSectionReader(part.file, span.at, span.length))
					if err != nil || n != span.length {
						t.Fatalf("offset %d: read %d: %v", span.at, n, err)
					}
				}
				if !bytes.Equal(want.Sum(nil), got.Sum(nil)) {
					t.Fatalf("content differs at offset %d", span.at)
				}
			}
			stat, err := out.Stat()
			if err != nil || stat.Size() != size {
				t.Fatalf("incorrect EOF: %v, %v", stat, err)
			}
		})
	}
}
