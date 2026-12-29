package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	checkTestMetadata    = `{"id":123456,"private":false,"full_name":"example-owner/example-app","stargazers_count":42,"license":{"spdx_id":"MIT"}}`
	checkTestReleaseInfo = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z","body":"Fix startup"}`
	checkTestLicense     = "MIT"
	checkTestNotes       = "Fix startup"
	checkTestAssetFormat = "/releases/%d/assets"
	checkTestOriginal    = "https://github.com/" + checkTestName + "/releases/download/" + checkTestTag + slash + checkTestAPK
	checkTestName        = "example-owner/example-app"
	checkTestID          = 123456
	checkTestAPI         = 36
	checkTestABI         = "arm64-v8a"
	checkTestTag         = "v1.2.3"
	checkTestPath        = "/releases/234567"
	checkTestDigits      = 10
	checkTestRelease     = "/releases"
	checkTestRedirect    = catalogTestRepo + "/releases/tag/" + checkTestTag
	checkTestTagPath     = "/releases/tags/" + checkTestTag
	checkTestSub         = "234567"
	checkTestVersion     = "v1.2.%d"
	checkTestPage        = "[%s]"
	checkTestComma       = ","
	checkTestNone        = "[]"
	checkTestAPK         = "example-app-android-arm64-v8a.apk"
	checkTestOld         = "windows-x64.zip"
	checkTestHeader      = "Link"
	checkTestNext        = `<%s?page=%d&per_page=%d>; rel="next"`
	checkTestQuery       = "?"
	checkTestPageKey     = "page"
	checkTestFirst       = "1"
	checkTestRaw         = `"state":"uploaded"`
	checkTestHash        = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	checkTestWithDigest  = checkTestRaw + `,"digest":"sha256:` + checkTestHash + `"`
)

type mobileFixture struct {
	calls, versions, assetPages int
	late                        func()
	bad, history, secondPage    bool
}

func (f *mobileFixture) Do(req *http.Request) (*http.Response, error) {
	f.calls++
	if req.Method == http.MethodHead && req.URL.Path == catalogTestRepo+catalogLatestPath {
		return &http.Response{Request: req, StatusCode: http.StatusFound, Header: http.Header{sampleLocation: {checkTestRedirect}}, Body: http.NoBody}, nil
	}
	data := catalogParent
	if f.history {
		data = checkTestMetadata
	}
	h := make(http.Header)
	path := req.URL.Path
	page := req.URL.Query().Get(checkTestPageKey)
	next := func(size int) {
		number, _ := strconv.Atoi(page)
		base, _, _ := strings.Cut(req.URL.String(), checkTestQuery)
		h.Set(checkTestHeader, fmt.Sprintf(checkTestNext, base, number+singleItem, size))
	}
	switch {
	case strings.HasSuffix(path, catalogTestRepo):
	case strings.HasSuffix(path, catalogLatestPath), strings.HasSuffix(path, checkTestTagPath), strings.HasSuffix(path, checkTestPath):
		data = catalogRelease
		if f.history {
			data = checkTestReleaseInfo
		}
	case strings.HasSuffix(path, checkTestRelease):
		var rows []string
		for i := firstIndex; i < f.versions; i++ {
			tag := fmt.Sprintf(checkTestVersion, wantCount3-i)
			if i > wantCount3 {
				tag = fmt.Sprintf(checkTestVersion, i)
			}
			rows = append(rows, strings.NewReplacer(checkTestSub, fmt.Sprint(checkTestID+i), checkTestTag, tag).Replace(catalogRelease))
		}
		rows[firstIndex] = catalogRelease
		if f.secondPage && page == checkTestFirst {
			next(github.ReleasesPageSize)
			rows = rows[:singleItem]
		} else if f.secondPage {
			rows = rows[singleItem:]
		}
		data = fmt.Sprintf(checkTestPage, strings.Join(rows, checkTestComma))
	case strings.HasSuffix(path, catalogAssetTail):
		if f.late != nil {
			f.late()
			f.late = nil
		}
		if f.bad {
			return nil, io.ErrUnexpectedEOF
		}
		data = checkTestNone
		number, _ := strconv.Atoi(page)
		if f.assetPages > number {
			next(network.SubscriptionAssetPageSize)
			data = strings.ReplaceAll(catalogAssets, catalogAssetKey, strconv.FormatInt(int64(checkTestID+number), checkTestDigits))
		} else if f.history {
			data = catalogAssets
		} else if f.versions <= singleItem || strings.HasSuffix(path, fmt.Sprintf(checkTestAssetFormat, checkTestID+f.versions-singleItem)) {
			tag := checkTestTag
			if f.versions > singleItem {
				n := f.versions - singleItem
				if n <= wantCount3 {
					n = wantCount3 - n
				}
				tag = fmt.Sprintf(checkTestVersion, n)
			}
			data = strings.NewReplacer(checkTestTag, tag, checkTestOld, checkTestAPK, checkTestRaw, checkTestWithDigest).Replace(catalogAssets)
		}
	default:
		return nil, github.ErrSubscriptionPage
	}
	return &http.Response{Request: req, StatusCode: http.StatusOK, Header: h, Body: io.NopCloser(strings.NewReader(data))}, nil
}
func TestMobileCheckBoundaries(t *testing.T) {
	ctx := t.Context()
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	id, err := a.Store.AddRepository(ctx, checkTestName, checkTestID, unsetID, nil)
	mustCatalog(t, err)
	target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
	f := &mobileFixture{versions: wantCount2}
	a.GitHub.HTTP = f
	check := func() MobileCheck {
		rows, err := a.MobileLibrary(ctx, target)
		mustCatalog(t, err)
		return rows[firstIndex].MobileCheck
	}
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
	if v := check(); v.State != library.AndroidAvailable || v.Checked != wantCount2 || v.Latest != checkTestTag || f.calls != mobileRoundLimit {
		t.Fatal(v, f.calls)
	}
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
	if f.calls != mobileRoundLimit {
		t.Fatal(f.calls)
	}
	f.versions, f.secondPage = mobileVersionLimit, true
	mustCatalog(t, a.CheckMobile(ctx, target, id, true))
	success := check()
	if success.Checked != mobileVersionLimit || success.State != library.AndroidAvailable {
		t.Fatal(success)
	}
	f.versions++
	if err := a.CheckMobile(ctx, target, id, true); !errors.Is(err, errMobileLimit) {
		t.Fatal(err)
	}
	if v := check(); v.Problem != MobileManual || v.Success != success.Success || v.Tag != success.Tag {
		t.Fatal(v)
	}
	f.bad = true
	if err := a.CheckMobile(ctx, target, id, true); err == nil {
		t.Fatal(check())
	}
	before := check()
	if before.Success != success.Success || before.Problem != MobileUnavailable {
		t.Fatal(before)
	}
	f.late = func() { pref := a.Preferences(); pref.Library.Auto = false; mustCatalog(t, a.Save(ctx, pref)) }
	if err := a.CheckMobile(ctx, target, id, true); !errors.Is(err, context.Canceled) || check().Attempt != before.Attempt {
		t.Fatal(err, check())
	}
	f.bad = false
	f.versions = singleItem
	f.late = func() { a.catalog.changes.Add(singleItem) }
	if err := a.CheckMobile(ctx, target, id, true); !errors.Is(err, context.Canceled) || check().Attempt != before.Attempt {
		t.Fatal(err, check())
	}
	f.assetPages = mobileAssetPages
	mustCatalog(t, a.CheckMobile(ctx, target, id, true))
	if check().State != library.AndroidAvailable {
		t.Fatal(check())
	}
	// Invalidate the complete head so this check must exercise pagination.
	q, err := github.Parse(checkTestName)
	mustCatalog(t, err)
	mustCatalog(t, a.GitHub.InvalidateRepositoryRelease(ctx, q.Owner, q.Repo, checkTestID))
	f.assetPages++
	if err := a.CheckMobile(ctx, target, id, true); !errors.Is(err, errMobileLimit) {
		t.Fatal(err)
	}
	f.assetPages = emptyCount
	before = check()
	f.late = func() { a.GitHub.Account = &marketTransport{} }
	if err := a.CheckMobile(ctx, target, id, true); !errors.Is(err, context.Canceled) || check().Attempt != before.Attempt {
		t.Fatal(err, check())
	}
}
func TestMobileAllowanceRotation(t *testing.T) {
	now := time.Now()
	var state MobileCheck
	state.record(now, time.Hour, library.AndroidVersion{}, network.ErrRoundLimit, true)
	if state.Problem != MobileDeferred || state.Due.Sub(now) >= time.Hour {
		t.Fatal(state)
	}
	state.record(now, time.Hour, library.AndroidVersion{}, network.ErrRoundLimit, false)
	if state.Problem != MobileManual || state.Due.Sub(now) != time.Hour {
		t.Fatal(state)
	}
}

