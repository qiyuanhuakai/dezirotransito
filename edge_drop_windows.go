package main

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"golang.org/x/sys/windows"
)

var (
	edgeOLE              = windows.NewLazySystemDLL("ole32.dll")
	edgeOLEInitialize    = edgeOLE.NewProc("OleInitialize")
	edgeOLEUninitialize  = edgeOLE.NewProc("OleUninitialize")
	edgeRegisterDragDrop = edgeOLE.NewProc("RegisterDragDrop")
	edgeRevokeDragDrop   = edgeOLE.NewProc("RevokeDragDrop")
	edgeReleaseMedium    = edgeOLE.NewProc("ReleaseStgMedium")
	edgeDragQueryFile    = windows.NewLazySystemDLL("shell32.dll").NewProc("DragQueryFileW")
	edgeRegisterFormat   = user32.NewProc("RegisterClipboardFormatW")
	edgeKernel           = windows.NewLazySystemDLL("kernel32.dll")
	edgeGlobalSize       = edgeKernel.NewProc("GlobalSize")
	edgeGlobalLock       = edgeKernel.NewProc("GlobalLock")
	edgeGlobalUnlock     = edgeKernel.NewProc("GlobalUnlock")
	edgeDropOnce         sync.Once
	edgeDropMethods      *[7]uintptr
	edgeURIFormat        = sync.OnceValue(func() uint16 { return registerEdgeFormat(string(transfer.URIList)) })
	edgeFileListFormat   = sync.OnceValue(func() uint16 { return registerEdgeFormat(string(transfer.FileList)) })
	edgeURLFormat        = sync.OnceValue(func() uint16 { return registerEdgeFormat("UniformResourceLocatorW") })
	iidEdgeUnknown       = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEdgeDropTarget    = windows.GUID{Data1: 0x122, Data4: iidEdgeUnknown.Data4}
)

const (
	edgeDropCopy       = 1
	edgeFormatFileDrop = 15 // CF_HDROP
	edgeGetData        = 3  // IDataObject::GetData
	edgeQueryGetData   = 5  // IDataObject::QueryGetData
)

type edgeDropTarget struct {
	methods *[7]uintptr
	refs    atomic.Int32
	pin     runtime.Pinner
	hwnd    uintptr
	format  uint16
}

type edgeDataObject struct {
	methods *[6]uintptr
}

type edgeFormat struct {
	id     uint16
	device uintptr
	aspect uint32
	index  int32
	tymed  uint32
}

type edgeMedium struct {
	tymed            uint32
	handle, releaser uintptr
}

func registerEdgeDropTarget(hwnd uintptr) *edgeDropTarget {
	status, _, _ := edgeOLEInitialize.Call(0)
	if int32(status) < 0 {
		return nil
	}
	edgeDropOnce.Do(func() { edgeDropMethods = newEdgeDropMethods() })
	t := &edgeDropTarget{hwnd: hwnd, methods: edgeDropMethods}
	t.refs.Store(1)
	t.pin.Pin(t)
	t.pin.Pin(t.methods)
	status, _, _ = edgeRegisterDragDrop.Call(hwnd, uintptr(unsafe.Pointer(t)))
	if status != 0 {
		t.release()
		edgeOLEUninitialize.Call()
		return nil
	}
	return t
}

func (t *edgeDropTarget) revoke(hwnd uintptr) {
	if t != nil {
		edgeRevokeDragDrop.Call(hwnd)
		t.release()
		edgeOLEUninitialize.Call()
	}
}

func (t *edgeDropTarget) addRef() uintptr { return uintptr(t.refs.Add(1)) }
func (t *edgeDropTarget) release() uintptr {
	remaining := t.refs.Add(-1)
	if remaining == 0 {
		t.pin.Unpin()
	}
	return uintptr(remaining)
}

