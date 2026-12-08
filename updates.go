package main

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

type updateState struct {
	timer           *time.Timer
	due             time.Time
	automatic       bool
	available       *mygo.Update
	status          string
	busy, installed bool
	cancel          context.CancelFunc
	download        *updateDownload
}

type updateDownload struct {
	downloaded, total atomic.Int64
}

const (
	updateStable  = "stable"
	updatePreview = "preview"
)

func (p preferences) updateChannel(currentVersion string) string {
	switch p.UpdateChannel {
	case updateStable, updatePreview:
		return p.UpdateChannel
	}
	releaseVersion, _, _ := strings.Cut(currentVersion, "+")
	if strings.Contains(releaseVersion, "-") {
		return updatePreview
	}
	return updateStable
}

func (a *application) updateChannelChanged() {
	u := &a.updateState
	if u.installed || u.download != nil {
		return
	}
	u.available, u.status = nil, ""
	u.due = time.Now()
	a.scheduleUpdates()
}

func (a *application) startUpdates() {
	a.updateState.due = time.Now().Add(15 * time.Second)
	a.scheduleUpdates()
}

// Defer ordinary checks while hidden. Only unattended installation needs
// to wake a tray-only process. Keep the deadline across hide/show cycles.
func (a *application) scheduleUpdates() {
	u, p := &a.updateState, a.state.Preferences
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	if !p.AutoCheck && u.automatic && u.cancel != nil {
		u.cancel()
	}
	if !p.AutoCheck || u.installed || a.shutdown == nil || (!p.AutoInstall && !a.shelfVisible()) || !mygo.Updater.Enabled() {
		return
	}
	due := u.due
	u.timer = time.AfterFunc(max(time.Until(due), time.Second), func() {
		mygo.RunOnMain(func() {
			if u.timer == nil || u.due != due || a.closingApp {
				return
			}
			u.timer = nil
			if !a.state.Preferences.AutoInstall && !a.shelfVisible() {
				return
			}
			a.checkUpdate(false)
		})
	})
}

// Automatic installation stages the new build without interrupting transfers.
func (a *application) checkUpdate(manual bool) {
	u := &a.updateState
	if u.busy || u.installed {
		return
	}
	if !mygo.Updater.Enabled() {
		if manual {
			u.status = tr("此安装方式由安装包管理，可从发布页获取新版。")
			a.invalidateShelf()
		}
		return
	}
	a.beginBackgroundWork()
	u.busy, u.status, u.automatic = true, tr("正在检查更新…"), !manual
	u.due = time.Now().Add(12 * time.Hour)
	a.scheduleUpdates()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	u.cancel = cancel
	channel := a.state.Preferences.updateChannel(version)
	mygo.Updater.SetPrereleases(channel == updatePreview)
	go func() {
		defer cancel()
		next, err := mygo.Updater.Check(ctx)
		mygo.RunOnMain(func() {
			u.busy, u.cancel, u.automatic = false, nil, false
			defer a.finishBackgroundWork()
			if channel != a.state.Preferences.updateChannel(version) {
				// Settings can be reset while a check is in flight.
				a.updateChannelChanged()
			} else if !manual && !a.state.Preferences.AutoCheck {
				u.status = ""
			} else if err != nil {
				u.status = tr("检查失败：") + err.Error()
			} else if next == nil {
				u.available = nil
				u.status = tr("已是最新版本")
			} else {
				u.available, u.status = next, tr("可更新至 v")+next.Version
				if a.state.Preferences.AutoCheck && a.state.Preferences.AutoInstall {
					a.installUpdate()
				}
			}
			if a.shelfVisible() {
				a.invalidateShelf()
			}
		})
	}()
}

func (a *application) installUpdate() {
	u := &a.updateState
	if u.available == nil || u.busy || u.installed {
		return
	}
	next := u.available
	a.beginBackgroundWork()
	u.busy, u.status = true, tr("正在下载并验证 v")+next.Version+"…"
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
			defer a.finishBackgroundWork()
			if err != nil {
				u.status = tr("安装失败：") + err.Error()
			} else {
				u.installed = true
				a.scheduleUpdates()
				u.status = "v" + next.Version + tr(" 已就绪，下次启动生效")
			}
			a.invalidateShelf()
		})
	}()
}

