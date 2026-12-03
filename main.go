package main

import (
	"context"
	_ "embed"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/icon.png
var iconPNG []byte

var version = "0.1.0"

const (
	appName                 = "dezirotransito"
	shelfWidth, shelfHeight = 430, 478
	edgeWidth, edgeHeight   = 28, 92
)

var fileDrop = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList, transfer.URIList},
	Operations: transfer.Copy,
}

type application struct {
	state                                 shelfState
	statePath                             string
	window, edge                          *mygo.Window
	tray                                  *mygo.Tray
	icon                                  *ui.Bitmap
	view                                  string
	status, saveIssue                     string
	shortcut, shortcutKeys, shortcutIssue string
	shortcutDraft                         string
	canEdge, canShake                     bool
	shakeIssue                            string
	shakeOn                               atomic.Bool
	pointerHeld                           atomic.Bool
	shutdown                              chan struct{}

	selected  ui.Selection[string]
	list      ui.ListState
	anchor    int
	row       int
	undo      []undoEntry
	undoUntil time.Time

	pending               bool
	passive               string
	dragging              bool
	edgeHover, shelfHover bool
	edgeTimer             *time.Timer
	edgeGeneration        uint64

	metadata  map[string]fileMetadata
	probes    chan string
	nextProbe time.Time

	destination     string
	transferPaths   []string
	cancel          context.CancelFunc
	login, explorer bool
}

func executablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	return path, nil
}

func main() {
	mygo.App.SetName(appName)
	mygo.App.SetVersion(version)
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Label: appName, Submenu: []*mygo.MenuItem{{Label: "退出 " + appName, Role: mygo.RoleQuit}}},
		}))
	} else {
		mygo.App.SetMenu(nil)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	directory, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	a := &application{
		statePath: filepath.Join(directory, appName, "shelf.json"),
		shutdown:  make(chan struct{}), metadata: make(map[string]fileMetadata),
		probes: make(chan string, 64), row: -1, anchor: -1,
	}
	a.state, err = loadShelf(a.statePath)
	if err != nil {
		a.saveIssue = "无法读取暂存架：" + err.Error()
		// Preserve damaged state for recovery before writing any updates.
		if err := os.Rename(a.statePath, a.statePath+".invalid-"+time.Now().Format("20060102T150405.000000000")); err != nil {
			a.statePath = ""
		}
	}
	a.list.Key = func(i int) any { return pathKey(a.state.Entries[i].Path) }
	a.list.KeepOffset = true
	a.list.Label = func(i int) string { return filepath.Base(a.state.Entries[i].Path) }
	a.icon, _ = ui.DecodeBitmap(iconPNG)

	mygo.App.WhenReady(func() { a.start(os.Args[1:]) })
	mygo.App.OnSecondInstance(func(args []string, cwd string) {
		a.show("")
		a.handleArgs(args, cwd)
	})
	mygo.App.OnActivate(func(visible bool) {
		if !visible && a.window != nil && a.passive == "" {
			a.show("")
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.cancel != nil {
			a.cancel()
			a.status = "正在取消复制，完成清理后退出…"
			a.pending = true
			e.PreventDefault()
		}
	})
	mygo.App.OnQuit(func() { close(a.shutdown) })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *application) start(args []string) {
	material := mygo.VibrancyAcrylic
	if runtime.GOOS == "darwin" {
		material = mygo.VibrancyGlass
	}
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title: appName, Width: shelfWidth, Height: shelfHeight, Hidden: true,
		Frameless: true, DisableResize: true, AlwaysOnTop: true, SkipTaskbar: true,
		CornerRadius: 17, Vibrancy: material, BackgroundColor: "#00000000",
		Panel:   keyboardPanel(),
		Content: ui.View(a.draw),
	})
	a.window.OnClose(func(e *mygo.CloseEvent) { e.PreventDefault(); a.hide() })
	a.window.OnFocus(func() { a.passive = "" })
	_ = a.window.SetIcon(iconPNG)
	if runtime.GOOS == "darwin" {
		_ = mygo.App.Dock.SetIcon(iconPNG)
	}
	a.login = mygo.App.OpenAtLogin()
	a.explorer = explorerEnabled()
	a.canEdge = edgeAvailable()
	read, release, issue := openPointer()
	a.canShake, a.shakeIssue = read != nil, issue
	if a.canShake {
		a.shakeOn.Store(a.state.Preferences.Shake)
		go a.watchPointer(read, release)
	} else {
		release()
	}
	for range 3 {
		go a.probeFiles()
	}
	go a.refreshProbes()

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开文件架", Click: func(*mygo.MenuItem, *mygo.Window) { a.view = ""; a.show("") }},
		{Label: "设置", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettings(); a.show("") }},
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: iconPNG, ToolTip: appName, Menu: menu})
	if err != nil {
		a.status = "当前桌面未显示托盘入口"
		// Keep a taskbar entry when the desktop offers no tray.
		a.window.SetSkipTaskbar(false)
	}
	a.bindShortcut(a.state.Preferences.Shortcut)
	a.placeEdge()
	mygo.Screen.OnDisplaysChanged(a.placeEdge)
	if !mygo.App.WasOpenedAtLogin() || a.state.Preferences.Pinned || a.tray == nil {
		a.show("")
	}
	cwd, _ := os.Getwd()
	a.handleArgs(args, cwd)
}

