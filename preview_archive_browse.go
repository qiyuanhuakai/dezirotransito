package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/mholt/archives"
)

const (
	previewArchiveLimit       = 512 << 20
	previewArchiveScanLimit   = 256 << 20
	previewArchiveMemberLimit = 32 << 20
	previewArchiveEntryLimit  = 4096
)

type archivePreview struct {
	format  archives.Format
	size    int64
	modTime time.Time
	entries []previewEntry
	clipped bool
	issue   string
}

type previewArchiveReader struct {
	*os.File
	ctx context.Context
}

func (r previewArchiveReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.File.Read(b)
}

func (r previewArchiveReader) ReadAt(b []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.File.ReadAt(b, off)
}

func maybePreviewArchive(ext string, header []byte) bool {
	switch ext {
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".tbz", ".tbz2", ".xz", ".txz", ".zst", ".tzst",
		".br", ".lz", ".lz4", ".sz", ".zz", ".7z", ".rar", ".cbz", ".cbr", ".cb7", ".jar", ".war", ".apk", ".ipa",
		".docx", ".docm", ".dotx", ".xlsx", ".xlsm", ".pptx", ".pptm", ".odt", ".ods", ".odp", ".epub", ".svgz":
		return true
	}
	for _, magic := range []string{"PK\x03\x04", "PK\x05\x06", "7z\xbc\xaf\x27\x1c", "Rar!\x1a\x07", "\x1f\x8b", "\xfd7zXZ\x00", "\x28\xb5\x2f\xfd"} {
		if bytes.HasPrefix(header, []byte(magic)) {
			return true
		}
	}
	return false
}

func inspectPreviewArchive(ctx context.Context, f *os.File, info os.FileInfo, ext string) *archivePreview {
	var magic [10]byte
	n, _ := f.ReadAt(magic[:], 0)
	if !maybePreviewArchive(ext, magic[:n]) {
		return nil
	}
	a := &archivePreview{size: info.Size(), modTime: info.ModTime()}
	if info.Size() > previewArchiveLimit {
		a.issue = tr("压缩容器过大或不可读取")
		return a
	}
	source := previewArchiveReader{f, ctx}
	format, err := identifyPreviewArchive(ctx, info.Name(), ext, magic[:n], source)
	if err != nil {
		// Some applications use package-specific extensions for ZIP archives.
		if errors.Is(err, archives.NoMatch) && ext != ".tar" && ext != ".7z" && ext != ".rar" && ext != ".zip" {
			return nil
		}
		a.issue = tr("无法读取压缩容器")
		return a
	}
	a.format = format
	switch format := format.(type) {
	case archives.Extractor:
		var ordinal int
		var expanded int64
		sequential := true
		switch format.(type) {
		case archives.Zip, archives.SevenZip:
			sequential = false
		}
		err := format.Extract(ctx, source, func(_ context.Context, item archives.FileInfo) error {
			if ordinal >= previewArchiveEntryLimit || sequential && expanded >= previewArchiveScanLimit {
				a.clipped = true
				return fs.SkipAll
			}
			member := safeArchiveMember(item.NameInArchive)
			if member != "" && (item.IsDir() || item.Mode().IsRegular()) && item.LinkTarget == "" {
				a.entries = append(a.entries, previewEntry{
					name: path.Base(member), member: member, size: item.Size(), directory: item.IsDir(), ordinal: ordinal,
				})
			}
			ordinal++
			if sequential {
				// The next header may require decompressing the current payload.
				if item.Size() > previewArchiveScanLimit-expanded || item.Size() < 0 && item.Mode().IsRegular() {
					a.clipped = true
					return fs.SkipAll
				}
				expanded += max(0, item.Size())
			}
			return nil
		})
		if err != nil {
			a.issue = tr("无法读取压缩容器")
		}
	case archives.Decompressor:
		name := strings.TrimSuffix(info.Name(), filepath.Ext(info.Name()))
		if ext == ".svgz" {
			name += ".svg"
		}
		if ext == ".tgz" || ext == ".tbz" || ext == ".tbz2" || ext == ".txz" || ext == ".tzst" {
			name += ".tar"
		}
		if name == "" {
			name = info.Name()
		}
		a.entries = []previewEntry{{name: name, member: name, size: -1}}
	default:
		return nil
	}
	return a
}

