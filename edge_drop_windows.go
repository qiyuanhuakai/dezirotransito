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
	"github.com/egoist/mygo/ui"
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
	dropDescriptorFormat = sync.OnceValue(func() uint16 { return registerEdgeFormat("FileGroupDescriptorW") })
	dropContentsFormat   = sync.OnceValue(func() uint16 { return registerEdgeFormat("FileContents") })
	dropIgnoreContents   = sync.OnceValue(func() uint16 { return registerEdgeFormat("chromium/x-ignore-file-contents") })
	dropPNGFormat        = sync.OnceValue(func() uint16 { return registerEdgeFormat("PNG") })
	dropMIMEPNGFormat    = sync.OnceValue(func() uint16 { return registerEdgeFormat(string(transfer.PNG)) })
	dropFindChild        = user32.NewProc("FindWindowExW")
	dropScreenToClient   = user32.NewProc("ScreenToClient")
	iidEdgeUnknown       = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidEdgeDropTarget    = windows.GUID{Data1: 0x122, Data4: iidEdgeUnknown.Data4}
)

const (
	edgeDropCopy       = 1
	edgeDropLink       = 4
	edgeFormatFileDrop = 15 // CF_HDROP
	edgeGetData        = 3  // IDataObject::GetData
	edgeQueryGetData   = 5  // IDataObject::QueryGetData
	dropGlobal         = 1  // TYMED_HGLOBAL
	dropStream         = 4  // TYMED_ISTREAM
)

type edgeDropTarget struct {
	methods *[7]uintptr
	refs    atomic.Int32
	pin     runtime.Pinner
	hwnd    uintptr
	app     *application
	zoneAt  func(ui.Point) *fileDropZone
	active  *fileDropZone
	offer   dropOffer
}

type dropOffer struct {
	localFiles   []uint16
	virtualFiles bool
	image        uint16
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

func (a *application) installShelfDropTarget() {
	a.installWindowDropTarget(a.window, func(point ui.Point) *fileDropZone {
		if a.view == "" {
			if zone := a.shelfDropZone; zone != nil && zone.element.Bounds().Contains(point) {
				return zone
			}
			return nil
		}
		if zone := a.destinationDropZone; a.view == "transfer" && a.transferTab != "quick" && a.transferTab != "history" && a.cancel == nil && zone != nil && zone.element.Bounds().Contains(point) && zone.clip.Bounds().Contains(point) {
			return zone
		}
		return nil
	})
}

func (a *application) installOrbDropTarget(window *mygo.Window) {
	zone := &fileDropZone{importFiles: true, receive: a.receiveEdgeFiles, hover: func(active bool) {
		a.setEdgeHover(active)
		a.trackOrb(active || a.orbDrag.pressed)
	}}
	a.installWindowDropTarget(window, func(ui.Point) *fileDropZone { return zone })
}

func (a *application) installWindowDropTarget(window *mygo.Window, zoneAt func(ui.Point) *fileDropZone) {
	class := windows.StringToUTF16Ptr("MyGoSurface")
	hwnd, _, _ := dropFindChild.Call(window.NativeHandle(), 0, uintptr(unsafe.Pointer(class)), 0)
	if hwnd == 0 {
		return
	}
	// MyGo's generic drop target accepts path lists and bitmaps, but it
	// cannot request the indexed FileContents representations from the shell.
	// Replace it on our own native surfaces, where these zones own all drops.
	if target := registerEdgeDropTarget(hwnd, a, zoneAt, true); target != nil {
		window.OnClosed(func() { target.revoke(hwnd) })
	}
}

func registerEdgeDropTarget(hwnd uintptr, a *application, zoneAt func(ui.Point) *fileDropZone, replace bool) *edgeDropTarget {
	status, _, _ := edgeOLEInitialize.Call(0)
	if int32(status) < 0 {
		return nil
	}
	edgeDropOnce.Do(func() { edgeDropMethods = newEdgeDropMethods() })
	t := &edgeDropTarget{hwnd: hwnd, methods: edgeDropMethods, app: a, zoneAt: zoneAt}
	t.refs.Store(1)
	t.pin.Pin(t)
	t.pin.Pin(t.methods)
	if replace {
		edgeRevokeDragDrop.Call(hwnd)
	}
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
		syscall.NewCallback(func(t *edgeDropTarget, data *edgeDataObject, _, point uintptr, effect *uint32) uintptr {
			t.offer = readDropOffer(data)
			t.dragOver(point, effect)
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget, _, point uintptr, effect *uint32) uintptr {
			t.dragOver(point, effect)
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget) uintptr {
			t.leave()
			return 0
		}),
		syscall.NewCallback(func(t *edgeDropTarget, data *edgeDataObject, _, point uintptr, effect *uint32) uintptr {
			t.drop(data, point, effect)
			return 0
		}),
	}
}

