package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/backupdav"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/zalando/go-keyring"
)

const (
	backupConfigKey   = "backup_webdav_v1"
	backupService     = "com.lifei6671.githubdownloader.webdav"
	defaultBackupPath = "/GitTrove"
	backupIDBytes     = 16
	backupDeviceLimit = 64
	backupHourly      = 1
	backupSixHours    = 6
	backupHalfDay     = 12
	backupDaily       = 24
	backupWeekly      = 168
	backupKeepFew     = 5
	backupKeepDefault = 10
	backupKeepTwenty  = 20
	backupKeepThirty  = 30
	backupKeepFifty   = 50
	backupGeneric     = "backup_error_generic"
	backupConfigError = "backup_error_config"
	backupAuth        = "backup_error_auth"
	backupForbidden   = "backup_error_forbidden"
	backupStorage     = "backup_error_storage"
	backupFormat      = "backup_error_format"
	backupNetwork     = "backup_error_network"
	backupBusy        = "backup_error_busy"
	backupConflict    = "backup_error_conflict"
	backupFile        = "backup_error_file"
	backupRetention   = "backup_error_retention"
	backupCleanup     = "backup_error_cleanup"
)

var (
	errBackupStorage   = errors.New(backupStorage)
	errBackupBusy      = errors.New(backupBusy)
	errBackupFormat    = errors.New(backupFormat)
	errBackupFile      = errors.New(backupFile)
	errBackupNetwork   = errors.New(backupNetwork)
	errBackupRetention = errors.New(backupRetention)
)

func BackupErrorKey(err error) string {
	switch {
	case err == nil:
		return emptyString
	case errors.Is(err, backupdav.ErrConfig):
		return backupConfigError
	case errors.Is(err, backupdav.ErrAuth):
		return backupAuth
	case errors.Is(err, backupdav.ErrForbidden):
		return backupForbidden
	case errors.Is(err, errBackupStorage):
		return backupStorage
	case errors.Is(err, errBackupBusy):
		return backupBusy
	case errors.Is(err, errBackupFormat):
		return backupFormat
	case errors.Is(err, errBackupFile):
		return backupFile
	case errors.Is(err, store.ErrBackupConflict):
		return backupConflict
	case errors.Is(err, errBackupRetention):
		return backupRetention
	case errors.Is(err, errBackupNetwork):
		return backupNetwork
	default:
		return backupGeneric
	}
}

type BackupConfig struct {
	URL, Username, Directory, DeviceName, DeviceID string
	Auto                                           bool
	IntervalHours, Keep                            int
}
type BackupStatus struct {
	Config            BackupConfig
	LastSuccess       time.Time
	HasPassword, Busy bool
	Problem           string
}
type BackupRecord = backupdav.Record

// No credential material is persisted in SQLite. The credential key is
// random per configuration and bound to the original destination.
type savedBackup struct {
	Config               BackupConfig
	Credential           string
	CredentialScope      string
	Retired              []string
	LastSuccess, RetryAt time.Time
	Digest, DigestRecord string
	Problem              string
	Failures             int
}

type backupRemote interface {
	Test(context.Context) error
	Upload(context.Context, []byte, bool, time.Time) (BackupRecord, error)
	List(context.Context) ([]BackupRecord, error)
	Download(context.Context, BackupRecord) ([]byte, error)
	Delete(context.Context, BackupRecord) error
	Prune(context.Context, int, BackupRecord) error
}

type backupManager struct {
	scope   string
	order   atomic.Pointer[string]
	current atomic.Pointer[savedBackup]
	busy    atomic.Bool
	unsaved atomic.Bool
	wake    chan struct{}
	open    func(backupdav.Config, string) (backupRemote, error)
}

func backupDeviceName() string {
	host, err := os.Hostname()
	if err != nil || !validBackupName(host) {
		return ProductName
	}
	return host
}

func validBackupName(name string) bool {
	return name != emptyString && len(name) <= backupDeviceLimit && utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}

func defaultBackup() savedBackup {
	return savedBackup{Config: BackupConfig{Directory: defaultBackupPath, DeviceName: backupDeviceName(), IntervalHours: backupDaily, Keep: backupKeepDefault}}
}

