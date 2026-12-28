package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	listTestOtherFile      = "desktop.zip"
	listTestEarlier        = `{"id":3,"tag_name":"v1","published_at":"2026-12-14T11:00:00Z","body":"v1","prerelease":true}`
	listTestLater          = `{"id":2,"tag_name":"v2","published_at":"2026-12-15T11:00:00Z"}`
	listTestRows           = `[` + listTestEarlier + `,` + listTestLater + `]`
	listTestDrafts         = `[{"draft":true}]`
	listTestNext           = `<https://api.github.com/repos/a/b/releases?page=2&per_page=5>; rel="next"`
	listTestFullNext       = `<https://api.github.com/repos/a/b/releases?page=2&per_page=20>; rel="next"`
	listTestFullSecond     = "per_page=20&page=2"
	listTestExtraRow       = `,{"id":%d,"tag_name":"v%d","published_at":"2026-12-15T11:00:00Z"}`
	listTestFullCount      = 20
	listTestLimit          = 16 << 20
	listTestMetadataLimit  = 2 << 20
	listTestOversize       = listTestLimit + responseOverflowByte - len(listTestRows)
	listTestPadding        = " "
	listTestFirst          = 0
	listTestSecondPage     = 2
	listTestSmallQuery     = "per_page=5&page=1"
	listTestSecondQuery    = "per_page=5&page=2"
	listTestLargeQuery     = "per_page=20&page=1"
	listTestListPath       = "/releases?"
	listTestParentAndPages = 3
)

func TestMixedTrackingUsesGitHubOrderAndSharesMenu(t *testing.T) {
	var calls int
	var rows strings.Builder
	rows.WriteString(openBracket + listTestEarlier)
	for i := previewFirstPage; i < listTestFullCount; i++ {
		id := previewTestReleaseID + i
		fmt.Fprintf(&rows, listTestExtraRow, id, id)
	}
	rows.WriteString(closeBracket)
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.RawQuery == listTestFullSecond {
			return apiResult(http.StatusOK, openBracket+listTestLater+closeBracket), nil
		}
		if req.URL.RawQuery != listTestLargeQuery {
			return nil, ErrSubscriptionPage
		}
		res := apiResult(http.StatusOK, rows.String())
		res.Header.Set(previewLinkHeader, listTestFullNext)
		return res, nil
	})}
	first, err := c.Latest(t.Context(), anchorTag, testB, true)
	if err != nil || first.ID != previewTestReleaseID || first.Body != testV1 || !first.Prerelease {
		t.Fatal(first, err)
	}
	page, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || calls != previewFirstPage || !page.More || page.Size != listTestFullCount || len(page.Items) != listTestFullCount || page.Items[listTestFirst].ID != first.ID || page.Items[listTestFirst].Body != emptyString {
		t.Fatal(page, calls, err)
	}
	second, err := c.MenuReleases(t.Context(), anchorTag, testB, listTestSecondPage, page.Size)
	if err != nil || calls != listTestSecondPage || second.More || second.Size != listTestFullCount || len(second.Items) != previewFirstPage || second.Items[listTestFirst].ID != previewTestOtherID {
		t.Fatal(second, calls, err)
	}
}

func TestMixedTrackingSkipsDraftPage(t *testing.T) {
	var calls int
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.RawQuery {
		case listTestLargeQuery:
			res := apiResult(http.StatusOK, listTestDrafts)
			res.Header.Set(previewLinkHeader, listTestFullNext)
			return res, nil
		case listTestFullSecond:
			res := apiResult(http.StatusOK, listTestRows)
			res.Header.Set(headerETag, testV1)
			return res, nil
		}
		return nil, ErrSubscriptionPage
	})}
	r, err := c.Latest(t.Context(), anchorTag, testB, true)
	if err != nil || r.ID != previewTestReleaseID || calls != listTestSecondPage || r.ETag != emptyString {
		t.Fatal(r, calls, err)
	}
}

