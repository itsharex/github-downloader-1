package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

// ErrUnconfirmedHistory marks a path-only entry that cannot be attributed to
// the verified repository currently at that path.
var ErrUnconfirmedHistory = errors.New(errMsgGitHubRepositoryIdentityChanged)

// Entry identifies one repository. Repo holds the canonical owner/name.
type Entry struct {
	ID, RepositoryID, CategoryID int64
	Repo                         string
	Tracking, Pinned             bool
	Subscribed                   bool
	RestorePending               bool // A restored path has not yet been verified against GitHub.
	SharedPath                   bool // Another known repository, possibly removed, used this path.
	AddedAt                      time.Time
	History                      []History
}

func ReleaseCacheKey(repo string) string { return pathReleaseRepository + strings.ToLower(repo) }

// BindReleaseCache isolates path-based caches once GitHub confirms path reuse.
func (s *Store) BindReleaseCache(ctx context.Context, repo string, repositoryID int64) error {
	return s.Put(ctx, ReleaseCacheKey(repo), repositoryID)
}

// ReleaseCacheID returns zero when the current owner has not been confirmed.
func (s *Store) ReleaseCacheID(ctx context.Context, repo string) (int64, error) {
	var id int64
	err := s.Get(ctx, ReleaseCacheKey(repo), &id)
	if errors.Is(err, sql.ErrNoRows) {
		return unsetID, nil
	}
	return id, err
}

// History is the immutable result of a published download. Missing identifiers
// and completion times from old task snapshots remain zero in memory.
type History struct {
	TargetOS, TargetArch, TargetVariant          string
	ContentURI, DisplayName                      string
	OriginalName, OriginalURL                    string
	CatalogOrigin, ExpectedSHA256                string
	TaskID, Path, Tag, Source                    string
	AssetID, ReleaseID, Size                     int64
	CompletedAt                                  time.Time
	Verified                                     bool
	Prerelease                                   bool
	UpdatedAt, SHA256, DigestSource, FinalSHA256 string
}

// Reserve the lowest SQLite integer for an absent timestamp. It sorts before
// all real downloads, including the Unix epoch and pre-epoch dates.
const noTimestamp int64 = math.MinInt64

func timestamp(t time.Time) int64 {
	if t.IsZero() {
		return noTimestamp
	}
	return t.UnixNano()
}

func instant(n int64) time.Time {
	if n == noTimestamp {
		return time.Time{}
	}
	return time.Unix(epochSeconds, n).UTC()
}

// RecordDownload indexes a durable Completed task. Check the task ID before
// looking up its old repository path: the repository might have moved since.
func (s *Store) RecordDownload(ctx context.Context, repo string, repositoryID int64, h History) error {
	return s.recordDownload(ctx, repo, repositoryID, h, nil)
}

// CompleteMedia commits the task and its public URI in one transaction.
func (s *Store) CompleteMedia(ctx context.Context, repo string, repositoryID int64, h History, task any) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	return s.recordDownload(ctx, repo, repositoryID, h, data)
}

