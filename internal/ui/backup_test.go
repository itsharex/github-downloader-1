package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/zalando/go-keyring"
)

const (
	backupTestURL        = "https://example.test/dav"
	backupTestURLChanged = "https://new.example.test/dav"
	backupTestUser       = "test-user"
	backupTestSecret     = "test-credential"
	backupTestDevice     = "办公电脑"
	backupTestOther      = "家中电脑"
	backupTestDeviceID   = "abcd12"
	backupTestOtherID    = "bcda34"
	backupTestSaveName   = "library" + app.BackupExtension
	backupTestError      = "backup_error_auth"
)

func backupApp(t *testing.T) *app.App {
	t.Helper()
	a, err := app.Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	})
	return a
}

func backupFixture(t *testing.T, lang string) (*ui.Tester, *desktopShell) {
	t.Helper()
	tt, v := shellWithTheme(t, lang == languageEnglish)
	tt.SetReduceMotion(true)
	v.app, v.ctx = backupApp(t), t.Context()
	v.post = func(f func()) { f() }
	v.background = func(f func()) { f() }
	v.report = func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	v.language.Set(lang)
	v.openSettings(keyData)
	tt.Frame()
	tt.Frame()
	return tt, v
}

func TestBackupConnectionFeedback(t *testing.T) {
	light, dark := themes()
	for _, theme := range []*ui.Theme{light, dark} {
		var v *desktopShell
		var passed func()
		tt := ui.NewTester(func() {
			v = &desktopShell{language: ui.NewSignal(languageChinese), window: ui.Current()}
			v.window.SetTheme(theme)
			v.backupTestButton(func(done func()) { passed = done })
		}, testDIP200, testDIP72)
		t.Cleanup(tt.Close)
		tt.Advance(time.Second)
		label, success := v.tr(keyProxyTest)(), v.tr(keyProxyPassed)()
		before, ok := tt.Find(label)
		if !ok {
			t.Fatal(tt.Texts())
		}
		green := func() bool {
			pixel := tt.Image().RGBAAt(int(before.Center().X), int(before.Y+dip5))
			return pixel.G > pixel.R && pixel.G > pixel.B
		}
		click(t, tt, label)
		tt.Advance(time.Second)
		if passed == nil || green() || tt.HasText(success) {
			t.Fatal(tt.Texts())
		}
		passed()
		tt.Frame()
		tt.Advance(testSeconds2*time.Second - testMilliseconds100*time.Millisecond)
		menuPreview(t, tt, fmt.Sprintf(backupFeedbackPreview, theme == dark))
		if !green() || !tt.HasText(success) {
			t.Fatal(tt.Texts())
		}
		tt.Advance(testMilliseconds100 * time.Millisecond)
		tt.Advance(testMilliseconds200 * time.Millisecond)
		if after, found := tt.Find(label); !found || after != before || green() || tt.HasText(success) {
			t.Fatal(before, after, tt.Texts())
		}
	}
}

const backupFeedbackPreview = "backup-connected-dark-%t"

func TestBackupConfiguration(t *testing.T) {
	keyring.MockInit()
	for _, lang := range []string{languageChinese, languageEnglish} {
		tt, v := backupFixture(t, lang)
		tt.Resize(testDIP820, testDIP600)
		tt.SetScale(testRatio1p5)
		tt.Frame()
		tt.Frame()
		_, toggle := tt.AccessByRole(ui.RoleButton, v.tr(keyBackupTitle)())
		if toggle || !tt.HasExactText(v.tr(keyBackupTitle)()) || !tt.HasExactText(v.tr(keyBackupPlain)()) ||
			!tt.HasExactText(v.tr(keyBackupNotConfigured)()) || !tt.HasExactText(v.tr(keyBackupImport)()) {
			t.Fatal(lang, tt.Texts())
		}
		menuPreview(t, tt, t.Name()+hyphen+lang+hyphen+keyBackupTitle)
		click(t, tt, v.tr(keyProxyConfigure)())
		set := func(key, value string) {
			t.Helper()
			click(t, tt, v.tr(key)())
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(value)
			tt.Frame()
		}
		set(keyBackupURL, backupTestURL)
		set(keyProxyUser, backupTestUser)
		set(keyProxyPassword, backupTestSecret)
		set(keyBackupDeviceName, backupTestDevice)
		click(t, tt, v.tr(keyBackupAuto)())
		click(t, tt, v.tr(keyBackupEvery)())
		click(t, tt, v.tr(keyBackupWeekly)())
		click(t, tt, v.tr(keyBackupKeep)())
		options := app.BackupRetentionCounts()
		keep := options[len(options)-lastIndexOffset]
		click(t, tt, fmt.Sprintf(v.tr(keyBackupCopies)(), keep))
		menuPreview(t, tt, t.Name()+hyphen+lang)
		if v.app.BackupStatus().Config.Auto || tt.HasExactText(backupTestSecret) {
			t.Fatal(lang)
		}
		click(t, tt, v.tr(keyProxySave)())
		status := v.app.BackupStatus()
		if v.backup.configure.Peek() || !status.HasPassword || status.Config.URL != backupTestURL || status.Config.DeviceName != backupTestDevice || !status.Config.Auto || status.Config.IntervalHours != backupWeekly || status.Config.Keep != keep {
			t.Fatal(lang, status.Config, tt.Texts())
		}
		click(t, tt, v.tr(keyProxyConfigure)())
		set(keyBackupURL, backupTestURLChanged)
		click(t, tt, v.tr(keyProxySave)())
		if v.app.BackupStatus().Config.URL != backupTestURL || !v.backup.configure.Peek() {
			t.Fatal(lang)
		}
		click(t, tt, v.tr(keyBackupDisconnect)())
		click(t, tt, v.tr(keyBackupDisconnect)())
		if v.app.BackupStatus().HasPassword || v.app.BackupStatus().Config.URL != emptyString {
			t.Fatal(lang)
		}
	}
}

