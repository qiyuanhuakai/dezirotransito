package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/png"
	"io"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/image/bmp"
	"golang.org/x/sys/windows"
)

const (
	dropDescriptorSize = 592 // sizeof(FILEDESCRIPTORW)
	maxDropFiles       = 256
	dropDIB            = 8
	dropDIBV5          = 17
)

func (a *application) readNativeDrop(data *edgeDataObject, offer dropOffer, importFiles bool) ([]string, bool) {
	for _, format := range offer.localFiles {
		if paths := edgeReadFiles(data, format); len(paths) > 0 {
			return paths, false
		}
	}
	if !importFiles {
		return nil, false
	}
	if offer.virtualFiles {
		paths, failed := a.importVirtualDrop(data)
		if len(paths) > 0 || offer.image == 0 {
			return paths, failed
		}
	}
	if offer.image != 0 {
		medium, ok := data.get(offer.image, -1, dropGlobal|dropStream)
		if !ok {
			return nil, true
		}
		defer releaseDropMedium(&medium)
		raw, err := medium.readBytes(64 << 20)
		if err == nil && (offer.image == dropDIB || offer.image == dropDIBV5) {
			raw, err = dropBitmapPNG(raw)
		}
		if err != nil {
			return nil, true
		}
		if path, err := a.importDropImage(raw); err == nil {
			return []string{path}, false
		}
		return nil, true
	}
	return nil, false
}

func dropBitmapPNG(dib []byte) ([]byte, error) {
	invalid := errors.New("invalid dropped bitmap")
	if len(dib) < 40 {
		return nil, invalid
	}
	header := binary.LittleEndian.Uint32(dib)
	depth := binary.LittleEndian.Uint16(dib[14:])
	colors := binary.LittleEndian.Uint32(dib[32:])
	if depth <= 8 && colors == 0 {
		colors = 1 << depth
	}
	const bmpHeader = 14
	offset := uint64(header) + uint64(colors)*4
	if offset > uint64(len(dib)) {
		return nil, invalid
	}
	file := [bmpHeader]byte{'B', 'M'}
	binary.LittleEndian.PutUint32(file[2:], uint32(len(dib)+bmpHeader))
	binary.LittleEndian.PutUint32(file[10:], uint32(offset)+bmpHeader)
	reader := func() io.Reader { return io.MultiReader(bytes.NewReader(file[:]), bytes.NewReader(dib)) }
	config, err := bmp.DecodeConfig(reader())
	if err != nil || int64(config.Width)*int64(config.Height) > 32<<20 {
		return nil, invalid
	}
	image, err := bmp.Decode(reader())
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	err = png.Encode(&output, image)
	return output.Bytes(), err
}

func (a *application) importVirtualDrop(data *edgeDataObject) ([]string, bool) {
	medium, ok := data.get(dropDescriptorFormat(), -1, dropGlobal)
	if !ok {
		return nil, true
	}
	raw, err := medium.readBytes(4 + maxDropFiles*dropDescriptorSize + 64)
	releaseDropMedium(&medium)
	if err != nil || len(raw) < 4 {
		return nil, true
	}
	count := binary.LittleEndian.Uint32(raw)
	if count == 0 || count > maxDropFiles || int(count) > (len(raw)-4)/dropDescriptorSize {
		return nil, true
	}
	var paths []string
	failed := false
	remaining := int64(maxDropBytes)
	for i := range int(count) {
		file := raw[4+i*dropDescriptorSize:][:dropDescriptorSize]
		flags := binary.LittleEndian.Uint32(file)
		attributes := binary.LittleEndian.Uint32(file[36:])
		if flags&4 != 0 && attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
			failed = true
			continue
		}
		var wide [260]uint16
		for j := range wide {
			wide[j] = binary.LittleEndian.Uint16(file[72+j*2:])
		}
		name := windows.UTF16ToString(wide[:])
		expected := int64(-1)
		if flags&0x40 != 0 { // FD_FILESIZE
			size := uint64(binary.LittleEndian.Uint32(file[64:]))<<32 | uint64(binary.LittleEndian.Uint32(file[68:]))
			if size > uint64(remaining) {
				failed = true
				continue
			}
			expected = int64(size)
		}
		path, size, err := a.importVirtualFile(data, int32(i), name, expected, remaining)
		if err != nil {
			failed = true
			continue
		}
		paths = append(paths, path)
		remaining -= size
	}
	return paths, failed
}

