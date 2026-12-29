package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/backupdav"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/zalando/go-keyring"
)

const (
	backupTestURL                       = "https://backup.example.test/dav"
	backupOtherURL                      = "https://other.example.test/dav"
	backupOtherDevice                   = "abcdef0123456789abcdef0123456789"
	backupTestUser                      = "backup-user"
	backupTestPassword                  = "not-a-real-webdav-password"
	backupTestRepo                      = "sample/backup"
	backupTestLocal                     = "another/local"
	backupTestID                        = 12345
	backupLocalID                       = 67890
	backupTestName                      = "transfer"
	backupLocalName                     = "local"
	backupTabbedName                    = "Build\tTools"
	backupTestOrder                     = "by_custom"
	backupTestPath                      = "export" + BackupExtension
	backupFuture       backupProtection = "future"
	backupTestInvalid                   = "bad data"
	backupTestCache                     = "machine-only-cache"
	backupWrongDigest                   = "invalid-checksum"
	backupLibraryField                  = "Library"
	backupContentField                  = "Content"
	backupWait                          = 5 * time.Second
)

func backupFixture(t *testing.T) *App {
	t.Helper()
	a, err := Open(t.Context(), t.TempDir(), false)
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
func mustBackup(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func seedBackup(t *testing.T, a *App, repo string, id int64, name string) int64 {
	t.Helper()
	ctx := t.Context()
	c, err := a.Library.SaveCategory(ctx, store.Category{Name: name})
	mustBackup(t, err)
	entry, err := a.Store.AddRepository(ctx, repo, id, c.ID, nil)
	mustBackup(t, err)
	mustBackup(t, a.Store.SetPinned(ctx, entry, true))
	mustBackup(t, a.Library.SaveAppOrder(ctx, []int64{entry}))
	a.SetBackupOrder(backupTestOrder)
	return entry
}

func TestBackupLocalRoundTrip(t *testing.T) {
	ctx := t.Context()
	src, dst := backupFixture(t), backupFixture(t)
	seedBackup(t, src, backupTestRepo, backupTestID, backupTestName)
	seedBackup(t, dst, backupTestLocal, backupLocalID, backupLocalName)
	from := src.Preferences()
	from.Language = languageEnglish
	from.CompactMarket = true
	from.Directory = t.TempDir()
	from.PauseSubscriptions = true
	mustBackup(t, src.Save(ctx, from))
	saved := dst.Preferences()
	saved.Directory = t.TempDir()
	mustBackup(t, dst.Save(ctx, saved))
	file := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, src.ExportBackup(ctx, file))
	p, err := dst.PreviewBackup(ctx, file, nil)
	mustBackup(t, err)
	if p.Order != backupTestOrder || p.Apps != singleItem || p.Merge.Added != singleItem || p.Merge.Removed != emptyCount || p.Replace.Removed != singleItem || p.Merge.NewCategories != singleItem {
		t.Fatal(p)
	}
	mustBackup(t, os.Remove(file)) // Confirmation is bound to what was previewed.
	mustBackup(t, dst.RestoreBackup(ctx, p, true, true))
	lib, err := dst.Store.BackupLibrary(ctx)
	mustBackup(t, err)
	if len(lib.Entries) != singleItem || lib.Entries[firstIndex].RepositoryID != backupTestID || !lib.Entries[firstIndex].Pinned || len(lib.Order) != singleItem || lib.Order[firstIndex] != lib.Entries[firstIndex].ID {
		t.Fatal(lib)
	}
	if got := dst.Preferences(); got.Directory != saved.Directory || got.PauseSubscriptions || !got.CompactMarket || got.Language != languageEnglish {
		t.Fatal(got)
	}
	files, err := os.ReadDir(dst.BackupDirectory())
	mustBackup(t, err)
	if len(files) != singleItem {
		t.Fatal(files)
	}
	rollback, err := dst.PreviewBackup(ctx, filepath.Join(dst.BackupDirectory(), files[firstIndex].Name()), nil)
	mustBackup(t, err)
	mustBackup(t, dst.RestoreBackup(ctx, rollback, true, true))
	lib, err = dst.Store.BackupLibrary(ctx)
	mustBackup(t, err)
	if len(lib.Entries) != singleItem || lib.Entries[firstIndex].RepositoryID != backupLocalID || dst.Preferences().Language != saved.Language {
		t.Fatal(lib)
	}
	mustBackup(t, src.ExportBackup(ctx, file))
	p, err = dst.PreviewBackup(ctx, file, nil)
	mustBackup(t, err)
	mustBackup(t, dst.RestoreBackup(ctx, p, false, false))
	lib, err = dst.Store.BackupLibrary(ctx)
	mustBackup(t, err)
	if len(lib.Entries) != p.Apps+singleItem || dst.Preferences().Language != saved.Language {
		t.Fatal(lib)
	}
	if err = dst.RestoreBackup(ctx, p, true, true); !errors.Is(err, store.ErrBackupConflict) {
		t.Fatal(err)
	}
}

func TestBackupPreviewEmptyCategoryRemoval(t *testing.T) {
	a := backupFixture(t)
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, a.ExportBackup(ctx, file))
	_, err := a.Library.SaveCategory(ctx, store.Category{Name: backupLocalName})
	mustBackup(t, err)
	p, err := a.PreviewBackup(ctx, file, nil)
	mustBackup(t, err)
	if p.Merge != (store.RestoreCounts{}) || p.Replace != (store.RestoreCounts{RemovedCategories: singleItem}) {
		t.Fatal(p.Merge, p.Replace)
	}
	mustBackup(t, a.RestoreBackup(ctx, p, true, false))
	categories, err := a.Library.Categories(ctx)
	mustBackup(t, err)
	if len(categories) != p.Categories {
		t.Fatal(categories)
	}
}

