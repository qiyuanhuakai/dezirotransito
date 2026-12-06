package main

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const previewXMLLimit = 1 << 20

func previewArchive(path, ext string) string {
	info, err := os.Stat(path)
	if err != nil || info.Size() > 128<<20 {
		return tr("压缩容器过大或不可读取")
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return tr("无法读取压缩容器")
	}
	defer z.Close()
	switch ext {
	case ".docx":
		if text := archiveXMLText(&z.Reader, "word/document.xml", "t", "p"); text != "" {
			return text
		}
	case ".pptx":
		var slides []string
		for i := 1; i <= 6; i++ {
			if text := archiveXMLText(&z.Reader, fmt.Sprintf("ppt/slides/slide%d.xml", i), "t", "p"); text != "" {
				slides = append(slides, fmt.Sprintf(tr("第 %d 页\n%s"), i, text))
			}
		}
		if len(slides) > 0 {
			return strings.Join(slides, "\n\n")
		}
	case ".xlsx":
		if text := previewSpreadsheet(&z.Reader); text != "" {
			return text
		}
	case ".odt", ".ods", ".odp":
		if text := archiveXMLText(&z.Reader, "content.xml", "", "p"); text != "" {
			return text
		}
	}
	var names []string
	for _, item := range z.File[:min(100, len(z.File))] {
		names = append(names, item.Name)
	}
	if len(z.File) > len(names) {
		names = append(names, "…")
	}
	if len(names) == 0 {
		return tr("空压缩包")
	}
	return strings.Join(names, "\n")
}

func archiveDecoder(z *zip.Reader, name string) (*xml.Decoder, io.Closer) {
	f, err := z.Open(name)
	if err != nil {
		return nil, nil
	}
	return xml.NewDecoder(io.LimitReader(f, previewXMLLimit)), f
}

func archiveXMLText(z *zip.Reader, name, textTag, paragraph string) string {
	decoder, closer := archiveDecoder(z, name)
	if decoder == nil {
		return ""
	}
	defer closer.Close()
	var out strings.Builder
	inParagraph := false
	for out.Len() < 65536 {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			if t.Name.Local == paragraph {
				inParagraph = true
			}
			if textTag != "" && t.Name.Local == textTag {
				var text string
				if decoder.DecodeElement(&text, &t) == nil {
					out.WriteString(text)
				}
			}
		case xml.EndElement:
			if t.Name.Local == paragraph {
				out.WriteByte('\n')
				inParagraph = false
			}
		case xml.CharData:
			if textTag == "" && inParagraph {
				out.Write([]byte(t))
			}
		}
	}
	return strings.TrimSpace(out.String())
}

func previewSpreadsheet(z *zip.Reader) string {
	type sharedString struct {
		Text string `xml:"t"`
		Runs []struct {
			Text string `xml:"t"`
		} `xml:"r"`
	}
	var shared []string
	if decoder, closer := archiveDecoder(z, "xl/sharedStrings.xml"); decoder != nil {
		for len(shared) < 4096 {
			token, err := decoder.Token()
			if err != nil {
				break
			}
			start, ok := token.(xml.StartElement)
			if !ok || start.Name.Local != "si" {
				continue
			}
			var item sharedString
			if decoder.DecodeElement(&item, &start) != nil {
				break
			}
			value := item.Text
			for _, run := range item.Runs {
				value += run.Text
			}
			shared = append(shared, value)
		}
		closer.Close()
	}
	name := "xl/worksheets/sheet1.xml"
	if len(z.File) > 0 {
		for _, item := range z.File {
			if strings.HasPrefix(item.Name, "xl/worksheets/") && strings.HasSuffix(item.Name, ".xml") && !strings.Contains(item.Name, "/_rels/") {
				name = item.Name
				break
			}
		}
	}
	decoder, closer := archiveDecoder(z, name)
	if decoder == nil {
		return ""
	}
	defer closer.Close()
	var rows []string
	for len(rows) < 60 {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "row" {
			continue
		}
		var row struct {
			Cells []struct {
				Type   string `xml:"t,attr"`
				Value  string `xml:"v"`
				Inline string `xml:"is>t"`
			} `xml:"c"`
		}
		if decoder.DecodeElement(&row, &start) != nil {
			break
		}
		var cells []string
		for _, cell := range row.Cells[:min(16, len(row.Cells))] {
			value := cell.Value
			switch cell.Type {
			case "s":
				if i, err := strconv.Atoi(value); err == nil && i >= 0 && i < len(shared) {
					value = shared[i]
				}
			case "inlineStr":
				value = cell.Inline
			}
			cells = append(cells, value)
		}
		if len(cells) > 0 {
			rows = append(rows, strings.Join(cells, "    |    "))
		}
	}
	if len(rows) == 0 {
		return ""
	}
	return filepath.Base(name) + "\n\n" + strings.Join(rows, "\n")
}
