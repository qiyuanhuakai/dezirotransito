package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) drawTransfer(c *ui.Context, kit uikit.Kit) {
	running := a.cancel != nil
	p := &a.state.Preferences
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(settingsCardWidth).AlignSelf(ui.Center).Padding(4, 4, 10, 4).Gap(14).Children(func() {
			if !running {
				settingsCard(c, kit, "复制或移动", nil, func() {
					a.drawDestination(c, kit)
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "传输引擎")
						if kit.Select(c, &p.Engine, "传输引擎", []uikit.SelectOption{
							{Value: "native", Label: "CopyFile2 智能"}, {Value: "parallel", Label: "智能并行"}, {Value: "robocopy", Label: "Robocopy 智能"},
						}, false).FillWidth().Changed() {
							a.save()
						}
					})
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "遇到同名项目")
						kit.SettingsChoices(c, "遇到同名项目", p.Conflict, []uikit.SelectOption{
							{Value: "rename", Label: "保留两者"}, {Value: "skip", Label: "跳过"},
						}, true, false, func(value string) { p.Conflict = value; a.save() })
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, fmt.Sprintf("已选 %d 项", len(a.transferPaths))).Grow(1).FontSize(12).TextColor(c.Theme().TextMuted)
						kit.Button(c, uikit.ButtonOptions{Label: "移动", Disabled: len(a.transferPaths) == 0 || a.destination == ""}).OnClick(func() { a.startTransfer(false, true) })
						kit.Button(c, uikit.ButtonOptions{Label: "开始复制", Primary: true,
							Disabled: len(a.transferPaths) == 0 || a.destination == ""}).OnClick(func() { a.startTransfer(false, false) })
					})
				})
			}
			if job := a.state.Transfer; job != nil {
				a.drawTransferJob(c, kit, job, running)
			}
		})
	})
}

func (a *application) drawDestination(c *ui.Context, kit uikit.Kit) {
	target := ui.Column(c).FillWidth().Padding(10).Gap(7).Radius(9).
		Border(1, c.Theme().Border).Background(c.Theme().Surface)
	if _, over := ui.DataDragOver(target, fileDrop); over {
		target.BorderColor(c.Theme().Accent).Background(c.Theme().Selection)
	}
	if drop, ok := ui.DropData(target, fileDrop); ok {
		if paths, err := drop.Data.Files(); err == nil {
			a.setDestination(paths)
		} else {
			a.note("请拖入一个实际的文件夹")
		}
	}
	target.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "目标文件夹").Grow(1).FontSize(12).FontWeight(650)
			button(c, kit, "选择…", a.chooseDirectory).Height(27)
		})
		label := a.destination
		if label == "" {
			label = "选择或拖入一个文件夹"
		}
		ui.Text(c, label).FillWidth().MaxLines(1).Ellipsis("…").FontSize(11).
			TextColor(c.Theme().TextMuted).Tooltip(a.destination)
	})
}

func (a *application) drawTransferJob(c *ui.Context, kit uikit.Kit, job *transferJob, running bool) {
	op := "复制"
	if job.Move {
		op = "移动"
	}
	title := "最近的" + op + "任务"
	if running {
		title = "正在" + op
	}
	kit.SettingsSectionCard(c, title, nil, func() {
		done, skipped, attention := job.counts()
		progress := byteProgress{Total: job.BytesTotal, Done: job.BytesDone, Ready: job.Measured}
		if running && a.meter != nil {
			progress = a.meter.sample(time.Now())
		}
		if running || progress.Ready {
			fraction := float64(-1)
			label := fmt.Sprintf("已传输 %s · 已发现 %s", byteLabel(float64(progress.Done)), byteLabel(float64(progress.Total)))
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
				label = fmt.Sprintf("已处理 %d / %d 项", done+skipped, len(job.Items))
				if len(job.Items) > 0 {
					fraction = float64(done+skipped) / float64(len(job.Items))
				}
			}
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).Grow(1).FontSize(12).FontWeight(600)
				if running && progress.Total > 0 {
					speed := byteLabel(progress.Speed) + "/s"
					ui.Text(c, speed).FontSize(12).TextColor(c.Theme().Accent)
				}
			})
			ui.Progress(c, fraction).FillWidth().Height(6).Label(op + "进度")
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			summary := fmt.Sprintf("完成 %d · 跳过 %d · 待处理 %d", done, skipped, attention)
			if job.PeakWorkers > 1 {
				summary += fmt.Sprintf(" · 峰值并发 %d", job.PeakWorkers)
			}
			label := ui.Text(c, summary).Grow(1).MinWidth(0).FontSize(12).TextColor(c.Theme().TextMuted)
			if job.IOCPFiles > 0 || job.ChunkFiles > 0 || job.ZeroTailFiles > 0 {
				label.Tooltip(fmt.Sprintf("IOCP 读写 %d 个文件 · 内核分块或块克隆 %d 个文件 · 已校验零尾部 %d 个文件", job.IOCPFiles, job.ChunkFiles, job.ZeroTailFiles))
			}
			if running {
				button(c, kit, "取消", func() {
					a.cancel()
					a.note("正在取消" + op + "…")
				})
			} else if job.retryable() {
				button(c, kit, "重试未完成项", func() { a.startTransfer(true, false) })
			}
		})
		if !running && job.Elapsed > 0 {
			ui.Text(c, "耗时 "+transferDuration(job.Elapsed)).FillWidth().FontSize(12).TextColor(c.Theme().TextMuted)
		}
		ui.Text(c, job.Destination).FillWidth().MaxLines(1).Ellipsis("…").FontSize(11).
			TextColor(c.Theme().TextMuted).Tooltip(job.Destination)
		for i, item := range job.Items {
			status := map[string]string{
				"interrupted": "需核对", "retained": "需检查源", "moved": "已移动", "copied": "已复制", "skipped": "已跳过", "failed": "失败",
				"copying": op + "中", "canceled": "已取消",
			}[item.Status]
			if status == "" || (!running && item.Status == "copying") {
				status = "待处理"
			}
			detail := item.Detail
			if item.Destination != "" {
				detail = item.Destination
				if item.Detail != "" {
					detail += " · " + item.Detail
				}
			}
			row := ui.Row(c).Key(i).FillWidth().PaddingY(3).Gap(8).AlignItems(ui.Center).
				Tooltip(detail)
			needsAttention := item.Status == "failed" || item.Status == "retained" || item.Status == "interrupted"
			row.Children(func() {
				ui.Text(c, filepath.Base(item.Source)).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").FontSize(12)
				color := c.Theme().TextMuted
				if needsAttention {
					color = c.Theme().Warning
				}
				ui.Text(c, status).FontSize(11).TextColor(color)
			})
			if item.Detail != "" && needsAttention {
				ui.Text(c, item.Detail).FillWidth().MaxLines(2).Ellipsis("…").FontSize(10).
					TextColor(c.Theme().Warning).Tooltip(detail)
			}
		}
	})
}

func transferDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d 毫秒", max(1, d.Milliseconds()))
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1f 秒", d.Seconds())
	}
	seconds := int64(d / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d 小时 %d 分 %d 秒", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%d 分 %d 秒", seconds/60, seconds%60)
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
	seen := map[string]bool{}
	for i := range a.state.Entries {
		entry := &a.state.Entries[i]
		dest := relocated(entry.Path)
		if dest != entry.Path {
			old := pathKey(entry.Path)
			entry.Path = dest
			if a.selected.Has(old) {
				a.selected.Remove(old)
				a.selected.Add(pathKey(dest))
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
}
