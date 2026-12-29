package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type updateState struct {
	timer           *time.Timer
	due             time.Time
	automatic       bool
	prompt          bool
	disabled        bool
	available       *mygo.Update
	packageInstall  packageInstallFunc
	status          string
	busy, installed bool
	cancel          context.CancelFunc
	download        *updateDownload
}

// Managed Linux installations require a native package transaction. Other
// installations keep MyGo's normal update and rollback implementation.
type packageInstallFunc func(context.Context, *http.Client, func(int64, int64), func()) error

type updateDownload struct {
	downloaded, total atomic.Int64
	visible           atomic.Bool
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
	u.available, u.packageInstall, u.status, u.prompt = nil, nil, "", false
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
	if !p.AutoCheck || (!p.AutoInstall && !a.shelfVisible()) {
		// An ordinary feed request may still be waiting on DNS or HTTPS
		// when the shelf closes. Leave explicit checks and installs alone.
		if u.automatic && u.cancel != nil {
			u.cancel()
			u.cancel = nil
			u.due = time.Now().Add(15 * time.Second)
		}
		return
	}
	if u.installed || u.disabled || a.shutdown == nil {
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

// Keep the system proxy and MyGo's redirect and signature checks, but don't
// leave the updater's connection pool running between checks twelve hours apart.
func updateClient() *http.Client {
	client := &http.Client{Transport: releaseTransport{netproxy.Transport().Clone()}}
	updater.SetHTTPClient(client)
	return client
}

func (a *application) checkUpdate(manual bool) {
	u := &a.updateState
	if u.busy || u.installed {
		return
	}
	u.prompt = manual
	u.available = nil
	u.packageInstall = nil
	a.beginBackgroundWork()
	u.busy, u.status, u.automatic = true, tr("正在检查更新…"), !manual
	if manual {
		a.invalidateShelf()
	}
	u.due = time.Now().Add(12 * time.Hour)
	a.scheduleUpdates()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	u.cancel = cancel
	channel := a.state.Preferences.updateChannel(version)
	mygo.Updater.SetPrereleases(channel == updatePreview)
	go func() {
		defer cancel()
		client := updateClient()
		// Check includes Enabled's installation-directory write probe. Keep
		// it off the UI thread and out of the show/hide scheduling path.
		next, install, err := checkAppUpdate(ctx, client, channel)
		client.CloseIdleConnections()
		mygo.RunOnMain(func() {
			postponed := u.automatic && u.cancel == nil
			u.busy, u.cancel, u.automatic = false, nil, false
			u.disabled = errors.Is(err, mygo.ErrUpdatesDisabled)
			if u.disabled || u.timer == nil {
				a.scheduleUpdates()
			}
			defer a.finishBackgroundWork()
			if channel != a.state.Preferences.updateChannel(version) {
				// Settings can be reset while a check is in flight.
				a.updateChannelChanged()
			} else if postponed || !manual && !a.state.Preferences.AutoCheck {
				u.status = ""
			} else if u.disabled {
				u.status = tr("此安装方式由安装包管理，可从发布页获取新版。")
			} else if err != nil {
				u.status = tr("检查失败：") + err.Error()
				if strings.Contains(err.Error(), "403") {
					u.status = tr("更新服务拒绝了请求（403）。请稍后重试，或从发布页下载安装包。")
				}
			} else if next == nil || olderReleaseCandidate(version, next.Version) {
				u.available = nil
				u.status = tr("已是最新版本")
			} else {
				u.packageInstall = install
				a.offerUpdate(next, manual)
			}
			if a.shelfVisible() {
				a.invalidateShelf()
			}
		})
	}()
}

// MyGo compares alphanumeric SemVer identifiers lexically, so a feed
// containing rc9 and rc10 can offer rc9 to rc10. Check our compact RC
// numbering before either manual confirmation or unattended installation.
func olderReleaseCandidate(current, offered string) bool {
	parse := func(v string) (string, int, bool) {
		v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "+")
		base, suffix, ok := strings.Cut(v, "-rc")
		n, err := strconv.Atoi(suffix)
		return base, n, ok && err == nil
	}
	base, installed, currentRC := parse(current)
	target, next, offeredRC := parse(offered)
	return currentRC && offeredRC && base == target && next <= installed
}

func (a *application) offerUpdate(next *mygo.Update, manual bool) {
	u := &a.updateState
	u.available, u.status = next, tr("可更新至 v")+next.Version
	if !manual && a.state.Preferences.AutoCheck && a.state.Preferences.AutoInstall {
		a.installUpdate()
	}
}

func (a *application) drawUpdatePrompt(kit desktopKit) {
	u := &a.updateState
	open := boundField(&u.prompt)
	title := tr("检查更新")
	if next := u.available; next != nil {
		kit.Dialogs().Confirmation(ui.Current(), open, patterns.ConfirmationOptions{
			DialogViewOptions: patterns.DialogViewOptions{Title: title, CloseLabel: tr("取消")},
			Message:           u.status, CancelLabel: tr("取消"), ConfirmLabel: tr("下载并安装"),
			Confirm: func() {
				if u.prompt && u.available == next {
					a.installUpdate()
				}
			},
		})
		return
	}
	kit.Dialogs().DialogView(ui.Current(), open, patterns.DialogViewOptions{Title: title, CloseLabel: tr("关闭窗口")}, func() {
		ui.Text(u.status).Style(s.Width(s.Fill))
	}, nil)
}

func (a *application) installUpdate() {
	u := &a.updateState
	if u.available == nil || u.busy || u.installed {
		return
	}
	next, install := u.available, u.packageInstall
	u.prompt = false
	a.beginBackgroundWork()
	u.busy, u.status = true, tr("正在下载并验证 v")+next.Version+"…"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	u.cancel = cancel
	progress := &updateDownload{}
	u.download = progress
	if a.shelfVisible() {
		a.invalidateShelf()
	}
	go func() {
		defer cancel()
		client := updateClient()
		var last atomic.Int64
		report := func(downloaded, total int64) {
			progress.total.Store(total)
			progress.downloaded.Store(downloaded)
			if progress.visible.Load() {
				now, prev := time.Now().UnixMilli(), last.Load()
				if now-prev >= 150 && last.CompareAndSwap(prev, now) {
					mygo.RunOnMain(func() {
						if progress.visible.Load() && a.updateState.download == progress {
							a.invalidateShelf()
						}
					})
				}
			}
		}
		var err error
		if install == nil {
			err = next.Install(ctx, report)
		} else {
			err = install(ctx, client, report, func() {
				mygo.RunOnMain(func() {
					if u.download == progress {
						u.status = tr("已验证安装包，正在请求系统授权并升级…")
						a.invalidateShelf()
					}
				})
			})
		}
		client.CloseIdleConnections()
		mygo.RunOnMain(func() {
			u.busy, u.cancel, u.download = false, nil, nil
			defer a.finishBackgroundWork()
			if errors.Is(err, context.Canceled) {
				u.status = tr("已取消更新")
			} else if err != nil {
				u.status = tr("安装失败：") + err.Error()
			} else {
				u.installed = true
				a.scheduleUpdates()
				u.status = "v" + next.Version + tr(" 已就绪，下次启动生效")
			}
			if a.shelfVisible() {
				a.invalidateShelf()
			}
		})
	}()
}

func (a *application) drawSystemSettings(kit desktopKit) {
	p, u := &a.state.Preferences, &a.updateState
	settingsCard(kit, tr("后台内存"), nil, func() {
		// Preserve each switch's animation state as the idle delay field appears.
		settingToggle(kit, &p.ReleaseRenderer, tr("空闲后销毁文件架渲染器"), "", tr("托盘、贴边接收和自动收纳继续工作，唤出时重建窗口。"), false, func() {
			a.save()
		})
		if p.ReleaseRenderer {
			ui.Row().Key("idle-seconds").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				draft := ui.NewSignal(a.idleSecondsDraft)
				c := ui.Current()
				field := kit.Inputs().NumberField(c, draft, tr("空闲等待时间（秒）"))
				finish := func() {
					a.idleSecondsDraft = draft.Peek()
					a.saveIdleSeconds(true)
					draft.Set(a.idleSecondsDraft)
				}
				field.OnSubmit(finish)
				field.OnFocus(func(focused bool) {
					if !focused {
						finish()
						return
					}
					c.Post(func() {
						if field.Focused() {
							field.SetTextSelection(0, len(draft.Peek()))
						}
					})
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
			kit.Form().Label(ui.Current(), tr("更新渠道"))
			channel := p.updateChannel(version)
			settingsChoices(kit, tr("更新渠道"), channel, []patterns.SelectOption{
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
		help := tr("签名验证通过后安装，下次启动使用新版。")
		if runtime.GOOS == "linux" {
			help += tr("系统安装包升级时可能需要管理员授权。")
		}
		settingToggle(kit, &p.AutoInstall, tr("自动安装更新"), "", help, !p.AutoCheck, func() {
			a.save()
			a.scheduleUpdates()
			if p.AutoInstall {
				a.installUpdate()
			}
		})
		kit.Form().Commands(ui.Current(), func() {
			kit.Form().Command(ui.Current(), controls.Glyph("RefreshCw"), tr("检查更新"), u.busy || u.installed).OnClick(func() { a.checkUpdate(true) })
			if u.installed {
				a.themedAction(tr("立即重启"), true, a.cancel != nil || a.archiveCancel != nil || a.copyCancel != nil || a.dragging).
					OnClick(a.restartAfterUpdate)
			} else if u.available != nil {
				kit.Form().Command(ui.Current(), controls.Glyph("Download"), tr("安装更新"), u.busy).OnClick(a.installUpdate)
			}
			kit.Form().Command(ui.Current(), controls.Glyph("ExternalLink"), tr("发布页"), false).OnClick(func() {
				mygo.Shell.OpenExternal("https://github.com/qiyuanhuakai/dezirotransito/releases")
			})
		})
		if d := u.download; d != nil {
			d.visible.Store(true)
			ui.OnCleanup(func() { d.visible.Store(false) })
			total, received := d.total.Load(), d.downloaded.Load()
			fraction := float64(-1)
			amount := ""
			if total > 0 {
				fraction = min(1, float64(received)/float64(total))
				amount = fmt.Sprintf("%.1f / %.1f MiB", float64(received)/(1<<20), float64(total)/(1<<20))
			}
			kit.Form().Progress(ui.Current(), patterns.ProgressOptions{Status: u.status, Amount: amount, Label: tr("安装更新"), Fraction: fraction})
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
	if !a.updateState.installed || a.cancel != nil || a.archiveCancel != nil || a.copyCancel != nil || a.dragging || a.dialogOpen {
		return
	}
	mygo.App.Relaunch("--updated")
}
