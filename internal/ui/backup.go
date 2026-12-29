package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

const (
	keyBackupTitle          = "backup_title"
	keyBackupPlain          = "backup_plain"
	keyBackupDAV            = "backup_dav"
	keyBackupURL            = "backup_url"
	keyBackupDirectory      = "backup_directory"
	keyBackupDeviceName     = "backup_device_name"
	keyBackupAuto           = "backup_auto"
	keyBackupEvery          = "backup_every"
	keyBackupHourly         = "backup_hourly"
	keyBackupDaily          = "backup_daily"
	keyBackupWeekly         = "backup_weekly"
	keyBackupKeep           = "backup_keep"
	keyBackupCopies         = "backup_copies"
	keyBackupDisconnect     = "backup_disconnect"
	keyBackupDisconnectHint = "backup_disconnect_hint"
	keyBackupNotConfigured  = "backup_not_configured"
	keyBackupNever          = "backup_never"
	keyBackupLatest         = "backup_latest"
	keyBackupRunning        = "backup_running"
	keyBackupComplete       = "backup_complete"
	keyBackupNow            = "backup_now"
	keyBackupRecords        = "backup_records"
	keyBackupLocal          = "backup_local"
	keyBackupLocalHint      = "backup_local_hint"
	keyBackupExport         = "backup_export"
	keyBackupImport         = "backup_import"
	backupHourly            = 1
	backupDaily             = 24
	backupWeekly            = 7 * backupDaily
	backupURLHint           = "https://dav.example.com/"
	backupSuccessDuration   = 2 * time.Second
)

type backupUI struct {
	v                        *desktopShell
	status                   *ui.Signal[app.BackupStatus]
	busy, configure, history *ui.Signal[bool]
	records                  *ui.Signal[[]app.BackupRecord]
	removing                 *ui.Signal[*app.BackupRecord]
	preview                  *ui.Signal[*app.BackupPreview]
}

func (v *desktopShell) initBackup() {
	v.backup = backupUI{
		v: v, status: ui.NewSignal(app.BackupStatus{}),
		busy: ui.NewSignal(false), configure: ui.NewSignal(false), history: ui.NewSignal(false),
		records:  ui.NewSignalFunc([]app.BackupRecord(nil), nil),
		removing: ui.NewSignal[*app.BackupRecord](nil), preview: ui.NewSignal[*app.BackupPreview](nil),
	}
	b := &v.backup
	ui.Watch(func() time.Time {
		if v.page.Get() != pageSettings || v.settingsTab.Get() != keyData {
			return time.Time{}
		}
		return v.clock.Get()
	}, func(_, _ time.Time) { b.refresh() })
	b.dialogs()
}

func (b *backupUI) settings() {
	v := b.v
	ui.Column().Style(panelStyle).Children(func() {
		ui.Row().Style(rowStyle, s.Padding(dip14, dip16)).Children(func() {
			ui.Text(v.tr(keyBackupTitle)).Style(headingStyle, s.Shrink(dip0))
			ui.Text(v.tr(keyBackupPlain)).Style(captionStyle, flexible, s.MaxLines(dip2)).TooltipTruncated()
			v.ioButton(v.tr(keyBackupSafety), func() {
				v.work(func() {
					dir, err := v.app.EnsureBackupDirectory()
					if err == nil {
						err = openLocalPath(dir)
					}
					if err != nil {
						v.report(err)
					}
				})
			}).Style(quietButtonStyle, s.TextColor(accentText), s.FontSize(fontSize12)).Disabled(b.busy)
		})
		v.preferenceRow(keyBackupDAV, b.summary, func() {
			ui.Button(v.tr(keyProxyConfigure)).Style(settingsAction).Disabled(b.busy).OnClick(func() { b.configure.Set(true) })
			disabled := func() bool { return b.disabled() || b.status.Get().Config.URL == emptyString }
			v.ioButton(v.tr(keyBackupRecords), b.list).Style(settingsAction).Disabled(disabled)
			v.feedbackButton(v.tr(keyBackupNow), func(done func(string)) {
				b.run(func() error { return v.app.BackupNow(v.ctx) }, func() { done(keyBackupComplete) })
			}).Style(settingsAction).Disabled(disabled)
		})
		v.preferenceRow(keyBackupLocal, v.tr(keyBackupLocalHint), func() {
			v.feedbackButton(v.tr(keyBackupExport), func(done func(string)) { b.export(nil, done) }).Style(settingsAction).Disabled(b.disabled)
			v.ioButton(v.tr(keyBackupImport), func() { b.inspect(nil) }).Style(settingsAction).Disabled(b.disabled)
		})
	})
}

