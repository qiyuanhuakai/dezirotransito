package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) drawTransfer(kit uikit.Kit) {
	a.destinationDropZone = nil
	running := a.cancel != nil
	p := &a.state.Preferences
	if !running && (a.hasTargets() || len(a.state.History) > 0) {
		tabs := []uikit.SelectOption{{Value: "transfer", Label: tr("复制或移动")}}
		if a.hasTargets() {
			tabs = append(tabs, uikit.SelectOption{Value: "quick", Label: tr("快捷目标")})
		}
		if len(a.state.History) > 0 {
			tabs = append(tabs, uikit.SelectOption{Value: "history", Label: tr("任务历史")})
		}
		if !slices.ContainsFunc(tabs, func(tab uikit.SelectOption) bool { return tab.Value == a.transferTab }) {
			a.transferTab = "transfer"
		}
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(settingsCardWidth), s.AlignSelf(s.Center), s.Padding(0, 4, 0, 4)).FocusGroup(ui.Horizontal).Children(func() {
			settingsChoices(kit, tr("传输记录"), a.transferTab, tabs, true, false, func(value string) {
				a.transferTab = value
				a.checkTargets()
				a.invalidateShelf()
			})
		})
	}
	panel := ui.ScrollView().Key(fmt.Sprintf("transfer-%t-%s", running, a.transferTab)).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	a.keepScroll(panel, "transfer-"+a.transferTab)
	panel.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(settingsCardWidth), s.AlignSelf(s.Center), s.Padding(4, 4, 10, 4), s.Gap(14)).Children(func() {
			if a.transferTab == "history" && !running {
				a.drawHistory(kit)
				return
			}
			if a.transferTab == "quick" && !running {
				a.drawTargetList(kit)
				return
			}
			if !running {
				settingsCard(kit, tr("复制或移动"), nil, func() {
					a.drawDestination(kit, panel)
					settingsGroup(func() {
						kit.SettingsLabel(ui.Current(), tr("传输引擎"))
						engine := ui.NewSignal(p.Engine)
						kit.Select(ui.Current(), engine, tr("传输引擎"), []uikit.SelectOption{
							{Value: "native", Label: tr("CopyFile2 智能")}, {Value: "parallel", Label: tr("智能并行")}, {Value: "robocopy", Label: tr("Robocopy 智能")},
						}, false).Style(s.Width(s.Fill))
						whenChanged(engine, func(value string) {
							p.Engine = value
							a.save()
						})
					})
					settingsGroup(func() {
						kit.SettingsLabel(ui.Current(), tr("遇到同名项目"))
						settingsChoices(kit, tr("遇到同名项目"), p.Conflict, []uikit.SelectOption{
							{Value: "rename", Label: tr("保留两者")}, {Value: "skip", Label: tr("跳过")},
						}, true, false, func(value string) { p.Conflict = value; a.save() })
					})
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Textf(tr("已选 %d 项"), len(a.transferPaths)).Style(s.Grow(1), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						kit.CompactSettingsAction(ui.Current(), tr("移动"), !a.canSend(a.destination) || a.hasProtectedSource()).OnClick(func() { a.startTransfer(false, true) })
						kit.Button(ui.Current(), uikit.ButtonOptions{Label: tr("开始复制"), Primary: true,
							Disabled: !a.canSend(a.destination)}).Style(s.Height(28)).OnClick(func() { a.startTransfer(false, false) })
					})
				})
			}
			if job := a.state.Transfer; job != nil {
				a.drawTransferJob(kit, job, running)
			}
		})
	})
}

