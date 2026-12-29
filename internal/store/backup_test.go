package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

const (
	backupTestAccent      = "blue"
	backupTestIcon        = "folder-open"
	backupTestAlias       = "A"
	backupTestEscape      = "owner/.."
	backupTestEncoded     = "owner/%2Fproject"
	backupTestSub         = `{"mode":"recurring"}`
	backupTestInvalidJSON = "{"
	backupDottedI         = "İ"
	backupLowerI          = "i"
	backupSigma           = "Σ"
	backupFinalSigma      = "ς"
	backupNextTask        = "verified-task"
)

func TestBackupProvisionalRestoresRemovedMembership(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testAB, sampleID42, History{TaskID: testOld}))
	known := entries(t, db, singleItem)[firstIndex].ID
	requireOK(t, db.RemoveEntry(ctx, known))
	in := BackupLibrary{
		Categories: []Category{{ID: sampleID1, Name: testNew}},
		Entries: []BackupEntry{
			{ID: sampleID1, Repo: testAB, AddedAt: time.Now().UTC().Add(time.Second), Tracking: true, Pinned: true, CategoryID: sampleID1},
			{ID: sampleID2, Repo: testAliceTool, RepositoryID: sampleID23},
		},
		Order: []int64{sampleID2, sampleID1},
	}
	_, err := db.RestoreLibrary(ctx, in, false, nil, false, nil, false)
	requireOK(t, err)
	before := backupSnapshot(t, db)
	id, err := db.Identify(ctx, before.Entries[firstIndex].ID, sampleID42, testAB)
	requireOK(t, err)
	after := backupSnapshot(t, db)
	if id != known || !slices.Equal(after.Order, []int64{before.Order[firstIndex], known}) {
		t.Fatal(before, after)
	}
	e := entries(t, db, wantCount2)[firstIndex]
	if !e.Tracking || !e.Pinned || e.CategoryID != after.Categories[firstIndex].ID || len(e.History) != singleItem || e.History[firstIndex].TaskID != testOld {
		t.Fatal(e)
	}
}

func TestBackupPathOnlyMergeWithActiveRepository(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testAB, sampleID42, History{TaskID: testOld}))
	known := entries(t, db, singleItem)[firstIndex]
	other, err := db.AddRepository(ctx, testAliceTool, sampleID23, unsetID, nil)
	requireOK(t, err)
	order := []int64{known.ID, other}
	requireOK(t, db.Put(ctx, BackupOrderKey, order))
	in := BackupLibrary{
		Categories: []Category{{ID: sampleID1, Name: testNew}},
		Entries: []BackupEntry{{
			ID: sampleID1, Repo: testAB, AddedAt: known.AddedAt.Add(-time.Hour),
			Pinned: true, CategoryID: sampleID1, Tracking: false,
		}},
		Order: []int64{sampleID1},
	}
	_, err = db.RestoreLibrary(ctx, in, false, nil, false, nil, false)
	requireOK(t, err)
	pending := entries(t, db, wantCount2+singleItem)[wantCount2]
	if !pending.RestorePending || pending.RepositoryID != unsetID || len(pending.History) != emptyCount ||
		!pending.Pinned || pending.CategoryID == unsetID || pending.Tracking || !pending.AddedAt.Before(known.AddedAt) {
		t.Fatal(pending)
	}
	id, err := db.Identify(ctx, pending.ID, sampleID42, testAB)
	requireOK(t, err)
	merged := entries(t, db, wantCount2)[firstIndex]
	after := backupSnapshot(t, db)
	if id != known.ID || !reflect.DeepEqual(merged, known) || !slices.Equal(after.Order, order) {
		t.Fatal(known, merged, after.Order)
	}
}

func TestBackupReplaceKeepsLocalHistoryBoundary(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testAB, unsetID, History{TaskID: testOld, CompletedAt: time.Now().Add(-time.Hour)}))
	id, err := db.AddRepository(ctx, testAB, sampleID42, unsetID, nil)
	requireOK(t, err)
	requireOK(t, db.RemoveEntry(ctx, id))
	local := backupSnapshot(t, db)
	provisional := local.Entries[firstIndex].ID
	remote := BackupLibrary{Entries: slices.Clone(local.Entries)}
	remote.Entries[firstIndex].AddedAt = time.Now().UTC().Add(time.Hour)
	for _, snapshot := range []BackupLibrary{remote, local} {
		_, err = db.RestoreLibrary(ctx, snapshot, true, nil, false, nil, false)
		requireOK(t, err)
		if _, err = db.Identify(ctx, provisional, sampleID42, testAB); !errors.Is(err, ErrUnconfirmedHistory) {
			t.Fatal(err)
		}
		e := entries(t, db, singleItem)[firstIndex]
		if e.ID != provisional || e.RepositoryID != unsetID || len(e.History) != singleItem || e.History[firstIndex].TaskID != testOld {
			t.Fatal(e)
		}
	}
}

