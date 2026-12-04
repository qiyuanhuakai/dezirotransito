package main

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type updateState struct {
	available       *mygo.Update
	status          string
	busy, installed bool
	cancel          context.CancelFunc
	download        *updateDownload
}

type updateDownload struct {
	downloaded, total atomic.Int64
}

func (a *application) startUpdates() {
	mygo.Updater.SetPrereleases(true) // Published builds use GitHub's prerelease channel.
	go func() {
		timer := time.NewTimer(15 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-a.shutdown:
				return
			case <-timer.C:
				mygo.RunOnMain(func() {
					if a.state.Preferences.AutoCheck {
						a.checkUpdate(false)
					}
				})
				timer.Reset(12 * time.Hour)
			}
		}
	}()
}

// Automatic installation stages the new build without interrupting transfers.
func (a *application) checkUpdate(manual bool) {
	u := &a.updateState
	if u.busy || u.installed {
		return
	}
	if !mygo.Updater.Enabled() {
		if manual {
			u.status = "此安装方式由安装包管理，可从发布页获取新版。"
			a.invalidateShelf()
		}
		return
	}
	u.busy, u.status = true, "正在检查更新…"
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	u.cancel = cancel
	go func() {
		defer cancel()
		next, err := mygo.Updater.Check(ctx)
		mygo.RunOnMain(func() {
			u.busy, u.cancel = false, nil
			if err != nil {
				u.status = "检查失败：" + err.Error()
			} else if next == nil {
				u.available = nil
				u.status = "已是最新版本"
			} else {
				u.available, u.status = next, "可更新至 v"+next.Version
				if a.state.Preferences.AutoCheck && a.state.Preferences.AutoInstall {
					a.installUpdate()
				}
			}
			a.invalidateShelf()
		})
	}()
}

func (a *application) installUpdate() {
	u := &a.updateState
	if u.available == nil || u.busy || u.installed {
		return
	}
	next := u.available
	u.busy, u.status = true, "正在下载并验证 v"+next.Version+"…"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	u.cancel = cancel
	progress := &updateDownload{}
	u.download = progress
	go func() {
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				mygo.RunOnMain(func() {
					if a.shelfVisible() && a.updateState.download == progress {
						a.invalidateShelf()
					}
				})
			}
		}
	}()
	go func() {
		defer cancel()
		err := next.Install(ctx, func(downloaded, total int64) {
			progress.total.Store(total)
			progress.downloaded.Store(downloaded)
		})
		mygo.RunOnMain(func() {
			u.busy, u.cancel, u.download = false, nil, nil
			if err != nil {
				u.status = "安装失败：" + err.Error()
			} else {
				u.installed = true
				u.status = "v" + next.Version + " 已就绪，下次启动生效"
			}
			a.invalidateShelf()
		})
	}()
}

var checkUpdateIcon = fileGlyph("M20 10 A8 8 0 1 0 18 18 M20 4 V10 H14")
var downloadUpdateIcon = fileGlyph("M12 3 V16 M8 12 L12 16 L16 12 M4 17 V21 H20 V17")
var restartIcon = fileGlyph("M12 3 V11 M6 6 A8 8 0 1 0 18 6")
var feedbackIcon = fileGlyph("M4 4 H20 V16 H10 L5 20 V16 H4 Z M8 9 H16 M8 12 H13")

func (a *application) drawSystemSettings(c *ui.Context, kit uikit.Kit) {
	p, u := &a.state.Preferences, &a.updateState
	settingsCard(c, kit, "后台内存", nil, func() {
		if kit.SettingsToggleField(c, &p.ReleaseRenderer, "空闲后销毁文件架渲染器", "", "托盘、贴边接收和自动收纳继续工作，唤出时重建窗口。", false) {
			a.save()
		}
		if p.ReleaseRenderer {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				field, finished := kit.SettingsNumberField(c, &a.idleSecondsDraft, "空闲等待时间（秒）", false)
				field.Grow(1).MinWidth(0)
				ui.Text(c, "秒").TextColor(c.Theme().TextMuted)
				if field.Changed() || finished {
					a.saveIdleSeconds(finished)
				}
			})
		}
		if runtime.GOOS == "windows" {
			if kit.SettingsToggleField(c, &p.TrimWindowsWorkingSet, "隐藏后裁切工作集", "", "减少驻留物理内存。再次访问被裁切的页时会产生缺页。", false) {
				a.save()
			}
			if kit.SettingsToggleField(c, &p.WindowsSoftwareRenderer, "使用软件渲染", "", "减少 GPU 渲染相关内存。重新启动应用后生效。", false) {
				a.save()
			}
		}
	})
	settingsCard(c, kit, "应用更新", nil, func() {
		if kit.SettingsToggleField(c, &p.AutoCheck, "自动检查更新", "", "启动后和每 12 小时检查一次。", false) {
			a.save()
			if p.AutoCheck {
				a.checkUpdate(false)
			}
		}
		if kit.SettingsToggleField(c, &p.AutoInstall, "自动安装更新", "", "签名验证通过后安装，下次启动使用新版。", !p.AutoCheck) {
			a.save()
			if p.AutoInstall {
				a.installUpdate()
			}
		}
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			glyphButton(c, checkUpdateIcon, "检查更新", false, u.busy || u.installed).Size(32, 32).OnClick(func() { a.checkUpdate(true) })
			if u.installed {
				glyphButton(c, restartIcon, "立即重启", true, a.cancel != nil || a.archiveCancel != nil || a.dragging).Size(32, 32).OnClick(a.restartAfterUpdate)
			} else if u.available != nil {
				glyphButton(c, downloadUpdateIcon, "安装更新", true, u.busy).Size(32, 32).OnClick(a.installUpdate)
			}
			kit.IconButton(c, "open", "发布页", false, false).OnClick(func() { mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/releases") })
		})
		if d := u.download; d != nil {
			total, received := d.total.Load(), d.downloaded.Load()
			fraction := float64(-1)
			if total > 0 {
				fraction = min(1, float64(received)/float64(total))
			}
			ui.Progress(c, fraction).FillWidth()
			if total > 0 {
				ui.Text(c, fmt.Sprintf("%.1f / %.1f MiB", float64(received)/(1<<20), float64(total)/(1<<20))).FontSize(11).TextColor(c.Theme().TextMuted)
			}
		}
		if u.status != "" {
			ui.Text(c, u.status).FillWidth().Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		}
	})
	settingsCard(c, kit, "支持与设置", nil, func() {
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			glyphButton(c, feedbackIcon, "问题反馈", false, false).Size(32, 32).OnClick(func() {
				mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/issues/new")
			})
			glyphButton(c, undoIcon, "恢复初始设置", false, false).Size(32, 32).OnClick(a.confirmRestoreSettings)
		})
	})
}

func (a *application) saveIdleSeconds(finished bool) {
	p := &a.state.Preferences
	seconds, err := strconv.ParseInt(a.idleSecondsDraft, 10, 32)
	if err != nil || seconds < 1 {
		if finished {
			a.idleSecondsDraft = strconv.Itoa(p.idleSeconds())
			a.note("请输入大于零的整数秒数")
		}
		return
	}
	if int(seconds) != p.IdleSeconds {
		p.IdleSeconds = int(seconds)
		a.save()
	}
	if finished {
		a.idleSecondsDraft = strconv.Itoa(p.IdleSeconds)
	}
}

func (a *application) restartAfterUpdate() {
	if !a.updateState.installed || a.cancel != nil || a.archiveCancel != nil || a.dragging || a.dialogOpen {
		return
	}
	mygo.App.Relaunch("--updated")
}
