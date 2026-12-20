package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	"github.com/egoist/mygo/ui"
	"github.com/mholt/archives"
)

func writePreviewFixture(t *testing.T, name, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImagePreviewZoomAtMinimumWidth(t *testing.T) {
	a := testApp(t)
	a.view = "preview"
	a.preview = filePreview{
		previewLocation: previewLocation{path: "image.png"},
		image:           ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 800, 600))),
		ready:           true,
	}
	view := newUITester(a.draw, detailMinWidth, 420)
	open, ok := view.Find("用默认应用打开")
	if !ok || open.W < 24 || open.X+open.W > detailMinWidth {
		t.Fatalf("missing or clipped image action: %+v", open)
	}
	for _, step := range []struct {
		label string
		fit   bool
	}{
		{"实际大小", false},
		{"放大", false},
		{"适合窗口", true},
	} {
		r, ok := view.Find(step.label)
		if !ok || r.X < 0 || r.X+r.W > detailMinWidth {
			t.Fatalf("%s is clipped: %+v", step.label, r)
		}
		if err := view.Click(step.label); err != nil {
			t.Fatal(err)
		}
		scale, fit := a.preview.imageView.Zoom()
		if fit != step.fit || (step.label == "实际大小" && scale != 1) || (step.label == "放大" && scale <= 1) {
			t.Fatalf("%s set scale %v and fit %t", step.label, scale, fit)
		}
	}
}

func TestSVGPreviewShowsImageAndHighlightedSource(t *testing.T) {
	const shape = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#176ce8"/></svg>`
	p := readPreview(context.Background(), writePreviewFixture(t, "shape.svg", shape))
	if p.vector == nil || p.text != shape || p.code == nil {
		t.Fatalf("SVG preview missing image or source: vector=%t, code=%t, issue=%s", p.vector != nil, p.code != nil, p.issue)
	}
	if color := p.vector.Image(16, 16, nil).RGBAAt(8, 8); color.B < 180 || color.A == 0 {
		t.Fatalf("SVG shape did not render: %v", color)
	}
	a := testApp(t)
	a.view, a.preview = "preview", p
	v := newUITester(a.draw, 390, 430)
	if !v.HasText("图像") || !v.HasText("代码") {
		t.Fatal(v.Texts())
	}
	if err := v.Click("代码"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("XML") || a.preview.mode != "code" {
		t.Fatal(v.Texts())
	}
}

func TestCodeAndTextPreviewEncodings(t *testing.T) {
	ctx := context.Background()
	code := readPreview(ctx, writePreviewFixture(t, "main.go", "package main\n// note\nconst value = 42\n"))
	if code.code == nil || code.code.language != "Go" {
		t.Fatal("no Go syntax highlighting")
	}
	var keyword, comment bool
	for _, token := range code.code.tokens {
		keyword = keyword || token.Type.InCategory(chroma.Keyword) && token.Value == "package"
		comment = comment || token.Type.InCategory(chroma.Comment) && strings.Contains(token.Value, "note")
	}
	if !keyword || !comment {
		t.Fatal(code.code.tokens)
	}
	for _, fixture := range []struct {
		name string
		data []byte
	}{
		{"big-endian.txt", []byte{0xfe, 0xff, 0x4f, 0x60, 0x59, 0x7d}},
		{"little-endian.txt", []byte{0xff, 0xfe, 0x60, 0x4f, 0x7d, 0x59}},
		{"gb18030.txt", []byte{0xc4, 0xe3, 0xba, 0xc3}},
	} {
		if text, ok, _ := readPreviewText(ctx, bytes.NewReader(fixture.data), fixture.name); !ok || text != "你好" {
			t.Fatalf("%s: %q, %t", fixture.name, text, ok)
		}
	}
	if _, ok, _ := readPreviewText(ctx, strings.NewReader("a\x00b"), "raw.txt"); ok {
		t.Fatal("binary content was treated as text")
	}
}

func TestPreviewBrowsesLocalDirectoryAndArchiveMembers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "subfolder"), 0o700); err != nil {
		t.Fatal(err)
	}
	zpath := filepath.Join(dir, "bundle.zip")
	f, err := os.Create(zpath)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("src/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "package preview"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	root := readPreview(ctx, dir)
	if len(root.entries) != 2 || !root.entries[0].directory || root.entries[1].name != "bundle.zip" {
		t.Fatalf("folder contents: %+v", root.entries)
	}
	a := testApp(t)
	a.view, a.preview = "preview", root
	v := newUITester(a.draw, 400, 440)
	if !v.HasText("subfolder") || !v.HasText("bundle.zip") {
		t.Fatal(v.Texts())
	}
	archive := readPreview(ctx, zpath)
	if len(archive.entries) != 1 || archive.entries[0].name != "src" || !archive.entries[0].directory {
		t.Fatalf("archive directory: %+v (%s)", archive.entries, archive.issue)
	}
	subdir := readPreviewLocation(ctx, previewLocation{path: zpath, archive: archive.archive, entry: archive.entries[0]})
	if len(subdir.entries) != 1 || subdir.entries[0].name != "main.go" {
		t.Fatalf("archive subdirectory: %+v", subdir.entries)
	}
	p := readPreviewLocation(ctx, previewLocation{path: zpath, archive: archive.archive, entry: subdir.entries[0]})
	if p.text != "package preview" || p.code == nil {
		t.Fatalf("archive source preview: %q (%s)", p.text, p.issue)
	}
	for _, name := range []string{"../escape", "a/../b", "/absolute", "C:\\file", "bad\x00name"} {
		if safeArchiveMember(name) != "" {
			t.Fatalf("accepted invalid member name %q", name)
		}
	}
}