func TestBackupCategoryWithTabAndSafetySnapshot(t *testing.T) {
	a := backupFixture(t)
	ctx := t.Context()
	before := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, a.ExportBackup(ctx, before))
	_, err := a.Library.SaveCategory(ctx, store.Category{Name: backupTabbedName})
	mustBackup(t, err)
	mustBackup(t, a.ExportBackup(ctx, filepath.Join(t.TempDir(), backupTestPath)))
	p, err := a.PreviewBackup(ctx, before, nil)
	mustBackup(t, err)
	mustBackup(t, a.RestoreBackup(ctx, p, true, false))
	files, err := os.ReadDir(a.BackupDirectory())
	mustBackup(t, err)
	if len(files) != singleItem {
		t.Fatal(files)
	}
	safety, err := a.PreviewBackup(ctx, filepath.Join(a.BackupDirectory(), files[firstIndex].Name()), nil)
	mustBackup(t, err)
	mustBackup(t, a.RestoreBackup(ctx, safety, true, false))
	categories, err := a.Library.Categories(ctx)
	mustBackup(t, err)
	for _, c := range categories {
		if c.Name == backupTabbedName {
			return
		}
	}
	t.Fatal(categories)
}

func TestBackupSafetyFileAndStalePreferences(t *testing.T) {
	src, dst := backupFixture(t), backupFixture(t)
	ctx := t.Context()
	seedBackup(t, src, backupTestRepo, backupTestID, backupTestName)
	file := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, src.ExportBackup(ctx, file))
	p, err := dst.PreviewBackup(ctx, file, nil)
	mustBackup(t, err)
	prefs := dst.Preferences()
	prefs.CompactLibrary = true
	mustBackup(t, dst.Save(ctx, prefs))
	if err = dst.RestoreBackup(ctx, p, true, true); !errors.Is(err, store.ErrBackupConflict) {
		t.Fatal(err)
	}
	other := backupFixture(t)
	p, err = other.PreviewBackup(ctx, file, nil)
	mustBackup(t, err)
	mustBackup(t, os.WriteFile(other.BackupDirectory(), nil, privateFileMode))
	if err = other.RestoreBackup(ctx, p, true, false); !errors.Is(err, errBackupFile) {
		t.Fatal(err)
	}
	lib, err := other.Store.BackupLibrary(ctx)
	mustBackup(t, err)
	if len(lib.Entries) != emptyCount {
		t.Fatal(lib)
	}
}