func TestMobileUpdatePreview(t *testing.T) {
	const (
		staleReleaseID = "234566"
		staleAssetID   = "345677"
		staleTag       = "v1.2.2"
	)
	ctx := t.Context()
	reader := marketReader(t)
	reader.data = []byte(strings.NewReplacer(checkTestSub, staleReleaseID, catalogAssetKey, staleAssetID, checkTestTag, staleTag).Replace(string(reader.data)))
	a, _, c := openMarketCase(t, reader)
	api := &mobileFixture{}
	a.GitHub.HTTP = api
	e := MobileEntry{Entry: store.Entry{Repo: checkTestName, RepositoryID: checkTestID}}
	e.Target = library.AndroidTarget{ABIs: []string{checkTestABI}, API: checkTestAPI}
	e.ReleaseID, e.AssetID, e.Tag, e.Latest = actionRelease, actionAsset, checkTestTag, checkTestTag
	snapshot, err := a.MobileMarketPreview(ctx, c, false)
	mustCatalog(t, err)
	if snapshot.Complete || snapshot.Release.ID == e.ReleaseID || snapshot.Release.Tag != staleTag || api.calls != emptyCount {
		t.Fatal(snapshot.Release)
	}
	api.bad = true
	if fallback, err := a.MobileUpdatePreview(ctx, e, &c, false); err == nil || fallback.Release.ID != unsetID {
		t.Fatal(fallback.Release, err)
	}
	api.bad = false
	v, err := a.MobileUpdatePreview(ctx, e, &c, false)
	mustCatalog(t, err)
	if !v.Complete || v.Release.Assets[firstIndex].Name != checkTestAPK {
		t.Fatal(v.Release)
	}
	mustCatalog(t, a.AdmitMobile(ctx, v, e.AssetID, func(s downloader.Selection) error {
		if s.Resource.ReleaseID != e.ReleaseID || s.Resource.AssetID != e.AssetID || s.CatalogOrigin == emptyString {
			t.Fatal(s)
		}
		return nil
	}))
	calls := api.calls
	api.bad = true
	cached, err := a.MobileUpdatePreview(ctx, e, &c, false)
	mustCatalog(t, err)
	if !cached.Complete || !cached.Release.Cached || !sameMobileFiles(cached.Release.Assets, v.Release.Assets) || cached.plan.Choice.History != unsetID || api.calls != calls {
		t.Fatal(cached.Release, api.calls, calls)
	}
	mustCatalog(t, a.AdmitMobile(ctx, cached, e.AssetID, func(s downloader.Selection) error {
		if s.CatalogOrigin == emptyString || s.Resource.AssetID != e.AssetID || s.Resource.SHA256 != checkTestHash {
			t.Fatal(s)
		}
		return nil
	}))
	if a.MobileSingle(cached, cached.Release.Assets[firstIndex], e.Target) != nil {
		t.Fatal(cached.Release)
	}
	e.Latest = newerTag
	older, err := a.MobileUpdatePreview(ctx, e, &c, false)
	mustCatalog(t, err)
	if older.plan.Choice.History != e.ReleaseID || c.History != unsetID {
		t.Fatal(older.Release)
	}
	e.Latest = e.Tag
	plain, err := a.MobileUpdatePreview(ctx, e, nil, false)
	mustCatalog(t, err)
	if plain.Release.Tag != e.Tag || !plain.Complete || !plain.Release.Cached || api.calls != calls {
		t.Fatal(plain.Release)
	}
	if forced, err := a.MobileUpdatePreview(ctx, e, &c, true); err != nil || !forced.Stale || !e.matchesUpdate(forced.Release) || !forced.Release.FetchedAt.Equal(cached.Release.FetchedAt) || api.calls == calls {
		t.Fatal(forced.Release, err, api.calls)
	}
	api.bad = false
	a.GitHub.HTTP = &mobileFixture{history: true}
	if wrong, err := a.MobileUpdatePreview(ctx, e, &c, true); !errors.Is(err, downloader.ErrAssetChanged) || wrong.Release.ID != unsetID {
		t.Fatal(wrong.Release, err)
	}
	a.GitHub.HTTP = api
	e.AssetID++
	if wrong, err := a.MobileUpdatePreview(ctx, e, &c, false); !errors.Is(err, downloader.ErrAssetChanged) || wrong.Release.ID != unsetID {
		t.Fatal(wrong.Release, err)
	}
	e.AssetID--
	e.ReleaseID++
	if wrong, err := a.MobileUpdatePreview(ctx, e, &c, false); !errors.Is(err, downloader.ErrAssetChanged) || wrong.Release.ID != unsetID {
		t.Fatal(wrong.Release, err)
	}
}