func (a *application) importVirtualFile(data *edgeDataObject, index int32, name string, expected, limit int64) (string, int64, error) {
	medium, ok := data.get(dropContentsFormat(), index, dropStream|dropGlobal)
	if !ok {
		return "", 0, errors.New("virtual file contents are unavailable")
	}
	defer releaseDropMedium(&medium)
	reader, closeReader, err := medium.reader(expected)
	if err != nil {
		return "", 0, err
	}
	defer closeReader()
	counted := &dropCountingReader{Reader: reader}
	path, err := a.importDropFile(name, counted, expected, limit)
	if err == nil {
		// The bytes may come from a browser or another remote source. Preserve a
		// Mark of the Web on volumes that support alternate data streams.
		_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
	}
	return path, counted.size, err
}

func (m edgeMedium) readBytes(limit int64) ([]byte, error) {
	if m.tymed == dropGlobal {
		size, _, _ := edgeGlobalSize.Call(m.handle)
		if uint64(size) > uint64(limit) {
			return nil, errors.New("drop data exceeds the import limit")
		}
	}
	reader, closeReader, err := m.reader(-1)
	if err != nil {
		return nil, err
	}
	defer closeReader()
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if int64(len(raw)) > limit {
		return nil, errors.New("drop data exceeds the import limit")
	}
	return raw, err
}

func (m edgeMedium) reader(expected int64) (io.Reader, func(), error) {
	if m.handle != 0 {
		switch m.tymed {
		case dropGlobal:
			size, _, _ := edgeGlobalSize.Call(m.handle)
			if expected >= 0 && uint64(expected) <= uint64(size) {
				size = uintptr(expected)
			}
			ptr, _, _ := edgeGlobalLock.Call(m.handle)
			if ptr != 0 || expected == 0 && size == 0 {
				return &dropGlobalReader{address: ptr, remaining: size}, func() {
					if ptr != 0 {
						edgeGlobalUnlock.Call(m.handle)
					}
				}, nil
			}
		case dropStream:
			var table uintptr
			var methods [6]uintptr
			process := windows.CurrentProcess()
			if err := windows.ReadProcessMemory(process, m.handle, (*byte)(unsafe.Pointer(&table)), unsafe.Sizeof(table), nil); err != nil {
				return nil, nil, err
			}
			if err := windows.ReadProcessMemory(process, table, (*byte)(unsafe.Pointer(&methods)), unsafe.Sizeof(methods), nil); err != nil {
				return nil, nil, err
			}
			// IDataObject::GetData may return the stream at its end.
			syscall.SyscallN(methods[5], m.handle, 0, 0, 0) // IStream::Seek
			return &dropStreamReader{stream: m.handle, read: methods[3]}, func() {}, nil
		}
	}
	return nil, nil, errors.New("unsupported drop storage medium")
}

type dropCountingReader struct {
	io.Reader
	size int64
}

func (r *dropCountingReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.size += int64(n)
	return n, err
}

type dropGlobalReader struct{ address, remaining uintptr }

func (r *dropGlobalReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	var n uintptr
	if err := windows.ReadProcessMemory(windows.CurrentProcess(), r.address, &p[0], min(r.remaining, uintptr(len(p))), &n); err != nil {
		return 0, err
	}
	r.address += n
	r.remaining -= n
	return int(n), nil
}

type dropStreamReader struct{ stream, read uintptr }

func (r *dropStreamReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var n uint32
	status, _, _ := syscall.SyscallN(r.read, r.stream, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)), uintptr(unsafe.Pointer(&n)))
	if int32(status) < 0 || n > uint32(len(p)) {
		return 0, errors.New("cannot read the dropped file stream")
	}
	if n == 0 || status == 1 { // S_FALSE marks the end of an IStream.
		return int(n), io.EOF
	}
	return int(n), nil
}