func unpackTestBackup(t *testing.T, data []byte) backupEnvelope {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(data))
	mustBackup(t, err)
	raw, err := io.ReadAll(r)
	mustBackup(t, err)
	mustBackup(t, r.Close())
	var e backupEnvelope
	mustBackup(t, json.Unmarshal(raw, &e))
	return e
}
func packTestBackup(t *testing.T, e backupEnvelope) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	mustBackup(t, json.NewEncoder(w).Encode(e))
	mustBackup(t, w.Close())
	return buf.Bytes()
}

func TestBackupValidationAndPrivacy(t *testing.T) {
	keyring.MockInit()
	a := backupFixture(t)
	ctx := t.Context()
	configureBackup(t, a)
	p := a.Preferences()
	p.Directory = filepath.Join(t.TempDir(), backupTestCache)
	mustBackup(t, a.Save(ctx, p))
	file := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, a.ExportBackup(ctx, file))
	data, err := os.ReadFile(file)
	mustBackup(t, err)
	envelope := unpackTestBackup(t, data)
	for _, forbidden := range []string{backupTestCache, backupTestPassword, backupTestUser, backupTestURL, a.backup.current.Load().Credential} {
		if bytes.Contains(envelope.Payload, []byte(forbidden)) {
			t.Fatal(backupTestInvalid)
		}
	}
	for _, change := range []func(*backupEnvelope){
		func(e *backupEnvelope) { e.Version++ },
		func(e *backupEnvelope) { e.Protection = backupFuture },
		func(e *backupEnvelope) { e.SHA256 = backupWrongDigest },
		func(e *backupEnvelope) {
			var fields, content map[string]json.RawMessage
			mustBackup(t, json.Unmarshal(e.Payload, &fields))
			mustBackup(t, json.Unmarshal(fields[backupContentField], &content))
			delete(content, backupLibraryField)
			fields[backupContentField], err = json.Marshal(content)
			mustBackup(t, err)
			e.Payload, err = json.Marshal(fields)
			mustBackup(t, err)
			e.SHA256 = backupDigest(e.Payload)
		},
		func(e *backupEnvelope) {
			var b backupSnapshot
			mustBackup(t, json.Unmarshal(e.Payload, &b))
			b.Content.Preferences.Language = backupTestInvalid
			e.Payload, err = json.Marshal(b)
			mustBackup(t, err)
			e.SHA256 = backupDigest(e.Payload)
		},
	} {
		changed := envelope
		change(&changed)
		if _, err := decodeBackup(packTestBackup(t, changed)); !errors.Is(err, errBackupFormat) {
			t.Fatal(err)
		}
	}
	if _, err := decodeBackup(data[:len(data)-lastIndexOffset]); !errors.Is(err, errBackupFormat) {
		t.Fatal(err)
	}
}

type testBackupRemote struct {
	deviceID        string
	uploads, prunes int
	data            []byte
	manual          bool
	err, pruneErr   error
	uploaded        chan struct{}
}

func (r *testBackupRemote) Test(context.Context) error { return r.err }
func (r *testBackupRemote) Upload(_ context.Context, data []byte, manual bool, _ time.Time) (BackupRecord, error) {
	r.uploads++
	r.data = data
	r.manual = manual
	if r.uploaded != nil {
		r.uploaded <- struct{}{}
	}
	return BackupRecord{DeviceID: r.deviceID, Name: backupTestPath, Manual: manual}, r.err
}
func (r *testBackupRemote) List(context.Context) ([]BackupRecord, error) {
	return []BackupRecord{{DeviceID: r.deviceID, Name: backupTestPath}}, r.err
}
func (r *testBackupRemote) Prune(context.Context, int, BackupRecord) error {
	r.prunes++
	return r.pruneErr
}
func (r *testBackupRemote) Download(context.Context, BackupRecord) ([]byte, error) {
	return r.data, r.err
}
func (r *testBackupRemote) Delete(context.Context, BackupRecord) error { r.data = nil; return r.err }

