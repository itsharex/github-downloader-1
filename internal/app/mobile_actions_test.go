package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	actionRelease = 234567
	actionAsset   = 345678
	otherChannel  = "example-app-foss-android-arm64-v8a.apk"
	newerTag      = "v3.1.0"
	actionRepo    = "example-app"
)

func TestMobileEligibleAndLatestOnly(t *testing.T) {
	a, err := OpenMobile(t.Context(), t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	for _, mixed := range []bool{false, true} {
		target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}, Mixed: mixed}
		file := github.Asset{ID: actionAsset, Name: checkTestAPK}
		v := MobilePreview{Complete: true, Release: github.Release{ID: actionRelease, RepositoryID: checkTestID, Repo: actionRepo, Assets: []github.Asset{file}, Tag: checkTestTag}}
		if a.MobileSingle(v, file, target) == nil {
			t.Fatal(v)
		}
		v.tag = checkTestTag
		if a.MobileSingle(v, file, target) != nil {
			t.Fatal(v)
		}
		v.tag = emptyString
		v.Complete = false
		if a.MobileSingle(v, file, target) != nil {
			t.Fatal(v)
		}
		v.Complete = true
		now := time.Now()
		f := assetmatch.ParseFeatures(file.Name, v.Release.Tag)
		e := MobileEntry{Entry: store.Entry{RepositoryID: checkTestID, Tracking: true}, Rule: store.MobileRule{Learned: catalogAssetKey, Variant: f.Template, Arch: f.Arch, Scope: MobileScope(target)}, MobileCheck: MobileCheck{Target: target, Attempt: now, Success: now, Due: now.Add(time.Hour), AndroidVersion: library.AndroidVersion{State: library.AndroidUpdate, Tag: checkTestTag, Latest: newerTag, ReleaseID: actionRelease, AssetID: actionAsset}}}
		if _, err = e.match(v, false); err != nil {
			t.Fatal(err)
		}
		reject := func() {
			if _, err = e.match(v, true); !errors.Is(err, ErrSelectAsset) {
				t.Fatal(err)
			}
		}
		reject()
		e.Latest = e.Tag
		if _, err = e.match(v, true); err != nil {
			t.Fatal(err)
		}
		v.Release.Assets = append(v.Release.Assets, github.Asset{ID: actionAsset + singleItem, Name: checkTestAPK})
		reject()
		v.Release.Assets = []github.Asset{{ID: actionAsset, Name: otherChannel}}
		reject()
		v.Release.Assets = nil
		reject()
		key := e.UpdateKey(now)
		if key == emptyString || e.UpdateKey(e.Due) != emptyString {
			t.Fatal(key)
		}
		e.AssetID++
		if e.UpdateKey(now) == key {
			t.Fatal(key)
		}
		e.Problem = MobileUnavailable
		if e.UpdateKey(now) != emptyString {
			t.Fatal(e)
		}
	}
}

const (
	actionPrior = "v1.1.0"
	actionTask  = "previous"
	actionURI   = "content://media/previous"
	actionEpoch = "round"
)

func learnMobileSubscription(t *testing.T, a *App, target library.AndroidTarget) {
	t.Helper()
	ctx := t.Context()
	features := assetmatch.ParseFeatures(checkTestAPK, actionPrior)
	h := store.History{ReleaseID: singleItem, AssetID: singleItem, TaskID: actionTask, Tag: actionPrior, TargetOS: features.OS, TargetArch: features.Arch, TargetVariant: features.Template, OriginalName: checkTestAPK, ContentURI: actionURI, CompletedAt: time.Now()}
	mustCatalog(t, a.Store.EnqueueMobile(ctx, actionTask, h, checkTestID, h.ReleaseID, h.AssetID, store.MobileIntent{Learn: MobileScope(target)}))
	mustCatalog(t, a.Store.CompleteMedia(ctx, checkTestName, checkTestID, h, downloader.Task{ID: actionTask, State: downloader.StateCompleted}))
}