func TestTrackingRevalidatesMenuAfterRefresh(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var calls int
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.RawQuery != listTestLargeQuery {
			return nil, ErrSubscriptionPage
		}
		if req.Header.Get(headerIfNoneMatch) == testV1 {
			return apiResult(http.StatusNotModified, emptyString), nil
		}
		if calls != previewFirstPage {
			return nil, ErrSubscriptionPage
		}
		res := apiResult(http.StatusOK, listTestRows)
		res.Header.Set(headerETag, testV1)
		res.Header.Set(previewLinkHeader, listTestFullNext)
		return res, nil
	})}
	if _, err = c.Latest(ctx, anchorTag, testB, true); err != nil {
		t.Fatal(err)
	}
	if err = c.InvalidateReleasePreview(ctx, anchorTag, testB); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Latest(ctx, anchorTag, testB, true); err != nil {
		t.Fatal(err)
	}
	page, err := c.MenuReleases(ctx, anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || calls != listTestSecondPage || page.Size != listTestFullCount || !page.More || len(page.Items) != listTestSecondPage || page.Items[listTestFirst].Body != emptyString {
		t.Fatal(page, calls, err)
	}
}

func TestMenuSharesOnlyFirstPublishedWithMixedTracking(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var calls int
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.RawQuery {
		case listTestLargeQuery:
			if req.Header.Get(headerIfNoneMatch) == sampleListTag {
				return apiResult(http.StatusNotModified, emptyString), nil
			}
			res := apiResult(http.StatusOK, openBracket+trackedReleaseDraft+linkSeparator+trackedReleasePreview+closeBracket)
			res.Header.Set(headerETag, sampleListTag)
			return res, nil
		case listTestFullSecond:
			return apiResult(http.StatusOK, openBracket+trackedReleaseStable+closeBracket), nil
		}
		return nil, ErrSubscriptionPage
	})}
	first, err := c.MenuReleases(ctx, sampleO, sampleR, previewFirstPage, ReleasesPageSize)
	if err != nil || len(first.Items) != singleItem || first.Items[listTestFirst].Assets != nil || first.Items[listTestFirst].Body != emptyString {
		t.Fatal(first, err)
	}
	if _, err = c.MenuReleases(ctx, sampleO, sampleR, listTestSecondPage, ReleasesPageSize); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.CachedLatest(ctx, sampleO, sampleR, false); ok {
		t.Fatal(msgStableSnapshotLeakedIntoPreviewTracking)
	}
	r, ok := c.CachedLatest(ctx, sampleO, sampleR, true)
	if !ok || r.ID != sampleID2 || !r.Prerelease || r.Body != sampleChanges || len(r.Assets) != singleItem || calls != wantCount2 {
		t.Fatal(r, ok, calls)
	}
	if err = c.InvalidateReleasePreview(ctx, sampleO, sampleR); err != nil {
		t.Fatal(err)
	}
	page, err := c.MenuReleases(ctx, sampleO, sampleR, previewFirstPage, ReleasesPageSize)
	current, ok := c.CachedLatest(ctx, sampleO, sampleR, true)
	if err != nil || !ok || current.FetchedAt.Before(page.FetchedAt) || current.Body != sampleChanges || calls != listTestParentAndPages {
		t.Fatal(current, page.FetchedAt, calls, err)
	}
}

