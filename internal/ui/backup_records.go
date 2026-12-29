package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	keyBackupFilter       = "backup_filter"
	keyBackupAll          = "backup_all"
	keyBackupManual       = "backup_manual"
	keyBackupScheduled    = "backup_scheduled"
	keyBackupEmpty        = "backup_empty"
	keyBackupRestore      = "backup_restore"
	keyBackupDelete       = "backup_delete"
	keyBackupDeleteHint   = "backup_delete_hint"
	keyBackupRestoreTitle = "backup_restore_title"
	keyBackupCounts       = "backup_counts"
	keyBackupChanges      = "backup_changes"
	keyBackupRemoved      = "backup_removed"
	keyBackupMerge        = "backup_merge"
	keyBackupMergeHint    = "backup_merge_hint"
	keyBackupReplace      = "backup_replace"
	keyBackupReplaceHint  = "backup_replace_hint"
	keyBackupPrefs        = "backup_prefs"
	keyBackupConfirm      = "backup_confirm"
	keyBackupRestored     = "backup_restored"
	keyBackupReload       = "backup_reload"
	keyBackupSafety       = "backup_safety"
	backupExportName      = "GitTrove-20060102-150405" + app.BackupExtension
	backupIDLength        = 6
	backupDeviceLength    = 18
)

func (b *backupUI) list() {
	var records []app.BackupRecord
	b.run(func() error {
		var err error
		records, err = b.v.app.BackupRecords(b.v.ctx)
		return err
	}, func() {
		b.records.Set(records)
		b.history.Set(true)
	})
}

func (b *backupUI) historyDialog(panel ui.Element) {
	v := b.v
	b.panel(panel, keyBackupRecords, func() { b.history.Set(false) })
	panel.Style(s.Height(func() float32 { return min(dip520, readingHeight(v.viewport.Get())) }))
	selected := ui.NewSignal(emptyString)
	line(func() {
		ui.Dynamic(func() {
			devices := []string{emptyString}
			names := make(map[string]string)
			for _, item := range b.records.Get() {
				if _, seen := names[item.DeviceID]; !seen {
					devices = append(devices, item.DeviceID)
					name := []rune(item.DeviceName)
					if len(name) > backupDeviceLength {
						name = append(name[:backupDeviceLength], []rune(ellipsis)...)
					}
					names[item.DeviceID] = string(name) + doubleSpace + item.DeviceID[:min(backupIDLength, len(item.DeviceID))]
				}
			}
			if _, found := names[selected.Peek()]; !found {
				selected.Set(emptyString)
			}
			choiceSelect(v, selected, devices, keyBackupFilter, func(id string) string {
				if id == emptyString {
					return v.tr(keyBackupAll)()
				}
				return names[id]
			}).Disabled(b.busy)
		})
		space()
		v.ioButton(v.tr(keyRefreshPage), b.list).Style(settingsAction).Disabled(b.disabled)
	})
	preferenceDivider()
	rows := ui.NewMemoFunc(func() []app.BackupRecord {
		records, id := b.records.Get(), selected.Get()
		if id == emptyString {
			return records
		}
		var matches []app.BackupRecord
		for _, r := range records {
			if r.DeviceID == id {
				matches = append(matches, r)
			}
		}
		return matches
	}, slices.Equal[[]app.BackupRecord])
	list := ui.List(rows.Get, func(r app.BackupRecord) app.BackupRecord { return r }, func(r app.BackupRecord, _ ui.ListRow) {
		line(func() {
			ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
				ui.Text(r.DeviceName).Style(labelStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
				ui.Text(func() string {
					kind := keyBackupScheduled
					if r.Manual {
						kind = keyBackupManual
					}
					return strings.Join([]string{date(r.Created), v.tr(kind)(), size(r.Size)}, doubleSpace)
				}).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
			})
			v.feedbackButton(v.tr(keyDownload), func(done func(string)) { b.export(&r, done) }).Style(settingsAction).Disabled(b.disabled)
			v.ioButton(v.tr(keyBackupRestore), func() { b.inspect(&r) }).Style(settingsAction).Disabled(b.disabled)
			iconButton(iconDeleteBin, v.tr(keyBackupDelete), func() { b.removing.Set(&r) }).Style(s.TextColor(s.Palette.Danger)).Disabled(b.disabled)
		})
	}).EstimatedRowHeight(dip66).RowStyle(s.Of(s.Padding(dip10, dip8), s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)))).Style(pageFill, insetScrollStyle, s.Background(s.Transparent))
	verticalScroll(list.Element)
	empty := func() bool { return len(rows.Get()) == emptyCount }
	list.Hidden(empty)
	ui.Show(empty, func() { ui.Text(v.tr(keyBackupEmpty)).Style(captionStyle, s.AlignSelf(s.Center), s.Padding(dip20)) })
}

func (b *backupUI) deleteDialog(r *app.BackupRecord, panel ui.Element) {
	v := b.v
	v.categories.dialog(panel, keyBackupDelete)
	ui.Text(func() string { return fmt.Sprintf(v.tr(keyBackupDeleteHint)(), r.DeviceName, date(r.Created)) }).Style(bodyStyle, s.Width(s.Fill))
	line(func() {
		space()
		dialogActions(func() {
			ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(b.busy).OnClick(func() { b.removing.Set(nil) }).AutoFocus()
		}, func() {
			v.ioButton(v.tr(keyBackupDelete), func() {
				b.run(func() error { return v.app.DeleteBackup(v.ctx, *r) }, func() {
					b.removing.Set(nil)
					records := slices.Clone(b.records.Peek())
					b.records.Set(slices.DeleteFunc(records, func(item app.BackupRecord) bool { return item.DeviceID == r.DeviceID && item.Name == r.Name }))
				})
			}).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(b.disabled)
		})
	})
}

