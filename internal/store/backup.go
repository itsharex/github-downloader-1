package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// IDs in these rows are references within one snapshot. Only RepositoryID
// identifies a GitHub repository across installations.
type BackupLibrary struct {
	Categories []Category
	Entries    []BackupEntry
	Order      []int64
}

type BackupEntry struct {
	ID, RepositoryID, CategoryID int64
	Repo                         string
	Tracking, Pinned             bool
	AddedAt                      time.Time
}

type RestoreCounts struct{ Added, Existing, Removed, NewCategories, RemovedCategories int }

const (
	BackupOrderKey = "library_app_order"

	backupRepoPattern = `^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`
	backupBadName     = "\r\n\x00"
	errBackupInvalid  = "invalid backup library"
	errBackupStale    = "application library changed since backup preview"

	sqlBackupEntries = `SELECT id, repository_id, category_id, repo, tracking, pinned, added_at
		FROM active_library_entries ORDER BY id`
	sqlBackupCategory    = `UPDATE library_categories SET name=?,icon=?,color=?,sort_order=? WHERE id=?`
	sqlBackupInsertEntry = `INSERT INTO library_entries(repo,repository_id,added_at,restore_pending) VALUES(?,?,?,1)`
	// Identify uses the local admission time to disambiguate path-only history
	// across a removal. An imported timestamp cannot establish that identity.
	sqlBackupRestoreEntry = `UPDATE library_entries SET category_id=?,tracking=?,pinned=?,
		added_at=CASE WHEN repository_id=0 AND EXISTS(SELECT 1 FROM download_history WHERE entry_id=library_entries.id)
			THEN added_at ELSE ? END,
		repo=CASE WHEN restore_pending THEN ? ELSE repo END,removed_at=?,
		restore_pending=restore_pending OR repository_id=0 WHERE id=?`
	sqlBackupLocalRules  = `SELECT config FROM release_subscriptions WHERE entry_id=?`
	sqlRestoreLocalRules = `UPDATE release_subscriptions SET config=? WHERE entry_id=? AND enabled=0`
	sqlBackupPause       = `UPDATE release_subscriptions SET enabled=0,revision=revision+1,updated_at=?
		WHERE entry_id=? AND enabled AND EXISTS(SELECT 1 FROM library_entries WHERE id=? AND tracking=0)`
)

var (
	ErrBackupConflict       = errors.New(errBackupStale)
	ErrInvalidBackupLibrary = errors.New(errBackupInvalid)
	backupRepo              = regexp.MustCompile(backupRepoPattern)
)

type backupIdentity struct {
	repository  int64
	provisional string
}

// Path-only downloads may coexist with identified repositories at the
// same path. A backup must not assign such history to today's GitHub owner.
func (e BackupEntry) identity() backupIdentity {
	if e.RepositoryID == unsetID {
		return backupIdentity{provisional: strings.ToLower(e.Repo)}
	}
	return backupIdentity{repository: e.RepositoryID}
}

// Use one representative per Unicode simple-fold cycle, matching the
// strings.EqualFold comparison used when the library saves a category.
func categoryNameKey(name string) string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, name)
}

func (b BackupLibrary) Validate() error {
	categories := make(map[int64]bool, len(b.Categories))
	names := make(map[string]bool, len(b.Categories))
	for _, c := range b.Categories {
		name := categoryNameKey(c.Name)
		if c.ID <= unsetID || categories[c.ID] || c.SortOrder < firstIndex ||
			name == emptyString || names[name] || strings.TrimSpace(c.Name) != c.Name || strings.ContainsAny(name, backupBadName) {
			return ErrInvalidBackupLibrary
		}
		categories[c.ID], names[name] = true, true
	}
	entries := make(map[int64]bool, len(b.Entries))
	repos := make(map[backupIdentity]bool, len(b.Entries))
	for _, e := range b.Entries {
		k := e.identity()
		if e.ID <= unsetID || entries[e.ID] || e.RepositoryID < unsetID || repos[k] ||
			e.CategoryID != unsetID && !categories[e.CategoryID] ||
			!fs.ValidPath(e.Repo) || !backupRepo.MatchString(e.Repo) || !e.AddedAt.Equal(instant(timestamp(e.AddedAt))) {
			return ErrInvalidBackupLibrary
		}
		entries[e.ID], repos[k] = true, true
	}
	for _, id := range b.Order {
		if !entries[id] {
			return ErrInvalidBackupLibrary
		}
		delete(entries, id)
	}
	return nil
}

