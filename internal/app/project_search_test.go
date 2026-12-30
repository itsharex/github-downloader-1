package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testSearchName             = "clashverge"
	testSearchSplit            = "clash verge"
	testSearchCamel            = "ClashVerge"
	testSearchCamelSplit       = "Clash Verge"
	testSearchHyphen           = "clash-verge"
	testSearchUnder            = "clash_verge"
	testSearchSpace            = "  clash    verge "
	testSearchZip              = "7-zip"
	testSearchPlayer           = "mpv.net"
	testSearchCpp              = "C++"
	testSearchSharp            = "C#"
	testSearchCN               = "截"
	testSearchShort            = "gh"
	testSearchPath             = "cli/cli"
	testSearchBase             = "https://github.com/cli/cli/"
	testSearchIssue            = testSearchBase + "issues/23?filter=closed"
	testSearchTag              = testSearchBase + "releases/tag/some/tag"
	testSearchAsset            = testSearchBase + "releases/download/v2/file.zip"
	testSearchUnknown          = "a/b/unknown"
	testSearchBare             = "github.com/a/b"
	testSearchSigned           = testSearchAsset + "?signature=sample"
	testSearchMail             = "x@example.org"
	testSearchToken            = "ghp_example"
	testSearchFilter           = "foo is:private"
	testSearchBroken           = "foo/"
	testSearchExclude          = "foo -bar"
	testSearchBool             = "a OR b"
	testSearchLine             = "one\ntwo"
	testSearchDir              = "C:\\folder"
	testSearchDots             = "..."
	testSearchOwner            = "team"
	testSearchRepo             = "clash-verge-rev"
	testSearchAmbiguous        = "clashv-erge"
	testSearchProjectID        = 101
	testSearchAltID            = 202
	testSearchCount            = 2
	testSearchWeak             = "team/weak-%d"
	testSearchResult           = `{"total_count":1,"incomplete_results":false,"items":[{"private":false,"id":101,"owner":{"login":"team"},"name":"tool","full_name":"team/tool"}]}`
	testSearchPartial          = `{"total_count":1,"incomplete_results":true,"items":[]}`
	testSearchMarketplace      = "exampleapp"
	testSearchMarketplaceSplit = "example app"
	testSearchWord             = "tool"
	testSearchWait             = 3 * time.Second
	testSearchMaxItems         = 20000
	testSearchLibraryItems     = 10000
	testSearchMarketRepo       = "market-app-%d"
	testSearchBuild            = "Build"
	testSearchMatch            = "Match"
)

func TestProjectSearchClassification(t *testing.T) {
	for _, text := range []string{testSearchPath, testSearchIssue, testSearchTag, testSearchAsset} {
		q, err := github.Parse(text)
		if got := ClassifySearch(text); err != nil || got.Kind != SearchExact || got.Query != q {
			t.Fatal(text, got, err)
		}
	}
	for _, text := range []string{testSearchUnknown, testSearchBare, testSearchSigned, testSearchMail, testSearchToken, testSearchFilter, testSearchBroken, testSearchExclude, testSearchBool, testSearchLine, testSearchDir, testSearchDots} {
		if got := ClassifySearch(text); got.Kind != SearchInvalid || got.Term != emptyString {
			t.Fatal(text, got)
		}
	}
	if got := ClassifySearch(strings.Repeat(testSearchCN, network.SearchTermLimit+indexStep)); got.Issue != SearchTooLong {
		t.Fatal(got)
	}
	for text, want := range map[string]string{testSearchSpace: testSearchSplit, testSearchCamel: testSearchCamelSplit, testSearchUnder: testSearchSplit, testSearchHyphen: testSearchSplit, testSearchZip: testSearchZip, testSearchPlayer: testSearchPlayer, testSearchCpp: testSearchCpp, testSearchSharp: testSearchSharp, testSearchCN: testSearchCN, testSearchShort: testSearchShort} {
		if got := ClassifySearch(text); got.Kind != SearchKeyword || got.Term != want {
			t.Fatal(text, got)
		}
	}
}

