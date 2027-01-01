package app

import (
	"context"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirotransito/assets"
)

var iconPNG = assets.IconPNG

const Version = "0.4.12"

const (
	appName                 = "dezirotransito"
	shelfWidth, shelfHeight = 316, 296
	detailMinWidth          = 360
	edgeLip, orbSize        = 6, 36
)

var fileDrop = transfer.DropOptions{
	Formats:    []transfer.Format{transfer.FileList, transfer.URIList},
	Operations: transfer.Copy,
}

type application struct {
	updates            Updates
	keeping            map[string]bool
	keepQueue          []string
	copyCancel         context.CancelFunc
	discardCopy        string
	copiesFromSettings bool
	storage            copyStorage

	stopClipboard   func()
	idleTimer       *time.Timer
	idleTrimTimer   *time.Timer
	idleEpoch       uint64
	idleGC          *idleGCPolicy
	idleDeferred    bool
	hiddenSince     time.Time
	probeTimer      *time.Timer
	blurTimer       *time.Timer
	dialogOpen      bool
	closingApp      bool
	archiveCancel   context.CancelFunc
	preview         filePreview
	previewHistory  []filePreview
	previewFromTags bool
	lastShelfSize   mygo.Rectangle
	updateState     updateState

	edgeWindows                           map[string]edgeWindow
	edgeKind                              string
	edgeRepair                            *time.Timer
	edgeRepairEpoch                       uint64
	expandedShelf                         mygo.Rectangle
	statusTimer                           *time.Timer
	statusUntil                           time.Time
	statusGeneration                      uint64
	state                                 shelfState
	statePath                             string
	lowMemoryRenderer                     bool // Fixed at startup, including after an idle window rebuild.
	window                                *mygo.Window
	edge                                  edgeWindow
	tray                                  *mygo.Tray
	trayWindow                            *mygo.Window
	shelfMenuWindow, miniTipWindow        *mygo.Window
	shelfDropZone, destinationDropZone    *fileDropZone
	miniMode                              bool
	miniHint                              miniTooltip
	icon                                  *ui.Bitmap
	view                                  string
	status, saveIssue                     string
	shortcut, shortcutKeys, shortcutIssue string
	recording                             bool
	started                               bool
	recordingShelf                        string
	shelfBindingsOpen                     bool
	settingsTab                           string
	restoreSettingsOpen                   bool
	languageChoice                        string
	shelfSize                             mygo.Rectangle
	orbExpanded, orbPointed               bool
	orbSawPointer                         bool
	orbGroup, orbGroupPage, orbFilePage   int
	orbDrag                               orbGesture
	openBatches                           map[uint64]bool
	orbGeneration                         uint64
	orbTimer                              *time.Timer
	entriesScroll                         entryScroller
	rackScroll                            entryScroller
	pendingEntryScroll, pendingRackScroll *int
	scrollPositions                       map[string]*ui.ScrollState
	writer                                *stateWriter
	meter                                 *copyMeter
	canEdge, canShake                     bool
	shakeIssue                            string
	shakeExpanded                         bool
	shakeAppsExpanded                     bool
	shakeAppChoice                        string
	shakeAppInput                         string
	idleSecondsDraft                      string
	tagActive, tagNameDraft               string
	tagPending                            []string
	tagSelected                           *ui.Set[string]
	tagRow, tagAnchor                     int
	tagList                               *ui.ListElement[string, string]
	tagReturnFocus                        bool
	tagRemoval                            *tagRemoval
	shakeAvailableApps                    []shakeApp
	shakeConfig                           atomic.Pointer[shakeGesture]
	shakeOn                               atomic.Bool
	shakePaused                           atomic.Bool
	sessionLocked                         bool
	pointerRead                           func() (image.Point, bool)
	pointerWake                           chan struct{}
	shutdown                              chan struct{}

	selected                    *ui.Set[string]
	shelfRevision, edgeRevision *ui.Signal[uint64]
	anchor                      int
	row                         int
	undo                        []undoEntry
	undoUntil                   time.Time

	pending               bool
	passive               string
	dragging              bool
	edgeHover, shelfHover bool
	edgeTimer             *time.Timer
	edgeGeneration        uint64

	metadata      map[string]fileMetadata
	thumbnails    thumbnailCache
	probes        chan *fileProbe
	probeWorkers  atomic.Int32
	probeContext  context.Context
	probeCancel   context.CancelFunc
	probeDeadline time.Time
	metadataFrame uint64

	destination     string
	targetChecks    map[string]targetStatus
	targetEpoch     uint64
	targetTimer     *time.Timer
	targetBusy      map[string]bool
	transferTab     string
	historyOpen     int
	transferPaths   []string
	cancel          context.CancelFunc
	login, explorer bool
}

func ExecutablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	return path, nil
}

