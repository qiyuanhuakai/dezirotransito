package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"path"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/klauspost/compress/zstd"
	"github.com/mholt/archives"
	fastxz "github.com/mikelolasagasti/xz"
	"github.com/nwaples/rardecode/v2"
	"github.com/ulikunitz/xz/lzma"
)

const archiveDictionaryLimit = 128 << 20

var errArchiveDictionary = errors.New("archive dictionary exceeds preview limit")

func identifyPreviewArchive(ctx context.Context, name, ext string, magic []byte, source io.ReadSeeker) (archives.Format, error) {
	var compression archives.Compression
	switch {
	case ext == ".xz" || ext == ".txz" || bytes.HasPrefix(magic, []byte("\xfd7zXZ\x00")):
		compression = previewXZ{}
	case ext == ".zst" || ext == ".tzst" || bytes.HasPrefix(magic, []byte("\x28\xb5\x2f\xfd")):
		compression = archives.Zstd{DecoderOptions: []zstd.DOption{
			zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderMaxMemory(archiveDictionaryLimit),
			zstd.WithDecoderMaxWindow(archiveDictionaryLimit),
		}}
	}
	if compression != nil {
		r, err := compression.OpenReader(source)
		if err != nil {
			return nil, err
		}
		tar := archives.Tar{}
		match, err := tar.Match(ctx, "", io.LimitReader(r, 1024))
		r.Close()
		if _, seekErr := source.Seek(0, io.SeekStart); seekErr != nil {
			return nil, seekErr
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if match.ByStream {
			return archives.CompressedArchive{Archival: tar, Extraction: tar, Compression: compression}, nil
		}
		return compression, nil
	}
	format, _, err := archives.Identify(ctx, name, source)
	if _, ok := format.(archives.Rar); ok {
		format = previewRAR{}
	}
	return format, err
}

type previewXZ struct{ archives.Xz }

func (previewXZ) OpenReader(r io.Reader) (io.ReadCloser, error) {
	xr, err := fastxz.NewReader(r, archiveDictionaryLimit)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(xr), nil
}

type previewRAR struct{ archives.Rar }

func (previewRAR) Extract(ctx context.Context, source io.Reader, handler archives.FileHandler) error {
	type rarReader interface {
		io.Reader
		Next() (*rardecode.FileHeader, error)
	}
	var r rarReader
	limit := rardecode.MaxDictionarySize(archiveDictionaryLimit)
	if file, ok := source.(previewArchiveReader); ok {
		// The named reader can locate the adjacent volumes of a split RAR.
		opened, err := rardecode.OpenReader(file.Name(), limit)
		if err != nil {
			return err
		}
		defer opened.Close()
		r = opened
	} else {
		var err error
		r, err = rardecode.NewReader(source, limit)
		if err != nil {
			return err
		}
	}
	for ctx.Err() == nil {
		header, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		info := previewRARInfo{header}
		err = handler(ctx, archives.FileInfo{
			FileInfo: info, NameInArchive: header.Name,
			Open: func() (fs.File, error) { return previewRARFile{r, info}, nil },
		})
		if errors.Is(err, fs.SkipAll) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}

type previewRARInfo struct{ header *rardecode.FileHeader }

func (r previewRARInfo) Name() string       { return path.Base(r.header.Name) }
func (r previewRARInfo) Mode() fs.FileMode  { return r.header.Mode() }
func (r previewRARInfo) ModTime() time.Time { return r.header.ModificationTime }
func (r previewRARInfo) IsDir() bool        { return r.header.IsDir }
func (r previewRARInfo) Sys() any           { return nil }
func (r previewRARInfo) Size() int64 {
	if r.header.UnKnownSize {
		return -1
	}
	return r.header.UnPackedSize
}

type previewRARFile struct {
	io.Reader
	info fs.FileInfo
}

func (r previewRARFile) Stat() (fs.FileInfo, error) { return r.info, nil }
func (r previewRARFile) Close() error               { return nil }

func init() {
	// 7z headers can themselves be compressed. Apply the same dictionary
	// limit before reading either a header or a member.
	sevenzip.RegisterDecompressor([]byte{0x03, 0x01, 0x01}, openPreviewLZMA)
	sevenzip.RegisterDecompressor([]byte{0x21}, openPreviewLZMA2)
}

type previewDecoder struct {
	io.Reader
	io.Closer
}

func openPreviewLZMA(props []byte, size uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
	if len(props) != 5 || len(readers) != 1 || binary.LittleEndian.Uint32(props[1:]) > archiveDictionaryLimit {
		return nil, errArchiveDictionary
	}
	header := binary.LittleEndian.AppendUint64(append([]byte(nil), props...), size)
	r, err := lzma.NewReader(io.MultiReader(bytes.NewReader(header), readers[0]))
	if err != nil {
		return nil, err
	}
	return previewDecoder{r, readers[0]}, nil
}

func openPreviewLZMA2(props []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
	if len(props) != 1 || len(readers) != 1 || props[0] >= 40 {
		return nil, errArchiveDictionary
	}
	dict := uint64(2|(props[0]&1)) << (props[0]/2 + 11)
	if dict > archiveDictionaryLimit {
		return nil, errArchiveDictionary
	}
	config := lzma.Reader2Config{DictCap: int(dict)}
	r, err := config.NewReader2(readers[0])
	if err != nil {
		return nil, err
	}
	return previewDecoder{r, readers[0]}, nil
}