func TestPickerRejectsTagWithdrawnBySearch(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := Query{Owner: anchorTag, Repo: testB, Tag: testV2}
	if err := db.BindReleaseCache(ctx, previewPath(q.Owner, q.Repo), sampleID1); err != nil {
		t.Fatal(err)
	}
	c := Client{Store: db, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == searchTestParent:
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		case req.URL.RawQuery == listTestLargeQuery:
			return apiResult(http.StatusOK, listTestRows), nil
		case strings.HasSuffix(req.URL.Path, pathTags+q.Tag):
			return apiResult(http.StatusNotFound, emptyString), nil
		default:
			return nil, ErrSubscriptionPage
		}
	})}
	if _, err := c.MenuReleases(ctx, q.Owner, q.Repo, previewFirstPage, ReleasesPageSize); err != nil {
		t.Fatal(err)
	}
	if r, ok := c.CachedRelease(ctx, q); !ok || r.Tag != q.Tag {
		t.Fatal(r, ok)
	}
	selection, err := c.SelectRepository(ctx, q.Owner, q.Repo, sampleID1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selection.Release(ctx, q.Tag, false); !errors.Is(err, ErrReleaseWithdrawn) {
		t.Fatal(err)
	}
	if r, ok := c.CachedRelease(ctx, q); ok {
		t.Error(r)
	}
	q.Tag = testV1
	if r, ok := c.CachedRelease(ctx, q); !ok || r.Tag != q.Tag {
		t.Fatal(r, ok)
	}
}

func TestRepositoryMenuIsolatesReusedPath(t *testing.T) {
	ctx := t.Context()
	c, prior := searchCacheClient(t, time.Minute)
	var parents, pages int
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == searchTestParent {
			parents++
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		pages++
		return apiResult(http.StatusOK, listTestRows), nil
	})
	// A recently opened path-only picker must not supply an old card.
	if _, err := c.MenuReleases(ctx, prior.Owner, prior.Repo, previewFirstPage, ReleasesPageSize); err != nil {
		t.Fatal(err)
	}
	for _, signed := range []bool{false, true} {
		if signed {
			c.Account = &mockAccount{}
		}
		list, err := c.RepositoryMenuReleases(ctx, prior.Owner, prior.Repo, sampleID2, previewFirstPage, ReleasesPageSize)
		if !errors.Is(err, ErrSubscriptionIdentity) || list.TrackingUpdated || len(list.Items) != previewNoRows || pages != singleItem {
			t.Fatal(signed, list, err, pages)
		}
		if r, ok := c.CachedTrackedLatest(ctx, prior.Owner, prior.Repo, sampleID2, true); ok {
			t.Fatal(r)
		}
		if r, ok := c.CachedRepositoryRelease(ctx, prior.Owner, prior.Repo, sampleID2, emptyString, true); ok {
			t.Fatal(r)
		}
	}
	c.Account = nil
	for _, first := range []bool{true, false} {
		list, err := c.RepositoryMenuReleases(ctx, prior.Owner, prior.Repo, prior.RepositoryID, previewFirstPage, ReleasesPageSize)
		if err != nil || list.TrackingUpdated != first || len(list.Items) != wantCount2 ||
			list.Items[listTestFirst].RepositoryID != prior.RepositoryID || list.Items[listTestFirst].Body != emptyString ||
			parents != wantCount2 || pages != wantCount2 {
			t.Fatal(list, err, parents, pages)
		}
	}
	head, ok := c.CachedRepositoryRelease(ctx, prior.Owner, prior.Repo, prior.RepositoryID, emptyString, true)
	if !ok || !head.Prerelease || head.Body != testV1 || head.Tag != testV1 {
		t.Fatal(head)
	}
	if err := c.WithdrawRelease(ctx, prior.Owner, prior.Repo, prior.RepositoryID, head.Tag); err != nil {
		t.Fatal(err)
	}
	c.Account = &mockAccount{private: true}
	if _, err := c.RepositoryMenuReleases(ctx, prior.Owner, prior.Repo, prior.RepositoryID, previewFirstPage, ReleasesPageSize); !errors.Is(err, ErrSubscriptionIdentity) {
		t.Fatal(err)
	}
}

