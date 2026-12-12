package main

import (
	"bytes"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const maxDropBytes = 256 << 20

func fileDragData(paths ...string) (transfer.Data, error) {
	data, err := transfer.FileData(paths...)
	if err != nil || runtime.GOOS != "windows" || len(paths) == 0 {
		return data, err
	}
	// MyGo also offers the first URI as UniformResourceLocatorW. Windows
	// Terminal prefers links over storage items, bypassing the Unicode
	// CF_HDROP paths and losing the remaining files in a multi-file drag.
	return data.Materialize([]transfer.Format{transfer.FileList})
}

var shelfDrop = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList, transfer.URIList, transfer.PNG},
	Operations: transfer.Copy,
}

type fileDropZone struct {
	element     ui.Element
	clip        ui.Element
	hover       func(bool)
	receive     func([]string)
	importFiles bool
}

func (a *application) receiveShelfDrop(data transfer.Data, receive func([]string)) {
	if paths, _ := data.Files(); len(paths) > 0 {
		receive(paths)
		return
	}
	if raw, err := data.Read(transfer.PNG); err == nil {
		if path, err := a.importDropImage(raw); err == nil {
			receive([]string{path})
			return
		}
		a.note(tr("无法保存拖入的文件"))
		return
	}
	a.note(tr("拖入内容没有可暂存的本地文件"))
}

func (a *application) importDropImage(raw []byte) (string, error) {
	if _, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil {
		return "", err
	}
	return a.importDropFile("图片.png", bytes.NewReader(raw), int64(len(raw)), maxDropBytes)
}

func (a *application) importDropFile(name string, data io.Reader, expected, limit int64) (string, error) {
	if a.statePath == "" {
		return "", errors.New("shelf data directory is unavailable")
	}
	if name == "" || name == "." || name == ".." || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\:*?"<>|`) || strings.TrimRight(name, " .") != name || strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 {
		return "", errors.New("invalid dropped filename")
	}
	if expected > limit {
		return "", errors.New("dropped file exceeds the import limit")
	}
	root := filepath.Join(filepath.Dir(a.statePath), "imports")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "drop-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		var size int64
		size, err = io.Copy(out, io.LimitReader(data, limit+1))
		err = errors.Join(err, out.Close())
		if err == nil && (size > limit || expected >= 0 && size != expected) {
			err = errors.New("dropped file exceeds the import limit or has an unexpected size")
		}
	}
	if err != nil {
		_ = os.Remove(path)
		_ = os.Remove(dir)
		return "", err
	}
	return path, nil
}
