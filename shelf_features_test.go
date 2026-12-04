package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOfficePreviewReadsDocumentAndCells(t *testing.T) {
	for _, test := range []struct {
		ext   string
		files map[string]string
		want  string
	}{
		{".docx", map[string]string{"word/document.xml": "<document><p><r><t>交付清单</t></r></p></document>"}, "交付清单"},
		{".xlsx", map[string]string{"xl/sharedStrings.xml": "<sst><si><t>名称</t></si></sst>",
			"xl/worksheets/sheet1.xml": "<worksheet><sheetData><row><c t='s'><v>0</v></c><c><v>42</v></c></row></sheetData></worksheet>"}, "名称    |    42"},
	} {
		path := filepath.Join(t.TempDir(), "fixture"+test.ext)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for filename, text := range test.files {
			w, err := z.Create(filename)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if got := previewArchive(path, test.ext); !strings.Contains(got, test.want) {
			t.Fatal(test.ext, got)
		}
	}
}

func TestShakeAllowAndBlockDecisions(t *testing.T) {
	p := preferences{ShakeAllow: []shakeApp{{ID: "editor"}}, ShakeBlock: []shakeApp{{ID: "game"}}}
	for _, row := range []struct {
		mode, id string
		allowed  bool
	}{
		{"off", "", true}, {"allow", "editor", true}, {"allow", "game", false}, {"allow", "", false},
		{"block", "editor", true}, {"block", "game", false}, {"block", "", true},
	} {
		p.ShakeAppMode = row.mode
		if got := p.allowsShakeApp(row.id); got != row.allowed {
			t.Fatal(row, got)
		}
	}
}

func TestUpdateSettingsDisplayReceivedBytes(t *testing.T) {
	a := testApp(t)
	a.view, a.settingsTab = "settings", "system"
	a.updateState.download = &updateDownload{}
	a.updateState.download.total.Store(8 << 20)
	a.updateState.download.downloaded.Store(2 << 20)
	v := ui.NewTester(a.draw, 430, 780)
	if !v.HasText("2.0 / 8.0 MiB") {
		t.Fatal(v.Texts())
	}
}