// On Windows amd64 and arm64, OLE passes the two 32-bit POINTL fields
// together in one argument. The last argument holds the source effects on entry.
func newEdgeDropMethods() *[7]uintptr {
	return &[7]uintptr{
		syscall.NewCallback(func(t *edgeDropTarget, iid *windows.GUID, out **edgeDropTarget) uintptr {
			if *iid != iidEdgeUnknown && *iid != iidEdgeDropTarget {
				*out = nil
				return 0x80004002 // E_NOINTERFACE
			}
			*out = t
			t.addRef()
			return 0
		}),
		syscall.NewCallback((*edgeDropTarget).addRef),
		syscall.NewCallback((*edgeDropTarget).release),
		syscall.NewCallback(func(t *edgeDropTarget, data *edgeDataObject, _, _ uintptr, effect *uint32) uintptr {
			t.format = 0
			if *effect&edgeDropCopy != 0 {
				t.format = edgeFileFormat(data)
			}
			t.dragOver(effect)
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget, _, _ uintptr, effect *uint32) uintptr {
			t.dragOver(effect)
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget) uintptr {
			t.leave()
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget, data *edgeDataObject, _, _ uintptr, effect *uint32) uintptr {
			e := nativeEdges[t.hwnd]
			var paths []string
			if e != nil && !e.app.dragging && *effect&edgeDropCopy != 0 {
				if format := edgeFileFormat(data); format != 0 {
					paths = edgeReadFiles(data, format)
				}
			}
			*effect = 0
			if len(paths) > 0 {
				*effect = edgeDropCopy
				// Return to OLE before creating or activating another window.
				time.AfterFunc(0, func() {
					mygo.RunOnMain(func() { e.app.receiveEdgeFiles(paths) })
				})
			}
			t.leave()
			return 0
		}),
	}
}

func (t *edgeDropTarget) dragOver(effect *uint32) {
	e := nativeEdges[t.hwnd]
	accept := e != nil && !e.app.dragging && t.format != 0 && *effect&edgeDropCopy != 0
	*effect = 0
	if accept {
		*effect = edgeDropCopy
	}
	if e != nil && accept != e.app.edgeHover {
		e.app.setEdgeHover(accept)
		e.Invalidate()
	}
}

func (t *edgeDropTarget) leave() {
	t.format = 0
	effect := uint32(0)
	t.dragOver(&effect)
}

func registerEdgeFormat(name string) uint16 {
	wide := windows.StringToUTF16Ptr(name)
	format, _, _ := edgeRegisterFormat.Call(uintptr(unsafe.Pointer(wide)))
	return uint16(format)
}

func edgeFileFormat(data *edgeDataObject) uint16 {
	if data == nil {
		return 0
	}
	for _, id := range []uint16{edgeFormatFileDrop, edgeFileListFormat(), edgeURIFormat(), edgeURLFormat()} {
		if id == 0 {
			continue
		}
		format := edgeFormat{id: id, aspect: 1, index: -1, tymed: 1}
		status, _, _ := syscall.SyscallN(data.methods[edgeQueryGetData], uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&format)))
		if status == 0 {
			return id
		}
	}
	return 0
}

func edgeReadFiles(data *edgeDataObject, id uint16) []string {
	format := edgeFormat{id: id, aspect: 1, index: -1, tymed: 1}
	var medium edgeMedium
	status, _, _ := syscall.SyscallN(data.methods[edgeGetData], uintptr(unsafe.Pointer(data)),
		uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium)))
	if status != 0 {
		return nil
	}
	defer func() { edgeReleaseMedium.Call(uintptr(unsafe.Pointer(&medium))) }()
	if medium.tymed != 1 || medium.handle == 0 {
		return nil
	}
	size, _, _ := edgeGlobalSize.Call(medium.handle)
	if size == 0 || size > 32<<20 {
		return nil
	}
	if id == edgeFormatFileDrop {
		return edgeReadFileDrop(medium.handle)
	}
	address, _, _ := edgeGlobalLock.Call(medium.handle)
	if address == 0 {
		return nil
	}
	defer edgeGlobalUnlock.Call(medium.handle)
	buffer := make([]byte, size)
	var n uintptr
	if windows.ReadProcessMemory(windows.CurrentProcess(), address, &buffer[0], size, &n) != nil {
		return nil
	}
	raw := buffer[:n]
	if id == edgeURLFormat() {
		wide := make([]uint16, len(raw)/2)
		for i := range wide {
			wide[i] = binary.LittleEndian.Uint16(raw[i*2:])
		}
		raw = []byte(windows.UTF16ToString(wide))
	} else {
		raw = bytes.TrimRight(raw, "\x00")
	}
	paths, _ := transfer.New(transfer.NewItem(transfer.Bytes(transfer.URIList, raw))).Files()
	return paths
}

func edgeReadFileDrop(handle uintptr) []string {
	count, _, _ := edgeDragQueryFile.Call(handle, 0xffffffff, 0, 0)
	if count == 0 || count > 1<<20 {
		return nil
	}
	paths := make([]string, 0, count)
	for index := uintptr(0); index < count; index++ {
		length, _, _ := edgeDragQueryFile.Call(handle, index, 0, 0)
		if length == 0 || length > 32767 {
			continue
		}
		buffer := make([]uint16, length+1)
		written, _, _ := edgeDragQueryFile.Call(handle, index, uintptr(unsafe.Pointer(&buffer[0])), length+1)
		if written != 0 {
			paths = append(paths, windows.UTF16ToString(buffer))
		}
	}
	return paths
}
