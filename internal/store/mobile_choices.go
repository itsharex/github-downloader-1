package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
)

const (
	sqlMobileChoices = `CREATE TABLE mobile_choices(
 repo_id INTEGER NOT NULL PRIMARY KEY,
 pending TEXT NOT NULL DEFAULT '', pending_scope TEXT NOT NULL DEFAULT '',
 learned TEXT NOT NULL DEFAULT '', scope TEXT NOT NULL DEFAULT '', variant TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
 authorization TEXT NOT NULL DEFAULT ''
 );
 CREATE TRIGGER mobile_forget AFTER UPDATE OF tracking,removed_at,repository_id,repo ON library_entries
 WHEN NEW.tracking<>OLD.tracking OR NEW.removed_at<>OLD.removed_at OR NEW.repository_id<>OLD.repository_id OR NEW.repo<>OLD.repo BEGIN
 DELETE FROM mobile_choices WHERE repo_id=OLD.repository_id;
 END;`
	// Removal already revoked the old rule. Reopening the same repository
	// must keep the explicit selection made after removal, including a newer
	// pending selection when an earlier download finishes first.
	sqlMobileReactivate = `DROP TRIGGER mobile_forget;
 CREATE TRIGGER mobile_forget AFTER UPDATE OF tracking,removed_at,repository_id,repo ON library_entries
 WHEN NEW.repository_id<>OLD.repository_id OR NEW.repo<>OLD.repo
 OR ((NEW.tracking<>OLD.tracking OR NEW.removed_at<>OLD.removed_at)
     AND NOT (OLD.removed_at<>-9223372036854775808 AND NEW.removed_at=-9223372036854775808)) BEGIN
 DELETE FROM mobile_choices WHERE repo_id=OLD.repository_id;
 END;`
	sqlMobileLearn = `INSERT INTO mobile_choices(repo_id,pending,pending_scope) VALUES(?,?,?)
 ON CONFLICT(repo_id) DO UPDATE SET pending=excluded.pending,pending_scope=excluded.pending_scope`
	sqlMobilePublish = `UPDATE mobile_choices SET learned=pending,scope=pending_scope,variant=?1,arch=?2,pending='',pending_scope='',
 authorization=CASE WHEN variant=?1 AND arch=?2 AND scope=pending_scope THEN authorization ELSE '' END
 WHERE repo_id=?3 AND pending=?4 AND pending<>''`
	sqlMobileRules     = `SELECT repo_id,learned,scope,variant,arch,authorization FROM mobile_choices WHERE learned<>''`
	sqlForgetChoice    = `DELETE FROM mobile_choices WHERE repo_id=? AND learned=?`
	sqlMobileSubscribe = `UPDATE mobile_choices SET authorization=? WHERE repo_id=? AND learned=? AND authorization=?
 AND EXISTS (SELECT 1 FROM active_library_entries WHERE repository_id=? AND tracking=1)`
	sqlMobileGuard = `SELECT EXISTS(SELECT 1 FROM mobile_choices m JOIN active_library_entries e ON e.repository_id=m.repo_id
 LEFT JOIN mobile_checks c ON c.entry_id=e.id WHERE e.tracking=1 AND m.repo_id=? AND m.learned=? AND m.scope=? AND m.variant=? AND m.arch=?
 AND ((?='' AND c.result=? AND c.ticket='') OR (?<>'' AND m.authorization=? AND (SELECT json_extract(CAST(value AS TEXT),'$.Epoch') FROM settings WHERE key=? AND json_extract(CAST(value AS TEXT),'$.Automatic')=1)=?
 AND (SELECT count(*) FROM download_history WHERE entry_id=e.id)=?))
 AND NOT EXISTS (SELECT 1 FROM download_history h WHERE h.entry_id=e.id AND h.release_id=? AND h.asset_id=?))`
	sqlMobileReset  = `DELETE FROM mobile_choices;DELETE FROM mobile_checks;`
	MobilePolicyKey = "android.automation"
)

type MobileRule struct{ Learned, Scope, Variant, Arch, Authorization string }
type MobilePolicy struct {
	Automatic, Alerts bool
	Epoch             string
}
type MobileIntent struct {
	HistoryCount int
	Learn        string
	Rule         MobileRule
	Check        []byte
	Policy       MobilePolicy
}

func (s *Store) MobileRules(ctx context.Context) (map[int64]MobileRule, error) {
	rows, err := s.db.QueryContext(ctx, sqlMobileRules)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]MobileRule)
	for rows.Next() {
		var id int64
		var r MobileRule
		if err = rows.Scan(&id, &r.Learned, &r.Scope, &r.Variant, &r.Arch, &r.Authorization); err != nil {
			return nil, err
		}
		out[id] = r
	}
	return out, rows.Err()
}
func (s *Store) ForgetMobile(ctx context.Context, repo int64, r MobileRule) error {
	return mobileWrite(s.db.ExecContext(ctx, sqlForgetChoice, repo, r.Learned))
}
func (s *Store) SubscribeMobile(ctx context.Context, repo int64, r MobileRule, enable bool) error {
	grant := emptyString
	if enable {
		grant = rand.Text()
	}
	return mobileWrite(s.db.ExecContext(ctx, sqlMobileSubscribe, grant, repo, r.Learned, r.Authorization, repo))
}
func (s *Store) MobilePolicy(ctx context.Context) (p MobilePolicy, err error) {
	err = s.Get(ctx, MobilePolicyKey, &p)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

// SavePreferences commits mobile route consent with its destinations. A scope
// change invalidates learned choices in the same transaction as the setting.
func (s *Store) SavePreferences(ctx context.Context, values map[string]any, reset bool) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if reset {
		if _, err = tx.ExecContext(ctx, sqlMobileReset); err != nil {
			return err
		}
	}
	for key, value := range values {
		data, e := json.Marshal(value)
		if e != nil {
			return e
		}
		if _, err = tx.ExecContext(ctx, sqlPutInsertSettings, key, data); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// The queue record and selection owner share a commit. A slow old task
// cannot win against a later selection, even after process recreation.
func (s *Store) EnqueueMobile(ctx context.Context, id string, task any, repo, release, asset int64, in MobileIntent) (err error) {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx, sqlSaveTaskInsertTasks, id, data); err != nil {
		return err
	}
	if in.Learn != emptyString {
		if _, err = tx.ExecContext(ctx, sqlMobileLearn, repo, id, in.Learn); err != nil {
			return err
		}
	} else {
		r := in.Rule
		grant := emptyString
		if in.Policy.Automatic {
			grant = r.Authorization
			if grant == emptyString || in.Policy.Epoch == emptyString {
				return sql.ErrNoRows
			}
		}

		var ok bool
		if err = tx.QueryRowContext(ctx, sqlMobileGuard, repo, r.Learned, r.Scope, r.Variant, r.Arch, grant, in.Check, grant, grant, MobilePolicyKey, in.Policy.Epoch, in.HistoryCount, release, asset).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return sql.ErrNoRows
		}
	}
	return tx.Commit()
}