func (a *application) drawDestination(kit uikit.Kit, panel ui.Element) {
	label := a.destination
	if label == "" {
		label = tr("选择或拖入一个文件夹")
	}
	target := kit.ItemCard(ui.Current(), uikit.ItemCardOptions{
		Summary: tr("目标文件夹"), ReadOnly: true, FlushHorizontal: true,
		Media: func(float32) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { kit.SettingsLabel(ui.Current(), tr("目标文件夹")) })
					kit.CompactSettingsAction(ui.Current(), tr("选择…"), false).OnClick(a.chooseDirectory)
				})
				ui.Text(label).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Selectable().
					Tooltip(a.destination)
				if a.destination != "" {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						a.targetLabel(kit, a.destination)
						ui.Box().Style(s.Grow(1), s.MinWidth(0))
						if a.targetChecks[pathKey(a.destination)] != targetReady {
							kit.CompactSettingsAction(ui.Current(), tr("刷新"), false).OnClick(a.checkTargets)
						}
						a.pinButton(kit, a.destination)
					})
				}
			})
		},
	}).Style(s.Width(s.Fill))
	over := ui.NewSignal(false)
	a.destinationDropZone = &fileDropZone{element: target, clip: panel, hover: over.Set, receive: a.setDestination}
	target.OnDataDragOver(func(_ transfer.Offer, active bool) { over.Set(active) }).
		Style(s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.BorderColor(s.Palette.Accent)
			}
			return s.Attr{}
		})).OnDataDrop(fileDrop, func(drop transfer.Drop) {
		if paths, err := drop.Data.Files(); err == nil {
			a.setDestination(paths)
		} else {
			a.note(tr("请拖入一个实际的文件夹"))
		}
	})
}

func (a *application) drawTransferJob(kit uikit.Kit, job *transferJob, running bool) {
	title, active := tr("最近的复制任务"), tr("正在复制")
	canceling, progressLabel := tr("正在取消复制…"), tr("复制进度")
	if job.Move {
		title, active = tr("最近的移动任务"), tr("正在移动")
		canceling, progressLabel = tr("正在取消移动…"), tr("移动进度")
	}
	if running {
		title = active
	}
	kit.SettingsSectionCard(ui.Current(), title, nil, func() {
		done, skipped, attention := job.counts()
		progress := byteProgress{Total: job.BytesTotal, Done: job.BytesDone, Ready: job.Measured}
		if running && a.meter != nil {
			progress = a.meter.sample(time.Now())
			a.scheduleProgressRefresh()
		}
		if running || progress.Ready {
			fraction := float64(-1)
			label := fmt.Sprintf(tr("已传输 %s · 已发现 %s"), byteLabel(float64(progress.Done)), byteLabel(float64(progress.Total)))
			if progress.Ready {
				fraction = 0
				if progress.Total > 0 {
					fraction = min(1, float64(progress.Done)/float64(progress.Total))
				} else if !running && attention == 0 {
					fraction = 1
				}
				label = fmt.Sprintf("%.0f%%  ·  %s / %s", fraction*100, byteLabel(float64(progress.Done)), byteLabel(float64(progress.Total)))
			}
			if job.Move && progress.Total == 0 {
				label = fmt.Sprintf(tr("已处理 %d / %d 项"), done+skipped, len(job.Items))
				if len(job.Items) > 0 {
					fraction = float64(done+skipped) / float64(len(job.Items))
				}
			}
			speed := ""
			if running && progress.Total > 0 {
				speed = byteLabel(progress.Speed) + "/s"
			}
			kit.UpdateProgress(ui.Current(), uikit.UpdateProgressOptions{
				Status: label, Amount: speed, Label: progressLabel, Fraction: fraction,
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			summary := fmt.Sprintf(tr("完成 %d · 跳过 %d · 待处理 %d"), done, skipped, attention)
			if job.PeakWorkers > 1 {
				summary += fmt.Sprintf(tr(" · 峰值并发 %d"), job.PeakWorkers)
			}
			label := ui.Text(summary).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			if job.IOCPFiles > 0 || job.ChunkFiles > 0 || job.ZeroTailFiles > 0 {
				label.Tooltip(fmt.Sprintf(tr("IOCP 读写 %d 个文件 · 内核分块或块克隆 %d 个文件 · 已校验零尾部 %d 个文件"), job.IOCPFiles, job.ChunkFiles, job.ZeroTailFiles))
			}
			if running {
				kit.CompactSettingsAction(ui.Current(), tr("取消"), false).OnClick(func() {
					a.cancel()
					a.note(canceling)
				})
			} else if job.retryable() {
				kit.CompactSettingsAction(ui.Current(), tr("重试未完成项"), false).OnClick(func() { a.startTransfer(true, false) })
			}
		})
		if !running && job.Elapsed > 0 {
			ui.Text(tr("耗时 ")+transferDuration(job.Elapsed)).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(job.Destination).Style(s.Width(s.Fill), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Tooltip(job.Destination)
		if !running {
			active = ""
		}
		for i, item := range job.Items {
			status := transferStatus(item.Status, active)
			detail := tr(item.Detail)
			if item.Destination != "" {
				detail = item.Destination
				if item.Detail != "" {
					detail += " · " + tr(item.Detail)
				}
			}
			row := ui.Row().Key(i).Style(s.Width(s.Fill), s.Padding(3, 0, 3, 0), s.Gap(8), s.Align(s.Center)).
				Tooltip(detail)
			needsAttention := item.Status == "failed" || item.Status == "retained" || item.Status == "interrupted"
			row.Children(func() {
				ui.Text(filepath.Base(item.Source)).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(12))
				kit.ItemCardStatus(ui.Current(), status, transferStatusTone(item.Status))
			})
			if item.Detail != "" && needsAttention {
				ui.Text(tr(item.Detail)).Style(s.Width(s.Fill), s.MaxLines(2), s.Ellipsis("…"), s.FontSize(10), s.TextColor(s.Palette.Warning)).Tooltip(detail)
			}
		}
	})
}

// The next sample belongs to this view, not to the copy job. Any intervening
// redraw samples the meter itself and replaces the pending refresh.
func (a *application) scheduleProgressRefresh() {
	if a.shutdown == nil || !a.hiddenSince.IsZero() {
		return
	}
	meter := a.meter
	live := true
	timer := time.AfterFunc(250*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if live && a.meter == meter && a.view == "transfer" && a.shelfVisible() {
				a.invalidateShelf()
			}
		})
	})
	ui.OnCleanup(func() {
		live = false
		timer.Stop()
	})
}

func transferDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf(tr("%d 毫秒"), max(1, d.Milliseconds()))
	}
	if d < time.Minute {
		return fmt.Sprintf(tr("%.1f 秒"), d.Seconds())
	}
	seconds := int64(d / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf(tr("%d 小时 %d 分 %d 秒"), seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf(tr("%d 分 %d 秒"), seconds/60, seconds%60)
}

// Apply only newly completed moves, including shelf and tag paths below a moved folder.
func (a *application) applyMovedPaths(previous, current *transferJob) {
	if !current.Move {
		return
	}
	moves := make(map[string]string)
	for n, item := range current.Items {
		if item.Status == "moved" && (previous == nil || n >= len(previous.Items) || previous.Items[n].Status != "moved") {
			moves[pathKey(item.Source)] = item.Destination
		}
	}
	if len(moves) == 0 {
		return
	}
	relocated := func(path string) string {
		for parent := filepath.Clean(path); ; parent = filepath.Dir(parent) {
			if dest, ok := moves[pathKey(parent)]; ok {
				rest, err := filepath.Rel(parent, path)
				if err == nil {
					return filepath.Join(dest, rest)
				}
			}
			if filepath.Dir(parent) == parent {
				return path
			}
		}
	}
	for id, r := range a.state.Records {
		dest := relocated(r.Source)
		if dest == r.Source {
			continue
		}
		if r.Version != "" {
			r.Previous, r.Source = r.Source, dest
			r.Identity = identifyPath(dest)
			r.Bookmark = sourceBookmark(dest)
			a.state.Records[id] = r
		} else {
			a.state.moveRecord(pathKey(r.Source), dest)
		}
	}
	seen := map[string]bool{}
	for i := range a.state.Entries {
		entry := &a.state.Entries[i]
		dest := relocated(entry.Path)
		if dest != entry.Path {
			old := pathKey(entry.Path)
			entry.Path = dest
			if a.shelfSelection().Has(old) {
				a.shelfSelection().Delete(old)
				a.shelfSelection().Add(pathKey(dest))
			}
			a.forgetMetadata(old)
			a.forgetMetadata(pathKey(dest))
		}
	}
	a.state.Entries = slices.DeleteFunc(a.state.Entries, func(e shelfEntry) bool {
		key := pathKey(e.Path)
		duplicate := seen[key]
		seen[key] = true
		return duplicate
	})
	for i := range a.state.Tags {
		tag := &a.state.Tags[i]
		for j, path := range tag.Paths {
			tag.Paths[j] = relocated(path)
		}
		tag.Paths = mergeTagPaths(tag.Paths, nil)
	}
	a.state.tagLabels = nil
	for i := range a.undo {
		entry := &a.undo[i].Entry
		entry.Path = relocated(entry.Path)
	}
	a.state.syncRecords(a.keeping, a.undo...)
}