func (t *edgeDropTarget) target(point uintptr, allowed uint32) (*fileDropZone, uint32) {
	if t.app.dragging {
		return nil, 0
	}
	p := struct{ x, y int32 }{int32(uint32(point)), int32(point >> 32)}
	ok, _, _ := dropScreenToClient.Call(t.hwnd, uintptr(unsafe.Pointer(&p)))
	if ok == 0 {
		return nil, 0
	}
	dpi, _, _ := dpiForWindow.Call(t.hwnd)
	if dpi == 0 {
		dpi = 96
	}
	zone := t.zoneAt(ui.Point{X: float32(p.x) * 96 / float32(dpi), Y: float32(p.y) * 96 / float32(dpi)})
	if zone == nil {
		return nil, 0
	}
	if allowed&edgeDropCopy != 0 && (len(t.offer.localFiles) > 0 || zone.importFiles && (t.offer.virtualFiles || t.offer.image != 0)) {
		return zone, edgeDropCopy
	}
	if allowed&edgeDropLink != 0 && len(t.offer.localFiles) > 0 && t.offer.localFiles[0] == edgeFormatFileDrop {
		return zone, edgeDropLink
	}
	return nil, 0
}

func (t *edgeDropTarget) setActive(zone *fileDropZone) {
	if zone == t.active {
		return
	}
	if t.active != nil {
		t.active.hover(false)
	}
	t.active = zone
	if zone != nil {
		zone.hover(true)
	}
}

func (t *edgeDropTarget) dragOver(point uintptr, effect *uint32) {
	zone, operation := t.target(point, *effect)
	*effect = operation
	t.setActive(zone)
}

func (t *edgeDropTarget) leave() {
	t.setActive(nil)
	t.offer = dropOffer{}
}

func (t *edgeDropTarget) drop(data *edgeDataObject, point uintptr, effect *uint32) {
	zone, operation := t.target(point, *effect)
	*effect = 0
	offer := t.offer
	t.leave()
	if zone == nil {
		return
	}
	paths, importFailed := t.app.readNativeDrop(data, offer, zone.importFiles && operation == edgeDropCopy)
	if len(paths) > 0 {
		*effect = operation
	}
	// Finish OLE callbacks before creating or activating any windows.
	time.AfterFunc(0, func() {
		mygo.RunOnMain(func() {
			if len(paths) > 0 {
				zone.receive(paths)
			}
			if importFailed {
				t.app.note(tr("无法保存拖入的文件"))
			} else if len(paths) == 0 && zone.importFiles {
				t.app.note(tr("拖入内容没有可暂存的本地文件"))
			}
		})
	})
}

func registerEdgeFormat(name string) uint16 {
	wide := windows.StringToUTF16Ptr(name)
	format, _, _ := edgeRegisterFormat.Call(uintptr(unsafe.Pointer(wide)))
	return uint16(format)
}

func readDropOffer(data *edgeDataObject) dropOffer {
	var offer dropOffer
	for _, id := range []uint16{edgeFormatFileDrop, edgeFileListFormat(), edgeURIFormat(), edgeURLFormat()} {
		if data.has(id, -1, dropGlobal) {
			offer.localFiles = append(offer.localFiles, id)
		}
	}
	offer.virtualFiles = data.has(dropDescriptorFormat(), -1, dropGlobal) && !data.has(dropIgnoreContents(), -1, dropGlobal)
	for _, id := range []uint16{dropPNGFormat(), dropMIMEPNGFormat(), dropDIBV5, dropDIB} {
		if data.has(id, -1, dropGlobal|dropStream) {
			offer.image = id
			break
		}
	}
	return offer
}

func (data *edgeDataObject) has(id uint16, index int32, tymed uint32) bool {
	if data == nil || id == 0 {
		return false
	}
	format := edgeFormat{id: id, aspect: 1, index: index, tymed: tymed}
	status, _, _ := syscall.SyscallN(data.methods[edgeQueryGetData], uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&format)))
	return status == 0
}

func (data *edgeDataObject) get(id uint16, index int32, tymed uint32) (edgeMedium, bool) {
	format := edgeFormat{id: id, aspect: 1, index: index, tymed: tymed}
	var medium edgeMedium
	status, _, _ := syscall.SyscallN(data.methods[edgeGetData], uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&format)), uintptr(unsafe.Pointer(&medium)))
	return medium, status == 0
}

func releaseDropMedium(medium *edgeMedium) {
	edgeReleaseMedium.Call(uintptr(unsafe.Pointer(medium)))
}

func edgeReadFiles(data *edgeDataObject, id uint16) []string {
	medium, ok := data.get(id, -1, dropGlobal)
	if !ok {
		return nil
	}
	defer releaseDropMedium(&medium)
	if medium.tymed != dropGlobal || medium.handle == 0 {
		return nil
	}
	size, _, _ := edgeGlobalSize.Call(medium.handle)
	if size == 0 || size > 32<<20 {
		return nil
	}
	if id == edgeFormatFileDrop {
		return edgeReadFileDrop(medium.handle)
	}
	raw, err := medium.readBytes(32 << 20)
	if err != nil {
		return nil
	}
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
