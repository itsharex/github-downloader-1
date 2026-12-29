package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

const (
	choiceLate        = "older"
	choiceFail        = "changed"
	choiceNext        = "next"
	choiceBatch       = "batch"
	choiceAuto        = "automatic"
	choiceReopen      = "reopen"
	choiceLegacyRules = `DROP TRIGGER mobile_forget; DROP TABLE mobile_choices;` + sqlMobileChoices
	choiceSchemaV13   = choiceLegacyRules + `ALTER TABLE library_entries DROP COLUMN restore_pending; PRAGMA user_version=13;`
	choiceSchemaV14   = choiceLegacyRules + `PRAGMA user_version=14;`
)

func TestMobileOwnershipAndAtomicGrant(t *testing.T) {
	ctx := t.Context()
	db := openLibrary(t, filepath.Join(t.TempDir(), databaseFilename))
	rule := func() MobileRule { rows, err := db.MobileRules(ctx); requireOK(t, err); return rows[proofRepoID] }
	enqueue := func(task string, in MobileIntent) error {
		return db.EnqueueMobile(ctx, task, task, proofRepoID, proofRelease+oneRow, proofAsset+oneRow, in)
	}
	learn := MobileIntent{Learn: mediaTestAndroid}
	publish := func(task, variant string) {
		h := History{TaskID: task, Tag: proofTag, CompletedAt: time.Now(), ReleaseID: proofRelease, AssetID: proofAsset, TargetOS: mediaTestAndroid, TargetArch: mediaTestABI, TargetVariant: variant, OriginalName: mediaTestOriginal, ContentURI: mediaTestContent + task}
		requireOK(t, db.CompleteMedia(ctx, mediaTestRepository, proofRepoID, h, task))
	}
	requireOK(t, enqueue(choiceLate, learn))
	requireOK(t, enqueue(mediaTestFirst, learn))
	if rule().Learned != emptyString {
		t.Fatal(rule())
	}
	publish(mediaTestFirst, mediaTestVariant)
	requireOK(t, enqueue(choiceFail, learn))
	publish(choiceLate, choiceLate)
	publish(mediaTestSecond, choiceBatch)
	if r := rule(); r.Learned != mediaTestFirst || r.Variant != mediaTestVariant || r.Authorization != emptyString {
		t.Fatal(r)
	}
	e := entries(t, db, oneRow)[firstIndex]
	token, err := db.BeginMobileCheck(ctx, e)
	requireOK(t, err)
	requireOK(t, db.FinishMobileCheck(ctx, e.ID, token, []byte(proofData)))
	policy := MobilePolicy{Automatic: true, Epoch: choiceNext}
	requireOK(t, db.Put(ctx, MobilePolicyKey, policy))
	blocked := func(in MobileIntent) {
		if err := enqueue(choiceFail, in); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
	}
	in := MobileIntent{HistoryCount: len(e.History), Rule: rule(), Policy: policy, Check: []byte(proofData)}
	blocked(in)
	requireOK(t, db.SubscribeMobile(ctx, proofRepoID, rule(), true))
	in.Rule = rule()
	requireOK(t, db.SubscribeMobile(ctx, proofRepoID, rule(), false))
	requireOK(t, db.SubscribeMobile(ctx, proofRepoID, rule(), true))
	blocked(in)
	in.Rule = rule()
	requireOK(t, db.Put(ctx, MobilePolicyKey, MobilePolicy{}))
	blocked(in)
	policy.Epoch = choiceAuto
	requireOK(t, db.Put(ctx, MobilePolicyKey, policy))
	blocked(in)
	in.Policy = policy
	policy.Alerts = true
	requireOK(t, db.Put(ctx, MobilePolicyKey, policy))
	requireOK(t, enqueue(choiceAuto, in))
	requireOK(t, db.SubscribeMobile(ctx, proofRepoID, rule(), false))
	blocked(in)
	manual := MobileIntent{Rule: rule(), Check: []byte(proofData)}
	requireOK(t, enqueue(choiceBatch, manual))
	requireOK(t, db.RemoveEntry(ctx, e.ID))
	_, err = db.AddRepository(ctx, e.Repo, e.RepositoryID, unsetID, nil)
	requireOK(t, err)
	blocked(manual)
	tasks, err := db.Tasks(ctx)
	requireOK(t, err)
	var auto, batch bool
	for _, task := range tasks {
		auto = auto || task.ID == choiceAuto
		batch = batch || task.ID == choiceBatch
	}
	if !auto || !batch || rule().Learned != emptyString {
		t.Fatal(tasks, rule())
	}
	requireOK(t, db.RemoveEntry(ctx, e.ID))
	requireOK(t, enqueue(choiceNext, learn))
	publish(choiceNext, mediaTestVariant)
	if r := rule(); r.Learned != choiceNext || r.Scope != learn.Learn || r.Authorization != emptyString {
		t.Fatal(r)
	}
	requireOK(t, db.SubscribeMobile(ctx, proofRepoID, rule(), true))
	requireOK(t, db.RemoveEntry(ctx, e.ID))
	if rule().Learned != emptyString {
		t.Fatal(rule())
	}
}

func TestMobileChoiceUpgradeKeepsNewerSelectionOnReactivation(t *testing.T) {
	for _, schema := range []string{choiceSchemaV13, choiceSchemaV14} {
		checkMobileChoiceUpgrade(t, schema)
	}
}

func checkMobileChoiceUpgrade(t *testing.T, schema string) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	requireOK(t, err)
	id, err := db.AddRepository(ctx, mediaTestRepository, proofRepoID, unsetID, nil)
	requireOK(t, err)
	_, err = db.db.ExecContext(ctx, schema)
	requireOK(t, err)
	requireOK(t, db.RemoveEntry(ctx, id))
	for _, task := range []string{choiceReopen, choiceNext} {
		requireOK(t, db.EnqueueMobile(ctx, task, task, proofRepoID, proofRelease, proofAsset, MobileIntent{Learn: mediaTestAndroid}))
	}
	requireOK(t, db.Close())
	db = openLibrary(t, path)
	for _, task := range []string{choiceReopen, choiceNext} {
		h := History{TaskID: task, CompletedAt: time.Now(), ReleaseID: proofRelease, AssetID: proofAsset,
			TargetOS: mediaTestAndroid, TargetArch: mediaTestABI, TargetVariant: mediaTestVariant, ContentURI: mediaTestContent + task}
		requireOK(t, db.CompleteMedia(ctx, mediaTestRepository, proofRepoID, h, task))
	}
	rules, err := db.MobileRules(ctx)
	requireOK(t, err)
	entry := entries(t, db, oneRow)[firstIndex]
	if entry.ID != id || entry.RestorePending || rules[proofRepoID].Learned != choiceNext {
		t.Fatal(schema, entry, rules)
	}
	requireOK(t, db.SetTracking(ctx, id, false))
	rules, err = db.MobileRules(ctx)
	requireOK(t, err)
	if len(rules) != emptyCount {
		t.Fatal(rules)
	}
}