func TestMobileUpdateUsesCheckedTagBeforeMarketHead(t *testing.T) {
	ctx := t.Context()
	a, _, c := openMarketCase(t, marketReader(t))
	api := &mobileFixture{}
	a.GitHub.HTTP = api
	e := MobileEntry{Entry: store.Entry{Repo: checkTestName, RepositoryID: checkTestID}}
	e.Target = library.AndroidTarget{ABIs: []string{checkTestABI}, API: checkTestAPI}
	e.ReleaseID, e.AssetID, e.Tag, e.Latest = actionRelease, actionAsset, checkTestTag, checkTestTag
	// The library has published only a tag. There is no current market head.
	v, err := a.MobileUpdatePreview(ctx, e, nil, false)
	mustCatalog(t, err)
	r := v.Release
	if _, ok := a.GitHub.CachedRepositoryRelease(ctx, r.Owner, r.Repo, e.RepositoryID, emptyString, false); ok {
		t.Fatal(r)
	}
	calls := api.calls
	local, err := a.MobileUpdatePreview(ctx, e, &c, false)
	mustCatalog(t, err)
	if api.calls != calls || !local.Release.Cached || !local.Release.FetchedAt.Equal(r.FetchedAt) {
		t.Fatal(local.Release, api.calls, calls)
	}
	// The same tag now points at a different asset. Re-read the official
	// listing and accept only the file identified by the update check.
	r.Assets[firstIndex].ID++
	r.FetchedAt = time.Now().UTC()
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, e.RepositoryID, r, r.Tag, false))
	fresh, err := a.MobileUpdatePreview(ctx, e, &c, false)
	mustCatalog(t, err)
	if api.calls == calls || fresh.Release.Cached || fresh.Release.Assets[firstIndex].ID != e.AssetID {
		t.Fatal(fresh.Release, api.calls, calls)
	}
	calls = api.calls
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, r.Owner, r.Repo, e.RepositoryID, r.Tag))
	if err = a.AdmitMobile(ctx, local, e.AssetID, func(downloader.Selection) error { t.Fatal(local.Release); return nil }); err == nil {
		t.Fatal(local.Release)
	}
	api.bad = true
	if denied, err := a.MobileUpdatePreview(ctx, e, &c, false); err == nil || denied.Release.ID != unsetID || api.calls == calls {
		t.Fatal(denied.Release, err, api.calls)
	}
}

func TestMobileHistoryCache(t *testing.T) {
	ctx := t.Context()
	a, pkg, c := openMarketCase(t, marketReader(t))
	api := &mobileFixture{versions: wantCount3, secondPage: true}
	a.GitHub.HTTP = api
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	read := func(choice *CatalogChoice, page int) github.ReleaseListPage {
		t.Helper()
		list, err := a.MobileHistory(ctx, q, checkTestID, choice, page, github.ReleasesPageSize, false)
		mustCatalog(t, err)
		return list
	}
	first := read(&c, mobileFirstPage)
	if !first.More || len(first.Items) != singleItem || first.Items[firstIndex].ID != actionRelease {
		t.Fatal(first)
	}
	second := read(&c, mobileFirstPage+singleItem)
	if second.More || len(second.Items) != wantCount3-singleItem {
		t.Fatal(second)
	}
	calls := api.calls
	first.Items[firstIndex].Tag = emptyString
	for _, choice := range []*CatalogChoice{nil, &c} {
		restored := read(choice, mobileFirstPage)
		if restored.Items[firstIndex].Tag != checkTestTag || restored.Items[firstIndex].RepositoryID != checkTestID || !restored.More || read(choice, mobileFirstPage+singleItem).More || api.calls != calls {
			t.Fatal(restored, calls, api.calls)
		}
	}
	if _, ok := a.GitHub.CachedRepositoryRelease(ctx, q.Owner, q.Repo, checkTestID, emptyString, true); ok {
		t.Fatal(first)
	}
	// Reopening the app loses the memory preview, not the verified page.
	a.GitHub = &github.Client{Store: a.Store, HTTP: api}
	read(&c, mobileFirstPage)
	if api.calls != calls {
		t.Fatal(calls, api.calls)
	}
	mustCatalog(t, a.GitHub.WithdrawRelease(ctx, q.Owner, q.Repo, checkTestID, checkTestTag))
	read(&c, mobileFirstPage)
	if api.calls == calls {
		t.Fatal(calls)
	}
	calls = api.calls
	mustCatalog(t, a.GitHub.InvalidateReleasePreview(ctx, q.Owner, q.Repo))
	read(nil, mobileFirstPage)
	if api.calls == calls {
		t.Fatal(calls)
	}
}

