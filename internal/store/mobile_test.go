package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

const (
	proofRepoID  = 131
	proofRelease = 192
	proofAsset   = 234
	proofTag     = "v1"
	proofData    = "complete"
	proofOld     = "late"
)

func TestMobileProofAndAttemptOwnership(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	h := History{TaskID: mediaTestFirst, OriginalURL: mediaTestURL, OriginalName: mediaTestOriginal, ContentURI: mediaTestContent + mediaTestFirst, Size: oneRow, CompletedAt: time.Now(), FinalSHA256: mediaTestDigest}
	requireOK(t, db.RecordDownload(ctx, mediaTestRepository, unsetID, h))
	other := h
	other.TaskID = mediaTestSecond
	other.ContentURI = mediaTestContent + mediaTestSecond
	requireOK(t, db.RecordDownload(ctx, mediaTestRepository, unsetID, other))
	read := func() Entry { return entries(t, db, oneRow)[firstIndex] }
	e := read()
	h.ReleaseID, h.AssetID, h.Tag = proofRelease, proofAsset, proofTag
	requireOK(t, db.ProveMobile(ctx, e, proofRepoID, h))
	if err = db.ProveMobile(ctx, e, proofRepoID, h); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	e = read()
	if e.RepositoryID != proofRepoID || len(e.History) != wantCount2 {
		t.Fatal(e)
	}
	for _, item := range e.History {
		if item.Verified || item.FinalSHA256 != mediaTestDigest || (item.TaskID == h.TaskID) != (item.AssetID == proofAsset) {
			t.Fatal(item)
		}
	}
	before, err := db.BeginMobileCheck(ctx, e)
	requireOK(t, err)
	after, err := db.BeginMobileCheck(ctx, e)
	requireOK(t, err)
	requireOK(t, db.CancelMobileCheck(ctx, e.ID, before))
	requireOK(t, db.FinishMobileCheck(ctx, e.ID, after, []byte(proofData)))
	if err = db.FinishMobileCheck(ctx, e.ID, before, []byte(proofOld)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	rows, err := db.MobileChecks(ctx)
	requireOK(t, err)
	if string(rows[e.ID]) != proofData {
		t.Fatal(rows)
	}
	before, err = db.BeginMobileCheck(ctx, e)
	requireOK(t, err)
	requireOK(t, db.RemoveEntry(ctx, e.ID))
	if err = db.ProveMobile(ctx, e, proofRepoID, other); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	_, err = db.AddRepository(ctx, e.Repo, e.RepositoryID, unsetID, nil)
	requireOK(t, err)
	if err = db.FinishMobileCheck(ctx, e.ID, before, []byte(proofOld)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	rows, err = db.MobileChecks(ctx)
	requireOK(t, err)
	if len(rows) != emptyCount {
		t.Fatal(rows)
	}
}

const (
	mobileSchemaPrior       = 11
	mobileSchemaInterrupted = `ALTER TABLE library_entries DROP COLUMN restore_pending;
 DROP TRIGGER mobile_forget; DROP TABLE mobile_choices; DROP TRIGGER mobile_entry; DROP TRIGGER mobile_download; DROP TABLE mobile_checks;
 PRAGMA user_version=11;`
	mobileSchemaResume = `DROP TRIGGER mobile_proof;`
	mobileSchemaAbsent = `SELECT COUNT(*) FROM sqlite_schema WHERE name IN ('mobile_checks','mobile_entry','mobile_download')`
)

func TestMobileSchemaInterrupted(t *testing.T) {
	s := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	ctx := t.Context()
	h := History{TaskID: mediaTestFirst, OriginalName: mediaTestOriginal, TargetOS: mediaTestAndroid, FinalSHA256: mediaTestDigest, ContentURI: mediaTestContent + mediaTestFirst}
	requireOK(t, s.RecordDownload(ctx, mediaTestRepository, proofRepoID, h))
	_, err := s.db.Exec(mobileSchemaInterrupted)
	requireOK(t, err)
	if err = initialize(s.db); err == nil {
		t.Fatal(mobileSchemaInterrupted)
	}
	var version, count int
	requireOK(t, s.db.QueryRow(sqlReadSchemaVersion).Scan(&version))
	requireOK(t, s.db.QueryRow(mobileSchemaAbsent).Scan(&count))
	if version != mobileSchemaPrior || count != emptyCount {
		t.Fatal(version, count)
	}
	_, err = s.db.Exec(mobileSchemaResume)
	requireOK(t, err)
	requireOK(t, initialize(s.db))
	row := entries(t, s, oneRow)[firstIndex].History[firstIndex]
	if row.ContentURI != h.ContentURI || row.FinalSHA256 != h.FinalSHA256 || row.TargetOS != h.TargetOS {
		t.Fatal(row)
	}
}
