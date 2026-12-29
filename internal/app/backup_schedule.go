package app

import (
	"context"
	"errors"
	"time"
)

const (
	backupCheckInterval = time.Minute
	backupRetryFirst    = 5 * time.Minute
	backupRetrySecond   = 30 * time.Minute
	backupRetryThird    = 2 * time.Hour
)

var backupRetries = [...]time.Duration{backupRetryFirst, backupRetrySecond, backupRetryThird}

// One worker for the desktop lifetime. Neither CLI nor Android opens a
// network connection simply by loading a profile. No upload on shutdown.
func (a *App) runBackups(ctx context.Context) {
	if initial := a.backup.current.Load(); initial != nil && len(initial.Retired) > emptyCount {
		if s, err := a.backup.begin(); err == nil {
			a.cleanupBackupCredentials(ctx, *s)
			a.backup.end()
		}
	}
	ticker := time.NewTicker(backupCheckInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		_ = a.backupAt(ctx, time.Now().UTC(), false)
		select {
		case <-ctx.Done():
			return
		case <-a.backup.wake:
		case <-ticker.C:
		}
	}
}

func (s savedBackup) autoPaused() bool {
	return s.Problem == backupAuth || s.Problem == backupForbidden || s.Problem == backupConfigError
}

// Failures counts the short retries already scheduled. After the last one
// the next failure falls back to the configured interval.
func (s savedBackup) retryDelay() time.Duration {
	if s.Failures > emptyCount && s.Failures <= len(backupRetries) {
		return backupRetries[s.Failures-indexStep]
	}
	return time.Duration(s.Config.IntervalHours) * time.Hour
}

func (s savedBackup) due(now time.Time) bool {
	if !s.Config.Auto || s.Config.URL == emptyString || s.autoPaused() {
		return false
	}
	// A deadline more than one full delay away predates a clock rollback.
	// Keep valid backoff even when the previous success is in the future.
	if !s.RetryAt.IsZero() {
		return !now.Before(s.RetryAt) || s.RetryAt.Sub(now) > s.retryDelay()
	}
	return s.Digest == emptyString || now.Before(s.LastSuccess) ||
		!now.Before(s.LastSuccess.Add(time.Duration(s.Config.IntervalHours)*time.Hour))
}

func (a *App) BackupNow(ctx context.Context) error {
	return a.backupAt(ctx, time.Now().UTC(), true)
}

func (a *App) backupAt(ctx context.Context, now time.Time, manual bool) error {
	m := &a.backup
	if !manual && !m.unsaved.Load() {
		if current := m.current.Load(); current == nil || !current.due(now) {
			return nil
		}
	}
	state, err := m.begin()
	if err != nil {
		return err
	}
	defer m.end()
	if m.unsaved.Load() {
		// Retry only the pending local write, never its remote side effects.
		if err := a.persistBackup(ctx, *state); err != nil {
			return err
		}
	}
	if !manual && !state.due(now) {
		return nil
	}
	next := *state
	content, err := a.backupContent(ctx)
	if err != nil {
		return a.backupFailed(ctx, next, now, err)
	}
	digest, err := content.digest()
	if err != nil {
		return a.backupFailed(ctx, next, now, err)
	}
	// Compare only portable data. The snapshot timestamp, refresh results,
	// histories and credentials do not participate in change detection.
	if !manual && next.DigestRecord != emptyString && digest == next.Digest {
		if next.Problem != emptyString && next.Problem != backupRetention {
			next.Problem = emptyString
			next.Failures = emptyCount
			next.RetryAt = time.Time{}
			return a.recordBackup(ctx, next)
		}
		return nil
	}
	data, err := (backupSnapshot{DeviceName: next.Config.DeviceName, Created: now, Content: content}).encode()
	if err != nil {
		return a.backupFailed(ctx, next, now, err)
	}
	client, err := m.client(state)
	if err != nil {
		return a.backupFailed(ctx, next, now, err)
	}
	uploaded, err := client.Upload(ctx, data, manual, now)
	if err != nil {
		return a.backupFailed(ctx, next, now, backupTransportError(err))
	}
	next.LastSuccess = now
	next.Digest = digest
	next.DigestRecord = uploaded.Name
	next.Problem = emptyString
	next.Failures = emptyCount
	next.RetryAt = time.Time{}
	if err := a.recordBackup(ctx, next); err != nil {
		return err
	}
	// Do not report a failed upload or re-upload if only retention failed.
	if err := client.Prune(ctx, next.Config.Keep, uploaded); err != nil {
		next.Problem = backupRetention
		return errors.Join(errBackupRetention, a.recordBackup(ctx, next))
	}
	return nil
}

// Uploads and failures have already occurred even if the local disk is full.
// Keep their success time or backoff in memory until the write succeeds.
func (a *App) recordBackup(ctx context.Context, s savedBackup) error {
	if err := a.persistBackup(ctx, s); err != nil {
		a.backup.current.Store(&s)
		a.backup.unsaved.Store(true)
		return err
	}
	return nil
}

func (a *App) backupFailed(ctx context.Context, s savedBackup, now time.Time, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.Problem = BackupErrorKey(err)
	s.RetryAt = time.Time{}
	if s.Config.Auto && !s.autoPaused() {
		if (s.Problem == backupNetwork || s.Problem == backupStorage) && s.Failures >= emptyCount && s.Failures < len(backupRetries) {
			s.Failures++
		} else {
			s.Failures = emptyCount
		}
		s.RetryAt = now.Add(s.retryDelay())
	}
	return errors.Join(err, a.recordBackup(ctx, s))
}