func (a *application) handleArgs(args []string, cwd string) {
	if len(args) == 2 && args[0] == "--paste-to" && runtime.GOOS == "windows" {
		if a.cancel != nil {
			a.note("已有复制正在进行")
			return
		}
		directory, err := canonicalDirectory(filepath.Clean(args[1]))
		if err != nil {
			a.note("目标目录不可用：" + err.Error())
			return
		}
		paths, err := mygo.Clipboard.ReadFiles()
		if err != nil || len(paths) == 0 {
			a.note("系统剪贴板中没有可粘贴的文件")
			return
		}
		a.transferPaths, a.destination, a.view = paths, directory, "transfer"
		a.show("")
		return
	}
	var paths []string
	for _, path := range args {
		if strings.HasPrefix(path, "-") {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		paths = append(paths, path)
	}
	if len(paths) > 0 {
		a.add(paths)
	}
}

func (a *application) bindShortcut(next string) bool {
	next = strings.TrimSpace(next)
	if next == a.shortcut && a.shortcut != "" {
		return true
	}
	a.shortcutIssue, a.shortcutKeys = "", ""
	if next != "" {
		err := mygo.GlobalShortcut.RegisterWith(next, mygo.GlobalShortcutOptions{
			Description: "打开 dezirotransito 文件架",
			OnKeys: func(keys string) {
				a.shortcutKeys = keys
				if keys == "" {
					a.shortcutIssue = "系统未绑定此快捷键"
				}
				a.window.Invalidate()
			},
		}, func() {
			a.view = ""
			if a.pointerHeld.Load() {
				a.show("shortcut")
			} else {
				a.show("")
			}
		})
		if err != nil {
			a.shortcutIssue = "快捷键不可用：" + err.Error()
			return false
		}
	}
	if a.shortcut != "" {
		mygo.GlobalShortcut.Unregister(a.shortcut)
	}
	a.shortcut = next
	a.state.Preferences.Shortcut = next
	return true
}

func (a *application) openSettings() {
	a.shortcutDraft = a.state.Preferences.Shortcut
	a.view = "settings"
	a.window.Invalidate()
}

func (a *application) watchPointer(read func() (image.Point, bool), release func()) {
	defer release()
	var detector shakeDetector
	timer := time.NewTimer(45 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-a.shutdown:
			return
		case now := <-timer.C:
			p, held := read()
			a.pointerHeld.Store(held)
			delay := 38 * time.Millisecond
			if a.shakeOn.Load() {
				if held {
					delay = 14 * time.Millisecond
				}
				if detector.sample(p, held, now) {
					mygo.RunOnMain(func() {
						if !a.window.IsVisible() {
							a.view = ""
							a.show("shake")
						}
					})
				}
			} else {
				detector.started = time.Time{}
			}
			timer.Reset(delay)
		}
	}
}