func TestBackupReplaceUpdatesOnlyPendingPath(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	in := BackupLibrary{Entries: []BackupEntry{{ID: sampleID1, RepositoryID: sampleID42, Repo: testBeforeRepo}}}
	restore := func(replace bool, want string) int64 {
		t.Helper()
		_, err := db.RestoreLibrary(ctx, in, replace, nil, false, nil, false)
		requireOK(t, err)
		e := backupSnapshot(t, db).Entries[firstIndex]
		if e.Repo != want || e.Tracking {
			t.Fatal(e)
		}
		return e.ID
	}
	restore(true, testBeforeRepo)
	in.Entries[firstIndex].Repo = testAfterRepo
	restore(false, testBeforeRepo)
	id := restore(true, testAfterRepo)
	found, err := db.HasRepository(ctx, testAfterRepo, unsetID)
	requireOK(t, err)
	if found {
		t.Fatal(testAfterRepo)
	}
	_, err = db.Identify(ctx, id, sampleID42, testAfterRepo)
	requireOK(t, err)
	in.Entries[firstIndex].Repo = testBeforeRepo
	restore(true, testAfterRepo)
}

func TestBackupPathNeedsVerification(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	now := time.Now().UTC()
	in := BackupLibrary{Entries: []BackupEntry{
		{ID: sampleID1, Repo: testAB, RepositoryID: sampleID42, AddedAt: now},
		{ID: sampleID2, Repo: testAliceTool, RepositoryID: sampleID23, AddedAt: now},
	}}
	_, err = db.RestoreLibrary(ctx, in, false, nil, false, nil, false)
	requireOK(t, db.Close())
	requireOK(t, err)
	db = openLibrary(t, path)
	verified := backupSnapshot(t, db).Entries[secondIndex]
	_, err = db.Identify(ctx, verified.ID, verified.RepositoryID, verified.Repo)
	requireOK(t, err)
	requireOK(t, db.RecordDownload(ctx, testAB, unsetID, History{TaskID: testNew, CompletedAt: now.Add(time.Second)}))
	requireOK(t, db.RecordDownload(ctx, verified.Repo, unsetID, History{TaskID: backupNextTask, CompletedAt: now.Add(time.Second)}))
	rows := entries(t, db, wantCount2+singleItem)
	if len(rows[firstIndex].History) != emptyCount || len(rows[secondIndex].History) != singleItem || rows[wantCount2].RepositoryID != unsetID || len(rows[wantCount2].History) != singleItem {
		t.Fatal(rows)
	}
	for _, e := range in.Entries {
		found, err := db.HasRepository(ctx, e.Repo, unsetID)
		requireOK(t, err)
		if found != (e.Repo == verified.Repo) {
			t.Fatal(e, found)
		}
	}
}

func TestBackupCategoryCaseFolding(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	for _, name := range []string{backupDottedI, backupLowerI, backupSigma} {
		_, err := db.SaveCategory(ctx, Category{Name: name})
		requireOK(t, err)
	}
	before := backupSnapshot(t, db)
	in := BackupLibrary{Categories: []Category{{ID: sampleID1, Name: backupFinalSigma}}}
	counts, err := db.RestoreLibrary(ctx, in, false, nil, false, nil, false)
	requireOK(t, err)
	if counts.NewCategories != emptyCount || !slices.Equal(before.Categories, backupSnapshot(t, db).Categories) {
		t.Fatal(counts)
	}
	in.Categories = append(in.Categories, Category{ID: sampleID2, Name: backupSigma})
	if !errors.Is(in.Validate(), ErrInvalidBackupLibrary) {
		t.Fatal(in)
	}
}

func backupSnapshot(t *testing.T, db *Store) BackupLibrary {
	t.Helper()
	b, err := db.BackupLibrary(t.Context())
	requireOK(t, err)
	requireOK(t, b.Validate())
	return b
}