func configureBackup(t *testing.T, a *App) *testBackupRemote {
	t.Helper()
	cfg := a.BackupStatus().Config
	cfg.URL, cfg.Username, cfg.Auto = backupTestURL, backupTestUser, true
	mustBackup(t, a.SaveBackupConfig(t.Context(), cfg, backupTestPassword))
	r := &testBackupRemote{deviceID: a.BackupStatus().Config.DeviceID}
	a.backup.open = func(c backupdav.Config, p string) (backupRemote, error) {
		if c.URL != backupTestURL || p != backupTestPassword {
			return nil, backupdav.ErrAuth
		}
		return r, nil
	}
	return r
}

func TestBackupScheduleClockRollback(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	now := time.Now().UTC()
	future := now.Add(backupWeekly * time.Hour)
	mustBackup(t, a.backupAt(ctx, future, false))
	mustBackup(t, a.backupAt(ctx, now, false))
	if r.uploads != singleItem {
		t.Fatal(r.uploads)
	}
	seedBackup(t, a, backupTestRepo, backupTestID, backupTestName)
	due := now.Add(backupDaily * time.Hour)
	r.err = backupdav.ErrRequest
	if err := a.backupAt(ctx, due, false); !errors.Is(err, backupdav.ErrRequest) {
		t.Fatal(err)
	}
	r.err = nil
	retry := due.Add(backupRetryFirst)
	before := r.uploads
	mustBackup(t, a.backupAt(ctx, retry.Add(-time.Second), false))
	if before != singleItem+indexStep || r.uploads != before {
		t.Fatal(r.uploads, a.BackupStatus())
	}
	mustBackup(t, a.backupAt(ctx, retry, false))
	if r.uploads != before+indexStep || !a.BackupStatus().LastSuccess.Equal(retry) {
		t.Fatal(r.uploads, a.BackupStatus())
	}
	_, err := a.Library.SaveCategory(ctx, store.Category{Name: backupLocalName})
	mustBackup(t, err)
	r.err = backupdav.ErrRequest
	if err = a.backupAt(ctx, future, false); !errors.Is(err, backupdav.ErrRequest) {
		t.Fatal(err)
	}
	r.err = nil
	before = r.uploads
	mustBackup(t, a.backupAt(ctx, retry.Add(backupRetryFirst), false))
	if r.uploads != before+indexStep || !a.backup.current.Load().RetryAt.IsZero() {
		t.Fatal(r.uploads, a.BackupStatus())
	}
}

func TestBackupSchedule(t *testing.T) {
	keyring.MockInit()
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	now := time.Now().UTC()
	mustBackup(t, a.backupAt(ctx, now, false))
	if r.uploads != singleItem || r.manual || r.prunes != singleItem {
		t.Fatal(r.uploads, r.manual, r.prunes)
	}
	p := a.Preferences()
	p.Directory = t.TempDir()
	mustBackup(t, a.Save(ctx, p))
	due := now.Add(backupDaily * time.Hour)
	mustBackup(t, a.backupAt(ctx, due, false))
	if r.uploads != singleItem {
		t.Fatal(r.uploads)
	}
	seedBackup(t, a, backupTestRepo, backupTestID, backupTestName)
	mustBackup(t, a.backupAt(ctx, now.Add(time.Hour), false))
	if r.uploads != singleItem {
		t.Fatal(r.uploads)
	}
	mustBackup(t, a.backupAt(ctx, due, false))
	if r.uploads != singleItem+indexStep || r.manual {
		t.Fatal(r.uploads)
	}
	previous := r.uploads
	mustBackup(t, a.BackupNow(ctx))
	if r.uploads != previous+indexStep || !r.manual {
		t.Fatal(r.uploads)
	}
	rows, err := a.BackupRecords(ctx)
	mustBackup(t, err)
	record := rows[firstIndex]
	preview, err := a.PreviewBackup(ctx, emptyString, &record)
	mustBackup(t, err)
	if preview.Apps != singleItem || preview.Merge.Existing != singleItem {
		t.Fatal(preview)
	}
	file := filepath.Join(t.TempDir(), backupTestPath)
	mustBackup(t, a.DownloadBackup(ctx, record, file))
	stored, err := os.ReadFile(file)
	mustBackup(t, err)
	if !bytes.Equal(stored, r.data) {
		t.Fatal(backupTestInvalid)
	}
	mustBackup(t, a.DeleteBackup(ctx, record))
	if r.data != nil {
		t.Fatal(backupTestInvalid)
	}
}