func (a *application) show(why string) {
	if a.window == nil {
		return
	}
	visible := a.window.IsVisible()
	if why != "" && visible && a.passive == "" {
		return
	}
	a.passive = why
	if why == "edge" {
		if a.edge == nil {
			return
		}
		b := a.edge.Bounds()
		d := mygo.Screen.DisplayNearestPoint(mygo.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2})
		w, h := a.window.Size()
		x, y := b.X-w, b.Y+(b.Height-h)/2
		switch a.state.Preferences.Edge {
		case "left":
			x = b.X + b.Width
		case "top":
			x, y = b.X+(b.Width-w)/2, b.Y+b.Height
		case "bottom":
			x, y = b.X+(b.Width-w)/2, b.Y-h
		}
		a.position(x, y, d.WorkArea)
	} else if why == "shake" {
		p := mygo.Screen.CursorScreenPoint()
		work := mygo.Screen.DisplayNearestPoint(p).WorkArea
		w, h := a.window.Size()
		x, y := p.X+16, p.Y+16
		if x+w > work.X+work.Width {
			x = p.X - w - 16
		}
		if y+h > work.Y+work.Height {
			y = p.Y - h - 16
		}
		a.position(x, y, work)
	} else if !visible {
		work := mygo.Screen.PrimaryDisplay().WorkArea
		w, h := a.window.Size()
		a.position(work.X+(work.Width-w)/2, work.Y+(work.Height-h)/2, work)
	}
	if why != "" {
		a.window.ShowInactive()
		a.armPassive()
	} else {
		a.window.Show()
		a.window.Focus()
	}
	a.window.Invalidate()
}

func (a *application) position(x, y int, work mygo.Rectangle) {
	if work.Width <= 0 || work.Height <= 0 {
		return
	}
	w, h := a.window.Size()
	a.window.SetPosition(
		max(work.X, min(x, work.X+work.Width-w)),
		max(work.Y, min(y, work.Y+work.Height-h)),
	)
}

func (a *application) placeEdge() {
	if !a.canEdge || a.state.Preferences.Edge == "off" {
		if a.edge != nil {
			a.edge.Hide()
		}
		return
	}
	work := mygo.Screen.PrimaryDisplay().WorkArea
	if work.Width <= edgeHeight || work.Height <= edgeHeight {
		return
	}
	w, h, x, y := edgeWidth, edgeHeight, work.X, work.Y+(work.Height-edgeHeight)/2
	switch a.state.Preferences.Edge {
	case "right":
		x = work.X + work.Width - w
	case "top", "bottom":
		w, h, x, y = edgeHeight, edgeWidth, work.X+(work.Width-edgeHeight)/2, work.Y
		if a.state.Preferences.Edge == "bottom" {
			y = work.Y + work.Height - h
		}
	}
	if a.edge == nil {
		a.edge = mygo.NewWindow(mygo.WindowOptions{
			Title: appName + " · 边缘入口", Width: w, Height: h, X: x, Y: y,
			Hidden: true, Frameless: true, DisableResize: true, AlwaysOnTop: true,
			SkipTaskbar: true, CornerRadius: 9, Panel: runtime.GOOS == "darwin",
			Content: ui.View(a.drawEdge),
		})
	}
	a.edge.SetBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: h})
	a.edge.ShowInactive()
	a.edge.Invalidate()
}

