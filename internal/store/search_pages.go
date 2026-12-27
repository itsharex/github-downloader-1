package store

import (
	"context"
	"encoding/json"
)

const (
	SearchPagePrefix    = "mobile/search/v1/"
	searchPagePattern   = SearchPagePrefix + "*"
	sqlSaveSearchPage   = "INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)"
	sqlDeleteSearchPage = "DELETE FROM settings WHERE key = ?"
	sqlTrimSearchPages  = `DELETE FROM settings WHERE rowid IN (
		SELECT rowid FROM settings WHERE key GLOB ? ORDER BY rowid DESC LIMIT -1 OFFSET ?
	)`
	sqlDropSearchPages = `DELETE FROM settings WHERE key GLOB ? AND
		(? = 0 OR NOT json_valid(CAST(value AS TEXT)) OR EXISTS (
			SELECT 1 FROM json_each(CAST(settings.value AS TEXT), '$.Items') AS item
			WHERE json_extract(item.value, '$.ID') = ?
		))`
)

// SaveSearchPage replaces a page and removes obsolete pages atomically.
func (s *Store) SaveSearchPage(ctx context.Context, digest string, page any, limit int, obsolete ...string) (err error) {
	data, err := json.Marshal(page)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	for _, id := range obsolete {
		if _, err = tx.ExecContext(ctx, sqlDeleteSearchPage, SearchPagePrefix+id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, sqlSaveSearchPage, SearchPagePrefix+digest, data); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, sqlTrimSearchPages, searchPagePattern, limit); err != nil {
		return err
	}
	return tx.Commit()
}

// DropSearchPages removes pages containing a revoked repository, or all pages on account change.
func (s *Store) DropSearchPages(ctx context.Context, repositoryID int64) error {
	_, err := s.db.ExecContext(ctx, sqlDropSearchPages, searchPagePattern, repositoryID, repositoryID)
	return err
}