func TestBackupDeleteDigestSource(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	now := time.Now().UTC()
	interval := backupDaily * time.Hour
	mustBackup(t, a.backupAt(ctx, now, false))
	current := BackupRecord{DeviceID: r.deviceID, Name: backupTestPath}
	other := current
	other.DeviceID = backupOtherDevice
	mustBackup(t, a.DeleteBackup(ctx, other))
	mustBackup(t, a.backupAt(ctx, now.Add(interval), false))
	if r.uploads != singleItem {
		t.Fatal(r.uploads)
	}
	mustBackup(t, a.DeleteBackup(ctx, current))
	if a.backup.current.Load().DigestRecord != emptyString {
		t.Fatal(backupTestInvalid)
	}
	mustBackup(t, a.backupAt(ctx, now.Add(interval+interval), false))
	if r.uploads != singleItem+indexStep || len(r.data) == emptyCount {
		t.Fatal(r.uploads)
	}
}

func TestBackupFirstProbeReusesDevice(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	ctx := t.Context()
	cfg := a.BackupStatus().Config
	cfg.URL, cfg.Username = backupTestURL, backupTestUser
	var seen []string
	probe := func(c backupdav.Config, _ string) (backupRemote, error) {
		seen = append(seen, c.DeviceID)
		return &testBackupRemote{}, nil
	}
	a.backup.open = probe
	mustBackup(t, a.TestBackup(ctx, cfg, backupTestPassword))
	mustBackup(t, a.loadBackup(ctx))
	a.backup.open = probe
	mustBackup(t, a.TestBackup(ctx, cfg, backupTestPassword))
	if a.BackupStatus().HasPassword || a.BackupStatus().Config.URL != emptyString {
		t.Fatal(backupTestInvalid)
	}
	mustBackup(t, a.SaveBackupConfig(ctx, cfg, backupTestPassword))
	for _, id := range seen {
		if id == emptyString || id != a.BackupStatus().Config.DeviceID {
			t.Fatal(seen)
		}
	}
}

func TestBackupRetryAndAuth(t *testing.T) {
	keyring.MockInit()
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	now := time.Now().UTC()
	r.err = backupdav.ErrRequest
	for _, delay := range backupRetries {
		if err := a.backupAt(ctx, now, false); !errors.Is(err, backupdav.ErrRequest) {
			t.Fatal(err)
		}
		before := r.uploads
		now = now.Add(delay)
		mustBackup(t, a.backupAt(ctx, now.Add(-time.Second), false))
		if r.uploads != before || r.prunes != emptyCount || !a.BackupStatus().LastSuccess.IsZero() {
			t.Fatal(a.BackupStatus())
		}
	}
	r.err = backupdav.ErrAuth
	if err := a.backupAt(ctx, now, false); !errors.Is(err, backupdav.ErrAuth) {
		t.Fatal(err)
	}
	before := r.uploads
	mustBackup(t, a.backupAt(ctx, now.Add(backupWeekly*time.Hour), false))
	if r.uploads != before || a.BackupStatus().Problem != backupAuth {
		t.Fatal(a.BackupStatus())
	}
	r.err = nil
	r.pruneErr = backupdav.ErrRequest
	if err := a.BackupNow(ctx); !errors.Is(err, errBackupRetention) || a.BackupStatus().LastSuccess.IsZero() {
		t.Fatal(err)
	}
}