func TestPreviousMenuSummaryNeedsMatchingOfficialDetail(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), databaseFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := Client{Store: db}
	q := Query{Owner: anchorTag, Repo: testB, includePrereleases: true}
	now := time.Now()
	old := Release{ID: previewTestOtherID, Tag: testV2, Provider: sourceOfficialAPI, PublishedAt: now.Add(-time.Hour), FetchedAt: now.Add(-time.Hour)}
	if err := db.Put(ctx, releaseKey(q), old); err != nil {
		t.Fatal(err)
	}
	head := Release{ID: previewTestReleaseID, Owner: q.Owner, Repo: q.Repo, Tag: testV1, Provider: sourceOfficialAPI, PublishedAt: now, FetchedAt: now}
	page := ReleaseListPage{Number: previewFirstPage, Size: ReleasesPageSize, Items: []Release{head}, FetchedAt: now}
	if err := db.Put(ctx, releasePageKey(emptyString, q.Owner, q.Repo, page.Size, page.Number), page); err != nil {
		t.Fatal(err)
	}
	tag := Query{Owner: q.Owner, Repo: q.Repo, Tag: head.Tag}
	detail := head
	detail.Body, detail.FetchedAt, detail.ETag = sampleChanges, now.Add(time.Second), testV1
	for _, id := range []int64{old.ID, head.ID} {
		detail.ID = id
		if err := db.Put(ctx, releaseKey(tag), detail); err != nil {
			t.Fatal(err)
		}
		r, ok := c.CachedLatest(ctx, q.Owner, q.Repo, true)
		if !ok || r.ID != id || id == head.ID && (r.Body != sampleChanges || !r.FetchedAt.Equal(now) || r.ETag != emptyString) {
			t.Fatal(r, ok)
		}
	}
	if r, ok := c.CachedTrackedLatest(ctx, q.Owner, q.Repo, previewTestRepositoryID, true); !ok || r.ID != old.ID {
		t.Fatal(r, ok)
	}
	if err := db.BindReleaseCache(ctx, legacyRepoPath, previewTestRepositoryID); err != nil {
		t.Fatal(err)
	}
	if r, ok := c.CachedLatest(ctx, q.Owner, q.Repo, true); ok {
		t.Fatal(r)
	}
}

func TestMenuIgnoresSmallPageWithoutOverflow(t *testing.T) {
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.RawQuery != listTestLargeQuery {
			return nil, ErrSubscriptionPage
		}
		return apiResult(http.StatusOK, listTestRows), nil
	})}
	p := c.previewFor(anchorTag, testB, previewUnknownID, c.account())
	c.savePreviewPage(p, previewFirstPage, previewPage{size: reducedReleasePageSize, at: time.Now()})
	page, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || page.Size != listTestFullCount {
		t.Fatal(page, err)
	}
}

func TestMixedTrackingShrinksOnlyOnSizeLimit(t *testing.T) {
	ctx := t.Context()
	var calls int
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.RawQuery {
		case listTestLargeQuery:
			return apiResult(http.StatusOK, strings.Repeat(listTestPadding, listTestOversize)+listTestRows), nil
		case listTestSmallQuery:
			return apiResult(http.StatusOK, listTestRows), nil
		}
		return nil, ErrSubscriptionPage
	})}
	r, err := c.Latest(ctx, anchorTag, testB, true)
	if err != nil || r.ID != previewTestReleaseID || calls != listTestSecondPage {
		t.Fatal(r, calls, err)
	}
	page, err := c.MenuReleases(ctx, anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || page.Size != reducedReleasePageSize || calls != listTestSecondPage {
		t.Fatal(page, calls, err)
	}
}