func TestBackupRecords(t *testing.T) {
	tt, v := backupFixture(t, languageEnglish)
	b := &v.backup
	records := []app.BackupRecord{
		{DeviceID: backupTestDeviceID, DeviceName: backupTestDevice, Created: time.Now(), Manual: true, Name: testA},
		{DeviceID: backupTestOtherID, DeviceName: backupTestOther, Created: time.Now(), Name: testB},
	}
	b.records.Set(records)
	b.history.Set(true)
	tt.Frame()
	tt.Frame()
	menuPreview(t, tt, t.Name())
	click(t, tt, v.tr(keyBackupFilter)())
	click(t, tt, backupTestOther+doubleSpace+backupTestOtherID)
	if tt.HasExactText(backupTestDevice) || !tt.HasExactText(backupTestOther) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyBackupDelete)())
	if r := b.removing.Peek(); r == nil || r.DeviceID != backupTestOtherID {
		t.Fatal(r)
	}
	click(t, tt, v.tr(keyCancel)())
	if !b.history.Peek() || b.removing.Peek() != nil || !slices.Equal(records, b.records.Peek()) {
		t.Fatal(b.records.Peek())
	}
	tt.KeyPress(noModifiers, ui.KeyEscape)
	tt.Frame()
	b.status.Set(app.BackupStatus{Problem: backupTestError})
	tt.Frame()
	if b.history.Peek() || !tt.HasExactText(v.tr(backupTestError)()) {
		t.Fatal(tt.Texts())
	}
}

func TestBackupRestore(t *testing.T) {
	ctx := t.Context()
	source := backupApp(t)
	category, err := source.Library.SaveCategory(ctx, store.Category{Name: sampleTools})
	if err != nil {
		t.Fatal(err)
	}
	id, err := source.Store.AddRepository(ctx, testJqlangJq, sampleID1, category.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Library.SaveAppOrder(ctx, []int64{id}); err != nil {
		t.Fatal(err)
	}
	source.SetBackupOrder(keyByCustom)
	prefs := source.Preferences()
	prefs.CompactMarket = true
	if err := source.Save(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), backupTestSaveName)
	if err := source.ExportBackup(ctx, file); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lang    string
		replace bool
	}{{languageChinese, false}, {languageChinese, true}, {languageEnglish, true}} {
		replace := tc.replace
		tt, v := backupFixture(t, tc.lang)
		local, err := v.app.Store.AddRepository(ctx, testOwner1LocalSend, sampleID2, uncategorizedID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := v.app.Library.SaveCategory(ctx, store.Category{Name: backupTestOther}); err != nil {
			t.Fatal(err)
		}
		p, err := v.app.PreviewBackup(ctx, file, nil)
		if err != nil {
			t.Fatal(err)
		}
		v.backup.preview.Set(p)
		tt.Frame()
		if !tt.Checked(v.tr(keyBackupMerge)()) || tt.Checked(v.tr(keyBackupPrefs)()) {
			t.Fatal(tt.Texts())
		}
		if replace {
			click(t, tt, v.tr(keyBackupReplace)())
			click(t, tt, v.tr(keyBackupPrefs)())
			if !tt.HasExactText(fmt.Sprintf(v.tr(keyBackupRemoved)(), singleItem, singleItem)) {
				t.Fatal(tt.Texts())
			}
			menuPreview(t, tt, t.Name()+hyphen+tc.lang)
		}
		click(t, tt, v.tr(keyBackupConfirm)())
		tt.Frame()
		l, err := v.app.Store.BackupLibrary(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if v.backup.preview.Peek() != nil || !slices.Equal(v.categories.list.Peek(), l.Categories) || !slices.Equal(v.categories.customOrder.Peek(), l.Order) || v.prefs.Peek().CompactMarket != replace || (v.categories.sortBy.Peek() == keyByCustom) != replace {
			t.Fatal(replace, tt.Texts())
		}
		if slices.ContainsFunc(l.Entries, func(e store.BackupEntry) bool { return e.ID == local }) == replace {
			t.Fatal(l.Entries)
		}
	}
}