func TestMobileHistoryPullRefresh(t *testing.T) {
	ctx := t.Context()
	a, pkg, choice := openMarketCase(t, marketReader(t))
	api := &mobileFixture{versions: wantCount3, secondPage: true}
	a.GitHub.HTTP = api
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	read := func(page int, refresh bool) github.ReleaseListPage {
		t.Helper()
		list, err := a.MobileHistory(ctx, q, checkTestID, &choice, page, github.ReleasesPageSize, refresh)
		mustCatalog(t, err)
		return list
	}
	const secondPage = mobileFirstPage + singleItem
	old := read(mobileFirstPage, false)
	next := read(secondPage, false)
	a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	if _, err := a.MobileHistory(ctx, q, checkTestID, &choice, mobileFirstPage, github.ReleasesPageSize, true); err == nil {
		t.Fatal(old)
	}
	a.GitHub.HTTP = api
	calls := api.calls
	if !read(mobileFirstPage, false).FetchedAt.Equal(old.FetchedAt) || !read(secondPage, false).FetchedAt.Equal(next.FetchedAt) || api.calls != calls {
		t.Fatal(calls, api.calls)
	}
	fresh := read(mobileFirstPage, true)
	if !fresh.FetchedAt.After(old.FetchedAt) || api.calls == calls {
		t.Fatal(fresh, api.calls)
	}
	a.GitHub = &github.Client{Store: a.Store, HTTP: api}
	calls = api.calls
	if !read(mobileFirstPage, false).FetchedAt.Equal(fresh.FetchedAt) || api.calls != calls {
		t.Fatal(calls, api.calls)
	}
	if !read(secondPage, false).FetchedAt.After(next.FetchedAt) || api.calls == calls {
		t.Fatal(next, api.calls)
	}
}

func TestMobileRepositoryCache(t *testing.T) {
	ctx := t.Context()
	a, pkg, c := openMarketCase(t, marketReader(t))
	api := &mobileFixture{}
	a.GitHub.HTTP = api
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	live, err := a.MobileRepository(ctx, q, unsetID, false)
	mustCatalog(t, err)
	if !live.Complete || live.Release.Cached {
		t.Fatal(live.Release)
	}
	calls := api.calls
	api.bad = true
	for _, query := range []github.Query{q, {Owner: q.Owner, Repo: q.Repo, Tag: checkTestTag}, {Owner: q.Owner, Repo: q.Repo, AssetURL: checkTestOriginal}} {
		hit, err := a.MobileRepository(ctx, query, unsetID, false)
		mustCatalog(t, err)
		if !hit.Complete || !hit.Release.Cached || !sameMobileFiles(hit.Release.Assets, live.Release.Assets) || api.calls != calls {
			t.Fatal(hit.Release, calls, api.calls)
		}
	}
	storeView, err := a.MobileMarketPreview(ctx, c, false)
	mustCatalog(t, err)
	if !storeView.Complete || !storeView.Release.Cached || api.calls != calls {
		t.Fatal(storeView.Release, api.calls, calls)
	}
	if _, err = a.MobileRepository(ctx, q, checkTestID, true); api.calls == calls {
		t.Fatal(err, api.calls)
	}
	api.bad = false
	calls = api.calls
	mustCatalog(t, a.GitHub.InvalidateReleasePreview(ctx, q.Owner, q.Repo))
	refreshed, err := a.MobileRepository(ctx, q, checkTestID, false)
	mustCatalog(t, err)
	if !refreshed.Complete || refreshed.Release.Cached || api.calls == calls {
		t.Fatal(refreshed.Release, api.calls)
	}
}

func TestMobileMarketHistory(t *testing.T) {
	ctx := t.Context()
	a, _, c := openMarketCase(t, marketReader(t))
	api := &mobileFixture{history: true}
	a.GitHub.HTTP = api
	live, err := a.MobileMarketPreview(ctx, c, true)
	mustCatalog(t, err)
	if live.Repository.License.SPDX != checkTestLicense || live.Repository.Stars == nil || live.Release.Body != checkTestNotes || live.Release.PublishedAt.IsZero() {
		t.Fatal(live.Repository, live.Release)
	}
	calls := api.calls
	c.History, c.HistoryTag = live.Release.ID, live.Release.Tag
	v, err := a.MobileMarketPreview(ctx, c, false)
	mustCatalog(t, err)
	if !v.Complete || !v.Release.Cached || v.Repository.License.SPDX != checkTestLicense || v.Repository.Stars == nil || v.Release.Body != checkTestNotes || api.calls != calls {
		t.Fatal(v, api.calls, calls)
	}
	asset := v.Release.Assets[firstIndex]
	var selected downloader.Selection
	start := func(s downloader.Selection) error { selected = s; return nil }
	mustCatalog(t, a.AdmitMobile(ctx, v, asset.ID, start))
	if selected.Resource.ReleaseID != c.History || selected.Resource.AssetID != asset.ID || selected.CatalogOrigin == emptyString {
		t.Fatal(selected)
	}
	v.Complete = false
	if err = a.AdmitMobile(ctx, v, asset.ID, start); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(err)
	}
	v.Complete = true
	mustCatalog(t, a.GitHub.InvalidateRepositoryRelease(ctx, v.Release.Owner, v.Release.Repo, v.Release.RepositoryID))
	if err = a.AdmitMobile(ctx, v, asset.ID, start); err == nil {
		t.Fatal(selected)
	}
}

