package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Chromium advertises a wide file descriptor and serves file bytes as an
// indexed stream. Model that at the IDataObject boundary, including a URL
// representation that cannot be read as a local path.
func TestWindowsDropReadsIndexedVirtualFiles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a := testApp(t)
	a.statePath = filepath.Join(t.TempDir(), "shelf.json")
	names := []string{"测试.png", "other.bin"}
	contents := [][]byte{iconPNG, {0, 1, 2, 0, 0}}
	descriptors := make([]byte, 4+len(names)*dropDescriptorSize)
	binary.LittleEndian.PutUint32(descriptors, uint32(len(names)))
	for i, name := range names {
		file := descriptors[4+i*dropDescriptorSize:]
		for j, c := range windows.StringToUTF16(name) {
			binary.LittleEndian.PutUint16(file[72+j*2:], c)
		}
	}
	var remote []byte
	for _, c := range windows.StringToUTF16("https://example.invalid/image.png") {
		remote = binary.LittleEndian.AppendUint16(remote, c)
	}
	alloc := edgeKernel.NewProc("GlobalAlloc")
	free := edgeKernel.NewProc("GlobalFree")
	newStream := windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream")
	ignoreContents := false
	query := func(_ *edgeDataObject, format *edgeFormat) uintptr {
		switch format.id {
		case dropDescriptorFormat(), edgeURLFormat():
			if format.index == -1 && format.tymed&dropGlobal != 0 {
				return 0
			}
		case dropIgnoreContents():
			if ignoreContents {
				return 0
			}
		case dropContentsFormat():
			if format.index >= 0 && int(format.index) < len(contents) && format.tymed&dropStream != 0 {
				return 0
			}
		}
		return 0x80040064 // DV_E_FORMATETC
	}
	get := func(data *edgeDataObject, format *edgeFormat, medium *edgeMedium) uintptr {
		if hr := query(data, format); hr != 0 {
			return hr
		}
		if format.id == dropContentsFormat() {
			raw := contents[format.index]
			stream, _, _ := newStream.Call(uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)))
			if stream == 0 {
				return 0x8007000e
			}
			*medium = edgeMedium{tymed: dropStream, handle: stream}
			return 0
		}
		raw := descriptors
		if format.id == edgeURLFormat() {
			raw = remote
		}
		memory, _, _ := alloc.Call(0, uintptr(len(raw)))
		if memory == 0 {
			return 0x8007000e
		}
		if err := windows.WriteProcessMemory(windows.CurrentProcess(), memory, &raw[0], uintptr(len(raw)), nil); err != nil {
			free.Call(memory)
			return 0x80004005
		}
		*medium = edgeMedium{tymed: dropGlobal, handle: memory}
		return 0
	}
	data := &edgeDataObject{methods: &[6]uintptr{
		edgeQueryGetData: syscall.NewCallback(query),
		edgeGetData:      syscall.NewCallback(get),
	}}
	offer := readDropOffer(data)
	if !offer.virtualFiles {
		t.Fatal("native target did not detect the virtual files")
	}
	if paths, _ := a.readNativeDrop(data, offer, false); len(paths) != 0 {
		t.Fatalf("directory target accepted virtual files: %v", paths)
	}
	paths, failed := a.readNativeDrop(data, offer, true)
	if failed || len(paths) != len(names) {
		t.Fatalf("failed to import virtual files: %v, failed = %t", paths, failed)
	}
	for i, path := range paths {
		raw, err := os.ReadFile(path)
		if filepath.Base(path) != names[i] || err != nil || !bytes.Equal(raw, contents[i]) {
			t.Errorf("incorrect virtual file %d: %q, %v", i, path, err)
		}
	}
	ignoreContents = true
	if readDropOffer(data).virtualFiles {
		t.Fatal("treated a synthesized Chromium URL shortcut as a file")
	}
}