func (a *application) armPassive() {
	a.edgeGeneration++
	generation := a.edgeGeneration
	delay := 2800 * time.Millisecond
	if a.passive == "edge" {
		delay = 650 * time.Millisecond
	}
	if a.edgeTimer != nil {
		a.edgeTimer.Stop()
	}
	a.edgeTimer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.edgeGeneration == generation && a.passive != "" && !a.edgeHover && !a.shelfHover && !a.state.Preferences.Pinned {
				a.hide()
			}
		})
	})
}

func (a *application) hide() {
	if a.window != nil && a.tray == nil && a.shortcut == "" && (!a.canEdge || a.state.Preferences.Edge == "off") {
		a.note("请先启用快捷键或边缘入口")
		return
	}
	a.passive, a.view = "", ""
	a.shelfHover = false
	a.window.Hide()
}

func (a *application) save() {
	if a.statePath == "" {
		return
	}
	if err := saveShelf(a.statePath, a.state); err != nil {
		a.saveIssue = "无法保存暂存架：" + err.Error()
	}
}

func (a *application) note(text string) {
	a.status = text
	if a.window != nil {
		a.window.Invalidate()
	}
}

func (a *application) add(paths []string) {
	count, matched := a.state.add(paths)
	if len(matched) == 0 {
		a.note("没有可暂存的本地文件")
		return
	}
	a.selected.Clear()
	for key := range matched {
		a.selected.Add(key)
	}
	a.row = slices.IndexFunc(a.state.Entries, func(entry shelfEntry) bool { return matched[pathKey(entry.Path)] })
	a.anchor = a.row
	a.list.ScrollTo(a.row, ui.Center)
	a.passive, a.view = "", ""
	if count > 0 {
		a.save()
	}
	if count == len(matched) {
		a.note(fmt.Sprintf("已加入 %d 项", count))
	} else {
		a.note(fmt.Sprintf("已加入 %d 项 · 已选中 %d 项重复文件", count, len(matched)-count))
	}
}

func (a *application) remove(paths map[string]bool) {
	removed := a.state.remove(paths)
	if len(removed) == 0 {
		return
	}
	for _, entry := range removed {
		key := pathKey(entry.Entry.Path)
		a.selected.Remove(key)
		delete(a.metadata, key)
	}
	a.row, a.anchor = -1, -1
	a.undo, a.undoUntil = removed, time.Now().Add(20*time.Second)
	expires := a.undoUntil
	time.AfterFunc(20*time.Second, func() {
		mygo.RunOnMain(func() {
			if a.undoUntil == expires {
				a.undo = nil
				a.window.Invalidate()
			}
		})
	})
	a.save()
	a.note(fmt.Sprintf("已移除 %d 项", len(removed)))
}

func (a *application) restore() {
	if len(a.undo) == 0 || !time.Now().Before(a.undoUntil) {
		return
	}
	a.state.undo(a.undo)
	a.undo = nil
	a.save()
	a.note("已撤销移除")
}

func (a *application) selectedKeys() map[string]bool {
	result := make(map[string]bool, a.selected.Len())
	for key := range a.selected.All() {
		result[key] = true
	}
	return result
}

func (a *application) paths(keys map[string]bool, validOnly bool) []string {
	var paths []string
	for _, entry := range a.state.Entries {
		key := pathKey(entry.Path)
		if (keys == nil || keys[key]) && (!validOnly || !a.metadata[key].missing) {
			paths = append(paths, entry.Path)
		}
	}
	return paths
}