func TestMobileSubscriptionRefreshAndQueue(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		ctx := t.Context()
		a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
		mustCatalog(t, err)
		defer a.Close()
		pref := a.Preferences()
		pref.Library.IncludePrereleases = mixed
		mustCatalog(t, a.Save(ctx, pref))
		f := &mobileFixture{versions: wantCount2}
		a.GitHub.HTTP = f
		target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}, Mixed: mixed}
		learnMobileSubscription(t, a, target)
		read := func() MobileEntry {
			entries, err := a.MobileLibrary(ctx, target)
			mustCatalog(t, err)
			e := entries[firstIndex]
			e.Target = target
			return e
		}
		policy := store.MobilePolicy{Automatic: true, Epoch: actionEpoch}
		mustCatalog(t, a.Store.Put(ctx, store.MobilePolicyKey, policy))
		if _, err = a.PlanMobile(ctx, read(), true, nil); !errors.Is(err, ErrSelectAsset) || f.calls != emptyCount {
			t.Fatal(err, f.calls)
		}
		mustCatalog(t, a.Store.SubscribeMobile(ctx, checkTestID, read().Rule, true))
		checked := read()
		now := time.Now()
		checked.Attempt, checked.Success, checked.Due = now, now, now.Add(time.Hour)
		checked.State = library.AndroidCurrent
		for _, problem := range []MobileProblem{emptyString, MobileLimited, MobileUnavailable} {
			checked.Problem = problem
			if _, err = a.PlanMobile(ctx, checked, true, nil); !errors.Is(err, ErrSelectAsset) || f.calls != emptyCount {
				t.Fatal(problem, err, f.calls)
			}
		}
		checked.Due = now
		if _, err = a.PlanMobile(ctx, checked, true, nil); !errors.Is(err, ErrSelectAsset) || f.calls != MobileCheckMinSends {
			t.Fatal(err, f.calls)
		}
		f.versions = singleItem
		plan, err := a.PlanMobile(ctx, read(), true, nil)
		mustCatalog(t, err)
		if plan.File.ID != actionAsset || plan.Entry.Tag != checkTestTag {
			t.Fatal(plan.File.ID, plan.Entry.Tag)
		}
		dir := t.TempDir()
		submit := func() error {
			return a.SubmitMobile(ctx, plan, policy, func(s downloader.Selection) error {
				_, err := a.Downloads.EnqueueForGrant(ctx, s, dir, downloader.Publication{})
				return err
			})
		}
		mustCatalog(t, a.Store.SubscribeMobile(ctx, checkTestID, read().Rule, false))
		if err = submit(); !errors.Is(err, sql.ErrNoRows) || len(a.Downloads.Tasks()) != emptyCount {
			t.Fatal(err)
		}
		mustCatalog(t, a.Store.SubscribeMobile(ctx, checkTestID, read().Rule, true))
		plan, err = a.PlanMobile(ctx, read(), true, nil)
		mustCatalog(t, err)
		mustCatalog(t, submit())
		if _, err = a.PlanMobile(ctx, read(), true, nil); !errors.Is(err, ErrMobileSkip) {
			t.Fatal(err)
		}
		calls := f.calls
		queued := plan.Entry
		queued.Success = time.Now()
		queued.Attempt = queued.Success
		queued.Due = queued.Success.Add(time.Hour)
		if _, err = a.PlanMobile(ctx, queued, true, nil); !errors.Is(err, ErrMobileSkip) || f.calls != calls {
			t.Fatal(err, f.calls)
		}
		if tasks := a.Downloads.Tasks(); len(tasks) != singleItem || !tasks[firstIndex].Media.Automatic || read().Rule.Learned != actionTask {
			t.Fatal(tasks)
		}
	}
}

func TestMobileCanceledCheckKeepsBatchEligible(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer func() {
		if a != nil {
			a.Close()
		}
	}()
	target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
	learnMobileSubscription(t, a, target)
	a.GitHub.HTTP = &mobileFixture{versions: singleItem}
	rows, err := a.MobileLibrary(ctx, target)
	mustCatalog(t, err)
	row := rows[firstIndex]
	mustCatalog(t, a.CheckMobile(ctx, target, row.ID, true))
	checks, err := a.Store.MobileChecks(ctx)
	mustCatalog(t, err)
	intent := store.MobileIntent{Rule: row.Rule, Check: checks[row.ID]}
	enqueue := func() error {
		task := downloader.Task{ID: newerTag, State: downloader.StateQueued}
		return a.Store.EnqueueMobile(ctx, task.ID, task, row.RepositoryID, actionRelease, actionAsset, intent)
	}
	for _, cancelRequest := range []bool{true, false} {
		work, cancel := context.WithCancel(ctx)
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			if cancelRequest {
				cancel()
			} else {
				a.catalog.changes.Add(singleItem)
			}
			return nil, context.Canceled
		})
		err = a.CheckMobile(work, target, row.ID, true)
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if err = enqueue(); err != nil {
			t.Error(cancelRequest, err)
		}
	}
	// The previous process stopped after claiming an attempt.
	_, err = a.Store.BeginMobileCheck(ctx, row.Entry)
	mustCatalog(t, err)
	if err = enqueue(); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	mustCatalog(t, enqueue())
}