func TestProjectSearchLocalSources(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	reader := marketReader(t)
	a.catalog.reader = reader
	term := ClassifySearch(testSearchMarketplace)
	local, err := a.LocalProjects(ctx, nil)
	if err != nil || len(local.rows) != emptyCount || reader.calls.Load() != emptyCount {
		t.Fatal(local, err)
	}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	before := reader.calls.Load()
	p := view.Items[firstIndex].Package.Repository
	cards := []library.Card{{Entry: store.Entry{ID: singleItem, RepositoryID: p.NumericID(), Repo: p.Owner + slash + p.Name}}}
	local, err = a.LocalProjects(ctx, cards)
	mustCatalog(t, err)
	got := local.Match(term, nil, false)
	if len(got.Items) != singleItem || got.Suggestion != testSearchMarketplaceSplit || !got.Items[firstIndex].Owned || !got.Items[firstIndex].Market || !slices.Equal(got.Items[firstIndex].Platforms, []catalog.Platform{catalog.Windows}) {
		t.Fatal(got)
	}
	prefs := a.Preferences()
	prefs.Recommendations = false
	mustCatalog(t, a.Save(ctx, prefs))
	local, err = a.LocalProjects(ctx, cards)
	mustCatalog(t, err)
	got = local.Match(term, nil, false)
	if len(got.Items) != singleItem || !got.Items[firstIndex].Owned || got.Items[firstIndex].Market || len(got.Items[firstIndex].Platforms) != emptyCount || reader.calls.Load() != before {
		t.Fatal(got, reader.calls.Load(), before)
	}
}

func TestProjectSearchMerge(t *testing.T) {
	a := &App{}
	cards := []library.Card{{Entry: store.Entry{RepositoryID: testSearchProjectID, Repo: testSearchOwner + slash + testSearchRepo}}}
	for i := range SearchDisplaySize + singleItem {
		cards = append(cards, library.Card{Entry: store.Entry{Repo: fmt.Sprintf(testSearchWeak, i), RepositoryID: int64(i + indexStep)}, Metadata: github.Repository{ID: int64(i + indexStep), Description: testSearchName}})
	}
	local, err := a.LocalProjects(t.Context(), cards)
	mustCatalog(t, err)
	term := ClassifySearch(testSearchName)
	pages := []github.SearchPage{{Items: []github.SearchResult{{ID: testSearchAltID, Owner: testSearchOwner, Repo: testSearchName}, {ID: testSearchProjectID, Owner: testSearchOwner, Repo: testSearchRepo}}}}
	pages = append(pages, pages[firstIndex])
	got := local.Match(term, pages, false)
	if got.Suggestion != testSearchSplit || !got.MoreLocal || len(got.Items) != SearchDisplaySize+testSearchCount || got.Items[firstIndex].ID != testSearchAltID || got.Items[firstIndex].Owned || !got.Items[indexStep].Owned {
		t.Fatal(got)
	}
	local.add(Project{SearchResult: github.SearchResult{Repo: testSearchAmbiguous}}, nil)
	got = local.Match(term, pages, true)
	if got.MoreLocal || got.Suggestion != emptyString || len(got.Items) != len(cards)+testSearchCount {
		t.Fatal(got)
	}
}

type testSearchServer struct {
	generation atomic.Uint64
	calls      atomic.Int32
	started    chan struct{}
	release    chan struct{}
}

