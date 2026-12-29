package store

import (
	"path/filepath"
	"testing"
	"time"
)

const (
	mediaTestRepository = "sample/mobile"
	mediaTestURL        = "https://github.com/sample/mobile/releases/download/v1/app.apk"
	mediaTestOriginal   = "app.apk"
	mediaTestRenamed    = "app (1).apk"
	mediaTestAndroid    = "android"
	mediaTestLinux      = "linux"
	mediaTestABI        = "arm64"
	mediaTestVariant    = "standard"
	mediaTestContent    = "content://media/external_primary/downloads/"
	mediaTestFirst      = "11"
	mediaTestSecond     = "12"
	mediaTestDigest     = "local-digest"
	mediaTestV10        = `ALTER TABLE library_entries DROP COLUMN restore_pending;
 DROP TRIGGER mobile_forget; DROP TABLE mobile_choices; DROP TRIGGER mobile_entry;
 DROP TRIGGER mobile_download;
 DROP TRIGGER mobile_proof;
 DROP TABLE mobile_checks;
 ALTER TABLE download_history DROP COLUMN target_os;
 ALTER TABLE download_history DROP COLUMN target_arch;
 ALTER TABLE download_history DROP COLUMN target_variant;
 PRAGMA user_version=10;`
	mediaTestCorrupt = `UPDATE download_history SET target_arch='' WHERE task_id=?`
)

func TestMediaTargetsIndependentOfTaskAndDisplayName(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(file)
	requireOK(t, err)
	h := History{OriginalName: mediaTestOriginal, OriginalURL: mediaTestURL, TargetOS: mediaTestAndroid, TargetArch: mediaTestABI, TargetVariant: mediaTestVariant, CompletedAt: time.Now(), Size: oneRow, FinalSHA256: mediaTestDigest, ContentURI: mediaTestContent + mediaTestFirst, DisplayName: mediaTestRenamed, TaskID: mediaTestFirst}
	var refs []PublishedTask
	for _, id := range []string{mediaTestFirst, mediaTestSecond} {
		if id == mediaTestSecond {
			h.TaskID = id
			h.ContentURI = mediaTestContent + id
			h.TargetOS = mediaTestLinux
			h.TargetVariant = emptyString
			h.DisplayName = mediaTestOriginal
		}
		requireOK(t, db.CompleteMedia(ctx, mediaTestRepository, emptyCount, h, h))
		refs = append(refs, PublishedTask{ID: id, Size: h.Size, OriginalName: h.OriginalName, OriginalURL: h.OriginalURL, ContentURI: h.ContentURI, DisplayName: h.DisplayName, CompletedAt: h.CompletedAt, FinalSHA256: h.FinalSHA256, TargetOS: h.TargetOS, TargetArch: h.TargetArch, TargetVariant: h.TargetVariant})
	}
	_, err = db.db.Exec(mediaTestCorrupt, mediaTestSecond)
	requireOK(t, err)
	removed, err := db.ClearTaskRecords(ctx, refs, nil)
	requireOK(t, err)
	if len(removed) != oneRow || removed[firstIndex] != mediaTestFirst {
		t.Fatal(removed)
	}
	requireOK(t, db.Close())
	reopened := openLibrary(t, file)
	history := entries(t, reopened, oneRow)[firstIndex].History
	if len(history) != wantCount2 {
		t.Fatal(history)
	}
	for _, item := range history {
		if item.OriginalName != mediaTestOriginal {
			t.Fatal(item)
		}
		if item.TaskID == mediaTestFirst && (item.TargetOS != mediaTestAndroid || item.TargetVariant != mediaTestVariant || item.TargetArch != mediaTestABI || item.DisplayName != mediaTestRenamed) {
			t.Fatal(item)
		}
		if item.TaskID == mediaTestSecond && item.TargetOS != mediaTestLinux {
			t.Fatal(item)
		}
	}
}

func TestMediaV10UpgradeDoesNotInferTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	h := History{TaskID: mediaTestFirst, OriginalName: mediaTestOriginal, OriginalURL: mediaTestURL, ContentURI: mediaTestContent + mediaTestFirst, DisplayName: mediaTestRenamed, CompletedAt: time.Now()}
	requireOK(t, db.RecordDownload(t.Context(), mediaTestRepository, emptyCount, h))
	_, err = db.db.Exec(mediaTestV10)
	requireOK(t, err)
	requireOK(t, db.Close())
	got := entries(t, openLibrary(t, path), oneRow)[firstIndex].History[firstIndex]
	if got.OriginalName != h.OriginalName || got.DisplayName != h.DisplayName || got.TargetOS != emptyString || got.TargetArch != emptyString || got.TargetVariant != emptyString {
		t.Fatal(got)
	}
}
