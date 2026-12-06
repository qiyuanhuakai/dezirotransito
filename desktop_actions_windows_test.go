package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func TestDesktopWindowsSendToShortcut(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "发送到 dezirotransito.lnk")
	if err := createSendToShortcut(path, exe); err != nil {
		t.Fatal(err)
	}
	link, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const shellLinkHeaderSize = 76
	arguments := binary.LittleEndian.AppendUint16(nil, uint16(len("--collect")))
	for _, codeUnit := range utf16.Encode([]rune("--collect")) {
		arguments = binary.LittleEndian.AppendUint16(arguments, codeUnit)
	}
	if len(link) < shellLinkHeaderSize || binary.LittleEndian.Uint32(link) != shellLinkHeaderSize || !bytes.Contains(link, arguments) {
		t.Fatal("Send To shortcut is missing its Shell Link header or collection argument")
	}
}