func TestCompressedArchiveAndStandaloneGzipPreview(t *testing.T) {
	for _, name := range []string{"package.tar.gz", "package.tar.xz", "package.tar.zst", "readme.txt.gz"} {
		t.Run(name, func(t *testing.T) {
			const body = "preview inside gzip"
			var buffer bytes.Buffer
			var stream io.WriteCloser
			var err error
			switch filepath.Ext(name) {
			case ".xz":
				stream, err = (archives.Xz{}).OpenWriter(&buffer)
			case ".zst":
				stream, err = (archives.Zstd{}).OpenWriter(&buffer)
			default:
				stream = gzip.NewWriter(&buffer)
			}
			if err != nil {
				t.Fatal(err)
			}
			var w io.Writer = stream
			var tw *tar.Writer
			if strings.HasPrefix(name, "package.tar.") {
				tw = tar.NewWriter(stream)
				if err := tw.WriteHeader(&tar.Header{Name: "readme.txt", Mode: 0o644, Size: int64(len(body))}); err != nil {
					t.Fatal(err)
				}
				w = tw
			}
			if _, err := io.WriteString(w, body); err != nil {
				t.Fatal(err)
			}
			if tw != nil {
				if err := tw.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if err := stream.Close(); err != nil {
				t.Fatal(err)
			}
			path := writePreviewFixture(t, name, buffer.String())
			ctx := context.Background()
			root := readPreview(ctx, path)
			if len(root.entries) != 1 || root.entries[0].name != "readme.txt" {
				t.Fatalf("gzip contents: %+v (%s)", root.entries, root.issue)
			}
			member := readPreviewLocation(ctx, previewLocation{path: path, archive: root.archive, entry: root.entries[0]})
			if member.text != body {
				t.Fatalf("unexpected gzip preview: %q (%s)", member.text, member.issue)
			}
		})
	}
}

func TestDocumentPreviewProvidesTableAndMarkdownViews(t *testing.T) {
	ctx := context.Background()
	p := readPreview(ctx, writePreviewFixture(t, "data.csv", "name,description\nalpha,\"a,b\"\n"))
	if p.table == nil || len(p.table.rows) != 2 || p.table.rows[1][1] != "a,b" {
		t.Fatalf("CSV table: %+v", p.table)
	}
	a := testApp(t)
	a.view, a.preview = "preview", p
	if v := newUITester(a.draw, 395, 420); !v.HasText("表格") || !v.HasText("a,b") {
		t.Fatal(v.Texts())
	}
	a.preview = readPreview(ctx, writePreviewFixture(t, "readme.md", "# Release notes\n\nThe current version.\n"))
	if v := newUITester(a.draw, 395, 420); !v.HasText("阅读") || !v.HasText("Release notes") {
		t.Fatal(v.Texts())
	}
}