func (b *backupUI) filters() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: b.v.tr(keyBackupTitle)(), Extensions: []string{strings.TrimPrefix(app.BackupExtension, dot)}}}
}

// Native save dialogs own overwrite confirmation. Never change the selected
// destination after the user has confirmed it.
func (b *backupUI) export(remote *app.BackupRecord, done func(string)) {
	v := b.v
	title, filters := v.tr(keyBackupExport)(), b.filters()
	if remote != nil {
		title = v.tr(keyDownload)()
	}
	chosen := false
	b.run(func() error {
		stamp := time.Now()
		if remote != nil {
			stamp = remote.Created.Local()
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: *v.win, Title: title, Filters: filters, DefaultPath: stamp.Format(backupExportName), CreateDirectories: true})
		if err != nil || path == emptyString {
			return err
		}
		chosen = true
		if remote != nil {
			return v.app.DownloadBackup(v.ctx, *remote, path)
		}
		return v.app.ExportBackup(v.ctx, path)
	}, func() {
		if chosen {
			done(keySubSaved)
		}
	})
}

func (b *backupUI) inspect(remote *app.BackupRecord) {
	v := b.v
	title, filters := v.tr(keyBackupImport)(), b.filters()
	var preview *app.BackupPreview
	b.run(func() error {
		var path string
		if remote == nil {
			files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: *v.win, Title: title, Filters: filters})
			if err != nil || len(files) == emptyCount {
				return err
			}
			path = files[firstIndex]
		}
		var err error
		preview, err = v.app.PreviewBackup(v.ctx, path, remote)
		return err
	}, func() { b.preview.Set(preview) })
}

func (b *backupUI) restoreDialog(p *app.BackupPreview, panel ui.Element) {
	v := b.v
	closeDialog := func() { b.preview.Set(nil) }
	b.panel(panel, keyBackupRestoreTitle, closeDialog)
	choice := ui.NewSignal(keyBackupMerge)
	prefs := ui.NewSignal(false)
	replace := func() bool { return choice.Get() == keyBackupReplace }
	line(func() {
		ui.Text(p.DeviceName).Style(labelStyle, flexible, s.SingleLine(true)).TooltipTruncated()
		ui.Text(date(p.Created)).Style(captionStyle)
	})
	ui.Text(func() string { return fmt.Sprintf(v.tr(keyBackupCounts)(), p.Apps, p.Categories) }).Style(bodyStyle)
	preferenceDivider()
	ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(recessed, s.Gap(dip2), s.Padding(dip2), s.Radius(dip9), s.AlignSelf(s.Start)).Disabled(b.busy).Children(func() {
		v.tabStrip([]string{keyBackupMerge, keyBackupReplace}, choice, compactTabs)
	})
	ui.Text(func() string {
		if replace() {
			return v.tr(keyBackupReplaceHint)()
		}
		return v.tr(keyBackupMergeHint)()
	}).Style(captionStyle, s.Width(s.Fill))
	ui.Text(func() string {
		counts := p.Merge
		if replace() {
			counts = p.Replace
		}
		return fmt.Sprintf(v.tr(keyBackupChanges)(), counts.Added, counts.Existing, counts.NewCategories)
	}).Style(bodyStyle, s.Width(s.Fill))
	ui.Show(replace, func() {
		ui.Text(func() string {
			return fmt.Sprintf(v.tr(keyBackupRemoved)(), p.Replace.Removed, p.Replace.RemovedCategories)
		}).Style(labelStyle, s.TextColor(s.Palette.Danger), s.Width(s.Fill))
	})
	ui.Checkbox(prefs, emptyString).Label(v.tr(keyBackupPrefs)).Disabled(b.busy).Children(func() { ui.Text(v.tr(keyBackupPrefs)).Style(bodyStyle) })
	line(func() {
		space()
		dialogActions(func() {
			ui.Button(v.tr(keyCancel)).Style(controlStyle).Disabled(b.busy).OnClick(closeDialog).AutoFocus()
		}, func() {
			v.ioButton(v.tr(keyBackupConfirm), func() { b.restore(p, replace(), prefs.Peek()) }).Style(primaryStyle).Disabled(func() bool { return b.disabled() || v.saving.Get() || v.categories.busy.Get() })
		})
	})
}

func (b *backupUI) restore(p *app.BackupPreview, replace, prefs bool) {
	v := b.v
	var categories []store.Category
	var order []int64
	var reloadErr error
	b.run(func() error {
		if err := v.app.RestoreBackup(v.ctx, p, replace, prefs); err != nil {
			return err
		}
		categories, reloadErr = v.app.Library.Categories(v.ctx)
		if reloadErr == nil {
			order, reloadErr = v.app.Library.AppOrder(v.ctx)
		}
		return nil
	}, func() {
		b.preview.Set(nil)
		b.history.Set(false)
		a := &v.categories
		a.revision.Add(revisionStep)
		a.selected.Clear()
		a.choose(allCategories)
		a.clearSearch()
		clear(a.drafts)
		if reloadErr == nil {
			a.list.Set(categories)
			a.customOrder.Set(order)
		}
		if replace || p.Merge.Existing+p.Replace.Removed == emptyCount {
			a.sortBy.Set(p.Order)
		}
		if prefs {
			v.applyPreferences(v.app.Preferences(), nil)
		}
		v.app.Library.Notify()
		v.readUsage()
		if reloadErr != nil {
			v.alert(v.tr(keyBackupReload)())
			return
		}
		v.notice(keyBackupRestored)
	})
}
