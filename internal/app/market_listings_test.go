package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	firstMarketPackage        = "github:111583593"
	laterMarketPackage        = "github:1087925615"
	intermediateMarketPackage = "github:76838017"
	officePackage             = "github:1511928763"
	tomoruPackage             = "github:1441036567"
	officeListed              = "2026-12-29T00:32:45Z"
	tomoruListed              = "2026-12-29T00:34:25Z"
	baselineSize              = 525
	legacyListings            = "market/listings"
	listingTail               = "/contents/listings.json"
	laterRevision             = listingBaselineRevision + wantCount3
	listingSyncWindow         = listingSaveReserve + 500*time.Millisecond
)

func TestMarketListingHistory(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	baseline, err := marketListingBaseline()
	mustCatalog(t, err)
	if len(baseline) != baselineSize || time.Unix(baseline[tomoruPackage], emptyCount).UTC().Format(time.RFC3339) != tomoruListed ||
		time.Unix(baseline[officePackage], emptyCount).UTC().Format(time.RFC3339) != officeListed ||
		baseline[firstMarketPackage] >= baseline[laterMarketPackage] || baseline[intermediateMarketPackage] <= baseline[firstMarketPackage] {
		t.Fatal(len(baseline), baseline[officePackage], baseline[tomoruPackage])
	}
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	// Older portable installations assigned the same revision to hundreds of apps.
	mustCatalog(t, a.Store.Put(ctx, legacyListings, map[string]int32{tomoruPackage: listingBaselineRevision, officePackage: listingBaselineRevision}))
	mustCatalog(t, a.Close())
	for _, ids := range [][]string{{tomoruPackage, officePackage}, {officePackage}, {tomoruPackage, officePackage}} {
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		var view CatalogView
		view.Binding.Revision = laterRevision
		for _, id := range ids {
			view.Items = append(view.Items, CatalogItem{Package: catalog.Package{ID: id}})
		}
		a.marketListings(ctx, &view, listingBaselineUpdated)
		mustCatalog(t, a.Close())
		if len(view.Listed) != len(ids) || view.Listed[officePackage] != baseline[officePackage] ||
			len(ids) > singleItem && view.Listed[tomoruPackage] <= view.Listed[officePackage] {
			t.Fatal(view.Listed)
		}
	}
}

type listingHTTP struct {
	*catalogHTTP
	dates    []byte
	requests int
}

func (r *listingHTTP) Do(req *http.Request) (*http.Response, error) {
	if !strings.HasSuffix(req.URL.Path, listingTail) {
		return r.catalogHTTP.Do(req)
	}
	if req.URL.RawQuery != marketRefQuery+strings.Repeat(r.sha, shaLength) || req.Header.Get(marketAccept) != github.CatalogMedia {
		return nil, github.ErrCatalog
	}
	r.requests++
	status := http.StatusOK
	if r.dates == nil {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(r.dates))}, nil
}

func listingFixture(t *testing.T) (*listingHTTP, string, int64) {
	t.Helper()
	_, source := seedFixture(t)
	var c catalog.Catalog
	var art catalog.IconPack
	mustCatalog(t, json.Unmarshal(source.data, &c))
	mustCatalog(t, json.Unmarshal(source.icons, &art))
	c.Revision = laterRevision
	var err error
	source.data, err = json.Marshal(c)
	mustCatalog(t, err)
	art.Snapshot = catalog.Digest(source.data)
	source.icons, err = json.Marshal(art)
	mustCatalog(t, err)
	id := c.Packages[firstIndex].ID
	stamp, err := time.Parse(time.RFC3339, c.Updated)
	mustCatalog(t, err)
	history, err := json.Marshal(catalog.ListingIndex{ID: c.ID, Revision: c.Revision, Snapshot: art.Snapshot,
		Entries: []catalog.Listing{{ID: id, ListedAt: c.Updated}}})
	mustCatalog(t, err)
	return &listingHTTP{catalogHTTP: source, dates: history}, id, stamp.Unix()
}

