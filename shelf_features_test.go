package main

import (
	"archive/zip"
	"context"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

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
		{".epub", map[string]string{
			"META-INF/container.xml": "<container><rootfiles><rootfile full-path='book/book.opf'/></rootfiles></container>",
			"book/book.opf":          "<package><manifest><item id='section' href='section.xhtml'/></manifest><spine><itemref idref='section'/></spine></package>",
			"book/section.xhtml":     "<html><head><title>章标题</title></head><body><p>可以预览的电子书正文</p></body></html>",
		}, "可以预览的电子书正文"},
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
		if got := readPreview(context.Background(), path).text; !strings.Contains(got, test.want) {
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
	v := newUITester(a.draw, 430, 780)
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

func TestIdleWaitAutomaticallySavesValidSeconds(t *testing.T) {
	a := testApp(t)
	a.state.Preferences.ReleaseRenderer = true
	a.settingsTab = "system"
	a.openSettings()
	v := newUITester(a.draw, 430, 560)
	set := func(value string) {
		t.Helper()
		if err := v.Click("空闲等待时间（秒）"); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Key(ui.Cmd, ui.KeyA)
		v.Type(value)
	}
	if a.idleSecondsDraft != "300" {
		t.Fatal("expected 300 seconds on first open")
	}
	if _, ok := v.Find("保存秒数"); ok {
		t.Fatal("unexpected save button")
	}
	set("3")
	if a.state.Preferences.IdleSeconds != 3 {
		t.Fatal(a.state.Preferences.IdleSeconds, a.status)
	}
	set("0")
	if a.state.Preferences.IdleSeconds != 3 {
		t.Fatal("invalid input replaced the saved value")
	}
	v.Key(0, ui.KeyEnter)
	if a.idleSecondsDraft != "3" {
		t.Fatal("invalid draft was not restored", a.idleSecondsDraft)
	}
	set("0")
	if err := v.Click("仅正式版"); err != nil {
		t.Fatal(err)
	}
	if a.idleSecondsDraft != "3" {
		t.Fatal("invalid draft remained after focus left the field", a.idleSecondsDraft)
	}
}

func TestTransferOptionsHaveRoomAtDefaultWidth(t *testing.T) {
	a := testApp(t)
	a.view = "transfer"
	a.transferPaths = []string{filepath.Join(t.TempDir(), "sample.pdf")}
	v := newUITester(a.draw, 420, 480)
	engine, hasEngine := v.Find("智能并行")
	_, hasRobo := v.Find("Robocopy 智能")
	conflict, hasConflict := v.Find("遇到同名项目")
	skip, hasSkip := v.Find("跳过")
	start, hasStart := v.Find("开始复制")
	if !hasEngine || hasRobo || engine.X+engine.W > 420 || !hasConflict || !hasSkip || !hasStart {
		t.Fatal(v.Texts())
	}
	statePath := filepath.Join(t.TempDir(), "shelf.json")
	a.writer = newStateWriter(statePath, nil)
	defer func() {
		a.writer.close()
		saved, err := loadShelf(statePath)
		if err != nil || saved.Preferences.Engine != "robocopy" {
			t.Errorf("persisted engine %q, %v", saved.Preferences.Engine, err)
		}
	}()
	if err := v.Click("智能并行"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("CopyFile2 智能"); err != nil || a.state.Preferences.Engine != "native" {
		t.Fatal("CopyFile2 setting", err, a.state.Preferences.Engine)
	}
	if err := v.Click("CopyFile2 智能"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("Robocopy 智能"); err != nil || a.state.Preferences.Engine != "robocopy" {
		t.Fatal(err, a.state.Preferences.Engine)
	}
	if conflict.Y < engine.Y+engine.H+8 || start.Y < skip.Y+skip.H+8 || start.Y+start.H > 480 {
		t.Fatalf("transfer groups are crowded or clipped: engine=%+v conflict=%+v skip=%+v start=%+v", engine, conflict, skip, start)
	}
}

func TestTransferEngineLabelsAndHistoryFit(t *testing.T) {
	a := testApp(t)
	a.view = "transfer"
	job := newTransferJob([]string{"sample.bin"}, t.TempDir(), "native", "rename")
	job.Items[0].Status = "copied"
	job.Elapsed = 3200 * time.Millisecond
	a.state.Transfer = &job
	for _, width := range []int{360, 396, 900} {
		v := newUITester(a.draw, width, 760)
		expectedMargin := float32(max(0, width-settingsCardWidth)) / 2
		for _, text := range []string{"复制或移动", "智能并行", "最近的复制任务", "耗时 3.2 秒"} {
			r, ok := v.Find(text)
			if !ok || r.X < expectedMargin-1 || r.X+r.W > float32(width)-expectedMargin+1 {
				t.Fatalf("%d: %s outside centered content: %+v", width, text, r)
			}
			if strings.Contains(text, "智能") && r.H > 36 {
				t.Fatalf("%d: engine label took more than one row: %s %+v", width, text, r)
			}
		}
		if err := v.Click("智能并行"); err != nil {
			t.Fatal(err)
		}
		for _, label := range []string{"CopyFile2 智能", "Robocopy 智能"} {
			r, ok := v.Find(label)
			if !ok || r.X < 0 || r.X+r.W > float32(width)+1 {
				t.Fatalf("%d: dropdown option %s outside view: %+v", width, label, r)
			}
		}
	}
	job.Elapsed = 0
	v := newUITester(a.draw, 360, 760)
	for _, label := range v.Texts() {
		if strings.HasPrefix(label, "耗时") {
			t.Fatal("duration shown for legacy history", label)
		}
	}
}

func TestCopyWindowSettingsAndHistory(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows transfer engine")
	}
	a := testApp(t)
	a.view, a.settingsTab = "settings", "copy"
	v := newUITester(a.draw, 360, 720)
	if a.state.Preferences.AdaptiveIOCP {
		t.Fatal("dynamic IOCP should be opt-in")
	}
	if err := v.Click("动态请求"); err != nil || !a.state.Preferences.AdaptiveIOCP {
		t.Fatal("dynamic IOCP choice", err)
	}
	if err := v.Click("固定窗口"); err != nil || a.state.Preferences.AdaptiveIOCP {
		t.Fatal("fixed IOCP choice", err)
	}
	if err := v.Click("内核分块"); err != nil || !a.state.Preferences.KernelChunks {
		t.Fatal(err)
	}
	if a.state.Preferences.WindowMode != "64" {
		t.Fatal("default window", a.state.Preferences.WindowMode)
	}
	for _, tc := range []struct{ label, mode string }{{"256 MiB", "256"}, {"512 MiB", "512"}, {"自动上探", "adaptive"}, {"1 GiB", "1024"}} {
		if err := v.Click(tc.label); err != nil || a.state.Preferences.WindowMode != tc.mode {
			t.Fatal(tc, err, a.state.Preferences.WindowMode)
		}
	}
	job := newTransferJob([]string{"example.bin"}, t.TempDir(), "parallel", "rename")
	if err := v.Click("独立 IOCP 读写"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("动态请求"); err != nil {
		t.Fatal(err)
	}
	job.WindowMode = a.state.Preferences.WindowMode
	job.AdaptiveIOCP = a.state.Preferences.AdaptiveIOCP
	a.state.Transfer = &job
	path := filepath.Join(t.TempDir(), "shelf.json")
	if err := saveShelf(path, a.state); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadShelf(path)
	if err != nil || loaded.Transfer == nil || loaded.Preferences.WindowMode != "1024" || loaded.Transfer.WindowMode != "1024" || !loaded.Transfer.AdaptiveIOCP || !loaded.Preferences.AdaptiveIOCP {
		t.Fatal(loaded.Transfer, err)
	}
}

func TestRestoreSettingsKeepsSavedFilesAndTags(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "file.pdf")
	a.state.add([]string{path})
	if err := a.state.saveTag("", "Release", []string{path}); err != nil {
		t.Fatal(err)
	}
	job := newTransferJob([]string{path}, dir, "native", "rename")
	a.state.Transfer = &job
	a.state.Preferences.IdleSeconds = 60
	a.state.Preferences.ReleaseRenderer = true
	a.state.Preferences.Shake = false
	a.state.Preferences.ShakeBlock = []shakeApp{{ID: "editor", Name: "Editor"}}
	a.state.Preferences.Mode = "dark"

	a.statePath = filepath.Join(dir, "shelf.json")
	a.writer = newStateWriter(a.statePath, nil)
	a.restoreSettings()
	a.writer.close()
	loaded, err := loadShelf(a.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Preferences, defaultPreferences()) || a.idleSecondsDraft != "300" || !a.shakeOn.Load() {
		t.Fatal("initial preferences were not restored", loaded.Preferences)
	}
	if !reflect.DeepEqual(loaded.Entries, a.state.Entries) || len(loaded.Entries) != 1 ||
		!reflect.DeepEqual(loaded.Tags, a.state.Tags) || len(loaded.Tags) != 1 || loaded.Transfer == nil {
		t.Fatal("reset changed the shelf data", loaded)
	}
}

func TestSystemFooterKeepsVersionAndActionsOnOneRow(t *testing.T) {
	a := testApp(t)
	a.state.Preferences.ReleaseRenderer = true
	a.settingsTab = "system"
	a.openSettings()
	const width = 396
	v := newUITester(a.draw, width, 780)

	versionText, hasVersion := v.Find("v" + version)
	feedback, hasFeedback := v.Find("问题反馈")
	restore, hasRestore := v.Find("恢复初始设置")
	waitInput, hasInput := v.Find("空闲等待时间（秒）")
	if !hasVersion || !hasFeedback || !hasRestore || !hasInput || v.HasText("支持与设置") {
		t.Fatal(v.Texts())
	}
	rowCenter := versionText.Y + versionText.H/2
	if versionText.X+versionText.W > feedback.X || feedback.X+feedback.W > restore.X ||
		rowCenter < feedback.Y || rowCenter > feedback.Y+feedback.H || feedback.Y != restore.Y ||
		restore.X+restore.W < width-36 {
		t.Fatalf("unexpected footer alignment: version=%+v feedback=%+v restore=%+v", versionText, feedback, restore)
	}
	if waitInput.W < 90 || waitInput.W > 110 {
		t.Fatalf("unexpected wait field width: %v", waitInput.W)
	}
}

func TestIdleRendererToggleDoesNotAnimateNeighboringSwitches(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the neighboring memory switches are Windows-only")
	}
	for _, material := range testMaterials {
		t.Run(material, func(t *testing.T) {
			const width = 396
			a := testApp(t)
			p := &a.state.Preferences
			p.Material = material
			p.TrimWindowsWorkingSet = true
			a.settingsTab = "system"
			a.openSettings()
			v := newUITester(a.draw, width, 780)
			for _, on := range []bool{true, false} {
				release, ok := v.Find("空闲后销毁文件架渲染器")
				if !ok {
					t.Fatal("missing idle renderer switch")
				}
				v.ClickAt(ui.Point{X: width - 48, Y: release.Y + release.H/2})
				_, hasSeconds := v.Find("空闲等待时间（秒）")
				if p.ReleaseRenderer != on || hasSeconds != on || !p.TrimWindowsWorkingSet || p.WindowsSoftwareRenderer {
					t.Fatalf("expected release and wait field %t, got release=%t, wait field=%t, trim=%t, software renderer=%t", on, p.ReleaseRenderer, hasSeconds, p.TrimWindowsWorkingSet, p.WindowsSoftwareRenderer)
				}
				first := v.Image()
				pixels := image.NewRGBA(first.Bounds())
				copy(pixels.Pix, first.Pix)
				v.Advance(time.Second)
				settled := v.Image()
				for _, label := range []string{"隐藏后裁切工作集", "使用软件渲染"} {
					row, ok := v.Find(label)
					if !ok {
						t.Fatalf("missing switch %q", label)
					}
					center := int(row.Y + row.H/2)
					for y := center - 10; y < center+10; y++ {
						for x := width - 110; x < width-18; x++ {
							if pixels.RGBAAt(x, y) != settled.RGBAAt(x, y) {
								t.Fatalf("%q animated when idle renderer release changed to %t", label, on)
							}
						}
					}
				}
			}
		})
	}
}

func TestMiniHeaderAnimatesIconAndControls(t *testing.T) {
	a := testApp(t)
	v := newUITester(a.draw, 420, shelfHeight)
	v.Resize(float32(miniWidth), float32(miniHeight))
	read := func() (float32, float32) {
		t.Helper()
		count, hasCount := v.Find("0")
		pin, hasPin := v.Find("保持展开")
		if !hasCount || !hasPin {
			t.Fatalf("missing mini header elements: %v", v.Texts())
		}
		return count.X, pin.W
	}
	startCount, startButton := read()
	v.Advance(80 * time.Millisecond)
	midCount, midButton := read()
	v.Advance(120 * time.Millisecond)
	finalCount, finalButton := read()
	if !(startCount < midCount && midCount < finalCount && startButton > midButton && midButton > finalButton) {
		t.Fatalf("count x positions %v/%v/%v; pin widths %v/%v/%v", startCount, midCount, finalCount, startButton, midButton, finalButton)
	}
}

func TestShelfHeaderSwitchesToMiniWhenActionsCannotFit(t *testing.T) {
	for _, material := range testMaterials {
		a := testApp(t)
		a.state.Preferences.Material = material
		v := newUITester(a.draw, 420, shelfHeight)
		for _, test := range []struct {
			width      int
			title      string
			buttonSize float32
		}{
			{420, "DeziroTransito", 32},
			{shelfWidth, "DT", 32},
			{258, "0", 32},
			{205, "0", 24},
			{miniWidth, "", 24},
			{shelfWidth, "DT", 32},
		} {
			v.Resize(float32(test.width), float32(shelfHeight))
			// Let the Native toolbar transition settle after the shelf resizes.
			v.Advance(400 * time.Millisecond)
			if test.title == "" {
				if !v.HasText("应用图标") || !v.HasText("文件堆叠") || v.HasText("排列方式") || v.HasText("标签管理") || v.HasText("拖出全部") {
					t.Fatalf("%s at %d: expected mini shelf, got %v", material, test.width, v.Texts())
				}
				for _, label := range []string{"保持展开", "设置", "收起文件架"} {
					button, ok := v.Find(label)
					if !ok || button.W < 23.9 || button.W > 24.1 || button.H < 23.9 || button.H > 24.1 {
						t.Fatalf("%s at %d: %q has unexpected bounds %+v", material, test.width, label, button)
					}
				}
				before := a.state.Preferences.Pinned
				if err := v.Click("保持展开"); err != nil || a.state.Preferences.Pinned == before {
					t.Fatal("mini pin does not toggle", err)
				}
				continue
			}
			title, ok := v.Find(test.title)
			if test.title == "0" && (v.HasText("DT") || v.HasText("DeziroTransito")) {
				t.Fatalf("%s at %d: expected the file count without title text, got %v", material, test.width, v.Texts())
			}
			if !ok || title.X < shelfPadding+19 || v.HasText("文件堆叠") {
				t.Fatalf("%s at %d: expected %q with app icon, got %+v (%v)", material, test.width, test.title, title, v.Texts())
			}
			for _, label := range []string{"排列方式", "保持展开", "标签管理", "设置", "收起文件架"} {
				button, ok := v.Find(label)
				if !ok || button.W < test.buttonSize-.1 || button.W > test.buttonSize+.1 ||
					button.H < test.buttonSize-.1 || button.H > test.buttonSize+.1 ||
					button.X < title.X+title.W || button.X+button.W > float32(test.width) {
					t.Fatalf("%s at %d: %q has unexpected bounds %+v", material, test.width, label, button)
				}
			}
		}
	}
}