func TestBackupLibraryMergeAndPreview(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	local, err := db.SaveCategory(ctx, Category{Name: testA})
	requireOK(t, err)
	stay, err := db.AddRepository(ctx, testAfterRepo, sampleID42, local.ID, nil)
	requireOK(t, err)
	other, err := db.AddRepository(ctx, testAB, sampleID8, unsetID, nil)
	requireOK(t, err)
	requireOK(t, db.Put(ctx, BackupOrderKey, []int64{sampleID45, stay, stay}))
	before := backupSnapshot(t, db)
	if !slices.Equal(before.Order, []int64{stay}) {
		t.Fatal(before)
	}
	// Backup IDs overlap unrelated local rows. The known project has moved
	// and its old name and category must not override newer local choices.
	in := BackupLibrary{
		Categories: []Category{
			{ID: sampleID1, Name: testNew, Icon: backupTestIcon, Color: backupTestAccent},
			{ID: sampleID2, Name: backupTestAlias, Icon: backupTestIcon, SortOrder: secondIndex},
		},
		Entries: []BackupEntry{
			{ID: sampleID1, RepositoryID: sampleID23, Repo: testAliceTool, CategoryID: sampleID1, Pinned: true, Tracking: true, AddedAt: time.Now().UTC()},
			{ID: sampleID2, RepositoryID: sampleID42, Repo: testBeforeRepo, CategoryID: sampleID1, Pinned: true},
			{ID: sampleID3, RepositoryID: sampleID12, Repo: testExampleProject, CategoryID: sampleID2},
		},
		Order: []int64{sampleID3, sampleID2, sampleID1},
	}
	settings := map[string]any{testAttachmentFallback: true}
	preview, err := db.RestoreLibrary(ctx, in, false, settings, true, &before, false)
	requireOK(t, err)
	if preview != (RestoreCounts{Added: wantCount2, Existing: wantCount1, NewCategories: wantCount1}) || !reflect.DeepEqual(before, backupSnapshot(t, db)) {
		t.Fatal(preview)
	}
	var saved bool
	if err = db.Get(ctx, testAttachmentFallback, &saved); err == nil {
		t.Fatal(saved)
	}
	got, err := db.RestoreLibrary(ctx, in, false, settings, false, &before, false)
	requireOK(t, err)
	requireOK(t, db.Get(ctx, testAttachmentFallback, &saved))
	after := backupSnapshot(t, db)
	if got != preview || !saved || len(after.Categories) != wantCount2 || after.Categories[firstIndex] != local ||
		after.Categories[secondIndex].Icon != backupTestIcon || after.Categories[secondIndex].Color != backupTestAccent ||
		len(after.Entries) != wantCount4 || after.Entries[firstIndex] != before.Entries[firstIndex] || after.Entries[secondIndex] != before.Entries[secondIndex] {
		t.Fatal(got, after)
	}
	a, b := after.Entries[thirdIndex], after.Entries[sampleCount3]
	if a.CategoryID != after.Categories[secondIndex].ID || !a.Pinned || !a.Tracking || a.AddedAt != in.Entries[firstIndex].AddedAt ||
		b.CategoryID != local.ID || !slices.Equal(after.Order, []int64{other, stay, b.ID, a.ID}) {
		t.Fatal(after)
	}
	_, err = db.RestoreLibrary(ctx, in, false, nil, false, nil, false)
	requireOK(t, err)
	if again := backupSnapshot(t, db); !reflect.DeepEqual(again, after) {
		t.Fatal(again)
	}
}

