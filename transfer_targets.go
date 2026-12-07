package main

import (
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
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

// A stat on a disconnected share cannot always be canceled. Share outstanding
// requests across refreshes and bound the number of blocked filesystem calls.
func (a *application) checkTargets() {
	a.targetEpoch++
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
						a.invalidateShelf()
					}
				})
			}()
		}
	}
	if len(a.targetChecks) > 0 {
		time.AfterFunc(4*time.Second, func() {
			mygo.RunOnMain(func() {
				if a.targetEpoch != epoch {
					return
				}
				for key, state := range a.targetChecks {
					if state == targetChecking {
						a.targetChecks[key] = targetTimeout
						a.invalidateShelf()
					}
				}
			})
		})
	}
}

func (a *application) canSend(path string) bool {
	return len(a.transferPaths) > 0 && path != "" && a.targetChecks[pathKey(path)] == targetReady
}

func (a *application) targetLabel(c *ui.Context, path string) {
	label, color := tr("检查中…"), c.Theme().TextMuted
	switch a.targetChecks[pathKey(path)] {
	case targetReady:
		label, color = tr("可用"), c.Theme().Accent
	case targetMissing:
		label, color = tr("不可用"), c.Theme().Warning
	case targetTimeout:
		label, color = tr("检查超时"), c.Theme().Warning
	}
	ui.Text(c, label).FontSize(11).TextColor(color)
}

func (a *application) pinButton(c *ui.Context, kit uikit.Kit, path string) {
	label := tr("固定")
	if targetIndex(a.state.PinnedTargets, path) >= 0 {
		label = tr("取消固定")
	}
	button(c, kit, label, func() {
		if !a.state.toggleTarget(path) {
			a.note(fmt.Sprintf(tr("最多固定 %d 个目录"), pinLimit))
			return
		}
		if !a.hasTargets() {
			a.transferTab = "transfer"
			a.checkTargets()
		}
		a.save()
	}).Height(26)
}

func (a *application) hasTargets() bool {
	return len(a.state.PinnedTargets)+len(a.state.RecentTargets) > 0
}

func (a *application) drawTargetList(c *ui.Context, kit uikit.Kit) {
	s := &a.state
	if len(s.PinnedTargets)+len(s.RecentTargets) == 0 {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(tr("已选 %d 项"), len(a.transferPaths))).Grow(1).FontWeight(650).FontSize(12)
		button(c, kit, tr("刷新"), a.checkTargets).Height(26)
	})
	for i, paths := range [][]string{s.PinnedTargets, s.RecentTargets} {
		for _, path := range paths {
			kind := tr("固定目标")
			if i == 1 {
				if targetIndex(s.PinnedTargets, path) >= 0 {
					continue
				}
				kind = tr("最近使用")
			}
			ui.Column(c.Key(pathKey(path))).FillWidth().Padding(8).Gap(5).Radius(8).Background(c.Theme().Surface).Border(1, c.Theme().Border).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, kind).FontSize(11).Grow(1).TextColor(c.Theme().TextMuted)
					a.targetLabel(c, path)
				})
				ui.Text(c, path).FillWidth().Wrap().FontSize(12).Selectable().Tooltip(path)
				ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
					a.pinButton(c, kit, path)
					ui.Box(c).Grow(1).MinWidth(0)
					for _, move := range []bool{false, true} {
						title := tr("复制")
						if move {
							title = tr("移动")
						}
						kit.Button(c, uikit.ButtonOptions{Label: title, Disabled: !a.canSend(path)}).Height(26).OnClick(func() {
							if !a.canSend(path) {
								return
							}
							a.destination = path
							a.startTransfer(false, move)
						})
					}
				})
			})
		}
	}
}