func TestMobileBatchRequiresSameCheckAndNoPriorTask(t *testing.T) {
	ctx := t.Context()
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.GitHub.HTTP = &mobileFixture{versions: singleItem}
	target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
	f := assetmatch.ParseFeatures(checkTestAPK, actionPrior)
	h := store.History{ReleaseID: singleItem, AssetID: singleItem, TaskID: actionTask, Tag: actionPrior, TargetOS: f.OS, TargetArch: f.Arch, TargetVariant: f.Template, OriginalName: checkTestAPK, ContentURI: actionURI, CompletedAt: time.Now()}
	mustCatalog(t, a.Store.EnqueueMobile(ctx, actionTask, h, checkTestID, h.ReleaseID, h.AssetID, store.MobileIntent{Learn: MobileScope(target)}))
	mustCatalog(t, a.Store.CompleteMedia(ctx, checkTestName, checkTestID, h, h))
	entries, err := a.MobileLibrary(ctx, target)
	mustCatalog(t, err)
	id := entries[firstIndex].ID
	check := func() MobileEntry {
		mustCatalog(t, a.CheckMobile(ctx, target, id, true))
		entries, err := a.MobileLibrary(ctx, target)
		mustCatalog(t, err)
		return entries[firstIndex]
	}
	first, err := a.PlanMobile(ctx, check(), false, nil)
	mustCatalog(t, err)
	if len(a.Downloads.Tasks()) != emptyCount {
		t.Fatal(first.File.Name)
	}
	dir := t.TempDir()
	start := func(s downloader.Selection) error {
		_, err := a.Downloads.EnqueueForGrant(ctx, s, dir, downloader.Publication{})
		return err
	}
	current := check()
	if err = a.SubmitMobile(ctx, first, store.MobilePolicy{}, start); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	plan, err := a.PlanMobile(ctx, current, false, nil)
	mustCatalog(t, err)
	mustCatalog(t, a.SubmitMobile(ctx, plan, store.MobilePolicy{}, start))
	if _, err = a.PlanMobile(ctx, current, false, nil); !errors.Is(err, ErrMobileSkip) {
		t.Fatal(err)
	}
	if tasks := a.Downloads.Tasks(); len(tasks) != singleItem || tasks[firstIndex].Media.Automatic {
		t.Fatal(tasks)
	}
}

func TestMobileAutomaticMarketChecksHeadOnce(t *testing.T) {
	ctx := t.Context()
	a, _, c := openMarketCase(t, marketReader(t))
	f := &mobileFixture{versions: singleItem}
	a.GitHub.HTTP = f
	target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
	features := assetmatch.ParseFeatures(checkTestAPK, actionPrior)
	origin, err := json.Marshal(CatalogOrigin{SourceID: c.SourceID, PackageID: c.PackageID, Hash: c.Hash})
	mustCatalog(t, err)
	h := store.History{ReleaseID: singleItem, AssetID: singleItem, TaskID: actionTask, Tag: actionPrior, TargetOS: features.OS, TargetArch: features.Arch, TargetVariant: features.Template, OriginalName: checkTestAPK, CatalogOrigin: string(origin)}
	e := MobileEntry{
		Entry:       store.Entry{RepositoryID: checkTestID, Repo: checkTestName, Tracking: true, History: []store.History{h}},
		MobileCheck: MobileCheck{Target: target},
		Rule:        store.MobileRule{Learned: actionTask, Authorization: actionEpoch, Scope: MobileScope(target), Variant: features.Template, Arch: features.Arch},
	}
	plan, err := a.PlanMobile(ctx, e, true, &c)
	if err != nil || plan.Preview.plan == nil || plan.File.ID != actionAsset || f.calls != MobileCheckMinSends {
		t.Fatal(err, plan.File.ID, f.calls)
	}
	f.bad = true
	if _, err = a.PlanMobile(ctx, e, true, &c); err == nil {
		t.Fatal(err, f.calls)
	}
}
