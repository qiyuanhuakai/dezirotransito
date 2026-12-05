package wincopy

import (
	"bytes"
	"crypto/sha256"
	"io"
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

// Refuse one live submission, then allow the smaller ring to finish. Check
// both the retry offset and the exact bytes credited across the transition.
func TestChunkWindowBacksOffWithoutRepeatingData(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	data := bytes.Repeat([]byte("window-backoff!"), (20<<20)/15+19)
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	table, err := imports()
	if err != nil {
		t.Fatal(err)
	}
	table = slices.Clone(table)
	real := table[len(table)-1]
	if real == 0 {
		t.Skip("NtCopyFileChunk is unavailable")
	}
	calls := 0
	var failed, retried int64
	table[len(table)-1] = syscall.NewCallback(func(src, dst, event, io, n uintptr, from *int64, to, k1, k2, flags uintptr) uintptr {
		calls++
		if calls == 3 {
			failed = *from
			return 0xc000009a
		} // STATUS_INSUFFICIENT_RESOURCES
		if calls == 4 {
			retried = *from
		}
		r, _, _ := syscall.SyscallN(real, src, dst, event, io, n, uintptr(unsafe.Pointer(from)), to, k1, k2, flags)
		return r
	})
	var state counters
	state.requested = 64
	from, _ := windows.UTF16PtrFromString(src)
	to, _ := windows.UTF16PtrFromString(dst)
	status, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
	runtime.KeepAlive(table)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if state.method == 2 {
		t.Skip("volume completed a block clone")
	}
	got, err := os.ReadFile(dst)
	if err != nil || status != 0 || calls < 4 || failed != retried || state.done.Load() != int64(len(data)) || !bytes.Equal(got, data) {
		t.Fatalf("status %d, error %v, calls %d, offsets %d/%d, credited %d", status, err, calls, failed, retried, state.done.Load())
	}
}

// Reject the second large range both at submission and after it goes pending.
// Each offset has distinct contents, including the nonaligned final range.
func TestLargeChunkRetriesAtOriginalOffset(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "src")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.New()
	writer := io.MultiWriter(f, want)
	block := bytes.Repeat([]byte{0xa5}, 1<<20)
	for i := range 129 {
		block[0] = byte(i)
		if _, err := writer.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Write(block[:333]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"immediate", "pending"} {
		t.Run(name, func(t *testing.T) {
			table, err := imports()
			if err != nil {
				t.Fatal(err)
			}
			table = slices.Clone(table)
			real := table[len(table)-1]
			if real == 0 {
				t.Skip("NtCopyFileChunk is unavailable")
			}
			var rejected, retried bool
			type ioStatus struct{ status, information uintptr }
			table[len(table)-1] = syscall.NewCallback(func(src, dst, event uintptr, ios *ioStatus, n uintptr, at *int64, to, k1, k2, flags uintptr) uintptr {
				if *at == 32<<20 {
					if !rejected && n == 32<<20 {
						rejected = true
						if name == "pending" {
							ios.status, ios.information = 0xc000000d, 0
							if windows.SetEvent(windows.Handle(event)) != nil {
								return 0xc0000001
							}
							return 0x103
						}
						return 0xc000000d
					}
					retried = n == 16<<20
				}
				r, _, _ := syscall.SyscallN(real, src, dst, event, uintptr(unsafe.Pointer(ios)), n, uintptr(unsafe.Pointer(at)), to, k1, k2, flags)
				return r
			})
			dest := filepath.Join(dir, name)
			from, _ := windows.UTF16PtrFromString(source)
			to, _ := windows.UTF16PtrFromString(dest)
			state := counters{batch: 1, requestMiB: 32}
			// The injected Go callback may grow its goroutine stack while C
			// still holds the original pointer to these counters.
			var pin runtime.Pinner
			pin.Pin(&state)
			defer pin.Unpin()
			r, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
			runtime.KeepAlive(table)
			runtime.KeepAlive(from)
			runtime.KeepAlive(to)
			if state.method == 2 {
				t.Skip("volume completed a block clone")
			}
			if r != 0 || !rejected || !retried || state.blockMiB != 16 || state.done.Load() != (129<<20)+333 {
				t.Fatalf("status %d, rejected %v, retried %v, block %d, credited %d", r, rejected, retried, state.blockMiB, state.done.Load())
			}
			out, err := os.Open(dest)
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			got := sha256.New()
			if _, err := io.Copy(got, out); err != nil || !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
				t.Fatalf("output digest mismatch, read error %v", err)
			}
		})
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

// Reject only unbuffered reopens. Both routes must produce identical content,
// including a non-sector-aligned tail after the asynchronous bulk transfer.
func TestUnalignedBulkCopyAndBufferedRetry(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 1<<20)
	for i := range block {
		block[i] = byte(i*17 + 31)
	}
	hash := sha256.New()
	w := io.MultiWriter(f, hash)
	for range 65 {
		if _, err := w.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write(block[:919]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	original, err := imports()
	if err != nil {
		t.Fatal(err)
	}
	if original[len(original)-1] == 0 {
		t.Skip("no NtCopyFileChunk")
	}
	for _, rejection := range []string{"none", "open", "tail"} {
		table := slices.Clone(original)
		create := table[len(kernelNames)]
		var attempts atomic.Int32
		table[len(kernelNames)] = syscall.NewCallback(func(h, access, attrs, io, size, fileAttr, share, disposition, options, ea, eaLen uintptr) uintptr {
			if options&8 != 0 {
				attempts.Add(1)
				if rejection == "open" {
					return 0xc000000d
				}
			}
			result, _, _ := syscall.SyscallN(create, h, access, attrs, io, size, fileAttr, share, disposition, options, ea, eaLen)
			return result
		})
		var rejectedTail atomic.Bool
		if rejection == "tail" {
			table[len(kernelNames)+slices.Index(ntNames[:], "NtWriteFile")] = syscall.NewCallback(func(h, event, apc, arg, io, buffer, length, offset, key uintptr) uintptr {
				rejectedTail.Store(true)
				return 0xc000000d
			})
		}
		dest := filepath.Join(t.TempDir(), "dest")
		src, _ := windows.UTF16PtrFromString(source)
		dst, _ := windows.UTF16PtrFromString(dest)
		var state counters
		result, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(dst)), 0, uintptr(unsafe.Pointer(&state)))
		runtime.KeepAlive(table)
		runtime.KeepAlive(src)
		runtime.KeepAlive(dst)
		if result != 0 {
			t.Fatal(syscall.Errno(result))
		}
		if rejection == "tail" && attempts.Load() > 0 && !rejectedTail.Load() {
			t.Fatal("missing final write")
		}
		if state.method != 2 && attempts.Load() == 0 {
			// This optimization is specific to local NTFS.
			from, err := os.Open(source)
			if err != nil {
				t.Fatal(err)
			}
			var fs [32]uint16
			err = windows.GetVolumeInformationByHandle(windows.Handle(from.Fd()), nil, 0, nil, nil, nil, &fs[0], uint32(len(fs)))
			from.Close()
			if err == nil && windows.UTF16ToString(fs[:]) == "NTFS" && filepath.VolumeName(dir)[0] != '\\' {
				t.Fatal("local NTFS did not exercise unbuffered path")
			}
		}
		out, err := os.Open(dest)
		if err != nil {
			t.Fatal(err)
		}
		got := sha256.New()
		n, err := io.Copy(got, out)
		out.Close()
		if err != nil || n != 65<<20+919 || !bytes.Equal(hash.Sum(nil), got.Sum(nil)) {
			t.Fatal("unaligned payload mismatch", rejection, n, err)
		}
	}
}

func TestCancelParallelZeroReaders(t *testing.T) {
	dir := t.TempDir()
	source, dest := filepath.Join(dir, "written"), filepath.Join(dir, "staged")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	zero := make([]byte, 1<<20)
	for range 160 {
		if _, err = f.Write(zero); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	table, err := imports()
	if err != nil {
		t.Fatal(err)
	}
	table = slices.Clone(table)
	index := slices.Index(kernelNames[:], "TrySubmitThreadpoolCallback")
	submit := table[index]
	var state counters
	var launched atomic.Int32
	table[index] = syscall.NewCallback(func(callback, params, environment uintptr) uintptr {
		ok, _, _ := syscall.SyscallN(submit, callback, params, environment)
		if ok != 0 && launched.Add(1) == 2 {
			state.cancel.Store(1)
		}
		return ok
	})
	src, _ := windows.UTF16PtrFromString(source)
	dst, _ := windows.UTF16PtrFromString(dest)
	result, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(src)), uintptr(unsafe.Pointer(dst)), 0, uintptr(unsafe.Pointer(&state)))
	runtime.KeepAlive(table)
	runtime.KeepAlive(src)
	runtime.KeepAlive(dst)
	if launched.Load() == 0 && result == 0 {
		t.Skip("filesystem provided an alternative to scanning")
	}
	if launched.Load() < 2 || syscall.Errno(result) != windows.ERROR_OPERATION_ABORTED {
		t.Fatalf("launched %d, status %v", launched.Load(), syscall.Errno(result))
	}
	// Removal requires every reader to have released its no-delete source handle.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
}

