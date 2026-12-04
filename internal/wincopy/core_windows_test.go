package wincopy

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Cancel inside a real kernel chunk submission, before its completion event
// has been processed. All I/O and handles must be drained on return.
func TestCancelWhileChunksAreInFlight(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(81 << 20); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte{1}, 81<<20-1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	table, err := imports()
	if err != nil {
		t.Fatal(err)
	}
	table = slices.Clone(table)
	realChunk := table[len(table)-1]
	if realChunk == 0 {
		t.Skip("NtCopyFileChunk is unavailable")
	}
	var state counters
	var calls atomic.Int32
	table[len(table)-1] = syscall.NewCallback(func(src, dst, event, io, n, from, to, k1, k2, flags uintptr) uintptr {
		status, _, _ := syscall.SyscallN(realChunk, src, dst, event, io, n, from, to, k1, k2, flags)
		if calls.Add(1) == 3 {
			state.cancel.Store(1)
		}
		return status
	})
	from, _ := windows.UTF16PtrFromString(src)
	to, _ := windows.UTF16PtrFromString(dst)
	r, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
	runtime.KeepAlive(table)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if state.method == 2 {
		t.Skip("volume completed a block clone")
	}
	if syscall.Errno(r) != windows.ERROR_OPERATION_ABORTED || calls.Load() != 3 {
		t.Fatal(r, calls.Load())
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
}

func TestBufferedFallbackWithoutNtCopyFileChunk(t *testing.T) {
	source := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "dst")
	payload := bytes.Repeat([]byte("0123456789"), (1<<20)/5+73)
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	table, err := imports()
	if err != nil {
		t.Fatal(err)
	}
	table = slices.Clone(table)
	table[len(table)-1] = 0
	from, _ := windows.UTF16PtrFromString(source)
	to, _ := windows.UTF16PtrFromString(target)
	var state counters
	r, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
	runtime.KeepAlive(table)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if r != 0 || state.done.Load() != int64(len(payload)) {
		t.Fatal(r, state.done.Load())
	}
	output, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(payload, output) {
		t.Fatal("buffered copy mismatch", err)
	}
}
