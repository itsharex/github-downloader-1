package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	movedWeb     = "https://github.com/next/new/releases/latest"
	movedName    = "next/new"
	movedURL     = "https://api.github.com/repos/" + movedName
	movedLookup  = "https://api.github.com/repositories/42"
	movedLatest  = movedURL + "/releases/latest"
	movedMixed   = movedURL + "/releases?per_page=20&page=1"
	movedBody    = `{"id":42,"full_name":"next/new","private":false,"language":"Go","stargazers_count":8,"default_branch":"main"}`
	movedOther   = `{"id":80,"full_name":"next/new","private":false}`
	movedPrivate = `{"id":42,"full_name":"next/new","private":true}`
	movedConfig  = `{"enabled":true,"directory":"downloads","rules":[{"pattern":"*.apk"}]}`
)

func (*testCatalog) MovedRepository(context.Context, int64) (github.Repository, error) {
	return github.Repository{}, github.ErrSubscriptionIdentity
}

type transferAPI struct {
	onLookup func() error
	checkAccount
	lookup, target   string
	lookups, targets int
	redirect         int
}

func (a *transferAPI) Get(_ context.Context, _ uint64, endpoint string) (*http.Response, error) {
	var data string
	switch endpoint {
	case checkRepoURL, checkMixedURL, checkLatestURL, checkLatestWeb:
		a.repos++
		return nil, errors.Join(network.ErrAccountEndpoint, &network.StatusError{Status: a.redirect})
	case mixedTestEndpoint:
		a.probes++
		data = strings.ReplaceAll(mixedTestOK, testOR, movedName)
	case movedLookup:
		a.lookups++
		if a.onLookup != nil {
			if err := a.onLookup(); err != nil {
				return nil, err
			}
		}
		data = a.lookup
	case movedURL:
		a.targets++
		data = a.target
	case movedLatest:
		a.releases++
		data = checkReleaseBody
	case movedMixed:
		a.releases++
		data = checkMixedBody
	default:
		return nil, errors.New(endpoint)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(data))}, nil
}

func (a *transferAPI) Do(req *http.Request) (*http.Response, error) {
	res, err := a.Get(req.Context(), unsetID, req.URL.String())
	if errors.Is(err, network.ErrAccountEndpoint) {
		return &http.Response{StatusCode: a.redirect, Header: http.Header{checkLocation: {movedWeb}}, Body: http.NoBody}, nil
	}
	return res, err
}

func TestTransferPreservesLibraryEntry(t *testing.T) {
	for _, signed := range []bool{false, true} {
		for _, fresh := range []bool{false, true} {
			ctx := t.Context()
			l, _ := testLib(t)
			api := &transferAPI{lookup: movedBody, target: movedBody, redirect: http.StatusMovedPermanently}
			client := &github.Client{HTTP: api, Store: l.db}
			if signed {
				client.Account = api
			}
			l.client = client
			cat, err := l.SaveCategory(ctx, store.Category{Name: sampleProjects})
			if err != nil {
				t.Fatal(err)
			}
			if err = l.MoveApps(ctx, []store.CategoryMove{{EntryID: sampleID1, To: cat.ID}}); err != nil {
				t.Fatal(err)
			}
			if err = l.db.SetPinned(ctx, sampleID1, true); err != nil {
				t.Fatal(err)
			}
			sub := store.Subscription{EntryID: sampleID1, RepositoryID: sampleID42, Enabled: true, Config: json.RawMessage(movedConfig)}
			if err = l.db.SaveSubscription(ctx, sub); err != nil {
				t.Fatal(err)
			}
			if fresh {
				meta := github.Repository{ID: sampleID42, FullName: testOR, FetchedAt: time.Now(), Stars: new(int64), Language: testGo}
				if err = l.db.Put(ctx, store.RepositoryMetadataKey(sampleID1), meta); err != nil {
					t.Fatal(err)
				}
			}
			before, err := l.db.Library(ctx)
			if err != nil {
				t.Fatal(err)
			}
			policy := schedule
			policy.IncludePrereleases = fresh
			if err = l.Check(ctx, policy, false, unsetID, nil); err != nil {
				t.Fatal(err)
			}
			cards, err := l.Cards(ctx, policy)
			if err != nil || len(cards) != singleItem {
				t.Fatal(cards, err)
			}
			c := cards[firstIndex]
			if c.Repo != movedName || c.Metadata.FullName != movedName || c.ID != sampleID1 || c.RepositoryID != sampleID42 ||
				c.CategoryID != cat.ID || !c.Pinned || !c.Tracking || !c.Subscribed || !c.AddedAt.Equal(before[firstIndex].AddedAt) ||
				len(c.History) != singleItem || c.History[firstIndex] != before[firstIndex].History[firstIndex] ||
				c.Problem != emptyString || c.Latest.Tag != testV100 || api.releases != singleItem || api.lookups != singleItem || api.targets != singleItem {
				t.Fatal(signed, fresh, c, api)
			}
			entries, err := l.db.SubscriptionEntries(ctx, c.ID, true, time.Now(), fresh, nil)
			if err != nil || len(entries) != singleItem || entries[firstIndex].Repo != movedName || entries[firstIndex].RepositoryID != sampleID42 {
				t.Fatal(entries, err)
			}
			saved, err := l.db.Subscription(ctx, c.ID, c.RepositoryID)
			if err != nil || !saved.Enabled || saved.Revision != sampleID1 || string(saved.Config) != movedConfig {
				t.Fatal(saved, err)
			}
		}
	}
}