func (s *testSearchServer) Snapshot() auth.Snapshot {
	return auth.Snapshot{Generation: s.generation.Load()}
}
func (s *testSearchServer) Bind(ctx context.Context, _ uint64) (context.Context, context.CancelFunc) {
	return context.WithCancel(ctx)
}
func (s *testSearchServer) Get(context.Context, uint64, string) (*http.Response, error) {
	return nil, auth.ErrChanged
}
func (s *testSearchServer) Do(req *http.Request) (*http.Response, error) {
	calls := s.calls.Add(singleItem)
	if calls == singleItem && s.started != nil {
		close(s.started)
		select {
		case <-s.release:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	body := testSearchResult
	if strings.Contains(req.URL.RawQuery, testSearchName) {
		body = testSearchPartial
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

const (
	batchSearchURL    = "https://api.github.com/search/repositories?page=1&per_page=100&q=tool+in%3Aname%2Cdescription+is%3Apublic"
	batchGraphURL     = "https://api.github.com/graphql"
	batchSearchRow    = `{"id":%[1]d,"name":"tool%[1]d","owner":{"login":"team"},"full_name":"team/tool%[1]d","private":false}`
	batchSearchBody   = `{"total_count":101,"incomplete_results":false,"items":[%s]}`
	batchGraphRow     = `"r%[1]d":{"databaseId":%[2]d,"nameWithOwner":"team/tool%[2]d","visibility":"PUBLIC","releases":{"nodes":[],"pageInfo":{"hasNextPage":false}}}`
	batchGraphBody    = `{"data":{%s}}`
	batchGraphPartial = `{"errors":[{"type":"NOT_FOUND","path":["r0"]}],"data":{%s}}`
	batchGraphMissing = `"r0":null`
	batchSeparator    = ","
)

type batchSearchAccount struct {
	testSearchServer
	searches, graphs int
	missingFirst     bool
}

func (a *batchSearchAccount) Snapshot() auth.Snapshot {
	return auth.Snapshot{Active: true, ID: sampleID1, Generation: singleItem}
}

func (a *batchSearchAccount) Get(ctx context.Context, generation uint64, endpoint string) (*http.Response, error) {
	var rows []string
	var format string
	switch endpoint {
	case batchSearchURL:
		a.searches++
		format = batchSearchBody
		for i := range network.SearchFetchSize {
			rows = append(rows, fmt.Sprintf(batchSearchRow, i+indexStep))
		}
	case batchGraphURL:
		format = batchGraphBody
		for i := range network.ReleaseFilterBatchSize {
			rows = append(rows, fmt.Sprintf(batchGraphRow, i, a.graphs*network.ReleaseFilterBatchSize+i+indexStep))
		}
		if a.missingFirst && a.graphs == emptyCount {
			format = batchGraphPartial
			rows[firstIndex] = batchGraphMissing
		}
		a.graphs++
	default:
		return nil, network.ErrAccountEndpoint
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fmt.Sprintf(format, strings.Join(rows, batchSeparator))))}, nil
}

func TestProjectSearchAuthenticatedBatches(t *testing.T) {
	account := &batchSearchAccount{}
	a := &App{GitHub: &github.Client{Account: account}}
	page, err := a.SearchProjects(t.Context(), testSearchWord)
	if err != nil || !page.More || len(page.Items) != network.SearchFetchSize || account.searches != singleItem || account.graphs != emptyCount {
		t.Fatal(err, len(page.Items), account.searches, account.graphs)
	}
	facts, err := a.ProjectReleases(t.Context(), account.Snapshot(), page.Items, true)
	if err != nil || len(facts) != network.SearchFetchSize || account.graphs != wantCount5 || account.searches != singleItem {
		t.Fatal(err, len(facts), account.searches, account.graphs)
	}
	for _, item := range page.Items {
		if facts[item.ID] != github.NoReleases {
			t.Fatal(item.ID, facts[item.ID])
		}
	}
}

func TestProjectSearchPartialGraphStopsPreloadedBatches(t *testing.T) {
	for _, assets := range []bool{false, true} {
		account := &batchSearchAccount{missingFirst: true}
		a := &App{GitHub: &github.Client{Account: account}}
		page, err := a.SearchProjects(t.Context(), testSearchWord)
		mustCatalog(t, err)
		facts, err := a.ProjectReleases(t.Context(), account.Snapshot(), page.Items, assets)
		if !errors.Is(err, github.ErrReleaseFilterIncomplete) || account.graphs != singleItem ||
			len(facts) != network.ReleaseFilterBatchSize-singleItem || facts[sampleID1] != github.PresenceUnknown ||
			facts[sampleID2] != github.NoReleases {
			t.Fatal(assets, err, account.graphs, facts)
		}
	}
}

func TestProjectSearchCache(t *testing.T) {
	s := &testSearchServer{}
	a := &App{GitHub: &github.Client{HTTP: s, Account: s}}
	read := func(term string) github.SearchPage {
		got, err := a.SearchProjects(t.Context(), term)
		mustCatalog(t, err)
		return got
	}
	got := read(testSearchWord)
	fetchedAt := got.FetchedAt
	got.Items[firstIndex].Repo = emptyString
	read(testSearchPlayer)
	got = read(testSearchWord)
	if fetchedAt.IsZero() || !got.FetchedAt.Equal(fetchedAt) || got.Items[firstIndex].Repo != testSearchWord || s.calls.Load() != testSearchCount {
		t.Fatal(got, s.calls.Load())
	}
	s.generation.Add(singleItem)
	before := s.calls.Load()
	read(testSearchWord)
	if s.calls.Load() != before+singleItem {
		t.Fatal(s.calls.Load())
	}
	a.InvalidateProjectSearch(testSearchProjectID)
	if len(a.search.pages) != emptyCount {
		t.Fatal(a.search.pages)
	}
	before = s.calls.Load()
	read(testSearchName)
	read(testSearchName)
	if s.calls.Load() != before+testSearchCount || len(a.search.pages) != emptyCount {
		t.Fatal(s.calls.Load())
	}
}

func TestProjectSearchCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), testSearchWait)
	defer cancel()
	s := &testSearchServer{started: make(chan struct{}), release: make(chan struct{})}
	a := &App{GitHub: &github.Client{HTTP: s}}
	first, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, singleItem)
	go func() { _, err := a.SearchProjects(first, testSearchWord); done <- err }()
	select {
	case <-s.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stop()
	_, err := a.SearchProjects(ctx, testSearchWord)
	if firstErr := <-done; !errors.Is(firstErr, context.Canceled) || err != nil || s.calls.Load() != testSearchCount {
		t.Fatal(firstErr, err, s.calls.Load())
	}
}

func TestProjectSearchSingleFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &testSearchServer{started: make(chan struct{}), release: make(chan struct{})}
		a := &App{GitHub: &github.Client{HTTP: s}}
		first, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, testSearchCount)
		run := func(ctx context.Context) {
			_, err := a.SearchProjects(ctx, testSearchWord)
			done <- err
		}
		go run(first)
		<-s.started
		go run(t.Context())
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		close(s.release)
		mustCatalog(t, <-done)
		if s.calls.Load() != singleItem {
			t.Fatal(s.calls.Load())
		}
		time.Sleep(searchResultLifetime)
		run(t.Context())
		mustCatalog(t, <-done)
		if s.calls.Load() != testSearchCount {
			t.Fatal(s.calls.Load())
		}
		a.ClearProjectSearch()
		if len(a.search.pages) != emptyCount || len(a.search.pending) != emptyCount {
			t.Fatal(a.search.pages)
		}
	})
}

func BenchmarkProjectSearchLocal(b *testing.B) {
	cards := make([]library.Card, testSearchLibraryItems)
	for i := range cards {
		cards[i].Entry = store.Entry{Repo: fmt.Sprintf(testSearchWeak, i), RepositoryID: int64(i + indexStep)}
	}
	market := make([]Project, testSearchMaxItems-testSearchLibraryItems)
	for i := range market {
		market[i] = Project{SearchResult: github.SearchResult{
			ID: int64(len(cards) + i + indexStep), Owner: testSearchOwner, Repo: fmt.Sprintf(testSearchMarketRepo, i),
		}, Name: testSearchMarketplaceSplit, Market: true}
	}
	a := &App{}
	build := func() LocalProjects {
		local, err := a.LocalProjects(b.Context(), cards)
		if err != nil {
			b.Fatal(err)
		}
		local.rows = slices.Grow(local.rows, len(market))
		for _, item := range market {
			local.add(item, nil)
		}
		return local
	}
	b.Run(testSearchBuild, func(b *testing.B) {
		for b.Loop() {
			build()
		}
	})
	local := build()
	b.Run(testSearchMatch, func(b *testing.B) {
		term := ClassifySearch(testSearchMarketplace)
		for b.Loop() {
			local.Match(term, nil, false)
		}
	})
}