func (b *backupUI) dialogs() {
	// Keep the active dialog mounted while its operation is in progress.
	ui.Watch(b.configure.Get, func(open, prev bool) {
		if !open && prev && b.busy.Peek() {
			b.configure.Set(true)
		}
	})
	ui.Watch(b.history.Get, func(open, prev bool) {
		if !open && prev {
			if b.busy.Peek() {
				b.history.Set(true)
				return
			}
			b.records.Set(nil)
		}
	})
	ui.Watch(b.preview.Get, func(p, prev *app.BackupPreview) {
		if p == nil && prev != nil && b.busy.Peek() {
			b.preview.Set(prev)
		}
	})
	ui.Watch(b.removing.Get, func(r, prev *app.BackupRecord) {
		if r == nil && prev != nil && b.busy.Peek() {
			b.removing.Set(prev)
		}
	})
	ui.Dialog(b.configure, b.configDialog)
	ui.Dialog(b.history, b.historyDialog)
	ui.DialogFor(b.preview, b.restoreDialog)
	ui.DialogFor(b.removing, b.deleteDialog)
}

func (b *backupUI) refresh() {
	if b.v.app != nil {
		b.status.Set(b.v.app.BackupStatus())
	}
}

func (b *backupUI) disabled() bool { return b.busy.Get() || b.status.Get().Busy }

func (b *backupUI) summary() string {
	v, status := b.v, b.status.Get()
	switch {
	case status.Busy:
		return v.tr(keyBackupRunning)()
	case status.Problem != emptyString:
		return v.tr(status.Problem)()
	case status.Config.URL == emptyString:
		return v.tr(keyBackupNotConfigured)()
	case status.LastSuccess.IsZero():
		return v.tr(keyBackupNever)()
	default:
		return fmt.Sprintf(v.tr(keyBackupLatest)(), date(status.LastSuccess))
	}
}

// Workers own file, credential and WebDAV operations. Only the UI thread
// changes signals or shows localized outcomes, even after a canceled dialog.
func (b *backupUI) run(work func() error, success func()) {
	v := b.v
	if b.busy.Peek() || v.app == nil {
		return
	}
	b.busy.Set(true)
	v.work(func() {
		err := work()
		v.post(func() {
			b.busy.Set(false)
			b.refresh()
			if err != nil {
				v.alert(v.tr(app.BackupErrorKey(err))())
				return
			}
			success()
		})
	})
}

func (b *backupUI) panel(panel ui.Element, title string, closeDialog func()) {
	v := b.v
	motion := s.Of()
	if !v.window.Preferences().ReduceMotion {
		motion = detailMotion
	}
	panel.Style(v.readingDialog(motion), s.Width(dip680), s.MaxWidth(dip680))
	line(func() {
		ui.Text(v.tr(title)).Style(dialogTitleStyle, flexible)
		iconButton(iconClose, v.tr(keyReleaseClose), closeDialog).Disabled(b.busy)
	})
}

func (v *desktopShell) backupTestButton(run func(passed func())) ui.Element {
	result, done := v.buttonResultFor(backupSuccessDuration)
	connected := func() bool { return result.Get() == keyProxyPassed }
	return v.actionButton(emptyString, v.tr(keyProxyTest), func() {
		done(emptyString)
		run(func() { done(keyProxyPassed) })
	}, result).Style(controlStyle, s.When(connected, tinted, s.TextColor(onInverse),
		s.Background(s.Palette.Success), s.Hover(s.Background(s.Palette.Success)), s.Pressed(s.Background(s.Palette.Success))))
}