func TestMobileMarketHistoryResume(t *testing.T) {
	ctx := t.Context()
	origin, pkg, _ := openMarketCase(t, marketReader(t))
	origin.GitHub.HTTP = &mobileFixture{}
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	live, err := origin.MobileRepository(ctx, q, checkTestID, false)
	mustCatalog(t, err)
	a, _, choice := openMarketCase(t, marketReader(t))
	r := live.Release
	r.FetchedAt = time.Now().Add(-github.ReleaseCacheTTL - time.Minute)
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, checkTestID, r, r.Tag, false))
	choice.History, choice.HistoryTag = r.ID, r.Tag
	v, err := a.MobileMarketPreview(ctx, choice, false)
	mustCatalog(t, err)
	var selected downloader.Selection
	mustCatalog(t, a.AdmitMobile(ctx, v, r.Assets[firstIndex].ID, func(s downloader.Selection) error {
		selected = s
		return nil
	}))
	task, err := a.Downloads.EnqueueForGrant(ctx, selected, t.TempDir(), downloader.Publication{})
	mustCatalog(t, err)
	task.State = downloader.StatePaused
	mustCatalog(t, a.CheckMobileTransfer(ctx, task))
	changed := task
	changed.Resource.AssetID++
	if err := a.CheckMobileTransfer(ctx, changed); err == nil {
		t.Fatal(changed.Resource)
	}
	mustCatalog(t, a.GitHub.InvalidateRepositoryRelease(ctx, r.Owner, r.Repo, checkTestID))
	if err := a.CheckMobileTransfer(ctx, task); err == nil {
		t.Fatal(task.Resource)
	}
}

func TestMobileProofUsesOfficialDigest(t *testing.T) {
	ctx := t.Context()
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.GitHub.HTTP = &mobileFixture{}

	h := store.History{OriginalURL: checkTestOriginal, OriginalName: checkTestAPK, Size: singleItem, FinalSHA256: checkTestHash, CompletedAt: time.Now(), TaskID: catalogAssetKey}
	mustCatalog(t, a.Store.RecordDownload(ctx, checkTestName, unsetID, h))
	rows, err := a.Store.Library(ctx)
	mustCatalog(t, err)
	e := rows[firstIndex]
	wrong := h
	wrong.FinalSHA256 = checkTestOld
	if err = a.ProveMobile(ctx, e, wrong); !errors.Is(err, store.ErrUnconfirmedHistory) {
		t.Fatal(err)
	}
	mustCatalog(t, a.ProveMobile(ctx, e, h))
	rows, err = a.Store.Library(ctx)
	mustCatalog(t, err)
	saved := rows[firstIndex].History[firstIndex]
	if saved.AssetID == unsetID || saved.Verified || saved.Tag != checkTestTag || saved.SHA256 != emptyString {
		t.Fatal(saved)
	}
}

func TestInstallHistoryDoesNotOfferDowngrade(t *testing.T) {
	old := store.History{OriginalName: checkTestAPK, ContentURI: catalogAssetKey, AssetID: singleItem, ReleaseID: singleItem}
	best := old
	best.AssetID++
	best.ReleaseID++
	e := MobileEntry{Entry: store.Entry{Repo: checkTestName, History: []store.History{old, best}}}
	e.AndroidVersion = library.AndroidVersion{State: library.AndroidCurrent, ReleaseID: best.ReleaseID, AssetID: best.AssetID}
	if got, ok := e.InstallHistory(); !ok || got != best {
		t.Fatal(got, ok)
	}
	e.History = e.History[:singleItem]
	if got, ok := e.InstallHistory(); ok {
		t.Fatal(got)
	}
}

func TestMobileTrackOnlyReopensWithoutHistory(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	fixture := &mobileFixture{}
	a.GitHub.HTTP = fixture
	q, err := github.Parse(checkTestName)
	mustCatalog(t, err)
	id, err := a.Library.AddVerified(ctx, q, unsetID, unsetID)
	mustCatalog(t, err)
	if _, err = a.Library.AddVerified(ctx, q, unsetID, checkTestID); !errors.Is(err, library.ErrAlreadyAdded) || fixture.calls != singleItem {
		t.Fatal(err, fixture.calls)
	}
	mustCatalog(t, a.Store.SetPinned(ctx, id, true))
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.GitHub.HTTP = fixture
	rows, err := a.MobileLibrary(ctx, library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}})
	mustCatalog(t, err)
	if len(rows) != singleItem || !rows[firstIndex].Pinned || !rows[firstIndex].Tracking || len(rows[firstIndex].History) != emptyCount || fixture.calls != singleItem {
		t.Fatal(rows, fixture.calls)
	}
}

func TestMobileHistoryAfterMarketSync(t *testing.T) {
	ctx := t.Context()
	a, pkg, current := openMarketCase(t, marketReader(t))
	api := &mobileFixture{versions: wantCount2}
	a.GitHub.HTTP = api
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	read := func(choice CatalogChoice) (github.ReleaseListPage, error) {
		return a.MobileHistory(ctx, q, checkTestID, &choice, mobileFirstPage, github.ReleasesPageSize, false)
	}
	first, err := read(current)
	mustCatalog(t, err)
	calls := api.calls
	// A search row created before sync still points at an older catalog.
	previous := current
	previous.Snapshot = catalog.Digest(nil)
	history, err := read(previous)
	mustCatalog(t, err)
	detail, err := a.MobileMarketPreview(ctx, previous, false)
	mustCatalog(t, err)
	if len(history.Items) != len(first.Items) || detail.plan == nil || detail.plan.Choice.Snapshot != current.Snapshot || api.calls != calls {
		t.Fatal(history, detail.plan, api.calls)
	}
	// A changed package is a different selection even under the same ID.
	previous.Hash = catalog.Digest(nil)
	if _, err = read(previous); !errors.Is(err, store.ErrCatalogStale) || api.calls != calls {
		t.Fatal(err, api.calls)
	}
	if _, err = a.MobileMarketPreview(ctx, previous, false); !errors.Is(err, store.ErrCatalogStale) || api.calls != calls {
		t.Fatal(err, api.calls)
	}
}