func (a *application) drawSystemSettings(kit uikit.Kit) {
	p, u := &a.state.Preferences, &a.updateState
	settingsCard(kit, tr("后台内存"), nil, func() {
		// Preserve each switch's animation state as the idle delay field appears.
		settingToggle(kit, &p.ReleaseRenderer, tr("空闲后销毁文件架渲染器"), "", tr("托盘、贴边接收和自动收纳继续工作，唤出时重建窗口。"), false, func() {
			a.save()
		})
		if p.ReleaseRenderer {
			ui.Row().Key("idle-seconds").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				draft := ui.NewSignal(a.idleSecondsDraft)
				field := kit.SettingsNumberField(ui.Current(), draft, tr("空闲等待时间（秒）"), nil, func(next string) {
					a.idleSecondsDraft = next
					a.saveIdleSeconds(true)
					draft.Set(a.idleSecondsDraft)
				})
				field.Style(s.Width(104))
				ui.Text(tr("秒")).Style(s.TextColor(s.Palette.TextMuted))
				whenChanged(draft, func(next string) {
					a.idleSecondsDraft = next
					a.saveIdleSeconds(false)
				})
			})
		}
		if runtime.GOOS == "windows" {
			settingToggle(kit, &p.TrimWindowsWorkingSet, tr("隐藏后裁切工作集"), "", tr("空闲清理完成后裁切一次。再次访问被裁切的页时会产生缺页。"), false, func() {
				a.save()
			})
			settingToggle(kit, &p.WindowsSoftwareRenderer, tr("使用软件渲染"), "", tr("减少 GPU 渲染相关内存。重新启动应用后生效。"), false, func() {
				a.save()
			})
		}
	})
	settingsCard(kit, tr("应用更新"), nil, func() {
		settingsGroup(func() {
			kit.SettingsLabel(ui.Current(), tr("更新渠道"))
			channel := p.updateChannel(version)
			settingsChoices(kit, tr("更新渠道"), channel, []uikit.SelectOption{
				{Value: updateStable, Label: tr("仅正式版")},
				{Value: updatePreview, Label: tr("含预发布版")},
			}, true, u.busy || u.installed, func(value string) {
				if value != channel {
					p.UpdateChannel = value
					a.save()
					a.updateChannelChanged()
				}
			})
		})
		settingToggle(kit, &p.AutoCheck, tr("自动检查更新"), "", tr("每 12 小时检查一次。隐藏时延至下次唤出，自动安装除外。"), false, func() {
			a.save()
			a.scheduleUpdates()
			if p.AutoCheck {
				a.checkUpdate(false)
			}
		})
		settingToggle(kit, &p.AutoInstall, tr("自动安装更新"), "", tr("签名验证通过后安装，下次启动使用新版。"), !p.AutoCheck, func() {
			a.save()
			a.scheduleUpdates()
			if p.AutoInstall {
				a.installUpdate()
			}
		})
		kit.UpdateActions(ui.Current(), func() {
			kit.UpdateAction(ui.Current(), uikit.UpdateCheck, tr("检查更新"), u.busy || u.installed).OnClick(func() { a.checkUpdate(true) })
			if u.installed {
				kit.Button(ui.Current(), uikit.ButtonOptions{Label: tr("立即重启"), Primary: true, Disabled: a.cancel != nil || a.archiveCancel != nil || a.dragging}).
					OnClick(a.restartAfterUpdate)
			} else if u.available != nil {
				kit.UpdateAction(ui.Current(), uikit.UpdateInstall, tr("安装更新"), u.busy).OnClick(a.installUpdate)
			}
			kit.UpdateAction(ui.Current(), uikit.UpdateReleases, tr("发布页"), false).OnClick(func() {
				mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/releases")
			})
		})
		if d := u.download; d != nil {
			total, received := d.total.Load(), d.downloaded.Load()
			fraction := float64(-1)
			amount := ""
			if total > 0 {
				fraction = min(1, float64(received)/float64(total))
				amount = fmt.Sprintf("%.1f / %.1f MiB", float64(received)/(1<<20), float64(total)/(1<<20))
			}
			kit.UpdateProgress(ui.Current(), uikit.UpdateProgressOptions{Status: u.status, Amount: amount, Label: tr("安装更新"), Fraction: fraction})
		} else if u.status != "" {
			ui.Text(u.status).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (a *application) saveIdleSeconds(finished bool) {
	p := &a.state.Preferences
	seconds, err := strconv.ParseInt(a.idleSecondsDraft, 10, 32)
	if err != nil || seconds < 1 {
		if finished {
			a.idleSecondsDraft = strconv.Itoa(p.idleSeconds())
			a.note(tr("请输入大于零的整数秒数"))
		}
		return
	}
	if int(seconds) != p.IdleSeconds {
		p.IdleSeconds = int(seconds)
		if a.writer != nil {
			a.writer.save(a.state)
		}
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