func (a *App) loadBackup(ctx context.Context) error {
	dir, err := filepath.Abs(a.dataDir)
	if err != nil {
		return err
	}
	if runtime.GOOS == systemWindows {
		dir = strings.ToLower(dir)
	}
	digest := sha256.Sum256([]byte(dir))
	m := &a.backup
	m.scope = hex.EncodeToString(digest[:])
	m.wake = make(chan struct{}, signalBuffer)
	m.open = func(c backupdav.Config, password string) (backupRemote, error) { return backupdav.New(c, password) }
	var state savedBackup
	if err := a.Store.Get(ctx, backupConfigKey, &state); err != nil {
		state = defaultBackup()
		if !errors.Is(err, sql.ErrNoRows) {
			state.Problem = backupStorage
		}
	} else if state.Config.URL != emptyString && state.Config.validate() != nil {
		state.Config.Auto = false
		state.Problem = backupConfigError
	}
	// A copied database can still read the original key on this machine,
	// but neither it nor a legacy unscoped profile owns that key's cleanup.
	if state.CredentialScope != m.scope {
		state.Retired = nil
		if state.Credential != emptyString && state.Config.validate() == nil {
			password, err := state.password(state.Config)
			if err == nil {
				err = a.commitBackupConfig(ctx, state, state, password)
			}
			if err == nil {
				return nil
			}
			// A locked keychain must not prevent opening or clearing the copy.
			state.Problem = backupStorage
		}
	}
	m.current.Store(&state)
	return nil
}

func (a *App) BackupStatus() BackupStatus {
	s := a.backup.current.Load()
	if s == nil {
		return BackupStatus{}
	}
	problem := s.Problem
	if a.backup.unsaved.Load() {
		problem = backupStorage
	} else if problem == emptyString && len(s.Retired) > emptyCount {
		problem = backupCleanup
	}
	return BackupStatus{Config: s.Config, LastSuccess: s.LastSuccess, HasPassword: s.Credential != emptyString, Busy: a.backup.busy.Load(), Problem: problem}
}

func (c BackupConfig) remote() backupdav.Config {
	return backupdav.Config{URL: c.URL, Username: c.Username, Directory: c.Directory, DeviceID: c.DeviceID, DeviceName: c.DeviceName}
}

func BackupIntervals() []int {
	return []int{backupHourly, backupSixHours, backupHalfDay, backupDaily, backupWeekly}
}

func BackupRetentionCounts() []int {
	return []int{backupKeepFew, backupKeepDefault, backupKeepTwenty, backupKeepThirty, backupKeepFifty}
}

func (c BackupConfig) validate() error {
	if !slices.Contains(BackupIntervals(), c.IntervalHours) || !slices.Contains(BackupRetentionCounts(), c.Keep) || !validBackupName(c.DeviceName) {
		return backupdav.ErrConfig
	}
	return c.remote().Validate()
}

func (c BackupConfig) normalized(old BackupConfig) BackupConfig {
	c.URL = strings.TrimSpace(c.URL)
	c.Directory = strings.TrimSpace(c.Directory)
	c.Username = strings.TrimSpace(c.Username)
	c.DeviceName = strings.TrimSpace(c.DeviceName)
	c.DeviceID = old.DeviceID
	if c.DeviceID == emptyString {
		var id [backupIDBytes]byte
		rand.Read(id[:])
		c.DeviceID = hex.EncodeToString(id[:])
	}
	return c
}
func (s savedBackup) key() string {
	digest := sha256.Sum256([]byte(s.Config.URL + lineBackupSeparator + s.Config.Username + lineBackupSeparator + s.Credential))
	return hex.EncodeToString(digest[:])
}

const lineBackupSeparator = "\x00"

func (s savedBackup) password(c BackupConfig) (string, error) {
	if s.Credential == emptyString || s.Config.URL != c.URL || s.Config.Username != c.Username {
		return emptyString, backupdav.ErrConfig
	}
	p, err := keyring.Get(backupService, s.key())
	if err != nil || p == emptyString {
		return emptyString, errBackupStorage
	}
	return p, nil
}

func (m *backupManager) begin() (*savedBackup, error) {
	if !m.busy.CompareAndSwap(false, true) {
		return nil, errBackupBusy
	}
	s := m.current.Load()
	if s == nil {
		m.busy.Store(false)
		return nil, errBackupStorage
	}
	return s, nil
}
func (m *backupManager) end() { m.busy.Store(false) }

func (a *App) persistBackup(ctx context.Context, s savedBackup) error {
	if err := a.Store.Put(ctx, backupConfigKey, s); err != nil {
		return errors.Join(errBackupStorage, err)
	}
	a.backup.current.Store(&s)
	a.backup.unsaved.Store(false)
	return nil
}