func TestBackupAccessErrors(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	cfg := a.BackupStatus().Config
	for _, tc := range []struct {
		err error
		key string
	}{{backupdav.ErrAuth, backupAuth}, {backupdav.ErrForbidden, backupForbidden}} {
		r.err = tc.err
		err := a.TestBackup(ctx, cfg, emptyString)
		if !errors.Is(err, tc.err) || BackupErrorKey(err) != tc.key {
			t.Fatal(err, BackupErrorKey(err))
		}
	}
	now := time.Now().UTC()
	r.err = backupdav.ErrForbidden
	if err := a.backupAt(ctx, now, false); !errors.Is(err, backupdav.ErrForbidden) {
		t.Fatal(err)
	}
	mustBackup(t, a.backupAt(ctx, now.Add(backupWeekly*time.Hour), false))
	if a.BackupStatus().Problem != backupForbidden || r.uploads != singleItem || r.prunes != emptyCount {
		t.Fatal(a.BackupStatus().Problem, r.uploads, r.prunes)
	}
	r.err = nil
	mustBackup(t, a.BackupNow(ctx))
	if a.BackupStatus().Problem != emptyString || a.BackupStatus().LastSuccess.IsZero() {
		t.Fatal(a.BackupStatus().Problem)
	}
}

func TestBackupCopiedDirectoryCredentials(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	ctx := t.Context()
	source := backupFixture(t)
	configureBackup(t, source)
	original := *source.backup.current.Load()
	// Copy the configuration, including a queued cleanup from the source.
	copyApp := backupFixture(t)
	retired := original
	retired.Credential = backupTestCache
	mustBackup(t, keyring.Set(backupService, retired.key(), backupTestPassword))
	original.Retired = []string{retired.key()}
	mustBackup(t, copyApp.Store.Put(ctx, backupConfigKey, original))
	mustBackup(t, copyApp.loadBackup(ctx))
	copyApp.cleanupBackupCredentials(ctx, *copyApp.backup.current.Load())
	if _, err := keyring.Get(backupService, retired.key()); err != nil {
		t.Error(err)
	}
	cloned := copyApp.backup.current.Load()
	if cloned.key() == original.key() {
		t.Error(backupTestInvalid)
	}
	if password, err := cloned.password(cloned.Config); err != nil || password != backupTestPassword {
		t.Fatal(err)
	}
	mustBackup(t, copyApp.loadBackup(ctx))
	if copyApp.backup.current.Load().key() != cloned.key() {
		t.Fatal(backupTestInvalid)
	}
	mustBackup(t, copyApp.SaveBackupConfig(ctx, cloned.Config, backupTestName))
	if _, err := keyring.Get(backupService, cloned.key()); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal(err)
	}
	mustBackup(t, source.TestBackup(ctx, original.Config, emptyString))
	mustBackup(t, copyApp.SaveBackupConfig(ctx, BackupConfig{}, emptyString))
	mustBackup(t, source.TestBackup(ctx, original.Config, emptyString))
}

func TestBackupCopyWithLockedKeychain(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	ctx := t.Context()
	source := backupFixture(t)
	configureBackup(t, source)
	original := *source.backup.current.Load()
	for _, legacy := range []bool{false, true} {
		copyApp := backupFixture(t)
		if legacy {
			original.CredentialScope = emptyString
		}
		mustBackup(t, copyApp.Store.Put(ctx, backupConfigKey, original))
		keyring.MockInitWithError(os.ErrPermission)
		mustBackup(t, copyApp.loadBackup(ctx))
		if copyApp.BackupStatus().Problem != backupStorage {
			t.Fatal(copyApp.BackupStatus())
		}
		keyring.MockInit()
		mustBackup(t, keyring.Set(backupService, original.key(), backupTestPassword))
		mustBackup(t, copyApp.SaveBackupConfig(ctx, BackupConfig{}, emptyString))
		mustBackup(t, source.TestBackup(ctx, original.Config, emptyString))
	}
}