func TestTransferReusedPathStartsWithIndependentRelease(t *testing.T) {
	for _, bound := range []bool{false, true} {
		ctx := t.Context()
		l, _ := testLib(t)
		original := &checkAccount{}
		client := &github.Client{Account: original, HTTP: original, Store: l.db}
		l.client = client
		if bound {
			if err := l.db.BindReleaseCache(ctx, testOR, sampleID42); err != nil {
				t.Fatal(err)
			}
		}
		if err := l.Check(ctx, schedule, true, sampleID1, nil); err != nil {
			t.Fatal(err)
		}
		move := &transferAPI{lookup: movedBody, target: movedBody, redirect: http.StatusMovedPermanently}
		client.Account, client.HTTP = move, move
		if err := l.Check(ctx, schedule, true, sampleID1, nil); err != nil {
			t.Fatal(err)
		}
		next := &checkAccount{repoBody: checkRecycledRepoBody}
		client.Account, client.HTTP = next, next
		owner, name, _ := strings.Cut(testOR, slash)
		if cached, ok := client.CachedLatest(ctx, owner, name, false); ok {
			t.Error(bound, cached)
		}
		if _, err := client.Fetch(ctx, github.Query{Owner: owner, Repo: name}); err != nil || next.releases != singleItem {
			t.Fatal(bound, err, next)
		}
		id, err := l.AddVerified(ctx, github.Query{Owner: owner, Repo: name}, unsetID, sampleID80)
		if err != nil {
			t.Fatal(err)
		}
		if cached, ok := client.CachedTrackedLatest(ctx, owner, name, sampleID80, false); ok {
			t.Error(bound, cached)
		}
		if err = l.Check(ctx, schedule, true, id, nil); err != nil {
			t.Fatal(err)
		}
		cards, err := l.Cards(ctx, schedule)
		if err != nil || len(cards) != wantCount2 || cards[firstIndex].Repo != movedName ||
			cards[secondIndex].Problem != emptyString || cards[secondIndex].Latest.RepositoryID != sampleID80 || next.releases != wantCount2 {
			t.Error(bound, cards, next, err)
		}
	}
}

func TestTransferFromLightweightCheck(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		ctx := t.Context()
		l, _ := testLib(t)
		original := &checkAccount{}
		client := &github.Client{Account: original, HTTP: original, Store: l.db}
		l.client = client
		policy := schedule
		policy.IncludePrereleases = mixed
		if err := l.Check(ctx, policy, true, sampleID1, nil); err != nil {
			t.Fatal(err)
		}
		api := &transferAPI{lookup: movedBody, target: movedBody, redirect: http.StatusPermanentRedirect}
		client.Account, client.HTTP = api, api
		if err := l.Check(ctx, policy, true, unsetID, nil); err != nil {
			t.Fatal(err)
		}
		cards, err := l.Cards(ctx, policy)
		if err != nil || len(cards) != singleItem || cards[firstIndex].Repo != movedName || cards[firstIndex].Latest.Tag != testV100 ||
			cards[firstIndex].Problem != emptyString || api.lookups != singleItem || api.targets != singleItem ||
			api.releases != singleItem || mixed && api.probes != singleItem || !mixed && api.repos != singleItem {
			t.Fatal(mixed, cards, err, api)
		}
	}
}