func TestMobileHistoryVersionCheck(t *testing.T) {
	const olderTag = "v1.2.1"
	ctx := t.Context()
	for _, changed := range []bool{false, true} {
		a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
		mustCatalog(t, err)
		defer a.Close()
		id, err := a.Store.AddRepository(ctx, checkTestName, checkTestID, unsetID, nil)
		mustCatalog(t, err)
		q, err := github.Parse(checkTestName)
		mustCatalog(t, err)
		target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
		api := &mobileFixture{versions: singleItem}
		a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
			if changed && strings.HasSuffix(req.URL.Path, checkTestRelease) {
				data := fmt.Sprintf(checkTestPage, strings.ReplaceAll(catalogRelease, checkTestTag, olderTag))
				return &http.Response{Request: req, StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data))}, nil
			}
			return api.Do(req)
		})
		read := func() github.ReleaseListPage {
			t.Helper()
			list, err := a.MobileHistory(ctx, q, checkTestID, nil, mobileFirstPage, github.ReleasesPageSize, false)
			mustCatalog(t, err)
			return list
		}
		before := read()
		a.GitHub.HTTP = api
		initial, err := a.MobileRepository(ctx, q, checkTestID, false)
		mustCatalog(t, err)
		prior := initial.Release
		if changed {
			prior.ID--
			prior.Tag = olderTag
			prior.FetchedAt = time.Now().UTC()
			prior.Assets[firstIndex].URL = strings.ReplaceAll(checkTestOriginal, checkTestTag, olderTag)
			mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, checkTestID, prior, emptyString, false))
		}
		start := api.calls
		mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
		calls := api.calls
		expected := singleItem
		if changed {
			expected += MobileCheckMinSends
		}
		if calls-start != expected {
			t.Fatal(changed, calls-start)
		}
		detail, err := a.MobileRepository(ctx, q, checkTestID, false)
		mustCatalog(t, err)
		if !detail.Complete || !detail.Release.Cached || detail.Release.ID != actionRelease || detail.Release.Tag != checkTestTag ||
			detail.Release.FetchedAt.After(prior.FetchedAt) != changed || api.calls != calls {
			t.Fatal(changed, detail.Release, calls, api.calls)
		}
		after := read()
		if after.Items[firstIndex].Tag != checkTestTag || (api.calls > calls) != changed || after.FetchedAt.After(before.FetchedAt) != changed {
			t.Fatal(changed, after, calls, api.calls)
		}
		calls = api.calls
		mustCatalog(t, a.CheckMobile(ctx, target, id, true))
		if list := read(); !list.FetchedAt.Equal(after.FetchedAt) || api.calls != calls+singleItem {
			t.Fatal(list, calls, api.calls)
		}

		// A changed manual probe must run the full check without a batch
		// allowance and expire the previously cached history.
		prior = detail.Release
		prior.Cached = false
		prior.ID--
		prior.Tag = olderTag
		prior.FetchedAt = time.Now().UTC()
		prior.Assets[firstIndex].URL = strings.ReplaceAll(checkTestOriginal, checkTestTag, olderTag)
		mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, checkTestID, prior, emptyString, false))
		mustCatalog(t, a.CheckMobile(ctx, target, id, true))
		calls = api.calls
		if list := read(); !list.FetchedAt.After(after.FetchedAt) || api.calls == calls {
			t.Fatal(list, calls, api.calls)
		}
		calls = api.calls
		read()
		if api.calls != calls {
			t.Fatal(calls, api.calls)
		}
	}
}

func TestMobileDetailCache(t *testing.T) {
	const lifetime = 12 * time.Hour
	ctx := t.Context()
	origin, pkg, _ := openMarketCase(t, marketReader(t))
	origin.GitHub.HTTP = &mobileFixture{}
	q := github.Query{Owner: pkg.Repository.Owner, Repo: pkg.Repository.Name}
	live, err := origin.MobileRepository(ctx, q, checkTestID, false)
	mustCatalog(t, err)
	e := MobileEntry{Entry: store.Entry{Repo: checkTestName, RepositoryID: checkTestID}}
	e.Target = library.AndroidTarget{ABIs: []string{checkTestABI}, API: checkTestAPI}
	e.ReleaseID, e.AssetID, e.Tag, e.Latest = actionRelease, actionAsset, checkTestTag, checkTestTag
	for _, age := range []time.Duration{time.Minute, lifetime - time.Minute, lifetime + time.Minute} {
		a, _, c := openMarketCase(t, marketReader(t))
		r := live.Release
		r.FetchedAt = time.Now().Add(-age)
		mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, checkTestID, r, emptyString, false))
		calls := emptyCount
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			calls++
			return nil, context.DeadlineExceeded
		})
		history := c
		history.History, history.HistoryTag = r.ID, r.Tag
		read := []func(bool) (MobilePreview, error){
			func(force bool) (MobilePreview, error) { return a.MobileMarketPreview(ctx, c, force) },
			func(force bool) (MobilePreview, error) { return a.MobileMarketPreview(ctx, history, force) },
			func(force bool) (MobilePreview, error) { return a.MobileRepository(ctx, q, checkTestID, force) },
			func(force bool) (MobilePreview, error) { return a.MobileUpdatePreview(ctx, e, &c, force) },
			func(force bool) (MobilePreview, error) { return a.MobileUpdatePreview(ctx, e, nil, force) },
		}
		for i, open := range read {
			for _, force := range []bool{false, true} {
				before := calls
				v, err := open(force)
				mustCatalog(t, err)
				stale := force || age >= lifetime
				if v.Release.FreshForUse() != (!stale && age < github.ReleaseCacheTTL) {
					t.Error(i, age, force, v.Stale, v.Release.FreshForUse())
				}
				if !v.Complete || !v.Release.Cached || v.Stale != stale || (calls > before) != stale ||
					!v.Release.FetchedAt.Equal(r.FetchedAt) || !sameMobileFiles(v.Release.Assets, r.Assets) {
					t.Fatal(i, age, force, v, calls, before)
				}
				var selected downloader.Selection
				mustCatalog(t, a.AdmitMobile(ctx, v, e.AssetID, func(s downloader.Selection) error {
					if s.Resource.AssetID != e.AssetID || s.Resource.ReleaseID != e.ReleaseID {
						t.Fatal(s.Resource)
					}
					selected = s
					return nil
				}))
				if !force && v.plan != nil && v.plan.Choice.History != unsetID {
					task, err := a.Downloads.EnqueueForGrant(ctx, selected, t.TempDir(), downloader.Publication{})
					mustCatalog(t, err)
					task.State = downloader.StatePaused
					err = a.CheckMobileTransfer(ctx, task)
					if stale && !errors.Is(err, catalog.ErrChanged) || !stale && err != nil {
						t.Fatal(age, err)
					}
				}
			}
		}
		history.History++
		if v, err := a.MobileMarketPreview(ctx, history, false); err == nil || v.Release.ID != unsetID {
			t.Fatal(v, err)
		}
		history.History--
		e.AssetID++
		if v, err := a.MobileUpdatePreview(ctx, e, &c, false); err == nil || v.Release.ID != unsetID {
			t.Fatal(v, err)
		}
		e.AssetID--
		api := &mobileFixture{}
		a.GitHub.HTTP = api
		reloaded, err := a.MobileMarketPreview(ctx, c, true)
		mustCatalog(t, err)
		if reloaded.Stale || reloaded.Release.Cached || !reloaded.Release.FetchedAt.After(r.FetchedAt) || api.calls == emptyCount {
			t.Fatal(reloaded, api.calls)
		}
		before := api.calls
		for _, open := range read {
			v, err := open(false)
			mustCatalog(t, err)
			if api.calls != before || v.Stale || !v.Release.FetchedAt.Equal(reloaded.Release.FetchedAt) {
				t.Fatal(v, before, api.calls)
			}
		}
	}
}

