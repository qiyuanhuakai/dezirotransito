package main

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

const previewXMLLimit = 1 << 20

func readOfficeText(source io.ReaderAt, size int64, ext string) string {
	ext = strings.ToLower(ext)
	switch ext {
	case ".docx", ".docm", ".dotx", ".pptx", ".pptm", ".xlsx", ".xlsm", ".odt", ".ods", ".odp", ".epub":
	default:
		return ""
	}
	if size > 128<<20 {
		return ""
	}
	z, err := zip.NewReader(source, size)
	if err != nil {
		return ""
	}
	switch ext {
	case ".docx", ".docm", ".dotx":
		return archiveXMLText(z, "word/document.xml", "t", "p")
	case ".pptx", ".pptm":
		var slides []string
		for i := 1; i <= 6; i++ {
			if text := archiveXMLText(z, fmt.Sprintf("ppt/slides/slide%d.xml", i), "t", "p"); text != "" {
				slides = append(slides, fmt.Sprintf(tr("第 %d 页\n%s"), i, text))
			}
		}
		return strings.Join(slides, "\n\n")
	case ".xlsx", ".xlsm":
		return previewSpreadsheet(z)
	case ".odt", ".ods", ".odp":
		return archiveXMLText(z, "content.xml", "", "p")
	case ".epub":
		return readEPUBText(z)
	}
	return ""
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
