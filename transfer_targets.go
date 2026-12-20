package main

import (
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/patterns"
)

type targetStatus uint8

const (
	targetChecking targetStatus = iota
	targetReady
	targetMissing
	targetTimeout
)

func directoryStatus(path string) targetStatus {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return targetReady
	}
	return targetMissing
}

func (a *application) stopTargetTimeout() {
	a.targetEpoch++
	if a.targetTimer != nil {
		a.targetTimer.Stop()
		a.targetTimer = nil
	}
}

func (a *application) checkingTargets() bool {
	for _, status := range a.targetChecks {
		if status == targetChecking {
			return true
		}
	}
	return false
}

// A stat on a disconnected share cannot always be canceled. Share outstanding
// requests across refreshes and bound the number of blocked filesystem calls.
func (a *application) checkTargets() {
	a.stopTargetTimeout()
	epoch := a.targetEpoch
	a.targetChecks = make(map[string]targetStatus)
	if a.cancel != nil || a.shutdown == nil || a.transferTab == "history" {
		return
	}
	if a.targetBusy == nil {
		a.targetBusy = make(map[string]bool)
	}
	lists := [][]string{{a.destination}}
	if a.transferTab == "quick" {
		lists = [][]string{a.state.PinnedTargets, a.state.RecentTargets}
	}
	for _, list := range lists {
		for _, path := range list {
			if path == "" {
				continue
			}
			key := pathKey(path)
			a.targetChecks[key] = targetChecking
			if a.targetBusy[key] {
				continue
			}
			if len(a.targetBusy) >= pinLimit+recentLimit+1 {
				a.targetChecks[key] = targetTimeout
				continue
			}
			a.targetBusy[key] = true
			go func() {
				result := directoryStatus(path)
				mygo.RunOnMain(func() {
					delete(a.targetBusy, key)
					if _, ok := a.targetChecks[key]; ok && a.view == "transfer" {
						a.targetChecks[key] = result
						if !a.checkingTargets() {
							a.stopTargetTimeout()
						}
						a.invalidateShelf()
					}
				})
			}()
		}
	}
	if a.checkingTargets() {
		a.targetTimer = time.AfterFunc(4*time.Second, func() {
			mygo.RunOnMain(func() {
				if a.targetEpoch != epoch {
					return
				}
				a.targetTimer = nil
				for key, state := range a.targetChecks {
					if state == targetChecking {
						a.targetChecks[key] = targetTimeout
					}
				}
				a.invalidateShelf()
			})
		})
	}
}

func (a *application) canSend(path string) bool {
	return len(a.transferPaths) > 0 && path != "" && a.targetChecks[pathKey(path)] == targetReady
}

func (a *application) targetLabel(kit desktopKit, path string) {
	label, tone := tr("检查中…"), patterns.ItemStatusPending
	switch a.targetChecks[pathKey(path)] {
	case targetReady:
		label, tone = tr("可用"), patterns.ItemStatusNeutral
	case targetMissing:
		label, tone = tr("不可用"), patterns.ItemStatusNegative
	case targetTimeout:
		label, tone = tr("检查超时"), patterns.ItemStatusNegative
	}
	kit.Cards().ItemCardStatus(ui.Current(), label, tone)
}

func (a *application) pinButton(kit desktopKit, path string) {
	label := tr("固定")
	if targetIndex(a.state.PinnedTargets, path) >= 0 {
		label = tr("取消固定")
	}
	kit.Form().CompactAction(ui.Current(), label, false).OnClick(func() {
		if !a.state.toggleTarget(path) {
			a.note(fmt.Sprintf(tr("最多固定 %d 个目录"), pinLimit))
			return
		}
		if !a.hasTargets() {
			a.transferTab = "transfer"
			a.checkTargets()
		}
		a.save()
	})
}

func (a *application) hasTargets() bool {
	return len(a.state.PinnedTargets)+len(a.state.RecentTargets) > 0
}

func (a *application) drawTargetList(kit desktopKit) {
	c := ui.Current()
	s := &a.state
	if len(s.PinnedTargets)+len(s.RecentTargets) == 0 {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		ui.Textf(tr("已选 %d 项"), len(a.transferPaths)).Style(style.Grow(1), style.FontWeight(650), style.FontSize(12))
		kit.Form().CompactAction(ui.Current(), tr("刷新"), false).OnClick(a.checkTargets)
	})
	protected := a.hasProtectedSource()
	for i, paths := range [][]string{s.PinnedTargets, s.RecentTargets} {
		for _, path := range paths {
			kind := tr("固定目标")
			if i == 1 {
				if targetIndex(s.PinnedTargets, path) >= 0 {
					continue
				}
				kind = tr("最近使用")
			}
			kit.Cards().ItemCard(c, patterns.ContentCardOptions{
				Summary: path, ReadOnly: true, FlushHorizontal: true,
				Media: func(float32) {
					ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(kind).Style(style.FontSize(11), style.Grow(1), style.TextColor(style.Palette.TextMuted))
							a.targetLabel(kit, path)
						})
						ui.Text(path).Style(style.Width(style.Fill), style.FontSize(12)).Selectable().Tooltip(path)
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
							a.pinButton(kit, path)
							ui.Box().Style(style.Grow(1), style.MinWidth(0))
							for _, move := range []bool{false, true} {
								title := tr("复制")
								if move {
									title = tr("移动")
								}
								kit.Form().CompactAction(ui.Current(), title, !a.canSend(path) || move && protected).OnClick(func() {
									if a.canSend(path) {
										a.destination = path
										a.startTransfer(false, move)
									}
								})
							}
						})
					})
				},
			}).Key(pathKey(path)).Style(style.Width(style.Fill))
		}
	}
}