func TestMobileDetailLinkAfterRestart(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	api := &mobileFixture{}
	a.GitHub.HTTP = api
	q, err := github.Parse(checkTestName)
	mustCatalog(t, err)
	live, err := a.MobileRepository(ctx, q, unsetID, false)
	a.Close()
	mustCatalog(t, err)
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	calls := emptyCount
	status := http.StatusTooManyRequests
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{Request: req, StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(emptyString))}, nil
	})
	local, err := a.MobileRepository(ctx, q, unsetID, false)
	mustCatalog(t, err)
	if calls != emptyCount || !local.Release.Cached || local.Stale || !sameMobileFiles(local.Release.Assets, live.Release.Assets) {
		t.Fatal(calls, local)
	}
	limited, err := a.MobileRepository(ctx, q, unsetID, true)
	mustCatalog(t, err)
	if calls == emptyCount || !limited.Stale || !limited.Release.FetchedAt.Equal(live.Release.FetchedAt) {
		t.Fatal(calls, limited)
	}
	status = http.StatusForbidden
	if denied, err := a.MobileRepository(ctx, q, checkTestID, true); !github.ReleaseAccessDenied(err) || denied.Release.ID != unsetID {
		t.Fatal(denied, err)
	}
}

func TestMobileSubscriptionRespectsDueChecks(t *testing.T) {
	for _, auto := range []bool{true, false} {
		ctx := t.Context()
		a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
		mustCatalog(t, err)
		defer a.Close()
		pref := a.Preferences()
		pref.Library.Auto = auto
		mustCatalog(t, a.Save(ctx, pref))
		f := &mobileFixture{versions: singleItem}
		a.GitHub.HTTP = f
		target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
		learnMobileSubscription(t, a, target)
		rows, err := a.MobileLibrary(ctx, target)
		mustCatalog(t, err)
		if updates, err := a.MobileSubscriptionUpdates(ctx, target); err != nil || len(updates) != emptyCount || f.calls != emptyCount {
			t.Fatal(err, updates, f.calls)
		}
		mustCatalog(t, a.Store.SubscribeMobile(ctx, checkTestID, rows[firstIndex].Rule, true))
		mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
		if !auto && f.calls != emptyCount {
			t.Fatal(f.calls)
		}
		for range wantCount2 {
			updates, err := a.MobileSubscriptionUpdates(ctx, target)
			if err != nil || len(updates) != singleItem || updates[firstIndex].Tag != checkTestTag || f.calls != MobileCheckMinSends {
				t.Fatal(err, updates, f.calls)
			}
		}
	}
}

func TestMobileUnchangedHeadAfterRestart(t *testing.T) {
	for _, manual := range []bool{false, true} {
		checkMobileUnchangedHeadAfterRestart(t, manual, false)
		checkMobileUnchangedHeadAfterRestart(t, manual, true)
	}
}