func (s *Store) recordDownload(ctx context.Context, repo string, repositoryID int64, h History, data []byte) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	if data != nil {
		if _, err = tx.ExecContext(ctx, sqlSaveTaskInsertTasks, h.TaskID, data); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, sqlSaveTerminalAsset, DispatchCompleted, time.Now().UnixNano(), h.TaskID); err != nil {
			return err
		}
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, sqlRecordDownloadSelectDownloadHistory, h.TaskID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		// Media completion and history are atomic. A prior history paired with
		// a non-terminal snapshot cannot be attributed to this publication.
		if data != nil {
			return ErrUnconfirmedHistory
		}
		// Recover the URL before clearing an old task without re-adding a
		// removed application or replacing a newer download at the same path.
		if h.AssetID == unsetID && h.OriginalURL != emptyString && h.Path != emptyString {
			if _, err = tx.ExecContext(ctx, sqlRecoverDownloadURL, h.OriginalURL, h.TaskID, h.Path,
				timestamp(h.CompletedAt), h.Size, h.ReleaseID, h.Tag, h.FinalSHA256); err != nil {
				return err
			}
			return tx.Commit()
		}
		return nil
	}
	id, err := downloadEntry(ctx, tx, repo, repositoryID, h.CompletedAt)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sqlRecordDownloadInsertDownloadHistory, h.TaskID, id, timestamp(h.CompletedAt), h.Path, h.Tag, h.ReleaseID, h.AssetID, h.Size, h.Source, h.Verified, h.UpdatedAt, h.SHA256, h.DigestSource, h.FinalSHA256, h.Prerelease, h.CatalogOrigin, h.ExpectedSHA256, h.OriginalName, h.OriginalURL, h.ContentURI, h.DisplayName, h.TargetOS, h.TargetArch, h.TargetVariant)
	if err != nil {
		return err
	}
	if data != nil && repositoryID > unsetID && h.AssetID > unsetID && h.ReleaseID > unsetID && h.ContentURI != emptyString && h.TargetVariant != emptyString && h.TargetArch != emptyString {
		if _, err = tx.ExecContext(ctx, sqlMobilePublish, h.TargetVariant, h.TargetArch, repositoryID, h.TaskID); err != nil {
			return err
		}
	}
	// Delayed reconciliation can include older, previously unindexed tasks.
	if _, err = tx.ExecContext(ctx, sqlRecordDownloadUpdateLibraryEntries, time.Now().UnixNano(), id, timestamp(h.CompletedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// A known GitHub ID wins over the path. Never attach an ambiguous path-only
// task to a known repository when several repositories have used that path.
func downloadEntry(ctx context.Context, tx *sql.Tx, repo string, repositoryID int64, completedAt time.Time) (int64, error) {
	var id int64
	if repositoryID != unsetID {
		err := tx.QueryRowContext(ctx, sqlEntryByRepositoryID, repositoryID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return unsetID, err
		}
	} else {
		// Reconciliation can visit a pre-removal download after a newer
		// provisional entry. Keep it behind the original removal boundary.
		err := tx.QueryRowContext(ctx, sqlRemovedEntryByName, repo, timestamp(completedAt)).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return unsetID, err
		}
		// Only another unidentified download can join a path-only history.
		// A new verified ID says nothing about the repository at that path
		// when an older task finished.
		err = tx.QueryRowContext(ctx, sqlUnidentifiedEntryByName, repo).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return unsetID, err
		}
		// An older completed task can be reconciled after the new owner's
		// entry. It must not inherit that owner's identity.
		err = tx.QueryRowContext(ctx, sqlUnambiguousEntryByName, repo, timestamp(completedAt)).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return unsetID, err
		}
	}
	res, err := tx.ExecContext(ctx, sqlDownloadEntryInsertLibraryEntries, repo, repositoryID, time.Now().UnixNano())
	if err != nil {
		return unsetID, err
	}
	return res.LastInsertId()
}

func RepositoryMetadataKey(id int64) string {
	return repositoryMetadataPrefix + strconv.FormatInt(id, decimalBase)
}

// RepositorySnapshots includes removed entries. Their cached data is still
// addressable by GitHub ID, but says nothing about library membership.
type RepositorySnapshot struct {
	EntryID  int64
	Repo     string
	Metadata []byte
}

const sqlRepositorySnapshots = `SELECT e.repository_id,e.id,e.repo,s.value
	FROM library_entries e LEFT JOIN settings s ON s.key=? || e.id
	WHERE e.repository_id>0 AND e.repository_id IN (SELECT value FROM json_each(?))`

func (s *Store) RepositorySnapshots(ctx context.Context, ids []int64) (map[int64]RepositorySnapshot, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, sqlRepositorySnapshots, repositoryMetadataPrefix, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]RepositorySnapshot)
	for rows.Next() {
		var id int64
		var r RepositorySnapshot
		if err := rows.Scan(&id, &r.EntryID, &r.Repo, &r.Metadata); err != nil {
			return nil, err
		}
		out[id] = r
	}
	return out, rows.Err()
}

// AddRepository records an explicit subscription, including the validated
// identity and snapshot, without manufacturing a completed download.
func (s *Store) AddRepository(ctx context.Context, repo string, repositoryID, categoryID int64, metadata any) (id int64, returnErr error) {
	if repositoryID <= unsetID {
		return unsetID, errors.New(errMsgMissingGitHubRepositoryID)
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		return unsetID, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return unsetID, err
	}
	defer rollback(tx, &returnErr)
	now := time.Now()
	id, err = addRepository(ctx, tx, repo, repositoryID, categoryID, data, now, now)
	if err != nil {
		return unsetID, err
	}
	return id, tx.Commit()
}

func addRepository(ctx context.Context, tx *sql.Tx, repo string, repositoryID, categoryID int64, data []byte, now, fetched time.Time) (int64, error) {
	id, err := downloadEntry(ctx, tx, repo, repositoryID, now)
	if err != nil {
		return unsetID, err
	}
	if _, err = tx.ExecContext(ctx, sqlAddRepository, repo, categoryID, now.UnixNano(), id); err != nil {
		return unsetID, err
	}
	if err = bindVerifiedPath(ctx, tx, repo, id, repositoryID); err != nil {
		return unsetID, err
	}
	if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, RepositoryMetadataKey(id), data); err != nil {
		return unsetID, err
	}
	if _, err = tx.ExecContext(ctx, sqlSaveRefreshInsertRefreshState, id, repositoryKey, noTimestamp, timestamp(fetched), timestamp(fetched), noTimestamp, emptyCount, emptyString); err != nil {
		return unsetID, err
	}
	return id, nil
}