func TestReleaseListResponseLimits(t *testing.T) {
	ctx := t.Context()
	var calls int
	body := strings.Repeat(listTestPadding, listTestLimit-len(listTestRows)) + listTestRows
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return apiResult(http.StatusOK, body), nil
	})}
	page, err := c.MenuReleases(ctx, anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || calls != previewFirstPage || page.Size != ReleasesPageSize || len(page.Items) != listTestSecondPage {
		t.Fatal(page.Size, calls, err)
	}
	src := SubscriptionSource{client: &c, owner: anchorTag, repo: testB}
	rows, _, err := src.FreshReleasePage(ctx, ReleasesPageSize, previewFirstPage)
	if err != nil || len(rows) != len(page.Items) {
		t.Fatal(rows, err)
	}
	body = strings.Repeat(listTestPadding, listTestMetadataLimit) + listTestEarlier
	if _, err = c.Latest(ctx, anchorTag, testB, false); err == nil || err.Error() != errMsgGitHubResponseExceeds2MiB {
		t.Fatal(err)
	}
	scan := src.NewAssetScan(rows[listTestFirst], ReleasesPageSize)
	if _, err = src.ReadAssets(ctx, &scan); !errors.Is(err, network.ErrSubscriptionPageSize) {
		t.Fatal(err)
	}
}

func TestMenuShrinksLargePageAndKeepsNextOffset(t *testing.T) {
	var calls int
	c := Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.RawQuery {
		case listTestLargeQuery:
			return apiResult(http.StatusOK, strings.Repeat(listTestPadding, listTestOversize)+listTestRows), nil
		case listTestSmallQuery:
			res := apiResult(http.StatusOK, listTestRows)
			res.Header.Set(previewLinkHeader, listTestNext)
			return res, nil
		case listTestSecondQuery:
			return apiResult(http.StatusOK, openBracket+listTestLater+closeBracket), nil
		}
		return nil, ErrSubscriptionPage
	})}
	first, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || first.Size != reducedReleasePageSize || !first.More || first.Number != previewFirstPage {
		t.Fatal(first, err)
	}
	second, err := c.MenuReleases(t.Context(), anchorTag, testB, listTestSecondPage, first.Size)
	if err != nil || second.More || len(second.Items) != previewFirstPage || second.Items[listTestFirst].ID != previewTestOtherID {
		t.Fatal(second, err)
	}
	again, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || calls != listTestParentAndPages || again.Size != reducedReleasePageSize {
		t.Fatal(again, calls, err)
	}
}

type pickerFailureAccount struct {
	mockAccount
	err error
}

func (a *pickerFailureAccount) Get(context.Context, uint64, string) (*http.Response, error) {
	return nil, a.err
}

func TestPickerDuringUnsentRefresh(t *testing.T) {
	account := &pickerFailureAccount{err: auth.ErrRefreshNotSent}
	var calls int
	q := Query{Owner: anchorTag, Repo: testB, Tag: testV1}
	c := Client{Account: account, HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.Header.Get(sampleAuthorization) != emptyString || len(req.Cookies()) != emptyCount {
			t.Fatal(sampleUnexpectedAnonymousRequest)
		}
		switch req.URL.String() {
		case fmt.Sprintf(releasePageURLFormat, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage):
			return apiResult(http.StatusOK, listTestRows), nil
		case apiEndpoint(q):
			return apiResult(http.StatusOK, fixtureOfficialDigestAndAccessFailure), nil
		}
		return nil, ErrSubscriptionPage
	})}
	page, err := c.MenuReleases(t.Context(), q.Owner, q.Repo, previewFirstPage, ReleasesPageSize)
	if err != nil || len(page.Items) != wantCount2 || page.Items[firstIndex].Tag != q.Tag {
		t.Fatal(page, err)
	}
	if _, ok := c.previewPage(c.previewFor(q.Owner, q.Repo, previewUnknownID, account.Snapshot()), previewFirstPage, pickerPageTTL); ok {
		t.Fatal(page)
	}
	r, err := c.Fetch(t.Context(), q)
	if err != nil || r.Tag != q.Tag || len(r.Assets) != wantCount1 || r.Provider != sourceOfficialAPI || calls != wantCount2 {
		t.Fatal(r, err, calls)
	}
	if _, err = c.Latest(t.Context(), q.Owner, q.Repo, true); !errors.Is(err, auth.ErrRefreshNotSent) || calls != wantCount2 {
		t.Fatal(err, calls)
	}
	if _, err = c.MenuReleases(network.Background(t.Context()), q.Owner, q.Repo, previewFirstPage, ReleasesPageSize); !errors.Is(err, auth.ErrRefreshNotSent) || calls != wantCount2 {
		t.Fatal(err, calls)
	}
}