func TestMarketListingSyncAndRetry(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r, id, stamp := listingFixture(t)
	a.catalog.reader = r
	data := r.dates
	r.dates = nil
	view, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if view.Listed[id] != emptyCount || r.requests != singleItem {
		t.Fatal(view.Listed, r.requests)
	}
	// A missing sidecar is retried even when the pinned commit hasn't changed.
	r.dates = data
	view, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if view.Listed[id] != stamp || r.requests != wantCount2 {
		t.Fatal(view.Listed, r.requests)
	}
	r.sha = nextHashChar
	view, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if view.Listed[id] != stamp || r.requests != wantCount2 {
		t.Fatal(view.Listed, r.requests)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if view.Listed[id] != stamp {
		t.Fatal(view.Listed)
	}
}

func TestMarketListingAfterSnapshot(t *testing.T) {
	ctx := t.Context()
	r, id, stamp := listingFixture(t)
	valid := r.dates
	updated := time.Unix(stamp, emptyCount).UTC()
	future := updated.Add(time.Second)
	r.dates = bytes.ReplaceAll(valid, []byte(updated.Format(time.RFC3339)), []byte(future.Format(time.RFC3339)))
	if _, err := PrepareMarketSeed(ctx, github.CatalogReader{HTTP: r}); !errors.Is(err, catalog.ErrInvalid) {
		t.Error(err)
	}
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	view, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(view.Items) != singleItem || view.Listed[id] != emptyCount {
		t.Error(view.Listed)
	}
	// An older client could already have persisted the invalid date.
	mustCatalog(t, a.Store.Put(ctx, marketListingDatesKey, map[string]int64{id: future.Unix()}))
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if view.Listed[id] != emptyCount {
		t.Error(view.Listed)
	}
	r.dates = valid
	view, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if view.Listed[id] != stamp {
		t.Fatal(view.Listed)
	}
}

func TestMarketListingTimeoutPreservesCatalog(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r, id, stamp := listingFixture(t)
	var stalled bool
	a.catalog.reader = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, listingTail) {
			return r.Do(req)
		}
		stalled = true
		<-req.Context().Done()
		return nil, req.Context().Err()
	})
	// Simulate a first sync with little time left after the main download.
	work, cancel := context.WithTimeout(ctx, listingSyncWindow)
	defer cancel()
	run := &catalogRun{cancel: cancel, done: make(chan struct{})}
	a.catalog.runs = map[int64]*catalogRun{unsetID: run}
	a.syncCatalog(work, store.CatalogSource{Name: github.ProjectCatalog, Enabled: true}, run, true)
	mustCatalog(t, run.err)
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if !stalled || len(view.Items) != singleItem || view.Listed[id] != emptyCount {
		t.Fatal(stalled, view.Listed)
	}
	a.catalog.reader = r
	view, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if view.Listed[id] != stamp {
		t.Fatal(view.Listed)
	}
}

func TestMarketListingSkipsRequestDuringSaveReserve(t *testing.T) {
	a, err := Open(t.Context(), t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r, _, _ := listingFixture(t)
	a.catalog.reader = r
	ctx, cancel := context.WithTimeout(t.Context(), listingSaveReserve)
	defer cancel()
	p, err := a.readSource(ctx, github.ProjectCatalog, store.CatalogSource{Enabled: true}, a.marketReader())
	mustCatalog(t, err)
	if len(p.items) != singleItem || r.requests != emptyCount || p.listings != nil {
		t.Fatal(len(p.items), r.requests, p.listings)
	}
}

func TestMarketListingOfflineSeed(t *testing.T) {
	r, id, stamp := listingFixture(t)
	ctx := t.Context()
	data, err := PrepareMarketSeed(ctx, github.CatalogReader{HTTP: r})
	mustCatalog(t, err)
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
	offline := new(offlineMarket)
	a.catalog.reader = offline
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if view.Listed[id] != stamp || offline.calls.Load() != emptyCount || view.Binding.UUID != store.MarketCatalog {
		t.Fatal(view.Listed, offline.calls.Load())
	}
}