func TestTransferLateResultCannotRestoreOldEntry(t *testing.T) {
	ctx := t.Context()
	l, _ := testLib(t)
	entries, err := l.db.Library(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old := entries[firstIndex]
	if err = l.db.MoveRepository(ctx, old, movedName, github.Repository{ID: old.RepositoryID, FullName: movedName}); err != nil {
		t.Fatal(err)
	}
	if err = l.db.MoveRepository(ctx, old, testOR, github.Repository{}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = l.db.RemoveEntry(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	old.Repo = movedName
	if err = l.db.MoveRepository(ctx, old, testOR, github.Repository{}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestTransferRejectsUnverifiedDestination(t *testing.T) {
	for _, tc := range []struct {
		lookup, target string
		status         int
	}{
		{movedPrivate, movedBody, http.StatusMovedPermanently},
		{movedOther, movedBody, http.StatusPermanentRedirect},
		{movedBody, movedPrivate, http.StatusMovedPermanently},
		{movedBody, movedOther, http.StatusMovedPermanently},
		{movedBody, movedBody, http.StatusForbidden},
		{movedBody, movedBody, http.StatusNotFound},
	} {
		l, _ := testLib(t)
		api := &transferAPI{lookup: tc.lookup, target: tc.target, redirect: tc.status}
		l.client = &github.Client{Account: api, Store: l.db}
		if err := l.Check(t.Context(), schedule, true, sampleID1, nil); err != nil {
			t.Fatal(err)
		}
		entries, err := l.db.Library(t.Context())
		if err != nil || len(entries) != singleItem || entries[firstIndex].Repo != testOR || api.releases != emptyCount ||
			(tc.status >= http.StatusBadRequest && api.lookups != emptyCount) {
			t.Fatal(entries, err, api)
		}
	}
}

type changedTagAccount struct{ checkAccount }

func (a *changedTagAccount) Do(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodHead && req.URL.String() == checkLatestWeb {
		a.probes++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{checkLocation: {checkTagURL + testV200}}, Body: http.NoBody}, nil
	}
	return a.checkAccount.Do(req)
}

func TestRecycledBoundPathAfterTagChange(t *testing.T) {
	for _, id := range []int64{unsetID, sampleID1} {
		checkRecycledBoundPath(t, id)
	}
}

func checkRecycledBoundPath(t *testing.T, id int64) {
	ctx := t.Context()
	l, _ := testLib(t)
	a := &changedTagAccount{}
	client := &github.Client{Account: a, HTTP: a, Store: l.db}
	l.client = client
	if err := l.db.BindReleaseCache(ctx, testOR, sampleID42); err != nil {
		t.Fatal(err)
	}
	if err := l.Check(ctx, schedule, true, sampleID1, nil); err != nil {
		t.Fatal(err)
	}
	a.repoBody = checkRecycledRepoBody
	before := a.releases
	if err := l.Check(ctx, schedule, true, id, nil); err != nil {
		t.Fatal(err)
	}
	// The single check detects a recycled repository before the tag probe.
	// Batch checks can still detect it when the tag causes a full review.
	wantProbes := singleItem
	if id != unsetID {
		wantProbes = emptyCount
	}
	cards, err := l.Cards(ctx, schedule)
	if err != nil || len(cards) != singleItem || a.probes != wantProbes || a.releases != before || cards[firstIndex].Problem != keyIdentityChanged || cards[firstIndex].Latest.Tag != emptyString {
		t.Fatal(err, a.probes, a.releases, before, cards)
	}
}

func TestRemovedDuringTransferContinuesBatch(t *testing.T) {
	ctx := t.Context()
	l, _ := testLib(t)
	a := &checkAccount{}
	client := &github.Client{Account: a, HTTP: a, Store: l.db}
	l.client = client
	if err := l.Check(ctx, schedule, true, sampleID1, nil); err != nil {
		t.Fatal(err)
	}
	api := &transferAPI{lookup: movedBody, target: movedBody, redirect: http.StatusPermanentRedirect, onLookup: func() error { return l.db.RemoveEntry(ctx, sampleID1) }}
	client.Account, client.HTTP = api, api
	continued := false
	err := l.CheckWithSubscriptions(ctx, schedule, CheckRequest{Manual: true}, nil, func(context.Context) error { continued = true; return nil })
	cards, loadErr := l.Cards(ctx, schedule)
	if err != nil || loadErr != nil || !continued || api.lookups != singleItem || api.releases != emptyCount || len(cards) != emptyCount {
		t.Fatal(err, loadErr, continued, api, cards)
	}
}