// Intercept real completions, while the other slots still own live requests.
func TestIndependentCompletionRecovery(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	data := bytes.Repeat([]byte("overlapped-read-write"), (65<<20)/21+1)
	for i := 0; i < len(data); i += 1 << 20 {
		data[i] = byte(i >> 20)
	}
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"cancel", "write-fault", "unaligned-retry", "allocation-pressure", "one-allocation", "wide-retry", "wide-allocation"} {
		t.Run(scenario, func(t *testing.T) {
			table, err := imports()
			if err != nil {
				t.Fatal(err)
			}
			table = slices.Clone(table)
			state := counters{independent: 1, batch: 1}
			wide := scenario == "wide-retry" || scenario == "wide-allocation"
			if wide {
				state.requested, state.requestMiB = 4, 8
			}
			if scenario == "unaligned-retry" || scenario == "one-allocation" || wide {
				state.batch = 0
			}
			var pin runtime.Pinner
			pin.Pin(&state)
			defer pin.Unpin()
			index := slices.Index(kernelNames[:], "GetQueuedCompletionStatus")
			real := table[index]
			writes, drained := 0, 0
			table[index] = syscall.NewCallback(func(port uintptr, n *uint32, key, op *uintptr, wait uintptr) uintptr {
				// A Go callback can change the thread's last-error value on its
				// way back into C. Consume empty timeouts here so the shim only
				// forwards completion packets. Cancellation is injected on a write.
				var ok uintptr
				for {
					var last syscall.Errno
					ok, _, last = syscall.SyscallN(real, port, uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(op)), wait)
					if ok != 0 || *op != 0 || last != syscall.Errno(windows.WAIT_TIMEOUT) {
						break
					}
				}
				if *op == 0 {
					return ok
				}
				if wait == windows.INFINITE {
					drained++
					return ok
				}
				if ok != 0 && *key == 2 {
					writes++
					if writes == 2 {
						switch scenario {
						case "cancel":
							state.cancel.Store(1)
						case "write-fault":
							*n = 0
						case "unaligned-retry", "wide-retry":
							*n = 1 // the direct handle rejects the resulting unaligned remainder
						}
					}
				}
				return ok
			})
			refused, granted := 0, 0
			if scenario == "allocation-pressure" || scenario == "one-allocation" || scenario == "wide-allocation" {
				alloc := slices.Index(kernelNames[:], "VirtualAlloc")
				reserve := table[alloc]
				table[alloc] = syscall.NewCallback(func(at, size, flags, prot uintptr) uintptr {
					if size == 32<<20 && scenario == "wide-allocation" {
						refused++
						return 0
					}
					if size == 4<<20 && scenario != "wide-allocation" {
						if scenario == "allocation-pressure" || granted > 0 {
							refused++
							return 0
						}
						granted++
					}
					p, _, _ := syscall.SyscallN(reserve, at, size, flags, prot)
					return p
				})
			}
			dst := filepath.Join(dir, scenario)
			from, _ := windows.UTF16PtrFromString(src)
			to, _ := windows.UTF16PtrFromString(dst)
			r, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
			runtime.KeepAlive(table)
			runtime.KeepAlive(from)
			runtime.KeepAlive(to)
			if state.method == 2 {
				t.Skip("volume completed a block clone")
			}
			if scenario == "wide-retry" && (state.peakRequest != 8<<20 || state.blockMiB != 4 || drained == 0 || state.method != 5) {
				t.Fatalf("wide retry failed: peak %d, settled %d MiB, drained %d, method %d", state.peakRequest, state.blockMiB, drained, state.method)
			}
			if scenario == "wide-allocation" && (refused != 1 || state.poolPeak != 2 || state.peakRequest != 1<<20 || state.method != 5) {
				t.Fatalf("wide lease fallback failed: refused %d, held %d, peak %d, method %d", refused, state.poolPeak, state.peakRequest, state.method)
			}
			if scenario == "allocation-pressure" && (refused == 0 || writes != 0) {
				t.Fatalf("refused %d allocations, observed %d IOCP writes", refused, writes)
			}
			if scenario == "one-allocation" && (refused == 0 || state.poolPeak != 1) {
				t.Fatalf("refused %d allocations, borrowed %d", refused, state.poolPeak)
			}
			if scenario != "allocation-pressure" && writes < 2 {
				t.Fatalf("only %d writes, status %d", writes, r)
			}
			switch scenario {
			case "cancel", "write-fault":
				want := windows.ERROR_OPERATION_ABORTED
				if scenario == "write-fault" {
					want = windows.ERROR_WRITE_FAULT
				}
				if syscall.Errno(r) != want || drained == 0 {
					t.Fatalf("status %d, drained %d", r, drained)
				}
			default:
				got, err := os.ReadFile(dst)
				if err != nil || r != 0 || state.done.Load() != int64(len(data)) || !bytes.Equal(data, got) {
					t.Fatalf("status %d, read %v, credited %d", r, err, state.done.Load())
				}
				t.Logf("drained %d packets on retry", drained)
			}
			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIndependentLargeNamedStream(t *testing.T) {
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	mainData := bytes.Repeat([]byte("primary-"), (10<<20)/8+1)
	named := bytes.Repeat([]byte("alternate!"), (13<<20)/10+1)
	if err := os.WriteFile(src, mainData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src+":note", named, 0600); err != nil {
		t.Fatal(err)
	}
	from, _ := windows.UTF16PtrFromString(src)
	to, _ := windows.UTF16PtrFromString(dst)
	_, err := Copy(t.Context(), from, to, false, false, int64(len(mainData)), func(int64) {}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for suffix, want := range map[string][]byte{"": mainData, ":note": named} {
		got, err := os.ReadFile(dst + suffix)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("stream %q, got %d bytes, error %v", suffix, len(got), err)
		}
	}
}

// Samples are deliberately zero. Nonzero bytes elsewhere in a block, including
// its final vector and the nonaligned EOF, must still reach the ordinary target.
func TestIndependentZeroBlocks(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	const size = (128 << 20) + 131
	const mib = 1 << 20
	block := make([]byte, mib)
	want := sha256.New()
	writer := io.MultiWriter(f, want)
	for at := 0; at < size; at += mib {
		clear(block)
		n := min(mib, size-at)
		switch at {
		case 0:
			block[0] = 1
		case 7 * mib:
			block[mib-1] = 2
		case 12 * mib:
			block[4095] = 3
		case 24 * mib:
			block[64] = 4
		case 64 * mib:
			block[33] = 5
		case 128 * mib:
			block[n-1] = 6
		}
		if _, err := writer.Write(block[:n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"native-simd", "baseline-simd", "uncertified"} {
		t.Run(mode, func(t *testing.T) {
			table, err := imports()
			if err != nil {
				t.Fatal(err)
			}
			table = slices.Clone(table)
			if mode == "baseline-simd" {
				table[slices.Index(kernelNames[:], "IsProcessorFeaturePresent")] = syscall.NewCallback(func(uintptr) uintptr { return 0 })
			}
			if mode == "uncertified" {
				index := slices.Index(kernelNames[:], "DeviceIoControl")
				real := table[index]
				table[index] = syscall.NewCallback(func(h, code, input, nIn, output, nOut uintptr, n *uint32, op uintptr) uintptr {
					if code == 0x90284 { // FSCTL_QUERY_FILE_REGIONS
						*n = 0
						return 1
					}
					ok, _, _ := syscall.SyscallN(real, h, code, input, nIn, output, nOut, uintptr(unsafe.Pointer(n)), op)
					return ok
				})
			}
			dst := filepath.Join(dir, mode)
			from, _ := windows.UTF16PtrFromString(src)
			to, _ := windows.UTF16PtrFromString(dst)
			state := counters{independent: 1}
			var pin runtime.Pinner
			pin.Pin(&state)
			defer pin.Unpin()
			status, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, uintptr(unsafe.Pointer(&state)))
			runtime.KeepAlive(from)
			runtime.KeepAlive(to)
			runtime.KeepAlive(table)
			if status != 0 || state.done.Load() != size {
				t.Fatalf("status %d, credited %d", status, state.done.Load())
			}
			out, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			got := sha256.New()
			n, err := io.Copy(got, out)
			if err != nil || n != size || !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
				t.Fatalf("%d bytes, hash mismatch or read error %v", n, err)
			}
			if mode == "uncertified" {
				if state.zeroBytes != 0 {
					t.Fatalf("skipped %d without a certificate", state.zeroBytes)
				}
			} else if state.zeroBytes == 0 {
				t.Skip("target did not certify an empty valid prefix, or volume cloned data")
			} else if state.zeroBytes < 100*mib || state.readOps <= state.writeOps {
				t.Fatalf("skipped %d bytes, reads %d, writes %d", state.zeroBytes, state.readOps, state.writeOps)
			}
		})
	}
}
