package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) drawHistory(c *ui.Context, kit uikit.Kit) {
	for index, r := range a.state.History {
		title := tr("复制")
		if r.Move {
			title = tr("移动")
		}
		if r.StartedAt != 0 {
			title += " · " + time.Unix(0, r.StartedAt).Local().Format("2006-01-02 15:04:05")
		}
		settingsCard(c.Key(index), kit, title, nil, func() {
			ui.Text(c, r.Destination).FillWidth().Wrap().Selectable().FontSize(12).FontWeight(600)
			summary := fmt.Sprintf(tr("完成 %d · 跳过 %d · 失败 %d · 需核对 %d"), r.Done, r.Skipped, r.Failed, r.Review)
			if r.Pending > 0 {
				summary += fmt.Sprintf(tr(" · 未完成 %d"), r.Pending)
			}
			ui.Text(c, summary).FillWidth().Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
			expanded := a.historyOpen == index
			label := tr("查看来源")
			if expanded {
				label = tr("收起")
			}
			ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
				button(c, kit, label, func() {
					a.historyOpen = index
					if expanded {
						a.historyOpen = -1
					}
				})
				button(c, kit, tr("打开目标位置"), func() {
					go func() {
						dir, err := canonicalDirectory(r.Destination)
						mygo.RunOnMain(func() {
							if err != nil {
								a.note(tr("目标目录不可用：") + err.Error())
								return
							}
							a.openFile(dir)
						})
					}()
				})
			})
			if len(r.Items) < r.total() {
				ui.Text(c, fmt.Sprintf(tr("保留 %d / %d 项明细，失败项优先"), len(r.Items), r.total())).FillWidth().Wrap().FontSize(11).TextColor(c.Theme().Warning)
			}
			if r.Failed > 0 {
				paths := r.failures()
				kit.Button(c, uikit.ButtonOptions{Label: fmt.Sprintf(tr("复制失败项列表 (%d/%d)"), len(paths), r.Failed), Disabled: len(paths) == 0}).OnClick(func() {
					if err := mygo.Clipboard.Write(transfer.TextData(strings.Join(paths, "\n"))); err != nil {
						a.note(err.Error())
						return
					}
					a.note(fmt.Sprintf(tr("已复制 %d 个失败路径"), len(paths)))
				})
			}
			if !expanded {
				return
			}
			for i, it := range r.Items {
				ui.Column(c.Key(i)).FillWidth().Gap(3).Children(func() {
					label := transferStatus(it.Status, "")
					color := c.Theme().TextMuted
					if recordPriority(it.Status) <= 2 {
						color = c.Theme().Warning
					}
					kit.ItemCardStatus(c, label, transferStatusTone(it.Status))
					ui.Text(c, it.Source).FillWidth().Wrap().FontSize(12).Selectable()
					if it.Destination != "" {
						ui.Text(c, "→ "+it.Destination).FillWidth().Wrap().FontSize(11).Selectable().TextColor(c.Theme().TextMuted)
					}
					if it.Detail != "" {
						ui.Text(c, tr(it.Detail)).FillWidth().Wrap().FontSize(11).TextColor(color)
					}
				})
			}
		})
	}
}

func transferStatusTone(status string) uikit.ItemStatusTone {
	switch status {
	case "moved", "copied":
		return uikit.ItemStatusPositive
	case "failed", "retained", "interrupted":
		return uikit.ItemStatusNegative
	case "copying":
		return uikit.ItemStatusPending
	default:
		return uikit.ItemStatusNeutral
	}
}

func transferStatus(status, active string) string {
	switch status {
	case "interrupted":
		return tr("需核对")
	case "retained":
		return tr("需检查源")
	case "moved":
		return tr("已移动")
	case "copied":
		return tr("已复制")
	case "skipped":
		return tr("已跳过")
	case "failed":
		return tr("失败")
	case "canceled":
		return tr("已取消")
	case "copying":
		if active != "" {
			return active
		}
	}
	return tr("待处理")
}