// A previously shared or vacated path must keep using ID-scoped releases,
// even after the old entry has moved away.
func bindVerifiedPath(ctx context.Context, tx *sql.Tx, repo string, id, repositoryID int64) error {
	key := ReleaseCacheKey(repo)
	_, err := tx.ExecContext(ctx, sqlBindVerifiedPath, key, []byte(strconv.FormatInt(repositoryID, decimalBase)), key, repo, id)
	return err
}

// MoveRepository changes only the path and its caches. The previous path
// guards against a delayed check overwriting a later rename or removal.
func (s *Store) MoveRepository(ctx context.Context, entry Entry, repo string, metadata any) (returnErr error) {
	data, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	res, err := tx.ExecContext(ctx, sqlMoveRepository, repo, entry.ID, entry.RepositoryID, entry.Repo, noTimestamp)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != oneRow {
		return sql.ErrNoRows
	}
	// An explicit zero isolates old path-only releases without requiring
	// future lookups to match the departed owner. Keep any new owner's ID.
	binding := []byte(strconv.FormatInt(entry.RepositoryID, decimalBase))
	vacant := []byte(strconv.FormatInt(unsetID, decimalBase))
	if _, err = tx.ExecContext(ctx, sqlVacateMovedPath, ReleaseCacheKey(entry.Repo), vacant, binding); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, ReleaseCacheKey(repo), binding); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, RepositoryMetadataKey(entry.ID), data); err != nil {
		return err
	}
	return tx.Commit()
}

// Library reads both sets from one snapshot, with no repeated repository data.
func (s *Store) Library(ctx context.Context) (result []Entry, returnErr error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx, &returnErr)
	rows, err := tx.QueryContext(ctx, sqlLibraryEntries)
	if err != nil {
		return nil, err
	}
	entries, err := scanEntries(rows, false)
	if err != nil {
		return nil, err
	}
	if len(entries) != emptyCount {
		if err = attachLibraryHistory(ctx, tx, entries); err != nil {
			return nil, err
		}
	}
	return entries, tx.Commit()
}

// CheckEntries includes other owners of the same path for identity checks.
func (s *Store) CheckEntries(ctx context.Context, id int64) ([]Entry, error) {
	query := sqlCheckEntries
	var args []any
	if id != unsetID {
		query += sqlCheckPath
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, query+sqlEntryOrder, args...)
	if err != nil {
		return nil, err
	}
	return scanEntries(rows, true)
}

func scanEntries(rows *sql.Rows, checking bool) ([]Entry, error) {
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		var e Entry
		var added int64
		fields := []any{&e.ID, &e.RepositoryID, &e.Repo, &e.Tracking, &e.Pinned, &e.CategoryID, &added, &e.SharedPath, &e.Subscribed, &e.RestorePending}
		var completed sql.NullInt64
		var origin sql.NullString
		if checking {
			fields = append(fields, &completed, &origin)
		}
		if err := rows.Scan(fields...); err != nil {
			return nil, err
		}
		if completed.Valid {
			e.History = []History{{CompletedAt: instant(completed.Int64), CatalogOrigin: origin.String}}
		}
		e.AddedAt = instant(added)
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func attachLibraryHistory(ctx context.Context, tx *sql.Tx, entries []Entry) error {
	rows, err := tx.QueryContext(ctx, sqlLibraryHistory)
	if err != nil {
		return err
	}
	defer rows.Close()
	// Both statements select the same active IDs in ascending order.
	i := firstIndex
	for rows.Next() {
		var h History
		var id int64
		if err = h.scanDownload(rows, &id); err != nil {
			return err
		}
		for entries[i].ID < id {
			i++
		}
		entries[i].History = append(entries[i].History, h)
	}
	return rows.Err()
}

func (h *History) scanDownload(rows *sql.Rows, keys ...any) error {
	var completed int64
	err := rows.Scan(append(keys, &h.TaskID, &h.Path, &h.Tag, &h.Source, &h.AssetID, &h.ReleaseID,
		&h.Size, &completed, &h.Verified, &h.UpdatedAt, &h.SHA256, &h.DigestSource, &h.FinalSHA256, &h.Prerelease, &h.CatalogOrigin, &h.ExpectedSHA256, &h.OriginalName, &h.OriginalURL, &h.ContentURI, &h.DisplayName, &h.TargetOS, &h.TargetArch, &h.TargetVariant)...)
	if err == nil {
		h.CompletedAt = instant(completed)
	}
	return err
}

// RemovedDownloads reads successful downloads without restoring membership or preferences.
func (s *Store) RemovedDownloads(ctx context.Context, ids []int64) (map[int64]Entry, error) {
	if len(ids) == emptyCount {
		return nil, nil
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, sqlRemovedDownloads, noTimestamp, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]Entry)
	for rows.Next() {
		var e Entry
		var h History
		if err := h.scanDownload(rows, &e.RepositoryID, &e.Repo); err != nil {
			return nil, err
		}
		e.History = append(out[e.RepositoryID].History, h)
		out[e.RepositoryID] = e
	}
	return out, rows.Err()
}