func checkMobileUnchangedHeadAfterRestart(t *testing.T, manual, signedIn bool) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	_, err = a.Store.AddRepository(ctx, checkTestName, checkTestID, unsetID, nil)
	mustCatalog(t, err)
	f := &mobileFixture{versions: singleItem}
	a.GitHub.HTTP = f
	target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}}
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
	if f.calls != MobileCheckMinSends {
		t.Fatal(f.calls)
	}
	q, err := github.Parse(checkTestName)
	mustCatalog(t, err)
	read := func() github.Release {
		t.Helper()
		r, ok := a.GitHub.CachedRepositoryRelease(ctx, q.Owner, q.Repo, checkTestID, emptyString, false)
		if !ok || !r.AssetsScanned {
			t.Fatal(r)
		}
		return r
	}
	head := read()
	due := func() MobileEntry {
		t.Helper()
		rows, err := a.MobileLibrary(ctx, target)
		mustCatalog(t, err)
		entry := rows[firstIndex]
		entry.Due = time.Now().Add(-time.Hour)
		data, err := json.Marshal(entry.MobileCheck)
		mustCatalog(t, err)
		ticket, err := a.Store.BeginMobileCheck(ctx, entry.Entry)
		mustCatalog(t, err)
		mustCatalog(t, a.Store.FinishMobileCheck(ctx, entry.ID, ticket, data))
		return entry
	}
	old := due()
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	var probes, rest int
	limited := false
	a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodHead && req.URL.Path == catalogTestRepo+catalogLatestPath {
			probes++
			if req.Header.Get(sourceAuthorization) != emptyString || req.Header.Get(sourceCookie) != emptyString {
				t.Fatal(req.URL)
			}
			if limited {
				return &http.Response{Request: req, StatusCode: http.StatusTooManyRequests, Header: make(http.Header), Body: http.NoBody}, nil
			}
		} else {
			rest++
		}
		return f.Do(req)
	})
	if signedIn {
		a.GitHub.Account = &mobileCheckAccount{api: a.GitHub.HTTP}
	}
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
	next := due()
	if probes != singleItem || rest != emptyCount || !read().FetchedAt.Equal(head.FetchedAt) || next.AndroidVersion != old.AndroidVersion || !next.Success.After(old.Success) {
		t.Fatal(probes, rest, next, old)
	}
	mustCatalog(t, a.CheckMobile(ctx, target, unsetID, true))
	mustCatalog(t, a.CheckMobile(ctx, target, old.ID, true))
	if probes != wantCount3 || rest != emptyCount || !read().FetchedAt.Equal(head.FetchedAt) {
		t.Fatal(probes, rest)
	}
	next = due()
	limited = true
	var id int64 = unsetID
	if manual {
		id = old.ID
	}
	if err = a.CheckMobile(ctx, target, id, manual); err == nil {
		t.Fatal(manual, err)
	}
	rows, err := a.MobileLibrary(ctx, target)
	mustCatalog(t, err)
	failed := rows[firstIndex]
	if probes != wantCount4 || rest != emptyCount || failed.Problem == emptyString || !failed.Success.Equal(next.Success) || failed.AndroidVersion != next.AndroidVersion {
		t.Fatal(probes, rest, failed)
	}
}

type mobileCheckAccount struct {
	marketTransport
	api github.HTTPDoer
}

func (a *mobileCheckAccount) Get(ctx context.Context, generation uint64, endpoint string) (*http.Response, error) {
	if generation != a.Snapshot().Generation {
		return nil, context.Canceled
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return a.api.Do(req)
}

func TestMobileConfirmListedAssets(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		ctx := t.Context()
		a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
		mustCatalog(t, err)
		defer a.Close()
		pref := a.Preferences()
		pref.Library.IncludePrereleases = mixed
		mustCatalog(t, a.Save(ctx, pref))
		id, err := a.Store.AddRepository(ctx, checkTestName, checkTestID, unsetID, nil)
		mustCatalog(t, err)
		target := library.AndroidTarget{API: checkTestAPI, ABIs: []string{checkTestABI}, Mixed: mixed}
		f := &mobileFixture{versions: singleItem}
		a.GitHub.HTTP = f
		mustCatalog(t, a.CheckMobile(ctx, target, unsetID, false))
		q, err := github.Parse(checkTestName)
		mustCatalog(t, err)
		head, ok := a.GitHub.CachedRepositoryRelease(ctx, q.Owner, q.Repo, checkTestID, emptyString, mixed)
		if !ok {
			t.Fatal(head)
		}
		var probes, assets, versions int
		api := fakeAPI(func(req *http.Request) (*http.Response, error) {
			var data []byte
			var err error
			switch {
			case strings.HasSuffix(req.URL.Path, catalogLatestPath) && !mixed:
				versions++
				data, err = json.Marshal(head)
			case strings.HasSuffix(req.URL.Path, checkTestRelease) && mixed:
				versions++
				data, err = json.Marshal([]github.Release{head})
			case strings.HasSuffix(req.URL.Path, catalogAssetTail):
				assets++
				data, err = json.Marshal(head.Assets)
			default:
				return f.Do(req)
			}
			if err != nil {
				return nil, err
			}
			return &http.Response{Request: req, StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		})
		a.GitHub.HTTP = api
		wantProbes, wantVersions := emptyCount, singleItem
		if !mixed {
			wantProbes, wantVersions = singleItem, emptyCount
			// Only the public tag probe may bypass the account transport.
			a.GitHub.Account = &mobileCheckAccount{api: api}
			a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodHead || req.URL.Path != catalogTestRepo+catalogLatestPath {
					t.Fatal(req.URL)
				}
				probes++
				redirect := strings.ReplaceAll(checkTestRedirect, checkTestTag, head.Tag)
				return &http.Response{Request: req, StatusCode: http.StatusFound, Header: http.Header{sampleLocation: {redirect}}, Body: http.NoBody}, nil
			})
		}
		mustCatalog(t, a.CheckMobile(ctx, target, id, true))
		if assets != emptyCount || probes != wantProbes || versions != wantVersions {
			t.Fatal(mixed, probes, assets, versions)
		}
		if !mixed {
			wantProbes++
			head.ID++
			head.Tag = newerTag
			head.Assets[firstIndex].URL = strings.ReplaceAll(checkTestOriginal, checkTestTag, newerTag)
		}
		head.Assets[firstIndex].ID++
		mustCatalog(t, a.CheckMobile(ctx, target, id, true))
		rows, err := a.MobileLibrary(ctx, target)
		mustCatalog(t, err)
		if probes != wantProbes || versions != wantVersions+singleItem ||
			assets != singleItem || rows[firstIndex].AssetID != head.Assets[firstIndex].ID || rows[firstIndex].Latest != head.Tag {
			t.Fatal(mixed, probes, assets, versions, rows)
		}
	}
}
