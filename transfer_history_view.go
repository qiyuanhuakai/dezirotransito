package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

func (a *application) drawHistory(kit desktopKit) {
	for index, r := range a.state.History {
		title := tr("复制")
		if r.Move {
			title = tr("移动")
		}
		if r.StartedAt != 0 {
			title += " · " + time.Unix(0, r.StartedAt).Local().Format("2006-01-02 15:04:05")
		}
		settingsCard(kit, title, nil, func() {
			ui.Text(r.Destination).Style(s.Width(s.Fill), s.FontSize(12), s.FontWeight(600)).Selectable()
			summary := fmt.Sprintf(tr("完成 %d · 跳过 %d · 失败 %d · 需核对 %d"), r.Done, r.Skipped, r.Failed, r.Review)
			if r.Pending > 0 {
				summary += fmt.Sprintf(tr(" · 未完成 %d"), r.Pending)
			}
			ui.Text(summary).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			expanded := a.historyOpen == index
			label := tr("查看来源")
			if expanded {
				label = tr("收起")
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				kit.Form().CompactAction(ui.Current(), label, false).OnClick(func() {
					a.historyOpen = index
					if expanded {
						a.historyOpen = -1
					}
					a.invalidateShelf()
				})
				kit.Form().CompactAction(ui.Current(), tr("打开目标位置"), false).OnClick(func() {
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
				ui.Textf(tr("保留 %d / %d 项明细，失败项优先"), len(r.Items), r.total()).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(s.Palette.Warning))
			}
			if r.Failed > 0 {
				paths := r.failures()
				kit.Form().CompactAction(ui.Current(), fmt.Sprintf(tr("复制失败项列表 (%d/%d)"), len(paths), r.Failed), len(paths) == 0).OnClick(func() {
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
				ui.Column().Key(i).Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					label := transferStatus(it.Status, "")
					color := s.Palette.TextMuted
					if recordPriority(it.Status) <= 2 {
						color = s.Palette.Warning
					}
					kit.Cards().ItemCardStatus(ui.Current(), label, transferStatusTone(it.Status))
					ui.Text(it.Source).Style(s.Width(s.Fill), s.FontSize(12)).Selectable()
					if it.Destination != "" {
						ui.Text("→ "+it.Destination).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Selectable()
					}
					if it.Detail != "" {
						ui.Text(tr(it.Detail)).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(color))
					}
				})
			}
		})
	}
}

func transferStatusTone(status string) patterns.ItemStatusTone {
	switch status {
	case "failed", "retained", "interrupted":
		return patterns.ItemStatusNegative
	case "copying":
		return patterns.ItemStatusPending
	default:
		return patterns.ItemStatusNeutral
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