func TestBackupLibraryReplaceHistoryAndSubscriptions(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	old, err := db.SaveCategory(ctx, Category{Name: testOld})
	requireOK(t, err)
	keep, err := db.AddRepository(ctx, testAfterRepo, sampleID42, old.ID, nil)
	requireOK(t, err)
	drop, err := db.AddRepository(ctx, testAB, sampleID8, old.ID, nil)
	requireOK(t, err)
	for id, repo := range map[int64]int64{keep: sampleID42, drop: sampleID8} {
		requireOK(t, db.SaveSubscription(ctx, Subscription{EntryID: id, RepositoryID: repo, Enabled: true, Config: json.RawMessage(backupTestSub)}))
	}
	requireOK(t, db.SetTracking(ctx, keep, false))
	requireOK(t, db.RecordDownload(ctx, testAB, sampleID8, History{TaskID: testOld, Path: testExampleProject, CompletedAt: time.Now()}))
	requireOK(t, db.RecordDownload(ctx, testAfterRepo, sampleID42, History{TaskID: testNew, CompletedAt: time.Now()}))
	before := backupSnapshot(t, db)
	in := BackupLibrary{
		Categories: []Category{{ID: sampleID1, Name: testNew, Icon: backupTestIcon}, {ID: sampleID42, Name: testSample, Icon: defaultCategoryIcon, SortOrder: secondIndex}},
		Entries: []BackupEntry{
			{ID: sampleID1, RepositoryID: sampleID23, Repo: testAB, CategoryID: sampleID1},
			{ID: sampleID2, RepositoryID: sampleID42, Repo: testBeforeRepo, Tracking: true, Pinned: true, CategoryID: sampleID1},
		},
		Order: []int64{sampleID1, sampleID2},
	}
	// A failure after the library writes must roll back removals, triggers and preferences.
	_, err = db.RestoreLibrary(ctx, in, true, map[string]any{testAttachmentFallback: json.RawMessage(backupTestInvalidJSON)}, false, &before, false)
	if err == nil || !reflect.DeepEqual(before, backupSnapshot(t, db)) {
		t.Fatal(err)
	}
	sub, err := db.Subscription(ctx, drop, sampleID8)
	requireOK(t, err)
	if !sub.Enabled {
		t.Fatal(sub)
	}
	counts, err := db.RestoreLibrary(ctx, in, true, nil, false, &before, false)
	requireOK(t, err)
	if counts != (RestoreCounts{Added: wantCount1, Existing: wantCount1, Removed: wantCount1, NewCategories: wantCount2, RemovedCategories: wantCount1}) {
		t.Fatal(counts)
	}
	after := backupSnapshot(t, db)
	all := entries(t, db, wantCount2)
	a, b := all[firstIndex], all[secondIndex]
	if a.ID != keep || a.Repo != testAfterRepo || !a.Pinned || !a.Tracking || len(a.History) != singleItem ||
		b.RepositoryID != sampleID23 || len(b.History) != emptyCount || a.CategoryID != b.CategoryID || a.CategoryID != after.Categories[firstIndex].ID ||
		len(after.Categories) != wantCount2 || after.Categories[secondIndex].Name != testSample || !slices.Equal(after.Order, []int64{b.ID, a.ID}) {
		t.Fatal(all, after)
	}
	sub, err = db.Subscription(ctx, keep, sampleID42)
	requireOK(t, err)
	if sub.Enabled || string(sub.Config) != backupTestSub {
		t.Fatal(sub)
	}
	// Restoring the local safety copy must find the tombstone and its history
	// by repository ID, even when the repo path has since been reused.
	_, err = db.RestoreLibrary(ctx, before, true, nil, false, &after, false)
	requireOK(t, err)
	restored := entries(t, db, wantCount2)[secondIndex]
	if restored.ID != drop || restored.Subscribed || len(restored.History) != singleItem || restored.History[firstIndex].TaskID != testOld {
		t.Fatal(restored)
	}
	sub, err = db.Subscription(ctx, drop, sampleID8)
	requireOK(t, err)
	if sub.Enabled || string(sub.Config) != backupTestSub {
		t.Fatal(sub)
	}
}

func TestBackupLibraryProvisionalAndStale(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	requireOK(t, db.RecordDownload(ctx, testAB, unsetID, History{TaskID: testOld}))
	before := backupSnapshot(t, db)
	in := BackupLibrary{Entries: []BackupEntry{{ID: sampleID1, RepositoryID: sampleID42, Repo: testAB}}}
	_, err := db.RestoreLibrary(ctx, in, false, nil, false, &before, false)
	requireOK(t, err)
	all := entries(t, db, wantCount2)
	if all[firstIndex].RepositoryID != unsetID || len(all[firstIndex].History) != singleItem || len(all[secondIndex].History) != emptyCount {
		t.Fatal(all)
	}
	after := backupSnapshot(t, db)
	_, err = db.RestoreLibrary(ctx, before, true, nil, false, &before, false)
	if !errors.Is(err, ErrBackupConflict) || !reflect.DeepEqual(after, backupSnapshot(t, db)) {
		t.Fatal(err)
	}
}

func TestBackupLibraryRejectsBrokenReferences(t *testing.T) {
	for _, mutate := range []func(*BackupLibrary){
		func(b *BackupLibrary) { b.Entries[firstIndex].Repo = backupTestEscape },
		func(b *BackupLibrary) { b.Entries[firstIndex].Repo = backupTestEncoded },
		func(b *BackupLibrary) { b.Entries[firstIndex].CategoryID = sampleID2 },
		func(b *BackupLibrary) {
			b.Entries = append(b.Entries, BackupEntry{ID: sampleID2, RepositoryID: sampleID42, Repo: testBeforeRepo})
		},
		func(b *BackupLibrary) {
			b.Categories = append(b.Categories, Category{ID: sampleID2, Name: backupTestAlias})
		},
		func(b *BackupLibrary) { b.Order = append(b.Order, sampleID1) },
		func(b *BackupLibrary) { b.Order = append(b.Order, sampleID2) },
	} {
		b := BackupLibrary{Categories: []Category{{ID: sampleID1, Name: testA}}, Entries: []BackupEntry{{ID: sampleID1, RepositoryID: sampleID42, CategoryID: sampleID1, Repo: testAB}}, Order: []int64{sampleID1}}
		mutate(&b)
		if !errors.Is(b.Validate(), ErrInvalidBackupLibrary) {
			t.Fatal(b)
		}
	}
}