func safeArchiveMember(name string) string {
	name = strings.TrimRight(strings.ReplaceAll(name, "\\", "/"), "/")
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	first, _, _ := strings.Cut(name, "/")
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(first, ":\x00") || strings.ContainsRune(name, 0) {
		return ""
	}
	return name
}

func (a *archivePreview) children(folder string) ([]previewEntry, bool) {
	if a.issue != "" && len(a.entries) == 0 {
		return nil, false
	}
	var prefix string
	if folder != "" {
		prefix = folder + "/"
	}
	children := make([]previewEntry, 0)
	dirs := make(map[string]bool)
	for _, entry := range a.entries {
		rel, ok := strings.CutPrefix(entry.member, prefix)
		if !ok || rel == "" {
			continue
		}
		name, _, parent := strings.Cut(rel, "/")
		if parent || entry.directory {
			if dirs[name] {
				continue
			}
			dirs[name] = true
			entry = previewEntry{name: name, member: prefix + name, directory: true, size: -1}
		}
		children = append(children, entry)
	}
	sortPreviewEntries(children)
	return children[:min(len(children), previewEntryLimit)], a.clipped || len(children) > previewEntryLimit
}

var errPreviewArchiveMemberLimit = errors.New("archive member exceeds preview limit")

func (a *archivePreview) memberBytes(ctx context.Context, f *os.File, entry previewEntry) ([]byte, error) {
	if entry.size > previewArchiveMemberLimit {
		return nil, errPreviewArchiveMemberLimit
	}
	read := func(r io.Reader) ([]byte, error) {
		b, err := io.ReadAll(io.LimitReader(probeReader{ctx, r}, previewArchiveMemberLimit+1))
		if len(b) > previewArchiveMemberLimit {
			return nil, errPreviewArchiveMemberLimit
		}
		return b, err
	}
	switch format := a.format.(type) {
	case archives.Extractor:
		var data []byte
		var match bool
		var ordinal int
		err := format.Extract(ctx, previewArchiveReader{f, ctx}, func(_ context.Context, item archives.FileInfo) error {
			current := ordinal
			ordinal++
			if current < entry.ordinal {
				return nil
			}
			if safeArchiveMember(item.NameInArchive) != entry.member || item.IsDir() || !item.Mode().IsRegular() || item.LinkTarget != "" {
				return fs.SkipAll
			}
			r, err := item.Open()
			if err != nil {
				return err
			}
			defer r.Close()
			data, err = read(r)
			if err != nil {
				return err
			}
			match = true
			return fs.SkipAll
		})
		if err == nil && !match {
			err = fs.ErrNotExist
		}
		return data, err
	case archives.Decompressor:
		r, err := format.OpenReader(probeReader{ctx, f})
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return read(r)
	default:
		return nil, fs.ErrInvalid
	}
}

func (p *filePreview) readArchiveMember(ctx context.Context) {
	p.detail = filepath.Base(p.path) + " / " + p.entry.member
	if p.entry.directory {
		p.entries, p.listClipped = p.archive.children(p.entry.member)
		return
	}
	f, err := os.Open(p.path)
	if err != nil {
		p.issue = tr("无法读取压缩容器")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() != p.archive.size || !info.ModTime().Equal(p.archive.modTime) {
		p.issue = tr("压缩包已变化，请重新打开预览")
		return
	}
	data, err := p.archive.memberBytes(ctx, f, p.entry)
	if err != nil {
		p.issue = tr("无法读取压缩包中的文件")
		if errors.Is(err, errPreviewArchiveMemberLimit) {
			p.issue = tr("压缩包中的文件过大，无法预览")
		}
		return
	}
	p.detail += " · " + byteLabel(float64(len(data)))
	reader := bytes.NewReader(data)
	if text := readOfficeText(reader, int64(len(data)), filepath.Ext(p.entry.name)); text != "" {
		p.text, p.hasText = text, true
		return
	}
	p.readContent(ctx, reader, int64(len(data)))
}