func TestBackupCredentialScope(t *testing.T) {
	keyring.MockInit()
	a := backupFixture(t)
	configureBackup(t, a)
	ctx := t.Context()
	cfg := a.BackupStatus().Config
	old := a.backup.current.Load().key()
	var raw json.RawMessage
	mustBackup(t, a.Store.Get(ctx, backupConfigKey, &raw))
	if strings.Contains(string(raw), backupTestPassword) {
		t.Fatal(backupTestInvalid)
	}
	open := a.backup.open
	mustBackup(t, a.loadBackup(ctx))
	a.backup.open = open
	mustBackup(t, a.TestBackup(ctx, cfg, emptyString))
	cfg.URL = backupOtherURL
	if err := a.SaveBackupConfig(ctx, cfg, emptyString); !errors.Is(err, backupdav.ErrConfig) {
		t.Fatal(err)
	}
	if err := a.TestBackup(ctx, cfg, emptyString); !errors.Is(err, backupdav.ErrConfig) {
		t.Fatal(err)
	}
	mustBackup(t, a.SaveBackupConfig(ctx, BackupConfig{}, emptyString))
	if _, err := keyring.Get(backupService, old); !errors.Is(err, keyring.ErrNotFound) || a.BackupStatus().HasPassword {
		t.Fatal(err)
	}
}

func TestBackupWorkerWake(t *testing.T) {
	keyring.MockInit()
	a := backupFixture(t)
	r := configureBackup(t, a)
	r.uploaded = make(chan struct{}, signalBuffer)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); a.runBackups(ctx) }()
	select {
	case <-r.uploaded:
	case <-time.After(backupWait):
		t.Error(backupTestInvalid)
	}
	cancel()
	<-done
	if r.uploads != singleItem || a.BackupStatus().Busy {
		t.Fatal(r.uploads)
	}
}

func TestBackupKeychainRecovery(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	key := a.backup.current.Load().key()
	now := time.Now().UTC()
	keyring.MockInitWithError(os.ErrPermission)
	if err := a.backupAt(ctx, now, false); !errors.Is(err, errBackupStorage) {
		t.Fatal(err)
	}
	keyring.MockInit()
	mustBackup(t, keyring.Set(backupService, key, backupTestPassword))
	mustBackup(t, a.backupAt(ctx, now.Add(backupRetryFirst), false))
	if r.uploads != singleItem || a.BackupStatus().Problem != emptyString {
		t.Fatal(a.BackupStatus())
	}
	// Forgetting the endpoint commits even if the old secret is locked.
	keyring.MockInitWithError(os.ErrPermission)
	mustBackup(t, a.SaveBackupConfig(ctx, BackupConfig{}, emptyString))
	if s := a.BackupStatus(); s.Problem != backupCleanup || s.Config.Auto || s.HasPassword {
		t.Fatal(s)
	}
	keyring.MockInit()
	mustBackup(t, keyring.Set(backupService, key, backupTestPassword))
	mustBackup(t, a.loadBackup(ctx))
	a.cleanupBackupCredentials(ctx, *a.backup.current.Load())
	if _, err := keyring.Get(backupService, key); !errors.Is(err, keyring.ErrNotFound) || a.BackupStatus().Problem != emptyString {
		t.Fatal(err)
	}
}

func TestBackupPendingStateDoesNotRepeatUpload(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	a := backupFixture(t)
	r := configureBackup(t, a)
	ctx := t.Context()
	state := *a.backup.current.Load()
	state.LastSuccess = time.Now().UTC()
	content, err := a.backupContent(ctx)
	mustBackup(t, err)
	state.Digest, err = content.digest()
	mustBackup(t, err)
	failed, cancel := context.WithCancel(ctx)
	cancel()
	if err = a.recordBackup(failed, state); !errors.Is(err, errBackupStorage) || a.BackupStatus().Problem != backupStorage {
		t.Fatal(err)
	}
	seedBackup(t, a, backupTestRepo, backupTestID, backupTestName)
	mustBackup(t, a.backupAt(ctx, state.LastSuccess.Add(backupCheckInterval), false))
	if r.uploads != emptyCount || a.BackupStatus().Problem != emptyString {
		t.Fatal(a.BackupStatus())
	}
	mustBackup(t, a.loadBackup(ctx))
	if !a.BackupStatus().LastSuccess.Equal(state.LastSuccess) {
		t.Fatal(a.BackupStatus())
	}
}
