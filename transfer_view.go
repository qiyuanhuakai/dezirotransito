package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) drawTransfer(c *ui.Context, kit uikit.Kit) {
	running := a.cancel != nil
	p := &a.state.Preferences
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(0, 4, 0, 0).Gap(12).Children(func() {
			if !running {
				settingsCard(c, kit, "复制任务", nil, func() {
					a.drawDestination(c, kit)
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "复制引擎")
						kit.SettingsChoices(c, "复制引擎", p.Engine, []uikit.SelectOption{
							{Value: "native", Label: "CopyFile2"}, {Value: "robocopy", Label: "Robocopy"},
						}, true, false, func(value string) { p.Engine = value; a.save() })
					})
					settingsGroup(c, func() {
						kit.SettingsLabel(c, "遇到同名项目")
						kit.SettingsChoices(c, "遇到同名项目", p.Conflict, []uikit.SelectOption{
							{Value: "rename", Label: "保留两者"}, {Value: "skip", Label: "跳过"},
						}, true, false, func(value string) { p.Conflict = value; a.save() })
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, fmt.Sprintf("已选 %d 项", len(a.transferPaths))).Grow(1).FontSize(12).TextColor(c.Theme().TextMuted)
						kit.Button(c, uikit.ButtonOptions{Label: "开始复制", Primary: true,
							Disabled: len(a.transferPaths) == 0 || a.destination == ""}).OnClick(func() { a.startTransfer(false) })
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
	title := "最近的复制任务"
	if running {
		title = "正在复制"
	}
	kit.SettingsSectionCard(c, title, nil, func() {
		done, skipped, attention := job.counts()
		progress := byteProgress{Total: job.BytesTotal, Done: job.BytesDone, Ready: job.Measured}
		if running && a.meter != nil {
			progress = a.meter.sample(time.Now())
		}
		if running || progress.Ready {
			fraction := float64(-1)
			label := "正在统计文件大小…"
			if progress.Ready {
				fraction = 0
				if progress.Total > 0 {
					fraction = min(1, float64(progress.Done)/float64(progress.Total))
				} else if !running && attention == 0 {
					fraction = 1
				}
				label = fmt.Sprintf("%.0f%%  ·  %s / %s", fraction*100, byteLabel(float64(progress.Done)), byteLabel(float64(progress.Total)))
			}
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).Grow(1).FontSize(12).FontWeight(600)
				if running && progress.Ready {
					speed := byteLabel(progress.Speed) + "/s"
					if job.Engine == "robocopy" {
						speed = "≈ " + speed
					}
					ui.Text(c, speed).FontSize(12).TextColor(c.Theme().Accent)
				}
			})
			ui.Progress(c, fraction).FillWidth().Height(6).Label("复制进度")
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			summary := fmt.Sprintf("完成 %d · 跳过 %d · 待处理 %d", done, skipped, attention)
			ui.Text(c, summary).Grow(1).MinWidth(0).FontSize(12).TextColor(c.Theme().TextMuted)
			if running {
				button(c, kit, "取消", func() {
					a.cancel()
					a.note("正在取消复制…")
				})
			} else if attention > 0 {
				button(c, kit, "重试未完成项", func() { a.startTransfer(true) })
			}
		})
		ui.Text(c, job.Destination).FillWidth().MaxLines(1).Ellipsis("…").FontSize(11).
			TextColor(c.Theme().TextMuted).Tooltip(job.Destination)
		for i, item := range job.Items {
			status := map[string]string{
				"copied": "已复制", "skipped": "已跳过", "failed": "失败",
				"copying": "复制中", "canceled": "已取消",
			}[item.Status]
			if status == "" || (!running && item.Status == "copying") {
				status = "待处理"
			}
			row := ui.Row(c).Key(i).FillWidth().PaddingY(3).Gap(8).AlignItems(ui.Center).
				Tooltip(item.Detail)
			row.Children(func() {
				ui.Text(c, filepath.Base(item.Source)).Grow(1).MinWidth(0).MaxLines(1).Ellipsis("…").FontSize(12)
				color := c.Theme().TextMuted
				if item.Status == "failed" {
					color = c.Theme().Warning
				}
				ui.Text(c, status).FontSize(11).TextColor(color)
			})
			if item.Detail != "" && item.Status == "failed" {
				ui.Text(c, item.Detail).FillWidth().MaxLines(2).Ellipsis("…").FontSize(10).
					TextColor(c.Theme().Warning).Tooltip(item.Detail)
			}
		}
	})
}