// BackupLibrary reads just the portable fields in a single SQLite snapshot.
func (s *Store) BackupLibrary(ctx context.Context) (b BackupLibrary, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return b, err
	}
	defer rollback(tx, &err)
	if b, err = readBackupLibrary(ctx, tx); err != nil {
		return b, err
	}
	return b, tx.Commit()
}

func readBackupLibrary(ctx context.Context, tx *sql.Tx) (b BackupLibrary, err error) {
	b.Categories, err = readCategories(tx.QueryContext(ctx, sqlListCategories))
	if err != nil {
		return b, err
	}
	rows, err := tx.QueryContext(ctx, sqlBackupEntries)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	active := make(map[int64]bool)
	for rows.Next() {
		var e BackupEntry
		var added int64
		if err = rows.Scan(&e.ID, &e.RepositoryID, &e.CategoryID, &e.Repo, &e.Tracking, &e.Pinned, &added); err != nil {
			return b, err
		}
		e.AddedAt = instant(added)
		b.Entries = append(b.Entries, e)
		active[e.ID] = true
	}
	if err = rows.Err(); err != nil {
		return b, err
	}
	ids, err := readLibraryOrder(ctx, tx)
	if err != nil {
		return b, err
	}
	// The stored drag order can still reference apps removed since the last drag.
	for _, id := range ids {
		if active[id] {
			b.Order = append(b.Order, id)
			delete(active, id)
		}
	}
	return b, nil
}

func readLibraryOrder(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	var data []byte
	err := tx.QueryRowContext(ctx, sqlGetSelectSettings, BackupOrderKey).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []int64
	err = json.Unmarshal(data, &ids)
	return ids, err
}

func remapRestoredOrder(ctx context.Context, tx *sql.Tx, from, to int64) error {
	order, err := readLibraryOrder(ctx, tx)
	if err != nil || !slices.Contains(order, from) {
		return err
	}
	if slices.Contains(order, to) {
		order = slices.DeleteFunc(order, func(id int64) bool { return id == from })
	} else {
		order[slices.Index(order, from)] = to
	}
	return writeBackupSetting(ctx, tx, BackupOrderKey, order)
}

// RestoreLibrary plans against the live transaction. The caller owns the
// preference allowlist; never pass arbitrary backup keys as settings.
func (s *Store) RestoreLibrary(ctx context.Context, b BackupLibrary, replace bool, settings map[string]any, preview bool, expected *BackupLibrary, reset bool) (counts RestoreCounts, err error) {
	if err = b.Validate(); err != nil {
		return counts, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: preview})
	if err != nil {
		return counts, err
	}
	defer rollback(tx, &err)
	local, err := readBackupLibrary(ctx, tx)
	if err != nil {
		return counts, err
	}
	if expected != nil && (!slices.Equal(expected.Categories, local.Categories) || !slices.Equal(expected.Entries, local.Entries) || !slices.Equal(expected.Order, local.Order)) {
		return counts, ErrBackupConflict
	}
	names := make(map[string]int64, len(local.Categories))
	for _, c := range local.Categories {
		names[categoryNameKey(c.Name)] = c.ID
	}
	for _, c := range b.Categories {
		if names[categoryNameKey(c.Name)] == unsetID {
			counts.NewCategories++
		}
	}
	active := make(map[backupIdentity]int64, len(local.Entries))
	for _, e := range local.Entries {
		active[e.identity()] = e.ID
	}
	for _, e := range b.Entries {
		if active[e.identity()] == unsetID {
			counts.Added++
		} else {
			counts.Existing++
		}
	}
	if replace {
		counts.Removed = len(local.Entries) - counts.Existing
		counts.RemovedCategories = len(local.Categories) - (len(b.Categories) - counts.NewCategories)
	}
	if preview {
		return counts, nil
	}

	categories, err := restoreBackupCategories(ctx, tx, b.Categories, names, replace)
	if err != nil {
		return counts, err
	}
	ids := make(map[int64]int64, len(b.Entries))
	now := time.Now().UnixNano()
	for _, e := range b.Entries {
		key := e.identity()
		id := active[key]
		delete(active, key)
		if id == unsetID {
			id, err = restoreBackupID(ctx, tx, e)
			if err != nil {
				return counts, err
			}
		} else if !replace {
			continue
		} else if e.Tracking {
			// Resuming version checks must not re-arm a local automatic download.
			if _, err = tx.ExecContext(ctx, sqlBackupPause, now, id, id); err != nil {
				return counts, err
			}
		}
		if _, err = tx.ExecContext(ctx, sqlBackupRestoreEntry, categories[e.CategoryID], e.Tracking, e.Pinned, timestamp(e.AddedAt), e.Repo, noTimestamp, id); err != nil {
			return counts, err
		}
		ids[e.ID] = id
	}
	if replace {
		// The normal removal trigger revokes recurring jobs and clears rules.
		// Retain the local draft for rollback, never its permission to run.
		for _, id := range active {
			var rules []byte
			if err := tx.QueryRowContext(ctx, sqlBackupLocalRules, id).Scan(&rules); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return counts, err
			}
			if _, err = tx.ExecContext(ctx, sqlRemoveEntryUpdateLibraryEntries, now, id); err != nil {
				return counts, err
			}
			if rules != nil {
				if _, err = tx.ExecContext(ctx, sqlRestoreLocalRules, rules, id); err != nil {
					return counts, err
				}
			}
		}
	}
	if reset {
		if _, err = tx.ExecContext(ctx, sqlMobileReset); err != nil {
			return counts, err
		}
	}
	for key, value := range settings {
		if err = writeBackupSetting(ctx, tx, key, value); err != nil {
			return counts, err
		}
	}
	if err = writeBackupSetting(ctx, tx, BackupOrderKey, restoreBackupOrder(local, b, ids, replace)); err != nil {
		return counts, err
	}
	return counts, tx.Commit()
}