func TestMobileSearchPagesAreIsolated(t *testing.T) {
	s := &testSearchServer{}
	a := &App{GitHub: &github.Client{HTTP: s}}
	for _, n := range []int{singleItem, testSearchCount, testSearchCount, singleItem} {
		got, err := a.SearchProjectPage(t.Context(), testSearchWord, n)
		mustCatalog(t, err)
		if len(got.Items) != singleItem {
			t.Fatal(n, got)
		}
	}
	if s.calls.Load() != testSearchCount {
		t.Fatal(s.calls.Load())
	}
}

func TestMobileSearchExpiryAndFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const lifetime = 12 * time.Hour
		ctx := t.Context()
		api := &testSearchServer{}
		a := &App{mobile: true, GitHub: &github.Client{HTTP: api, Account: api}}
		read := func() github.SearchPage {
			t.Helper()
			page, err := a.SearchProjects(ctx, testSearchWord)
			mustCatalog(t, err)
			if len(page.Items) != singleItem || page.Items[firstIndex].ID != testSearchProjectID {
				t.Fatal(page)
			}
			return page
		}
		saved := time.Now()
		read()
		time.Sleep(lifetime - time.Minute)
		if page := read(); !page.StaleAt.IsZero() || api.calls.Load() != singleItem {
			t.Fatal(page, api.calls.Load())
		}
		time.Sleep(time.Minute)
		var attempts int
		var problem error
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			attempts++
			return nil, problem
		})
		for _, failure := range []error{context.DeadlineExceeded, network.ErrBudget, io.ErrUnexpectedEOF} {
			problem = failure
			before := attempts
			page := read()
			if !page.StaleAt.Equal(saved) || attempts != before+singleItem {
				t.Fatal(page, attempts)
			}
			page.Items[firstIndex].ID = unsetID
		}
		if _, err := a.SearchProjectPage(ctx, testSearchWord, testSearchCount); !errors.Is(err, problem) {
			t.Fatal(err)
		}
		api.generation.Add(singleItem)
		if _, err := a.SearchProjects(ctx, testSearchWord); !errors.Is(err, problem) {
			t.Fatal(err)
		}
	})
}

func TestMobileSearchReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		api := &testSearchServer{}
		a := &App{mobile: true, GitHub: &github.Client{HTTP: api}}
		_, err := a.SearchProjects(ctx, testSearchWord)
		mustCatalog(t, err)
		time.Sleep(mobileSearchLifetime)
		for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusOK} {
			a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(testSearchPartial))}, nil
			})
			page, err := a.SearchProjects(ctx, testSearchWord)
			if status == http.StatusForbidden {
				if !github.ReleaseAccessDenied(err) || len(page.Items) != emptyCount {
					t.Fatal(page, err)
				}
			} else if err != nil || page.StaleAt.IsZero() || len(page.Items) != singleItem {
				t.Fatal(status, page, err)
			}
		}
		a.GitHub.HTTP = api
		for range testSearchCount {
			page, err := a.SearchProjects(ctx, testSearchWord)
			if err != nil || !page.StaleAt.IsZero() || api.calls.Load() != testSearchCount {
				t.Fatal(page, err, api.calls.Load())
			}
		}
		time.Sleep(mobileSearchLifetime)
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			a.InvalidateProjectSearch(testSearchProjectID)
			return nil, context.DeadlineExceeded
		})
		if page, err := a.SearchProjects(ctx, testSearchWord); !errors.Is(err, context.DeadlineExceeded) || len(page.Items) != emptyCount {
			t.Fatal(page, err)
		}
	})
}