func (a *application) dragSource(e ui.Element, paths func() []string) {
	var dragged []string
	e.DragDataFrom(func() transfer.Data {
		dragged = paths()
		data, err := transfer.FileData(dragged...)
		if err != nil {
			a.note(err.Error())
		} else if len(dragged) > 0 {
			a.dragging = true
			a.window.Invalidate()
			if a.edge != nil {
				a.edge.Invalidate()
			}
		}
		return data
	}, transfer.DragOptions{
		Operations: transfer.Copy,
		Done: func(result transfer.Result) {
			a.dragging = false
			a.window.Invalidate()
			if a.edge != nil {
				a.edge.Invalidate()
			}
			if result.Err != nil {
				a.note("拖放失败：" + result.Err.Error())
			}
			if result.Canceled || result.Err != nil || result.Operation != transfer.Copy {
				return
			}
			if a.state.Preferences.RemoveAfterDrag {
				keys := make(map[string]bool, len(dragged))
				for _, path := range dragged {
					keys[pathKey(path)] = true
				}
				a.remove(keys)
			} else {
				a.note(fmt.Sprintf("已拖出 %d 项", len(dragged)))
			}
			if a.state.Preferences.HideAfterDrag && !a.state.Preferences.Pinned {
				a.hide()
			}
		},
	})
}

func (a *application) clipboardPaste() {
	paths, err := mygo.Clipboard.ReadFiles()
	if err != nil || len(paths) == 0 {
		a.note("系统剪贴板中没有文件")
		return
	}
	a.add(paths)
}

func (a *application) clipboardCopy(keys map[string]bool, pathsOnly bool) {
	paths := a.paths(keys, !pathsOnly)
	if len(paths) == 0 {
		a.note("请选择可复制的项目")
		return
	}
	if pathsOnly {
		mygo.Clipboard.WriteText(strings.Join(paths, "\n"))
	} else if err := mygo.Clipboard.WriteFiles(paths...); err != nil {
		a.note("无法写入剪贴板：" + err.Error())
		return
	}
	a.note(fmt.Sprintf("已复制 %d 项到剪贴板", len(paths)))
}

func (a *application) addFromDialog(directory bool) {
	options := mygo.OpenDialogOptions{Parent: a.window, Title: "加入文件", Multiple: true}
	if directory {
		options.Title, options.Directory = "加入文件夹", true
	}
	paths, err := mygo.Dialog.Open(options)
	if err != nil {
		a.note(err.Error())
	} else if len(paths) > 0 {
		a.add(paths)
	}
}

func (a *application) chooseDirectory() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.window, Title: "选择复制目标", Directory: true, CreateDirectories: true,
	})
	if err != nil {
		a.note(err.Error())
	} else if len(paths) > 0 {
		a.setDestination(paths)
	}
}

func (a *application) setDestination(paths []string) {
	if len(paths) != 1 {
		a.note("请选择一个目录作为目标")
		return
	}
	directory, err := canonicalDirectory(paths[0])
	if err != nil {
		a.note("目标目录不可用：" + err.Error())
		return
	}
	a.destination = directory
	a.note("")
}

func (a *application) prepareTransfer(paths []string) {
	a.view = "transfer"
	if a.cancel == nil {
		a.transferPaths = paths
	}
	a.window.Invalidate()
}

func (a *application) startTransfer(retry bool) {
	if a.cancel != nil {
		return
	}
	var job transferJob
	if retry && a.state.Transfer != nil {
		job = *a.state.Transfer.snapshot()
	} else {
		if len(a.transferPaths) == 0 || a.destination == "" {
			return
		}
		p := a.state.Preferences
		job = newTransferJob(a.transferPaths, a.destination, p.Engine, p.Conflict)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.state.Transfer = job.snapshot()
	a.save()
	a.note("")
	go func() {
		defer cancel()
		job.run(ctx, func(snapshot *transferJob) {
			mygo.RunOnMain(func() {
				a.state.Transfer = snapshot
				a.save()
				a.window.Invalidate()
			})
		})
		mygo.RunOnMain(func() {
			a.cancel = nil
			a.transferPaths = nil
			done, skipped, remaining := a.state.Transfer.counts()
			a.note(fmt.Sprintf("复制完成 %d · 跳过 %d · 待处理 %d", done, skipped, remaining))
			if a.pending {
				mygo.App.Quit()
			}
		})
	}()
}