func writeBackupSetting(ctx context.Context, tx *sql.Tx, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, sqlPutInsertSettings, key, data)
	return err
}

func restoreBackupCategories(ctx context.Context, tx *sql.Tx, categories []Category, names map[string]int64, replace bool) (map[int64]int64, error) {
	ids := make(map[int64]int64, len(categories))
	categories = slices.Clone(categories)
	slices.SortStableFunc(categories, func(a, b Category) int { return cmp.Compare(a.SortOrder, b.SortOrder) })
	for rank, c := range categories {
		name := categoryNameKey(c.Name)
		id := names[name]
		delete(names, name)
		if id == unsetID {
			var position int
			if err := tx.QueryRowContext(ctx, sqlCreateCategory, c.Name, c.Icon, c.Color).Scan(&id, &position); err != nil {
				return nil, err
			}
		}
		if replace {
			if _, err := tx.ExecContext(ctx, sqlBackupCategory, c.Name, c.Icon, c.Color, rank, id); err != nil {
				return nil, err
			}
		}
		ids[c.ID] = id
	}
	if replace {
		for _, id := range names {
			if _, err := tx.ExecContext(ctx, sqlDeleteCategory, id); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// Reuse a removed row without changing its verified path or cache bindings.
// New rows carry an expected ID only. No metadata or refresh success is imported.
func restoreBackupID(ctx context.Context, tx *sql.Tx, e BackupEntry) (int64, error) {
	var id int64
	var err error
	if e.RepositoryID == unsetID {
		err = tx.QueryRowContext(ctx, sqlUnidentifiedEntryByName, e.Repo).Scan(&id)
	} else {
		err = tx.QueryRowContext(ctx, sqlEntryByRepositoryID, e.RepositoryID).Scan(&id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	result, err := tx.ExecContext(ctx, sqlBackupInsertEntry, e.Repo, e.RepositoryID, timestamp(e.AddedAt))
	if err != nil {
		return unsetID, err
	}
	return result.LastInsertId()
}

func restoreBackupOrder(local, b BackupLibrary, ids map[int64]int64, replace bool) []int64 {
	if !replace && len(ids) == emptyCount {
		return local.Order
	}
	var order []int64
	incoming := b.Order
	if !replace && len(local.Entries) != emptyCount {
		order = local.customOrder()
		incoming = b.customOrder()
	}
	for _, old := range incoming {
		if id := ids[old]; id != unsetID {
			order = append(order, id)
		}
	}
	return order
}

// Library custom sorting puts unranked apps first, newest first. Materialize
// that prefix before appending a second library so neither group interleaves.
func (b BackupLibrary) customOrder() []int64 {
	ranked := make(map[int64]bool, len(b.Order))
	for _, id := range b.Order {
		ranked[id] = true
	}
	var extra []BackupEntry
	for _, e := range b.Entries {
		if !ranked[e.ID] {
			extra = append(extra, e)
		}
	}
	slices.SortFunc(extra, func(a, b BackupEntry) int {
		if d := b.AddedAt.Compare(a.AddedAt); d != emptyCount {
			return d
		}
		return cmp.Compare(b.ID, a.ID)
	})
	order := make([]int64, emptyCount, len(b.Entries))
	for _, e := range extra {
		order = append(order, e.ID)
	}
	return append(order, b.Order...)
}