// A new destination is authoritative once SQLite commits. A locked keychain
// must not turn a successful save into an ambiguous configuration failure.
func (a *App) cleanupBackupCredentials(ctx context.Context, state savedBackup) {
	remaining := slices.DeleteFunc(slices.Clone(state.Retired), func(key string) bool {
		if key == state.key() {
			return true
		}
		err := keyring.Delete(backupService, key)
		return err == nil || errors.Is(err, keyring.ErrNotFound)
	})
	if len(remaining) != len(state.Retired) {
		state.Retired = remaining
		// An interrupted cleanup is idempotent on the next launch.
		_ = a.persistBackup(ctx, state)
	}
}

func (a *App) SaveBackupConfig(ctx context.Context, c BackupConfig, password string) error {
	m := &a.backup
	old, err := m.begin()
	if err != nil {
		return err
	}
	defer func() {
		m.end()
		if m.current.Load() != old {
			select {
			case m.wake <- struct{}{}:
			default:
			}
		}
	}()
	c = c.normalized(old.Config)
	next := *old
	if c.URL == emptyString && c.Username == emptyString && password == emptyString {
		next = defaultBackup()
		next.Config.DeviceID = old.Config.DeviceID
	} else {
		if err := c.validate(); err != nil {
			return err
		}
		if c.URL != old.Config.URL || c.Username != old.Config.Username || c.Directory != old.Config.Directory {
			next.Digest = emptyString
			next.DigestRecord = emptyString
			next.LastSuccess = time.Time{}
		}
		next.Config = c
		next.Problem = emptyString
		next.Failures = emptyCount
		next.RetryAt = time.Time{}
		if !old.Config.Auto && c.Auto {
			next.Digest = emptyString
			next.DigestRecord = emptyString
		}
		if password == emptyString {
			saved, err := old.password(c)
			if err != nil {
				return err
			}
			if old.CredentialScope != m.scope {
				password = saved
			}
		}
	}
	return a.commitBackupConfig(ctx, *old, next, password)
}

func (a *App) commitBackupConfig(ctx context.Context, old, next savedBackup, password string) error {
	next.CredentialScope = a.backup.scope
	if password != emptyString {
		next.Credential = rand.Text()
		if err := keyring.Set(backupService, next.key(), password); err != nil {
			return errBackupStorage
		}
	}
	next.Retired = nil
	if old.CredentialScope == next.CredentialScope {
		next.Retired = old.Retired
		if old.Credential != emptyString && next.Credential != old.Credential {
			next.Retired = append(slices.Clone(old.Retired), old.key())
		}
	}
	if err := a.persistBackup(ctx, next); err != nil {
		if password != emptyString {
			_ = keyring.Delete(backupService, next.key())
		}
		return err
	}
	a.cleanupBackupCredentials(ctx, next)
	return nil
}

func (a *App) TestBackup(ctx context.Context, c BackupConfig, password string) error {
	m := &a.backup
	s, err := m.begin()
	if err != nil {
		return err
	}
	defer m.end()
	c = c.normalized(s.Config)
	if err := c.validate(); err != nil {
		return err
	}
	if password == emptyString {
		password, err = s.password(c)
		if err != nil {
			return err
		}
	}
	client, err := m.open(c.remote(), password)
	if err != nil {
		return err
	}
	// Only the device identity survives a probe, never the draft credentials.
	if s.Config.DeviceID == emptyString {
		next := *s
		next.Config.DeviceID = c.DeviceID
		if err := a.persistBackup(ctx, next); err != nil {
			return err
		}
	}
	return backupTransportError(client.Test(ctx))
}

func backupTransportError(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(errBackupNetwork, err)
}

func (m *backupManager) client(s *savedBackup) (backupRemote, error) {
	password, err := s.password(s.Config)
	if err != nil {
		return nil, err
	}
	return m.open(s.Config.remote(), password)
}

func (a *App) BackupRecords(ctx context.Context) ([]BackupRecord, error) {
	m := &a.backup
	s, err := m.begin()
	if err != nil {
		return nil, err
	}
	defer m.end()
	c, err := m.client(s)
	if err != nil {
		return nil, err
	}
	rows, err := c.List(ctx)
	return rows, backupTransportError(err)
}
func (a *App) DeleteBackup(ctx context.Context, r BackupRecord) error {
	m := &a.backup
	s, err := m.begin()
	if err != nil {
		return err
	}
	defer m.end()
	c, err := m.client(s)
	if err != nil {
		return err
	}
	if err := c.Delete(ctx, r); err != nil {
		return backupTransportError(err)
	}
	if r.DeviceID != s.Config.DeviceID || r.Name != s.DigestRecord {
		return nil
	}
	// Keep the normal interval, but require a fresh upload when it expires.
	next := *s
	next.DigestRecord = emptyString
	return a.recordBackup(ctx, next)
}
