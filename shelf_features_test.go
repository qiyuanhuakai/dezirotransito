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

func TestManuallyAddShakeAppWithoutOpenWindows(t *testing.T) {
	path, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t)
	a.state.Preferences.ShakeAppMode = "block"
	if !a.addShakeAppInput(path) || len(a.state.Preferences.ShakeBlock) != 1 {
		t.Fatal(a.state.Preferences.ShakeBlock, a.status)
	}
	if !a.addShakeAppInput(path) || len(a.state.Preferences.ShakeBlock) != 1 {
		t.Fatal("duplicated the application rule")
	}
	if a.state.Preferences.allowsShakeApp(pathKey(path)) || len(a.state.Preferences.ShakeAllow) != 0 {
		t.Fatal("the manual rule was applied to the wrong list")
	}
}

func TestIdleWaitAcceptsManualSeconds(t *testing.T) {
	a := testApp(t)
	a.state.Preferences.ReleaseRenderer = true
	a.settingsTab = "system"
	a.openSettings()
	v := ui.NewTester(a.draw, 430, 560)
	set := func(value string) {
		t.Helper()
		if err := v.Click("空闲等待时间（秒）"); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Key(ui.Cmd, ui.KeyA)
		v.Type(value)
		if err := v.Click("保存秒数"); err != nil {
			t.Fatal(err, v.Texts())
		}
	}
	if a.idleSecondsDraft != "300" {
		t.Fatal("expected 300 seconds on first open")
	}
	set("3")
	if a.state.Preferences.IdleSeconds != 3 {
		t.Fatal(a.state.Preferences.IdleSeconds, a.status)
	}
	set("0")
	if a.state.Preferences.IdleSeconds != 3 {
		t.Fatal("invalid input replaced the saved value")
	}
}

func TestTransferOptionsHaveRoomAtDefaultWidth(t *testing.T) {
	a := testApp(t)
	a.view = "transfer"
	a.transferPaths = []string{filepath.Join(t.TempDir(), "sample.pdf")}
	v := ui.NewTester(a.draw, 420, 480)
	engine, hasEngine := v.Find("CopyFile2")
	conflict, hasConflict := v.Find("遇到同名项目")
	skip, hasSkip := v.Find("跳过")
	start, hasStart := v.Find("开始复制")
	if !hasEngine || !hasConflict || !hasSkip || !hasStart {
		t.Fatal(v.Texts())
	}
	if conflict.Y < engine.Y+engine.H+8 || start.Y < skip.Y+skip.H+8 || start.Y+start.H > 480 {
		t.Fatalf("transfer groups are crowded or clipped: engine=%+v conflict=%+v skip=%+v start=%+v", engine, conflict, skip, start)
	}
}
