// Package wincopy runs the native transfer loop on the calling system thread.
package wincopy

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:generate go run src/generate.go

func entry() uintptr

var ntNames = [...]string{"NtCreateFile", "RtlDosPathNameToNtPathName_U_WithStatus", "RtlFreeUnicodeString", "NtQueryEaFile", "NtSetEaFile", "NtSetInformationFile", "NtWriteFile", "NtQueryVolumeInformationFile", "NtQueryInformationFile", "RtlNtStatusToDosError", "NtCopyFileChunk"}

var imports = sync.OnceValues(func() ([]uintptr, error) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	nt := windows.NewLazySystemDLL("ntdll.dll")
	var table []uintptr
	for _, name := range kernelNames {
		p := kernel.NewProc(name)
		if err := p.Find(); err != nil {
			return nil, err
		}
		table = append(table, p.Addr())
	}
	for _, name := range ntNames {
		p := nt.NewProc(name)
		if err := p.Find(); err != nil {
			if name == "NtCopyFileChunk" {
				table = append(table, 0)
				continue
			}
			return nil, err
		}
		table = append(table, p.Addr())
	}
	return table, nil
})

type counters struct {
	cancel                                              atomic.Uint32
	method                                              uint32
	done                                                atomic.Int64
	retain                                              uint32
	batch                                               uint32
	owned                                               windows.Handle
	requested, peak, adaptive, settled                  uint32
	requestMiB, blockMiB, peakRequest                   uint32
	independent, poolPeak, readyPeak, readOps, writeOps uint32
	zeroBytes                                           int64
	rechecks, switches, pendingBytesPeak                uint32
}

// StreamWindow reports submitted requests still awaiting collection. The
// kernel and the device may have completed some of them already.
type StreamWindow struct {
	Limit, Peak, Settled     uint32
	BlockMiB, PeakRequestMiB uint32
	// RequestMiB overrides the block size for fixed-window transfer benchmarks.
	RequestMiB                             uint32
	Adaptive                               bool
	Kernel                                 bool
	PoolPeak, ReadyPeak, ReadOps, WriteOps uint32
	ZeroBytes                              int64
	Rechecks, Switches                     uint32
	// Peak bytes submitted to IOCP for which completion has yet to be collected.
	PendingBytesPeak uint32
}

// Copy creates a staging object. When retained is supplied it returns the opened
// destination handle even after an error. The caller owns disposal and publication.
// Batch copies share the system write cache across independent streams.
func Copy(ctx context.Context, from, to *uint16, directory, batch bool, size int64, advance func(int64), retained *windows.Handle, window *StreamWindow) (uint32, error) {
	if window != nil {
		window.Peak, window.Settled, window.BlockMiB, window.PeakRequestMiB = 0, 0, 0, 0
		window.PoolPeak, window.ReadyPeak, window.ReadOps, window.WriteOps = 0, 0, 0, 0
		window.ZeroBytes = 0
		window.Rechecks, window.Switches, window.PendingBytesPeak = 0, 0, 0
	}
	if retained != nil {
		*retained = 0
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	table, err := imports()
	if err != nil {
		return 0, err
	}
	var state counters
	if window == nil || !window.Kernel {
		state.independent = 1
	}
	if window != nil {
		state.requested = window.Limit
		state.requestMiB = window.RequestMiB
		if window.Adaptive {
			state.adaptive = 1
		}
	}
	if batch {
		state.batch = 1
	}
	if retained != nil {
		state.retain = 1
	}
	stop := context.AfterFunc(ctx, func() { state.cancel.Store(1) })
	defer stop()
	var last int64
	poll := func() { current := state.done.Load(); advance(current - last); last = current }
	var finished chan struct{}
	var joined chan struct{}
	if size > 1<<20 {
		finished, joined = make(chan struct{}), make(chan struct{})
		go func() {
			defer close(joined)
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					poll()
				case <-finished:
					return
				}
			}
		}()
	}
	var dir uintptr
	if directory {
		dir = 1
	}
	r, _, _ := syscall.SyscallN(entry(), uintptr(unsafe.Pointer(&table[0])), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), dir, uintptr(unsafe.Pointer(&state)))
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	runtime.KeepAlive(table)
	if finished != nil {
		close(finished)
		<-joined
	}
	poll()
	if window != nil {
		window.Peak, window.Settled, window.BlockMiB = state.peak, state.settled, state.blockMiB
		window.PeakRequestMiB = state.peakRequest >> 20
		window.ZeroBytes = state.zeroBytes
		window.Rechecks, window.Switches, window.PendingBytesPeak = state.rechecks, state.switches, state.pendingBytesPeak
		window.PoolPeak, window.ReadyPeak, window.ReadOps, window.WriteOps = state.poolPeak, state.readyPeak, state.readOps, state.writeOps
	}
	if retained != nil {
		*retained = state.owned
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return state.method, nil
}

func compareEntry() uintptr

// Equal compares already pinned file objects. The buffers are reused across the move.
func Equal(ctx context.Context, src, dst uintptr, left, right []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(left) == 0 || len(left) != len(right) {
		return syscall.EINVAL
	}
	table, err := imports()
	if err != nil {
		return err
	}
	var cancel atomic.Uint32
	stop := context.AfterFunc(ctx, func() { cancel.Store(1) })
	defer stop()
	r, _, _ := syscall.SyscallN(compareEntry(), uintptr(unsafe.Pointer(&table[0])), src, dst, uintptr(unsafe.Pointer(&left[0])), uintptr(unsafe.Pointer(&right[0])), uintptr(len(left)), uintptr(unsafe.Pointer(&cancel)))
	runtime.KeepAlive(left)
	runtime.KeepAlive(right)
	if err := ctx.Err(); err != nil {
		return err
	}
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func renameEntry() uintptr

// Rename commits a staged file within its parent directory without overwriting.
func Rename(h windows.Handle, leaf string) error {
	name, err := windows.UTF16FromString(leaf)
	if err != nil {
		return err
	}
	table, err := imports()
	if err != nil {
		return err
	}
	r, _, _ := syscall.SyscallN(renameEntry(), uintptr(unsafe.Pointer(&table[0])), uintptr(h), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)-1))
	runtime.KeepAlive(name)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