func (b *backupUI) configDialog(panel ui.Element) {
	v := b.v
	current := b.status.Peek().Config
	url, username, password := ui.NewSignal(current.URL), ui.NewSignal(current.Username), ui.NewSignal(emptyString)
	dir, device := ui.NewSignal(current.Directory), ui.NewSignal(current.DeviceName)
	auto, interval, keep := ui.NewSignal(current.Auto), ui.NewSignal(current.IntervalHours), ui.NewSignal(current.Keep)
	closeDialog := func() { b.configure.Set(false) }
	b.panel(panel, keyBackupDAV, closeDialog)
	ui.OnCleanup(func() { password.Set(emptyString) })
	config := func() app.BackupConfig {
		return app.BackupConfig{URL: strings.TrimSpace(url.Peek()), Username: strings.TrimSpace(username.Peek()), Directory: strings.TrimSpace(dir.Peek()), DeviceName: strings.TrimSpace(device.Peek()), DeviceID: current.DeviceID, Auto: auto.Peek(), IntervalHours: interval.Peek(), Keep: keep.Peek()}
	}
	field := func(key string, value *ui.Signal[string], hint func() string) {
		ui.Column().Style(flexible, s.Gap(dip6)).Children(func() {
			ui.Text(v.tr(key)).Style(labelStyle)
			input := ui.TextInput(value)
			input.Label(v.tr(key)).Style(searchStyle, s.Width(s.Fill)).Disabled(b.busy)
			if hint != nil {
				input.Placeholder(hint)
			}
			if value == password {
				input.Password(true)
			}
			if value == url || value == username {
				input.OnChange(func() { password.Set(emptyString) })
			}
		})
	}
	scrollView().Style(v.readingBody(dip136), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(dip12), s.Padding(dip4, dip12, dip4, dip4)).Children(func() {
			line(func() { field(keyBackupURL, url, func() string { return backupURLHint }) })
			line(func() {
				field(keyProxyUser, username, nil)
				field(keyProxyPassword, password, func() string {
					if b.status.Get().HasPassword && strings.TrimSpace(url.Get()) == current.URL && strings.TrimSpace(username.Get()) == current.Username {
						return v.tr(keyProxySavedLogin)()
					}
					return emptyString
				})
			})
			line(func() {
				field(keyBackupDirectory, dir, nil)
				field(keyBackupDeviceName, device, nil)
			})
			v.switchRow(keyBackupAuto, v.tr(keyBackupPlain), auto).Disabled(b.busy)
			line(func() {
				ui.Text(v.tr(keyBackupEvery)).Style(labelStyle)
				choiceSelect(v, interval, app.BackupIntervals(), keyBackupEvery, b.intervalLabel).Disabled(func() bool { return b.busy.Get() || !auto.Get() })
				space()
				ui.Text(v.tr(keyBackupKeep)).Style(labelStyle)
				choiceSelect(v, keep, app.BackupRetentionCounts(), keyBackupKeep, func(n int) string { return fmt.Sprintf(v.tr(keyBackupCopies)(), n) }).Disabled(b.busy)
			})
		})
	})
	confirm := ui.NewSignal(false)
	save := func(c app.BackupConfig, secret string) {
		b.run(func() error { return v.app.SaveBackupConfig(v.ctx, c, secret) }, func() {
			b.records.Set(nil)
			closeDialog()
			v.notice(keySubSaved)
		})
	}
	ui.Show(confirm.Get, func() {
		line(func() {
			ui.Text(v.tr(keyBackupDisconnectHint)).Style(captionStyle, flexible)
			ui.Button(v.tr(keyCancel)).Style(controlStyle).OnClick(func() { confirm.Set(false) }).Disabled(b.busy).AutoFocus()
			v.ioButton(v.tr(keyBackupDisconnect), func() { save(app.BackupConfig{}, emptyString) }).Style(controlStyle, s.TextColor(s.Palette.Danger)).Disabled(b.disabled)
		})
	}, func() {
		line(func() {
			if current.URL != emptyString {
				ui.Button(v.tr(keyBackupDisconnect)).Style(quietButtonStyle, s.TextColor(s.Palette.Danger)).Disabled(b.disabled).OnClick(func() { confirm.Set(true) })
			}
			space()
			disabled := func() bool { return b.disabled() || strings.TrimSpace(url.Get()) == emptyString }
			v.backupTestButton(func(passed func()) {
				c, secret := config(), password.Peek()
				b.run(func() error { return v.app.TestBackup(v.ctx, c, secret) }, passed)
			}).Disabled(disabled)
			v.ioButton(v.tr(keyProxySave), func() { save(config(), password.Peek()) }).Style(primaryStyle).Disabled(disabled)
		})
	})
}

func (b *backupUI) intervalLabel(n int) string {
	switch n {
	case backupHourly:
		return b.v.tr(keyBackupHourly)()
	case backupDaily:
		return b.v.tr(keyBackupDaily)()
	case backupWeekly:
		return b.v.tr(keyBackupWeekly)()
	default:
		return fmt.Sprintf(b.v.tr(keyIntervalHours)(), n)
	}
}