func TestPickerDoesNotBypassAccountErrors(t *testing.T) {
	for _, cause := range []error{network.ErrBudget, network.ErrNotSent, auth.ErrReconnect, auth.ErrStorage, auth.ErrChanged, &network.StatusError{Status: http.StatusForbidden}} {
		c := Client{Account: &pickerFailureAccount{err: cause}, HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal(sampleUnexpectedAnonymousRequest)
			return nil, cause
		})}
		if _, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize); !errors.Is(err, cause) {
			t.Fatal(cause, err)
		}
		if _, err := c.Fetch(t.Context(), Query{Owner: anchorTag, Repo: testB, Tag: testV1}); !errors.Is(err, cause) {
			t.Fatal(cause, err)
		}
	}
}

type largeListAccount struct {
	mockAccount
	calls int
}

func (a *largeListAccount) Get(ctx context.Context, g uint64, endpoint string) (*http.Response, error) {
	a.calls++
	switch {
	case strings.HasSuffix(endpoint, listTestListPath+listTestLargeQuery):
		return nil, network.ErrSubscriptionPageSize
	case strings.HasSuffix(endpoint, listTestListPath+listTestSmallQuery):
		return apiResult(http.StatusOK, listTestRows), nil
	}
	return a.mockAccount.Get(ctx, g, endpoint)
}
func TestMenuShrinksAuthenticatedPageWithoutSwitchingAccounts(t *testing.T) {
	account := &largeListAccount{}
	c := Client{Account: account}
	page, err := c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if err != nil || page.Size != reducedReleasePageSize || account.calls != listTestParentAndPages {
		t.Fatal(page, err, account.calls)
	}
	var calls int
	c = Client{HTTP: doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return nil, network.ErrBudget
	})}
	_, err = c.MenuReleases(t.Context(), anchorTag, testB, previewFirstPage, ReleasesPageSize)
	if !errors.Is(err, network.ErrBudget) || calls != previewFirstPage {
		t.Fatal(err, calls)
	}
}

func TestAPKNamesAreOnlyListHints(t *testing.T) {
	var c Client
	src := SubscriptionSource{client: &c, owner: anchorTag, repo: testB}
	row := Release{ID: previewTestReleaseID, Tag: testV1, PublishedAt: time.Now(), Assets: []Asset{
		{Name: fileAApk, State: assetUploaded},
		{Name: fileBApk, State: sampleStarter},
		{Name: listTestOtherFile, State: assetUploaded},
	}}
	page := ReleaseListPage{Items: []Release{row}}
	page.summarize()
	if err := src.summary(&row); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Release{row, page.Items[firstIndex]} {
		if r.Assets != nil || len(r.ListedAPKs) != singleItem || r.ListedAPKs[firstIndex] != fileAApk {
			t.Fatal(r)
		}
	}
}

