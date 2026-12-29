package store

import (
	"context"
	"crypto/rand"
	"database/sql"
)

const (
	sqlMobileChecks = `CREATE TABLE mobile_checks (
 entry_id INTEGER NOT NULL PRIMARY KEY REFERENCES library_entries(id) ON DELETE CASCADE,
 ticket TEXT NOT NULL, result BLOB NOT NULL DEFAULT X''
);
CREATE TRIGGER mobile_entry AFTER UPDATE OF tracking,removed_at,repository_id,repo ON library_entries
WHEN NEW.tracking<>OLD.tracking OR NEW.removed_at<>OLD.removed_at OR NEW.repository_id<>OLD.repository_id OR NEW.repo<>OLD.repo BEGIN
 DELETE FROM mobile_checks WHERE entry_id=OLD.id;
END;
CREATE TRIGGER mobile_download AFTER INSERT ON download_history BEGIN
 DELETE FROM mobile_checks WHERE entry_id=NEW.entry_id;
END;
CREATE TRIGGER mobile_proof AFTER UPDATE OF entry_id,asset_id ON download_history BEGIN
 DELETE FROM mobile_checks WHERE entry_id IN (OLD.entry_id,NEW.entry_id);
END;`
	sqlMobileBegin = `INSERT INTO mobile_checks(entry_id,ticket)
 SELECT id,? FROM active_library_entries WHERE id=? AND repository_id=? AND added_at=? AND repo=? AND tracking=1
 AND (SELECT count(*) FROM download_history WHERE entry_id=?)=?
 ON CONFLICT(entry_id) DO UPDATE SET ticket=excluded.ticket`
	sqlMobileEnd     = `UPDATE mobile_checks SET result=?,ticket='' WHERE entry_id=? AND ticket=? AND ticket<>''`
	sqlMobileCancel  = `UPDATE mobile_checks SET ticket='' WHERE entry_id=? AND ticket=? AND ticket<>''`
	sqlMobileRecover = `UPDATE mobile_checks SET ticket='' WHERE ticket<>''`
	sqlMobileList    = `SELECT entry_id,result FROM mobile_checks WHERE length(result)>0`
	sqlProveEntry    = `UPDATE library_entries SET repository_id=?1 WHERE id=?2 AND added_at=?3 AND repo=?4 AND removed_at=?5 AND repository_id IN (0,?1)
 AND NOT EXISTS(SELECT 1 FROM library_entries WHERE id<>?2 AND (repository_id=?1 OR repo=?4 AND repository_id>0))`
	sqlProveFile = `UPDATE download_history SET release_id=?,asset_id=?,tag=?,prerelease=?,updated_at=?,target_os=?,target_arch=?,target_variant=?
 WHERE entry_id=? AND task_id=? AND asset_id=0 AND release_id=0 AND tag='' AND original_url=? AND size=? AND final_sha256=? AND content_uri=? AND original_name=?`
	mobileSingleRow = 1
)

func mobileWrite(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n != mobileSingleRow {
		return sql.ErrNoRows
	}
	return err
}

// A newer attempt takes ownership before any requests, even if it later fails.
func (s *Store) BeginMobileCheck(ctx context.Context, e Entry) (string, error) {
	ticket := rand.Text()
	return ticket, mobileWrite(s.db.ExecContext(ctx, sqlMobileBegin, ticket, e.ID, e.RepositoryID, timestamp(e.AddedAt), e.Repo, e.ID, len(e.History)))
}
func (s *Store) FinishMobileCheck(ctx context.Context, id int64, ticket string, result []byte) error {
	return mobileWrite(s.db.ExecContext(ctx, sqlMobileEnd, result, id, ticket))
}

// Cancellation preserves the last result. A newer owner or a removed entry
// makes cleanup a no-op.
func (s *Store) CancelMobileCheck(ctx context.Context, id int64, ticket string) error {
	_, err := s.db.ExecContext(ctx, sqlMobileCancel, id, ticket)
	return err
}

// RecoverMobileChecks runs only at mobile app startup, before any checks run.
func (s *Store) RecoverMobileChecks(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, sqlMobileRecover)
	return err
}

func (s *Store) MobileChecks(ctx context.Context) (map[int64][]byte, error) {
	rows, err := s.db.QueryContext(ctx, sqlMobileList)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64][]byte)
	for rows.Next() {
		var id int64
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		out[id] = data
	}
	return out, rows.Err()
}

// Only bind this task. Its original verification and digest source are immutable.
func (s *Store) ProveMobile(ctx context.Context, e Entry, id int64, h History) (returnErr error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &returnErr)
	if err = mobileWrite(tx.ExecContext(ctx, sqlProveEntry, id, e.ID, timestamp(e.AddedAt), e.Repo, noTimestamp)); err != nil {
		return err
	}
	if err = mobileWrite(tx.ExecContext(ctx, sqlProveFile, h.ReleaseID, h.AssetID, h.Tag, h.Prerelease, h.UpdatedAt, h.TargetOS, h.TargetArch, h.TargetVariant, e.ID, h.TaskID, h.OriginalURL, h.Size, h.FinalSHA256, h.ContentURI, h.OriginalName)); err != nil {
		return err
	}
	return tx.Commit()
}
