package main

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/uikit"
)

func (a *application) chooseCopyDirectory() {
	paths, err := a.openFileDialog(mygo.OpenDialogOptions{Parent: a.window, Title: tr("选择副本目录"), Directory: true, DefaultPath: a.storagePath()})
	if err != nil {
		a.note(err.Error())
		return
	}
	if len(paths) > 0 {
		a.changeCopyDirectory(paths[0])
	}
}

func (a *application) changeCopyDirectory(dir string) {
	if a.storageBusy() {
		return
	}
	if err := a.setCopyDirectory(dir); err != nil {
		a.note(tr("无法使用此目录：") + err.Error())
		return
	}
	a.note(tr("已设置新副本的存储目录"))
}

func (a *application) drawCopyStorage(kit uikit.Kit) {
	c := ui.Current()
	storage := &a.storage
	rootKey := pathKey(a.storagePath())
	busy := a.storageBusy()
	count, other := 0, 0
	var records []fileRecord
	for _, r := range a.state.Records {
		if r.Version != "" {
			count++
			if !storage.scanned && storage.scan == nil && !storage.migrating {
				records = append(records, r)
			}
			if pathKey(storageRoot(a.statePath, r.Storage)) != rootKey {
				other++
			}
		}
	}
	a.scanCopies(records)
	settingsGroup(func() {
		kit.SettingsDataPath(c, tr("新副本存储目录"), a.storagePath, func() {
			kit.SettingsFolderAction(c, tr("选择目录…"), tr("选择副本目录"), busy).OnClick(a.chooseCopyDirectory)
		})
		kit.SettingsDataActions(c, func() {
			kit.SettingsDataAction(c, tr("恢复默认目录"), "", busy || a.state.CopyDirectory == "").OnClick(func() { a.changeCopyDirectory("") })
			if storage.migrating {
				kit.SettingsDataAction(c, tr("取消迁移"), "", false).OnClick(func() {
					if a.copyCancel != nil {
						a.copyCancel()
					}
				})
			} else if other > 0 {
				kit.SettingsDataAction(c, tr("迁移已有副本…"), "", busy).OnClick(func() { storage.confirm = true; a.invalidateShelf() })
			}
		})
		if other > 0 && !storage.migrating {
			ui.Textf(tr("另有 %d 项保存在其他目录。可继续使用，也可以迁移到上方目录。"), other).Style(s.Width(s.Fill), s.Wrap(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			kit.SettingsLabel(c, fmt.Sprintf(tr("已保留 %d 项"), count)).Style(s.Width(s.Fill), s.Wrap(true))
			amount := tr("正在统计…")
			if storage.scanned {
				amount = byteLabel(float64(storage.usage.bytes))
				if storage.usage.estimated {
					amount = tr("约 ") + amount
				}
				if storage.usage.unavailable > 0 {
					amount += fmt.Sprintf(tr("（%d 项未完整统计）"), storage.usage.unavailable)
				}
			}
			ui.Text(tr("磁盘占用")+" · "+amount).Style(s.Width(s.Fill), s.Wrap(true), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		a.glyphButton(kit, updateCopyIcon, tr("刷新磁盘占用"), false, storage.scan != nil || storage.migrating, headerButtonSize).OnClick(func() { storage.invalidate(); a.invalidateShelf() })
		a.glyphButton(kit, copyToIcon, tr("管理副本…"), false, false, headerButtonSize).OnClick(func() { a.openDetail("copies") })
	})
	if storage.status != "" {
		ui.Text(storage.status).Style(s.Width(s.Fill), s.Wrap(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(storage.status)
	}
}

func (a *application) drawMigrationConfirmation(kit uikit.Kit) {
	kit.Confirmation(ui.Current(), boundField(&a.storage.confirm), uikit.ConfirmationOptions{
		DialogViewOptions: uikit.DialogViewOptions{Title: tr("迁移已有副本"), CloseLabel: tr("取消")},
		Message:           fmt.Sprintf(tr("将 %d 项已保存的副本迁移到下列目录？"), len(a.migrationJobs())) + "\n" + a.storagePath() + "\n\n" + tr("迁移会临时占用额外空间。校验并保存成功后，旧副本会移入回收站。原件不受影响。"),
		CancelLabel:       tr("取消"), ConfirmLabel: tr("开始迁移"), Confirm: a.startMigration,
	})
}