func TestRepositoryHistoryRefreshFallback(t *testing.T) {
	ctx := t.Context()
	c, repo := searchCacheClient(t, time.Minute)
	q := repositoryQuery(repo.Owner, repo.Repo, repo.RepositoryID, emptyString, true)
	key := releasePageKey(q.cachePrefix, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage)
	saved := ReleaseListPage{Size: ReleasesPageSize, Number: previewFirstPage, Items: []Release{repo}}
	read := func(age time.Duration, status int) (ReleaseListPage, error) {
		t.Helper()
		saved.FetchedAt = time.Now().Add(-age)
		saved.Items[listTestFirst].FetchedAt = saved.FetchedAt
		if err := c.Store.Put(ctx, key, saved); err != nil {
			t.Fatal(err)
		}
		c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
			return apiResult(status, emptyString), nil
		})
		return c.RepositoryHistory(ctx, q.Owner, q.Repo, repo.RepositoryID, previewFirstPage, ReleasesPageSize, false)
	}
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		page, err := read(mobilePreviewTTL+time.Hour, status)
		if err != nil || !page.Stale || len(page.Items) != singleItem || !page.FetchedAt.Equal(saved.FetchedAt) || page.Items[listTestFirst].RepositoryID != repo.RepositoryID {
			t.Fatal(status, page, err)
		}
	}
	if page, err := read(mobilePreviewTTL-time.Minute, http.StatusTooManyRequests); err != nil || page.Stale || len(page.Items) != singleItem {
		t.Fatal(page, err)
	}
	if page, err := read(mobilePreviewTTL, http.StatusForbidden); !ReleaseAccessDenied(err) || page.Stale {
		t.Fatal(page, err)
	}
}

func TestRepositoryHistoryInvalidatedDuringRequest(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, mobilePreviewTTL)
	q := repositoryQuery(r.Owner, r.Repo, r.RepositoryID, emptyString, true)
	key := releasePageKey(q.cachePrefix, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage)
	page := ReleaseListPage{Size: ReleasesPageSize, Number: previewFirstPage, Items: []Release{r}, FetchedAt: r.FetchedAt}
	if err := c.Store.Put(ctx, key, page); err != nil {
		t.Fatal(err)
	}
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		if err := c.WithdrawRelease(ctx, r.Owner, r.Repo, r.RepositoryID, r.Tag); err != nil {
			t.Fatal(err)
		}
		return nil, network.ErrBudget
	})
	if got, err := c.RepositoryHistory(ctx, r.Owner, r.Repo, r.RepositoryID, previewFirstPage, ReleasesPageSize, false); !errors.Is(err, network.ErrBudget) || len(got.Items) != previewNoRows {
		t.Fatal(got, err)
	}
}

func TestRepositoryHistoryReducedPageReopens(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Minute)
	var calls int
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.RawQuery {
		case emptyString:
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		case listTestLargeQuery:
			return nil, network.ErrSubscriptionPageSize
		case listTestSmallQuery:
			return apiResult(http.StatusOK, listTestRows), nil
		}
		return nil, ErrSubscriptionPage
	})
	for _, id := range []int64{unsetID, unsetID, r.RepositoryID} {
		if id != unsetID {
			c = &Client{Store: c.Store, HTTP: c.HTTP}
		}
		list, err := c.RepositoryHistory(ctx, r.Owner, r.Repo, id, previewFirstPage, ReleasesPageSize, false)
		if err != nil || list.Stale || list.Size != reducedReleasePageSize || calls != listTestParentAndPages {
			t.Fatal(id, list, err, calls)
		}
	}
}

func TestRepositoryHistorySharesVerifiedScan(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Minute)
	var calls int
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Path == searchTestParent {
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		return apiResult(http.StatusOK, listTestRows), nil
	})
	src, err := c.HistoryPreviewSource(ctx, r.Owner, r.Repo, r.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = src.FreshReleasePage(ctx, ReleasesPageSize, previewFirstPage); err != nil {
		t.Fatal(err)
	}
	list, err := c.RepositoryHistory(ctx, r.Owner, r.Repo, r.RepositoryID, previewFirstPage, ReleasesPageSize, false)
	if err != nil || list.Stale || calls != wantCount2 || len(list.Items) != wantCount2 || list.Items[listTestFirst].RepositoryID != r.RepositoryID {
		t.Fatal(list, err, calls)
	}
}