// Run starts the desktop application on the main thread.
func Run(updates Updates) {
	os.Args = desktopLaunchArgs(os.Args)
	if len(os.Args) == 3 && os.Args[1] == "--render-preview-pdf" {
		if err := writePDFPreview(os.Args[2], os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	mygo.App.SetName(appName)
	mygo.App.SetVersion(Version)
	mygo.App.SetLanguages("zh-Hans", "en", "eo")
	if runtime.GOOS != "darwin" {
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
		updates:   updates,
		statePath: filepath.Join(directory, appName, "shelf.json"),
		shutdown:  make(chan struct{}),
		probes:    make(chan *fileProbe, 64), row: -1, anchor: -1,
	}
	a.state, err = loadShelf(a.statePath)
	if err != nil {
		a.saveIssue = tr("无法读取暂存架：") + err.Error()
		// Preserve damaged state for recovery before writing any updates.
		if err := os.Rename(a.statePath, a.statePath+".invalid-"+time.Now().Format("20060102T150405.000000000")); err != nil {
			a.statePath = ""
		}
	}
	a.lowMemoryRenderer = runtime.GOOS == "windows" && a.state.Preferences.WindowsSoftwareRenderer
	if a.lowMemoryRenderer {
		_ = os.Setenv("MYGO_GPU", "0")
	}
	a.writer = newStateWriter(a.statePath, func(err error) {
		mygo.RunOnMain(func() {
			a.saveIssue = ""
			if err != nil {
				a.saveIssue = tr("无法保存文件架：") + err.Error()
			}
			if a.window != nil {
				a.invalidateShelf()
			}
		})
	})
	if a.state.migratedRecords && a.saveIssue == "" {
		a.writer.save(a.state)
	}
	a.icon, _ = ui.DecodeBitmap(iconPNG)

	mygo.App.OnWindowAllClosed(func() { /* The tray and global shortcuts own the background lifetime. */ })
	mygo.App.WhenReady(func() { a.start(os.Args[1:]) })
	mygo.App.OnSecondInstance(func(args []string, cwd string) {
		a.show("")
		a.handleArgs(args, cwd)
	})
	mygo.App.OnActivate(func(visible bool) {
		if !visible && a.trayWindow == nil && a.passive == "" && (a.started || !a.state.Preferences.SilentStart) {
			a.show("")
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if a.cancel != nil || a.archiveCancel != nil || a.copyCancel != nil {
			if a.copyCancel != nil {
				a.copyCancel()
			}
			if a.cancel != nil {
				a.cancel()
			}
			if a.archiveCancel != nil {
				a.archiveCancel()
			}
			a.status = tr("正在清理文件任务…")
			a.pending = true
			e.PreventDefault()
			return
		}
		a.closingApp = true
	})
	mygo.App.OnQuitCanceled(func() { a.closingApp = false })
	mygo.App.OnQuit(func() {
		a.storage.leave()
		a.cancelEdgeRepair()
		a.stopIdle()
		if a.updateState.timer != nil {
			a.updateState.timer.Stop()
			a.updateState.timer = nil
		}
		if a.updateState.cancel != nil {
			a.updateState.cancel()
		}
		close(a.shutdown)
		a.writer.close()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *application) windowBackground() string {
	if !a.lowMemoryRenderer {
		return "#00000000"
	}
	fill := a.themeControls().DesktopWindow(false).Fill
	return fmt.Sprintf("#%02x%02x%02x", fill[0], fill[1], fill[2])
}

func (a *application) createShelfWindow() {
	if a.window != nil {
		return
	}
	w, h := shelfWidth, shelfHeight
	if a.lastShelfSize.Width > 0 {
		w, h = a.lastShelfSize.Width, a.lastShelfSize.Height
	}
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title: appName, Width: w, Height: h, Hidden: true,
		Frameless: true, Transparent: !a.lowMemoryRenderer, DisableMaximize: true, MinWidth: miniWidth, MinHeight: miniHeight, AlwaysOnTop: true, SkipTaskbar: a.tray != nil,
		CornerRadius: 17, BackgroundColor: a.windowBackground(),
		Panel:   keyboardPanel(),
		Content: ui.View(a.draw),
	})
	a.installShelfDropTarget()
	a.window.OnClose(func(e *mygo.CloseEvent) {
		if !a.closingApp {
			e.PreventDefault()
			a.hide()
		}
	})
	a.window.OnFocus(func() {
		a.passive = ""
		if a.blurTimer != nil {
			a.blurTimer.Stop()
		}
	})
	a.window.OnBlur(func() { a.recording = false; a.recordingShelf = ""; a.armBlur() })
	_ = a.window.SetIcon(iconPNG)
	a.applyMaterial()
}

func (a *application) applyMaterial() {
	if a.window == nil {
		return
	}
	if a.lowMemoryRenderer {
		a.syncAppearanceMode()
		return
	}
	material := mygo.VibrancyNone
	switch a.state.Preferences.Material {
	case "cove":
		material = mygo.VibrancyAcrylic
	case "liquid-glass":
		if a.state.Preferences.FrostedGlass {
			material = mygo.VibrancyAcrylic
			if runtime.GOOS == "darwin" {
				material = mygo.VibrancyGlassClear
			}
		}
	}
	a.window.SetVibrancy(material)
	a.window.SetActiveAppearance(material != mygo.VibrancyNone)
	a.syncAppearanceMode()
}

func (a *application) syncAppearanceMode() {
	if a.window == nil {
		return
	}
	mode := a.state.Preferences.Mode
	setBackdropDark(a.window, mode == "dark" || mode == "system" && mygo.Theme.IsDark())
}

func (a *application) refreshEdgeAppearance() {
	if a.edge != nil {
		a.edge.Invalidate()
	}
	notifyModel(a.edgeRevision)
}

func (a *application) start(args []string) {
	mygo.Theme.OnUpdated(func() {
		if a.state.Preferences.Mode == "system" {
			a.syncAppearanceMode()
			a.invalidateShelf()
			a.refreshEdgeAppearance()
		}
	})
	a.syncClipboard()
	a.startUpdates()
	if runtime.GOOS == "darwin" {
		_ = mygo.App.Dock.SetIcon(iconPNG)
	}
	a.login = mygo.App.OpenAtLogin()
	a.explorer = explorerEnabled()
	a.canEdge = edgeAvailable()
	read, release, issue := openPointer()
	a.canShake, a.shakeIssue = read != nil, issue
	if a.canShake {
		var mu sync.Mutex
		a.pointerWake = make(chan struct{}, 1)
		a.pointerRead = func() (image.Point, bool) {
			mu.Lock()
			defer mu.Unlock()
			if read != nil {
				return read()
			}
			return image.Point{}, false
		}
		a.syncShake()
		go a.watchPointer(a.pointerRead, func() { mu.Lock(); read = nil; release(); mu.Unlock() })
	} else {
		release()
	}

	setLanguage(mygo.App.Locale())
	a.languageChoice = mygo.App.ChosenLocale()
	a.setMacAppMenu()
	if err := a.registerDesktopActions(); err != nil {
		log.Printf("desktop integration: %v", err)
	}
	mygo.App.OnLocaleChanged(func(language string) {
		setLanguage(language)
		a.languageChoice = mygo.App.ChosenLocale()
		a.setMacAppMenu()
		if a.tray != nil && runtime.GOOS == "linux" {
			a.tray.SetMenu(a.newTrayMenu())
		}
		if a.trayWindow != nil {
			a.trayWindow.Invalidate()
		}
		a.invalidateShelf()
		if a.edge != nil {
			a.edge.Invalidate()
		}
	})
	if err := a.syncTray(); err != nil {
		a.status = tr("当前桌面未显示托盘入口")
	}
	a.bindShortcut(a.state.Preferences.Shortcut)
	if runtime.GOOS == "windows" {
		mygo.Power.OnLockScreen(func() { a.sessionLocked = true; a.pauseShake(true) })
	}
	mygo.Power.OnUnlockScreen(func() {
		if runtime.GOOS == "windows" {
			a.sessionLocked = false
			a.pauseShake(a.shelfVisible())
		}
		a.requestEdgeRepair()
	})
	mygo.Power.OnResume(a.requestEdgeRepair)
	mygo.Screen.OnDisplaysChanged(a.requestEdgeRepair)
	a.placeEdge()
	// The shell can publish a temporary work area before the taskbar maps.
	a.requestEdgeRepair()
	canReopen := a.shortcut != "" || a.edgeReady() || a.canShake && a.state.Preferences.Shake
	if showShelfAtLaunch(a.state.Preferences, mygo.App.WasOpenedAtLogin(), a.tray != nil, canReopen) {
		a.show("")
	}
	cwd, _ := os.Getwd()
	a.handleArgs(args, cwd)
	a.started = true
	if !a.shelfVisible() {
		a.scheduleIdle()
	}
}

func (a *application) syncTray() error {
	if a.state.Preferences.HideTray {
		if a.trayWindow != nil {
			a.trayWindow.Destroy()
		}
		if a.tray != nil {
			a.tray.Destroy()
			a.tray = nil
		}
	} else if a.tray == nil {
		var menu *mygo.Menu
		if runtime.GOOS == "linux" {
			// StatusNotifier hosts draw their exported menu and send no secondary clicks.
			menu = a.newTrayMenu()
		}
		tray, err := mygo.NewTray(mygo.TrayOptions{Icon: iconPNG, ToolTip: appName, Menu: menu})
		if err != nil {
			return err
		}
		if runtime.GOOS != "linux" {
			tray.OnRightClick(a.showTrayMenu)
		}
		tray.OnClick(a.toggleShelf)
		a.tray = tray
	}
	if a.window != nil {
		a.window.SetSkipTaskbar(a.tray != nil)
	}
	return nil
}

func showShelfAtLaunch(p preferences, openedAtLogin, hasTray, canReopen bool) bool {
	if p.SilentStart {
		return !hasTray && !canReopen
	}
	return !openedAtLogin || p.Pinned || !hasTray
}

func (a *application) handleArgs(args []string, cwd string) {
	if len(args) == 2 && args[0] == "--paste-to" && runtime.GOOS == "windows" {
		if a.cancel != nil {
			a.note(tr("已有复制正在进行"))
			return
		}
		directory, err := canonicalDirectory(filepath.Clean(args[1]))
		if err != nil {
			a.note(tr("目标目录不可用：") + err.Error())
			return
		}
		paths, err := mygo.Clipboard.ReadFiles()
		if err != nil || len(paths) == 0 {
			a.note(tr("系统剪贴板中没有可粘贴的文件"))
			return
		}
		a.transferPaths, a.destination = paths, directory
		a.openDetail("transfer")
		a.checkTargets()
		a.show("")
		return
	}
	if paths := argumentPaths(args, cwd); len(paths) > 0 {
		a.add(paths)
		a.show("")
	}
}

func argumentPaths(args []string, cwd string) []string {
	collect := len(args) > 0 && args[0] == "--collect"
	if collect {
		args = args[1:]
	}
	var paths []string
	for _, path := range args {
		if path == "" || !collect && strings.HasPrefix(path, "-") {
			continue
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		paths = append(paths, path)
	}
	return paths
}

func (a *application) bindShortcut(next string) bool {
	next = strings.TrimSpace(next)
	if next == a.shortcut && a.shortcut != "" {
		a.shortcutIssue = ""
		return true
	}
	a.shortcutIssue, a.shortcutKeys = "", ""
	if next != "" {
		err := mygo.GlobalShortcut.RegisterWith(next, mygo.GlobalShortcutOptions{
			Description: tr("打开 dezirotransito 文件架"),
			OnKeys: func(keys string) {
				a.shortcutKeys = keys
				if keys == "" {
					a.shortcutIssue = tr("系统未绑定此快捷键")
				}
				a.invalidateShelf()
			},
		}, func() {
			if a.recording || a.recordingShelf != "" {
				a.recording = false
				a.recordingShelf = ""
				a.shortcutIssue = ""
				a.invalidateShelf()
				return
			}
			a.closeDetail()
			if a.primaryHeld() {
				a.show("shortcut")
			} else {
				a.show("")
			}
		})
		if err != nil {
			a.shortcutIssue = tr("快捷键不可用：") + err.Error()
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
	a.idleSecondsDraft = strconv.Itoa(a.state.Preferences.idleSeconds())
	a.openDetail("settings")
}

func (a *application) openDetail(view string) {
	if view != "settings" {
		a.storage.leave()
	}
	a.dismissShelfPopups()
	if a.shutdown != nil {
		a.createShelfWindow()
	}
	if a.window != nil {
		w, h := a.window.Size()
		if a.view == "" {
			a.shelfSize = mygo.Rectangle{Width: w, Height: h}
		}
		a.window.SetMinimumSize(detailMinWidth, 300)
		if a.view == "" {
			a.window.SetSize(396, max(480, min(h, 620)))
		}
	}
	a.copiesFromSettings = view == "copies" && a.view == "settings"
	a.view = view
	if view == "transfer" {
		a.transferTab = "transfer"
		a.historyOpen = -1
	}
	a.recording = false
	a.recordingShelf = ""
	a.invalidateShelf()
}

func (a *application) closeDetail() {
	a.storage.leave()
	a.dismissShelfPopups()
	a.restoreSettingsOpen = false
	a.discardCopy = ""
	a.copiesFromSettings = false
	a.updateState.prompt = false
	if d := a.updateState.download; d != nil {
		d.visible.Store(false)
	}
	if a.view == "transfer" {
		a.stopTargetTimeout()
		a.targetChecks = nil
		if a.cancel == nil {
			a.transferPaths = nil
		}
	}
	if a.view == "tags" || a.previewFromTags {
		a.tagPending = nil
		a.tagRemoval = nil
		a.tagReturnFocus = false
	}
	if a.view != "" && (a.view != "preview" || a.previewFromTags) && a.window != nil {
		a.window.SetMinimumSize(miniWidth, miniHeight)
		if a.shelfSize.Width > 0 {
			a.window.SetSize(a.shelfSize.Width, a.shelfSize.Height)
		}
	}
	a.view = ""
	a.clearPreview()
	a.recording = false
	a.invalidateShelf()
}

func (a *application) backFromDetail() {
	if a.view == "copies" && a.copiesFromSettings {
		a.discardCopy = ""
		a.openSettings()
		return
	}
	if a.view == "preview" && a.previewFromTags {
		a.clearPreview()
		a.view = "tags"
		a.tagReturnFocus = true
		a.invalidateShelf()
		return
	}
	a.closeDetail()
}

func (a *application) clearPreview() {
	if a.preview.request != nil {
		a.preview.request.cancel()
	}
	a.preview = filePreview{}
	a.previewHistory = nil
	a.previewFromTags = false
}

func (a *application) toggleShelf() {
	if a.shelfVisible() {
		a.hide()
		return
	}
	a.closeDetail()
	a.show("")
}

func (a *application) primaryHeld() bool {
	if a.pointerRead == nil {
		return false
	}
	_, held := a.pointerRead()
	return held
}

func (a *application) syncShake() {
	cfg := a.state.Preferences.ShakeGesture.normalized()
	a.shakeConfig.Store(&cfg)
	a.shakeOn.Store(a.state.Preferences.Shake)
	a.wakePointer()
}

func (a *application) pauseShake(paused bool) {
	if a.shakePaused.Swap(paused) != paused {
		a.wakePointer()
	}
}

func (a *application) wakePointer() {
	select {
	case a.pointerWake <- struct{}{}:
	default:
	}
}

func (a *application) watchPointer(read func() (image.Point, bool), release func()) {
	defer release()
	var detector shakeDetector
	var poll shakePoll
	var previous *shakeGesture
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		if !a.shakeOn.Load() || a.shakePaused.Load() {
			detector = shakeDetector{}
			poll = shakePoll{}
			select {
			case <-a.shutdown:
				return
			case <-a.pointerWake:
				continue
			}
		}
		p, held := read()
		cfg := a.shakeConfig.Load()
		if cfg != previous {
			detector = shakeDetector{}
			poll = shakePoll{}
			previous = cfg
		}
		now := time.Now()
		windowMS := 0
		if runtime.GOOS == "windows" && cfg != nil {
			windowMS = cfg.WindowMS
		}
		delay := poll.delay(now, held, windowMS, sessionInputStamp)
		if cfg != nil && detector.sample(p, held, now, *cfg) {
			mygo.RunOnMain(func() {
				if !a.shelfVisible() && a.state.Preferences.Shake && a.shakeAppAllowed() {
					a.show("shake")
				}
			})
		}
		timer.Reset(delay)
		select {
		case <-a.shutdown:
			return
		case <-a.pointerWake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (a *application) show(why string) {
	if !a.edgeReady() {
		a.requestEdgeRepair()
	}
	a.stopIdle()
	a.hiddenSince = time.Time{}
	a.syncShelfExpiry(time.Now())
	a.createShelfWindow()
	if a.tray == nil {
		a.window.SetSkipTaskbar(false)
	}
	visible := a.shelfVisible()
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
	a.pauseShake(true)
	a.scheduleUpdates()
	a.invalidateShelf()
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
	if a.shutdown == nil || a.closingApp {
		return
	}
	if !a.canEdge || a.state.Preferences.Edge == "off" {
		a.cancelEdgeRepair()
		wasRing := a.edgeKind == "orb"
		a.edgeKind = ""
		a.orbPointed, a.orbExpanded, a.edgeHover = false, false, false
		a.orbSawPointer = false
		a.orbGeneration++
		a.edge = nil
		for kind, window := range a.edgeWindows {
			delete(a.edgeWindows, kind)
			window.Destroy()
		}
		if wasRing {
			a.ringClosed()
		}
		return
	}
	if !a.placeEdgeIn(mygo.Screen.PrimaryDisplay().WorkArea) {
		a.requestEdgeRepair()
	}
}

func (a *application) placeEdgeIn(work mygo.Rectangle) bool {
	if work.Width < orbSize || work.Height < orbSize {
		return false
	}
	p := a.state.Preferences
	b, ring := edgePlacement(work, p, a.orbExpanded)
	kind := "edge"
	fixed := runtime.GOOS != "windows"
	if fixed {
		// A mapped GTK window can retain its natural size after shrinking.
		kind = "vertical"
		if b.Width > b.Height {
			kind = "horizontal"
		}
		if !ring && a.orbExpanded {
			kind = "orb-small"
		}
	}
	if ring {
		kind = "orb"
	}
	if a.edgeWindows == nil {
		a.edgeWindows = make(map[string]edgeWindow)
	}
	previous := a.edge
	if ring && a.edgeKind != "orb" && !a.shelfVisible() {
		// Rebuilding a renderer is foreground work, even without a shelf.
		a.stopIdle()
	}
	a.edgeKind = kind
	next := a.edgeWindows[kind]
	if next != nil && (next.IsDestroyed() || next.IsMinimized()) {
		delete(a.edgeWindows, kind)
		if previous == next {
			a.edge, previous = nil, nil
		}
		next.Destroy()
		next = nil
	}
	if next == nil {
		title := appName + tr(" · 边缘入口")
		if kind == "orb" {
			title = appName + tr(" · 悬浮球")
		}
		opts := mygo.WindowOptions{
			Title: title, Width: b.Width, Height: b.Height, X: b.X, Y: b.Y, Hidden: true,
			Frameless: true, DisableResize: true, DisableMaximize: true, DisableMinimize: true, AlwaysOnTop: true, SkipTaskbar: true,
			Transparent: !a.lowMemoryRenderer, BackgroundColor: a.windowBackground(), Panel: runtime.GOOS == "darwin",
			Content: ui.View(func() { a.drawEdge(kind) }),
		}
		if fixed {
			opts.MinWidth, opts.MinHeight = b.Width, b.Height
			opts.MaxWidth, opts.MaxHeight = b.Width, b.Height
		}
		if kind == "orb" {
			opts.DisableShadow = true
			orb := mygo.NewWindow(opts)
			a.installOrbDropTarget(orb)
			next = orb
		} else {
			next = createEdgeWindow(a, opts)
		}
		if w, ok := next.(*mygo.Window); ok {
			lost := func() {
				if a.edge == w {
					a.requestEdgeRepair()
				}
			}
			w.OnHide(lost)
			w.OnClosed(lost)
			w.OnMinimize(lost)
		}
		a.edgeWindows[kind] = next
	}
	a.edge = next
	next.SetBounds(b)
	fitted := fitNativeEdge(next, b, p.Edge, p.EdgeOffset)
	if !next.IsVisible() {
		next.ShowInactive()
		fitted = fitNativeEdge(next, b, p.Edge, p.EdgeOffset)
	}
	if previous != nil && previous != next {
		previous.Hide()
		if previous == a.edgeWindows["orb"] {
			delete(a.edgeWindows, "orb")
			previous.Destroy()
			a.ringClosed()
		}
	}
	next.Invalidate()
	notifyModel(a.edgeRevision)
	return fitted && a.edgeReady()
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
			if a.edgeGeneration == generation && a.passive != "" && !a.edgeHover && !a.shelfHover && !a.state.Preferences.Pinned && !a.dragging && !a.dialogOpen && a.shelfMenuWindow == nil && a.view == "" {
				a.hide()
			}
		})
	})
}

func (a *application) armBlur() {
	if a.blurTimer != nil {
		a.blurTimer.Stop()
	}
	w := a.window
	if w == nil || a.state.Preferences.Pinned || a.shelfMenuWindow != nil {
		return
	}
	a.blurTimer = time.AfterFunc(160*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if a.window == w && a.shelfVisible() && !w.IsFocused() && !a.state.Preferences.Pinned && a.shelfMenuWindow == nil &&
				a.view == "" && a.passive == "" && !a.dragging && !a.dialogOpen {
				a.hide()
			}
		})
	})
}

func (a *application) togglePin() {
	p := &a.state.Preferences
	p.Pinned = !p.Pinned
	a.save()
	if !p.Pinned {
		if a.passive != "" {
			a.armPassive()
		} else {
			a.armBlur()
		}
	}
}

func (a *application) hide() {
	if a.window != nil && a.tray == nil && a.shortcut == "" && !a.edgeReady() &&
		!(a.canShake && a.state.Preferences.Shake) && runtime.GOOS != "darwin" {
		a.note(tr("请先启用快捷键或边缘入口"))
		return
	}
	a.closeDetail()
	a.passive = ""
	a.shelfHover = false
	if a.window != nil {
		a.window.Hide()
		a.edgeGeneration++
		if a.edgeTimer != nil {
			a.edgeTimer.Stop()
			a.edgeTimer = nil
		}
		if a.blurTimer != nil {
			a.blurTimer.Stop()
			a.blurTimer = nil
		}
		a.pauseShake(a.sessionLocked)
		a.scheduleUpdates()
		a.stopFileProbes()
		a.scheduleIdle()
	}
}

func (a *application) save() {
	a.state.syncRecords(a.keeping, a.undo...)
	if a.writer != nil {
		a.writer.save(a.state)
	}
	a.invalidateShelf()
}

func (a *application) note(text string) {
	now := time.Now()
	a.status = text
	a.statusUntil = time.Time{}
	if text != "" {
		a.statusUntil = now.Add(4 * time.Second)
		if len(a.undo) > 0 && now.Before(a.undoUntil) {
			a.statusUntil = a.undoUntil
		}
	}
	a.syncShelfExpiry(now)
	a.invalidateShelf()
}

// Status and undo usually expire together. While hidden only wake to free
// removed entries, which can hold an entire batch of file paths.
func (a *application) syncShelfExpiry(now time.Time) {
	a.statusGeneration++
	if a.statusTimer != nil {
		a.statusTimer.Stop()
		a.statusTimer = nil
	}
	if !a.statusUntil.IsZero() && !now.Before(a.statusUntil) {
		a.status, a.statusUntil = "", time.Time{}
	}
	if len(a.undo) > 0 && !now.Before(a.undoUntil) {
		a.undo = nil
		a.state.syncRecords(a.keeping)
	}
	next := a.statusUntil
	if len(a.undo) > 0 && (next.IsZero() || a.undoUntil.Before(next)) {
		next = a.undoUntil
	}
	if !a.hiddenSince.IsZero() {
		if len(a.undo) == 0 {
			return
		}
		next = a.undoUntil
	}
	if next.IsZero() || a.shutdown == nil {
		return
	}
	generation := a.statusGeneration
	a.statusTimer = time.AfterFunc(time.Until(next), func() {
		mygo.RunOnMain(func() {
			if a.statusGeneration == generation && !a.closingApp {
				a.syncShelfExpiry(time.Now())
				a.invalidateShelf()
			}
		})
	})
}

func (a *application) receiveFiles(paths []string) {
	a.add(paths)
	if a.passive != "" {
		a.armPassive()
	}
}

func (a *application) add(paths []string) {
	keep := a.state.Preferences.KeepOnAdd
	if keep {
		paths = a.pathsWithSavedCopies(paths)
	}
	count, matched := a.state.add(paths)
	if len(matched) == 0 {
		a.note(tr("没有可暂存的本地文件"))
		return
	}
	a.shelfSelection().Clear()
	for key := range matched {
		a.shelfSelection().Add(key)
	}
	a.row = slices.IndexFunc(a.state.Entries, func(entry shelfEntry) bool { return matched[pathKey(entry.Path)] })
	a.anchor = a.row
	row := a.row
	a.pendingEntryScroll = &row
	a.closeDetail()
	if count > 0 {
		a.save()
	}
	if count == len(matched) {
		a.note(fmt.Sprintf(tr("已加入 %d 项"), count))
	} else {
		a.note(fmt.Sprintf(tr("已加入 %d 项 · 已选中 %d 项重复文件"), count, len(matched)-count))
	}
	if keep && count > 0 {
		// Only the entries appended by this action are eligible. Background
		// clipboard collection has a separate path and stays reference-only.
		var added []string
		for _, e := range a.state.Entries[len(a.state.Entries)-count:] {
			if a.state.Records[e.Record].Version == "" {
				added = append(added, e.Path)
			}
		}
		if len(added) > 0 {
			a.keepCopies(added, false)
		}
	}
}

func (a *application) remove(paths map[string]bool) {
	removed := a.state.remove(paths)
	if len(removed) == 0 {
		return
	}
	for _, entry := range removed {
		key := pathKey(entry.Entry.Path)
		a.shelfSelection().Delete(key)
		a.forgetMetadata(key)
	}
	a.row, a.anchor = -1, -1
	a.undo, a.undoUntil = removed, time.Now().Add(20*time.Second)
	a.save()
	a.note(fmt.Sprintf(tr("已移除 %d 项"), len(removed)))
}

func (a *application) restore() {
	if len(a.undo) == 0 || !time.Now().Before(a.undoUntil) {
		return
	}
	a.state.undo(a.undo)
	a.undo = nil
	a.save()
	a.note(tr("已撤销移除"))
}

func (a *application) selectedKeys() map[string]bool {
	result := make(map[string]bool, a.shelfSelection().Len())
	for _, key := range a.shelfSelection().Keys() {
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
	a.dragFiles(e, paths, true)
}

func (a *application) dragFiles(e ui.Element, paths func() []string, fromShelf bool) {
	var dragged []string
	e.DragDataFrom(func() transfer.Data {
		dragged = a.resolvePaths(paths())
		if len(dragged) == 0 {
			return transfer.Data{}
		}
		data, err := fileDragData(dragged...)
		if err != nil {
			a.note(err.Error())
		} else {
			a.dragging = true
		}
		return data
	}, transfer.DragOptions{
		Operations: transfer.Copy,
		Done:       func(result transfer.Result) { a.finishFileDrag(dragged, fromShelf, result) },
	})
}

func (a *application) startOrbDrag(paths []string, fromShelf bool) {
	paths = a.resolvePaths(paths)
	window, ok := a.edge.(*mygo.Window)
	if !ok || len(paths) == 0 || a.dragging {
		return
	}
	data, err := fileDragData(paths...)
	if err == nil {
		a.dragging = true
		err = window.StartDataDrag(data, transfer.DragOptions{
			Operations: transfer.Copy,
			Done:       func(result transfer.Result) { a.finishFileDrag(paths, fromShelf, result) },
		})
	}
	if err != nil {
		a.finishFileDrag(paths, fromShelf, transfer.Result{Err: err})
	}
}

func (a *application) finishFileDrag(paths []string, fromShelf bool, result transfer.Result) {
	a.dragging = false
	a.finishBackgroundWork()
	a.invalidateShelf()
	if a.edge != nil {
		a.edge.Invalidate()
	}
	notifyModel(a.edgeRevision)
	if result.Err != nil {
		a.note(tr("拖放失败：") + result.Err.Error())
	}
	if result.Canceled || result.Err != nil || result.Operation != transfer.Copy {
		a.armBlur()
		return
	}
	if fromShelf && a.state.Preferences.RemoveAfterDrag {
		keys := make(map[string]bool, len(paths))
		for _, path := range paths {
			if a.state.Records[a.state.byPath[pathKey(path)]].Version != "" {
				continue
			}
			keys[pathKey(path)] = true
		}
		a.remove(keys)
	} else {
		a.note(fmt.Sprintf(tr("已拖出 %d 项"), len(paths)))
	}
	if a.state.Preferences.HideAfterDrag && !a.state.Preferences.Pinned {
		a.hide()
	}
}

func (a *application) clipboardPaste() {
	paths, err := mygo.Clipboard.ReadFiles()
	if err != nil || len(paths) == 0 {
		a.note(tr("系统剪贴板中没有文件"))
		return
	}
	a.add(paths)
}

func (a *application) clipboardCopy(keys map[string]bool, pathsOnly bool) {
	a.copyPaths(a.paths(keys, !pathsOnly), pathsOnly)
}

func (a *application) copyPaths(paths []string, pathsOnly bool) {
	if len(paths) == 0 {
		a.note(tr("请选择可复制的项目"))
		return
	}
	paths = a.resolvePaths(paths)
	if len(paths) == 0 {
		return
	}
	var err error
	if pathsOnly {
		err = mygo.Clipboard.Write(transfer.TextData(strings.Join(paths, "\n")))
	} else {
		err = mygo.Clipboard.WriteFiles(paths...)
	}
	if err != nil {
		a.note(tr("无法写入剪贴板：") + err.Error())
		return
	}
	a.note(fmt.Sprintf(tr("已复制 %d 项到剪贴板"), len(paths)))
}

func (a *application) addFromDialog(directory bool) {
	options := mygo.OpenDialogOptions{Parent: a.window, Title: tr("加入文件"), Multiple: true}
	if directory {
		options.Title, options.Directory = tr("加入文件夹"), true
	}
	paths, err := a.openFileDialog(options)
	if err != nil {
		a.note(err.Error())
	} else if len(paths) > 0 {
		a.add(paths)
	}
}

func (a *application) chooseDirectory() {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{
		Parent: a.window, Title: tr("选择复制目标"), Directory: true, CreateDirectories: true,
	})
	if err != nil {
		a.note(err.Error())
	} else if len(paths) > 0 {
		a.setDestination(paths)
	}
}

func (a *application) setDestination(paths []string) {
	if len(paths) != 1 {
		a.note(tr("请选择一个目录作为目标"))
		return
	}
	directory, err := canonicalDirectory(paths[0])
	if err != nil {
		a.note(tr("目标目录不可用：") + err.Error())
		return
	}
	a.destination = directory
	if a.targetChecks == nil {
		a.targetChecks = make(map[string]targetStatus)
	}
	a.targetChecks[pathKey(directory)] = targetReady
	a.note("")
}

func (a *application) prepareTransfer(paths []string) {
	if len(paths) > 0 {
		paths = a.resolvePaths(paths)
		if len(paths) == 0 {
			return
		}
	}
	a.openDetail("transfer")
	if a.cancel == nil {
		a.transferPaths = paths
		if len(paths) == 0 && len(a.state.History) > 0 {
			a.transferTab = "history"
		} else if a.hasTargets() && len(paths) > 0 {
			a.transferTab = "quick"
		}
		a.checkTargets()
	}
	a.invalidateShelf()
}

func (a *application) startTransfer(retry bool, move bool) {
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
		if p.Engine == "parallel" {
			job.WindowMode = p.WindowMode
			job.IndependentIO = !p.KernelChunks
			job.AdaptiveIOCP = job.IndependentIO && p.AdaptiveIOCP
		}
		job.Move = move
		job.StartedAt = time.Now().UnixNano()
	}
	if a.managedPath(job.Destination) {
		a.note(tr("请选择副本目录以外的位置"))
		return
	}
	for i, item := range job.Items {
		if item.finished() {
			continue
		}
		p := a.resolvePath(item.Source)
		if p == "" {
			return
		}
		if job.Move && a.moveProtected(p) {
			a.note(tr("已保留的副本只能复制"))
			return
		}
		job.Items[i].Source = p
	}
	a.state.rememberTarget(job.Destination)
	a.transferTab = "transfer"
	a.historyOpen = -1
	ctx, cancel := context.WithCancel(context.Background())
	meter := &copyMeter{}
	ctx = context.WithValue(ctx, progressKey{}, meter)
	a.meter = meter
	a.cancel = cancel
	a.stopTargetTimeout()
	job.Active = true
	a.state.Transfer = job.snapshot()
	a.save()
	a.note("")
	go func() {
		defer cancel()
		job.run(ctx, func(snapshot *transferJob) {
			mygo.RunOnMain(func() {
				a.applyMovedPaths(a.state.Transfer, snapshot)
				a.state.Transfer = snapshot
				if !snapshot.Active {
					a.state.recordTransfer(snapshot)
				}
				a.save()
				a.invalidateShelf()
			})
		})
		mygo.RunOnMain(func() {
			a.cancel = nil
			a.meter = nil
			a.transferPaths = nil
			if a.view == "transfer" {
				a.checkTargets()
			}
			a.finishBackgroundWork()
			done, skipped, remaining := a.state.Transfer.counts()
			a.note(fmt.Sprintf(tr("传输完成 %d · 跳过 %d · 待处理 %d"), done, skipped, remaining))
			if a.pending && a.archiveCancel == nil && a.copyCancel == nil {
				mygo.App.Quit()
			}
		})
	}()
}