func TestMobileSearchRestart(t *testing.T) {
	const (
		emptyResponse = `{"total_count":0,"incomplete_results":false,"items":[]}`
		searchTTL     = 12 * time.Hour
	)
	ctx, dir := t.Context(), t.TempDir()
	calls := emptyCount
	var failure error
	body := testSearchResult
	open := func() *App {
		t.Helper()
		a, err := OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			calls++
			if failure != nil {
				return nil, failure
			}
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		return a
	}
	a := open()
	read := func(n int) github.SearchPage {
		t.Helper()
		page, err := a.SearchProjectPage(ctx, testSearchPlayer, n)
		mustCatalog(t, err)
		return page
	}
	read(firstSearchPage)
	body = emptyResponse
	read(testSearchCount)
	before := calls
	// Change only the stored timestamps, never the application's clock.
	backdate := func(n int, age time.Duration) time.Time {
		t.Helper()
		key := searchPageKey{a.projectAccount(), testSearchPlayer, n}
		digest := key.digest()
		var saved storedSearchPage
		mustCatalog(t, a.Store.Get(ctx, store.SearchPagePrefix+digest, &saved))
		saved.Saved = time.Now().UTC().Add(-age)
		mustCatalog(t, a.Store.SaveSearchPage(ctx, digest, saved, searchCacheLimit))
		return saved.Saved
	}
	fetchedAt := backdate(firstSearchPage, searchTTL-time.Minute)
	backdate(testSearchCount, searchTTL-time.Minute)
	mustCatalog(t, a.Close())
	failure = context.DeadlineExceeded
	a = open()
	if page := read(firstSearchPage); !page.FetchedAt.Equal(fetchedAt) || !page.StaleAt.IsZero() || len(page.Items) != singleItem || page.Items[firstIndex].ID != testSearchProjectID {
		t.Fatal(page)
	}
	if page := read(testSearchCount); !page.StaleAt.IsZero() || len(page.Items) != emptyCount || calls != before {
		t.Fatal(page, calls)
	}
	at := backdate(firstSearchPage, searchTTL+time.Minute)
	mustCatalog(t, a.Close())
	for _, err := range []error{network.ErrBudget, context.DeadlineExceeded} {
		failure = err
		a = open()
		before = calls
		if page := read(firstSearchPage); !page.FetchedAt.Equal(at) || !page.StaleAt.Equal(at) || len(page.Items) != singleItem || calls != before+singleItem {
			t.Fatal(page, calls)
		}
		mustCatalog(t, a.Close())
	}
	a = open()
	failure = nil
	body = strings.ReplaceAll(testSearchResult, testSearchWord, testSearchRepo)
	if page := read(firstSearchPage); !page.StaleAt.IsZero() || page.Items[firstIndex].Repo != testSearchRepo {
		t.Fatal(page)
	}
	mustCatalog(t, a.Close())
	a = open()
	defer a.Close()
	failure = context.DeadlineExceeded
	before = calls
	if page := read(firstSearchPage); calls != before || page.Items[firstIndex].Repo != testSearchRepo {
		t.Fatal(page, calls)
	}
	a.InvalidateProjectSearch(testSearchProjectID)
	if _, err := a.SearchProjects(ctx, testSearchPlayer); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	before = calls
	if page := read(testSearchCount); calls != before || len(page.Items) != emptyCount {
		t.Fatal(page, calls)
	}
	a.ClearProjectSearch()
	if _, err := a.SearchProjectPage(ctx, testSearchPlayer, testSearchCount); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestMobileSearchDiskIsolation(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	api := &testSearchServer{}
	a.GitHub.HTTP, a.GitHub.Account = api, api
	_, err = a.SearchProjects(ctx, testSearchWord)
	mustCatalog(t, err)
	api.generation.Add(singleItem)
	_, err = a.SearchProjects(ctx, testSearchWord)
	mustCatalog(t, err)
	if api.calls.Load() != testSearchCount {
		t.Fatal(api.calls.Load())
	}
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.GitHub.HTTP = api
	for i := firstIndex; i < searchCacheLimit; i++ {
		_, err = a.SearchProjects(ctx, fmt.Sprintf(testSearchMarketRepo, i))
		mustCatalog(t, err)
	}
	var saved storedSearchPage
	old := searchPageKey{a.projectAccount(), testSearchWord, firstSearchPage}
	if err = a.Store.Get(ctx, store.SearchPagePrefix+old.digest(), &saved); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestMobileSearchInvalidPage(t *testing.T) {
	ctx := t.Context()
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	key := searchPageKey{a.projectAccount(), testSearchWord, firstSearchPage}
	result := github.SearchPage{Total: singleItem, Items: []github.SearchResult{{ID: testSearchProjectID, Owner: testSearchOwner, Repo: testSearchBroken}}}
	mustCatalog(t, a.Store.SaveSearchPage(ctx, key.digest(), storedSearchPage{SearchPage: result, Saved: time.Now().UTC()}, searchCacheLimit))
	api := &testSearchServer{}
	a.GitHub.HTTP = api
	page, err := a.SearchProjects(ctx, testSearchWord)
	mustCatalog(t, err)
	if api.calls.Load() != singleItem || len(page.Items) != singleItem || page.Items[firstIndex].Repo != testSearchWord {
		t.Fatal(page, api.calls.Load())
	}
}

func TestMobileSearchManualRefresh(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer func() { a.Close() }()
	calls := emptyCount
	body := testSearchResult
	var failure error
	api := fakeAPI(func(*http.Request) (*http.Response, error) {
		calls++
		if failure != nil {
			return nil, failure
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	a.GitHub.HTTP = api
	read := func(term string, n int, repo string) {
		t.Helper()
		page, err := a.SearchProjectPage(ctx, term, n)
		mustCatalog(t, err)
		if len(page.Items) != singleItem || page.Items[firstIndex].Repo != repo || !page.StaleAt.IsZero() {
			t.Fatal(page)
		}
	}
	read(testSearchWord, firstSearchPage, testSearchWord)
	read(testSearchWord, testSearchCount, testSearchWord)
	read(testSearchPlayer, testSearchCount, testSearchWord)
	key := searchPageKey{a.projectAccount(), testSearchWord, firstSearchPage}
	savedAt := func() time.Time {
		t.Helper()
		var saved storedSearchPage
		mustCatalog(t, a.Store.Get(ctx, store.SearchPagePrefix+key.digest(), &saved))
		return saved.Saved
	}
	before := savedAt()
	body = testSearchPartial
	for _, problem := range []error{context.DeadlineExceeded, nil} {
		failure = problem
		want := calls + singleItem
		_, err = a.RefreshProjectSearch(ctx, testSearchWord)
		if err == nil || !savedAt().Equal(before) {
			t.Fatal(err, savedAt(), before)
		}
		read(testSearchWord, firstSearchPage, testSearchWord)
		read(testSearchWord, testSearchCount, testSearchWord)
		if calls != want {
			t.Fatal(calls, want)
		}
	}
	body = strings.ReplaceAll(testSearchResult, testSearchWord, testSearchRepo)
	want := calls + singleItem
	page, err := a.RefreshProjectSearch(ctx, testSearchWord)
	mustCatalog(t, err)
	if len(page.Items) != singleItem || page.Items[firstIndex].Repo != testSearchRepo || calls != want {
		t.Fatal(page, calls, want)
	}
	failure = context.DeadlineExceeded
	check := func() {
		t.Helper()
		read(testSearchWord, firstSearchPage, testSearchRepo)
		read(testSearchPlayer, testSearchCount, testSearchWord)
		if calls != want {
			t.Fatal(calls, want)
		}
		if _, err := a.SearchProjectPage(ctx, testSearchWord, testSearchCount); !errors.Is(err, failure) {
			t.Fatal(err)
		}
		want++
	}
	check()
	a.Close()
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	a.GitHub.HTTP = api
	check()
}

func TestMobileSearchSharedRefreshFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		a := &App{mobile: true, GitHub: &github.Client{HTTP: &testSearchServer{}}}
		_, err := a.SearchProjects(ctx, testSearchWord)
		mustCatalog(t, err)
		time.Sleep(mobileSearchLifetime)
		release := make(chan struct{})
		var calls atomic.Int32
		a.GitHub.HTTP = fakeAPI(func(*http.Request) (*http.Response, error) {
			calls.Add(singleItem)
			<-release
			return nil, context.DeadlineExceeded
		})
		var ordinary github.SearchPage
		var readErr, refreshErr error
		go func() { ordinary, readErr = a.SearchProjects(ctx, testSearchWord) }()
		synctest.Wait()
		go func() { _, refreshErr = a.RefreshProjectSearch(ctx, testSearchWord) }()
		synctest.Wait()
		close(release)
		synctest.Wait()
		mustCatalog(t, readErr)
		if calls.Load() != singleItem || ordinary.StaleAt.IsZero() || !errors.Is(refreshErr, context.DeadlineExceeded) {
			t.Fatal(calls.Load(), ordinary, refreshErr)
		}
	})
}