func (s *Store) HistoryPaths(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, sqlLibraryPaths)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var path string
		if err = rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, rows.Err()
}

// HasRepository checks a confirmed ID or, before resolution, an unambiguous path.
func (s *Store) HasRepository(ctx context.Context, repo string, id int64) (bool, error) {
	var found bool
	var err error
	if id == unsetID {
		err = s.db.QueryRowContext(ctx, sqlKnownPath, repo).Scan(&found)
	} else {
		err = s.db.QueryRowContext(ctx, sqlKnownRepository, id, repo).Scan(&found)
	}
	return found, err
}

func (s *Store) HasEntry(ctx context.Context, id int64) (bool, error) {
	var active bool
	err := s.db.QueryRowContext(ctx, sqlHasEntrySelectLibraryEntries, id).Scan(&active)
	return active, err
}

func (s *Store) RemoveEntry(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, sqlRemoveEntryUpdateLibraryEntries, time.Now().UnixNano(), id)
	return err
}

func (s *Store) SetTracking(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, sqlSetTrackingUpdateLibraryEntries, enabled, id)
	return err
}

func (s *Store) SetPinned(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, sqlSetPinnedUpdateLibraryEntries, enabled, id)
	return err
}

// Identify applies an official repository response. A transfer may reveal
// that a provisional entry belongs to a previously known repository.
func (s *Store) Identify(ctx context.Context, id, repositoryID int64, repo string) (resultID int64, returnErr error) {
	if repositoryID <= unsetID {
		return unsetID, errors.New(errMsgMissingGitHubRepositoryID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return unsetID, err
	}
	defer rollback(tx, &returnErr)
	var known int64
	var restored bool
	if err = tx.QueryRowContext(ctx, sqlIdentifySelectLibraryEntries, id).Scan(&known, &restored); err != nil {
		return unsetID, err
	}
	if known != unsetID && known != repositoryID {
		return unsetID, errors.New(errMsgGitHubRepositoryIdentityChanged)
	}
	var target int64
	err = tx.QueryRowContext(ctx, sqlEntryByRepositoryID, repositoryID).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		target = id
	} else if err != nil {
		return unsetID, err
	}
	if target != id {
		// Today's owner cannot prove who owned older path-only downloads.
		// A restored entry with no downloads has no such history to protect.
		var ambiguous bool
		if err = tx.QueryRowContext(ctx, sqlUnconfirmedHistory, id, target).Scan(&ambiguous); err != nil {
			return unsetID, err
		}
		if ambiguous {
			return unsetID, ErrUnconfirmedHistory
		}
		if err = mergeEntry(ctx, tx, id, target); err != nil {
			return unsetID, err
		}
		if restored {
			if err = remapRestoredOrder(ctx, tx, id, target); err != nil {
				return unsetID, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, sqlDownloadEntryUpdateLibraryEntries, repositoryID, repo, target); err != nil {
		return unsetID, err
	}
	if err = bindVerifiedPath(ctx, tx, repo, target, repositoryID); err != nil {
		return unsetID, err
	}
	return target, tx.Commit()
}

func mergeEntry(ctx context.Context, tx *sql.Tx, from, to int64) error {
	if _, err := tx.ExecContext(ctx, sqlMergeEntryUpdateLibraryEntries, from, to); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlMergeEntryUpdateDownloadHistory, to, from); err != nil {
		return err
	}
	// Keep the most recent attempt for each resource, and never shorten an
	// outstanding cooldown from either side.
	if _, err := tx.ExecContext(ctx, sqlMergeEntryInsertRefreshState, to, from); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sqlMergeEntryDeleteLibraryEntries, from)
	return err
}

const (
	epochSeconds             = 0
	repositoryKey            = "repository"
	repositoryMetadataPrefix = "repository_metadata/"
)
