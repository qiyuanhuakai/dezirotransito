package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"golang.org/x/net/html"
)

func parsePreviewSVG(data []byte) (*ui.SVG, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var depth, nodes int
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch el := t.(type) {
		case xml.StartElement:
			if nodes == 0 && el.Name.Local != "svg" {
				return nil, errors.New("expected an SVG document")
			}
			depth++
			nodes++
			if depth > 96 || nodes > 6000 {
				return nil, errors.New("SVG exceeds the preview complexity limit")
			}
		case xml.EndElement:
			depth--
		}
	}
	return ui.ParseSVG(data)
}

var previewMarkdownOptions markdown.Options

func drawMarkdownPreview(c *ui.Context, text string) {
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		markdown.View(c, text, &previewMarkdownOptions).FillWidth().Padding(10)
	})
}

type previewTable struct {
	rows    [][]string
	columns int
	clipped bool
}

func readPreviewTable(text string, delim rune, clipped bool) *previewTable {
	const maxRows, maxCols = 80, 24
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.FieldsPerRecord = delim, -1
	t := &previewTable{clipped: clipped}
	for len(t.rows) <= maxRows {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if clipped && len(t.rows) > 0 {
				break
			}
			return nil
		}
		if len(t.rows) == maxRows {
			t.clipped = true
			break
		}
		t.clipped = t.clipped || len(row) > maxCols
		row = row[:min(len(row), maxCols)]
		t.columns = max(t.columns, len(row))
		t.rows = append(t.rows, row)
	}
	if len(t.rows) == 0 || t.columns < 2 {
		return nil
	}
	return t
}

func (t *previewTable) draw(c *ui.Context) {
	if t.clipped {
		ui.Text(c, tr("仅显示部分单元格")).Padding(6, 9).FontSize(11).TextColor(c.Theme().TextMuted)
	}
	const cellWidth = 120
	ui.ScrollBoth(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Width(float32(t.columns * cellWidth)).PaddingY(5).Selectable().Children(func() {
			for i, row := range t.rows {
				line := ui.Row(c).Height(29).FillWidth()
				if i%2 == 0 {
					line.Background(c.Theme().SurfaceHover)
				}
				line.Children(func() {
					for col := range t.columns {
						var value string
						if col < len(row) {
							value = row[col]
						}
						ui.Text(c, value).Width(cellWidth).FillHeight().Padding(6, 8).
							SingleLine().Ellipsis("…").Tooltip(value).FontSize(12)
					}
				})
			}
		})
	})
}

func readEPUBText(z *zip.Reader) string {
	var pkg struct {
		Root struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if !readArchiveXML(z, "META-INF/container.xml", &pkg) {
		return ""
	}
	root := safeArchiveMember(pkg.Root.Path)
	if root == "" {
		return ""
	}
	var book struct {
		Manifest []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			ID string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if !readArchiveXML(z, root, &book) {
		return ""
	}
	items := make(map[string]string, len(book.Manifest))
	for _, item := range book.Manifest {
		u, err := url.Parse(item.Href)
		if err == nil && u.Scheme == "" && u.Host == "" && u.Path != "" && !strings.HasPrefix(u.Path, "/") {
			items[item.ID] = safeArchiveMember(path.Join(path.Dir(root), u.Path))
		}
	}
	var chapters []string
	for _, item := range book.Spine[:min(len(book.Spine), 8)] {
		name := items[item.ID]
		if name == "" {
			continue
		}
		f, err := z.Open(name)
		if err != nil {
			continue
		}
		text := epubChapter(io.LimitReader(f, previewXMLLimit))
		f.Close()
		if text != "" {
			chapters = append(chapters, text)
		}
		if len(chapters) == 3 {
			break
		}
	}
	return strings.Join(chapters, "\n\n")
}

func readArchiveXML(z *zip.Reader, name string, dst any) bool {
	d, f := archiveDecoder(z, name)
	if d == nil {
		return false
	}
	defer f.Close()
	return d.Decode(dst) == nil
}

func epubChapter(r io.Reader) string {
	t := html.NewTokenizer(r)
	skip := ""
	var out strings.Builder
	for out.Len() < 20<<10 {
		switch t.Next() {
		case html.ErrorToken:
			return strings.TrimSpace(out.String())
		case html.StartTagToken:
			name, _ := t.TagName()
			if skip == "" {
				switch string(name) {
				case "script", "style", "head", "nav":
					skip = string(name)
				case "br":
					out.WriteByte('\n')
				}
			}
		case html.EndTagToken:
			name, _ := t.TagName()
			if skip == string(name) {
				skip = ""
			} else if skip == "" {
				switch string(name) {
				case "p", "h1", "h2", "h3", "li", "blockquote", "div":
					out.WriteByte('\n')
				}
			}
		case html.TextToken:
			if skip == "" {
				if words := strings.Fields(string(t.Text())); len(words) != 0 {
					out.WriteString(strings.Join(words, " "))
					out.WriteByte(' ')
				}
			}
		}
	}
	return strings.TrimSpace(out.String())
}