func TestRepositoryHistoryRefreshKeepsOfflinePage(t *testing.T) {
	const oldHistoryAge = 48 * time.Hour
	ctx := t.Context()
	c, r := searchCacheClient(t, oldHistoryAge)
	q := repositoryQuery(r.Owner, r.Repo, r.RepositoryID, emptyString, true)
	old := ReleaseListPage{Number: previewFirstPage, Size: ReleasesPageSize, FetchedAt: r.FetchedAt, Items: []Release{r}}
	if err := c.Store.Put(ctx, q.menuPageKey(), old); err != nil {
		t.Fatal(err)
	}
	calls := previewNoRows
	offline := true
	c.HTTP = doerFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if offline {
			return nil, context.DeadlineExceeded
		}
		if req.URL.Path == searchTestParent {
			return apiResult(http.StatusOK, jsonGetId1Full), nil
		}
		return apiResult(http.StatusOK, listTestRows), nil
	})
	read := func() ReleaseListPage {
		t.Helper()
		list, err := c.RepositoryHistory(ctx, r.Owner, r.Repo, r.RepositoryID, previewFirstPage, ReleasesPageSize, false)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if list := read(); !list.Stale || !list.FetchedAt.Equal(old.FetchedAt) || len(list.Items) != singleItem {
		t.Fatal(list)
	}
	offline = false
	refreshed := read()
	if refreshed.Stale || len(refreshed.Items) != wantCount2 || !refreshed.FetchedAt.After(old.FetchedAt) {
		t.Fatal(refreshed)
	}
	before := calls
	if list := read(); list.Stale || calls != before {
		t.Fatal(list, calls)
	}
	if err := c.RequestHistoryRefresh(ctx, r.Owner, r.Repo, time.Now()); err != nil {
		t.Fatal(err)
	}
	c = &Client{Store: c.Store, HTTP: c.HTTP}
	offline = true
	if list := read(); !list.Stale || !list.FetchedAt.Equal(refreshed.FetchedAt) || calls != before+singleItem {
		t.Fatal(list, calls)
	}
	offline = false
	if list := read(); list.Stale || !list.FetchedAt.After(refreshed.FetchedAt) {
		t.Fatal(list)
	}
}

// A fresh persisted scan must win over an older in-memory page that was
// invalidated by a check. Falling through to the API spends quota needlessly.
func TestRepositoryHistoryFreshDiskAfterCheck(t *testing.T) {
	ctx := t.Context()
	c, r := searchCacheClient(t, time.Minute)
	q := repositoryQuery(r.Owner, r.Repo, r.RepositoryID, emptyString, true)
	old := r.FetchedAt.Add(-time.Hour)
	bucket := c.previewFor(r.Owner, r.Repo, r.RepositoryID, c.account())
	c.savePreviewPage(bucket, previewFirstPage, previewPage{historyID: r.RepositoryID, at: old, size: ReleasesPageSize, rows: []Release{r}})
	if err := c.RequestHistoryRefresh(ctx, r.Owner, r.Repo, old.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	saved := ReleaseListPage{Items: []Release{r}, Number: previewFirstPage, Size: ReleasesPageSize, FetchedAt: r.FetchedAt}
	if err := c.Store.Put(ctx, q.menuPageKey(), saved); err != nil {
		t.Fatal(err)
	}
	calls := previewNoRows
	c.HTTP = doerFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return apiResult(http.StatusTooManyRequests, emptyString), nil
	})
	list, err := c.RepositoryHistory(ctx, q.Owner, q.Repo, r.RepositoryID, previewFirstPage, ReleasesPageSize, false)
	if err != nil || calls != previewNoRows || list.Stale || !list.FetchedAt.Equal(saved.FetchedAt) {
		t.Fatal(err, calls, list.Stale, list.FetchedAt)
	}
}

func TestReleaseListNotesPreserveUnicodeWithoutFullBody(t *testing.T) {
	const glyph = "更"
	want := strings.Repeat(glyph, listedNotesRunes)
	list := ReleaseListPage{Items: []Release{{Body: want + glyph}}}
	list.summarize()
	list.summarize()
	r := list.Items[firstIndex]
	if r.ListedNotes != want+listedNotesEnd || r.Body != emptyString {
		t.Fatal(r)
	}
}
