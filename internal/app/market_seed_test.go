package app

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	seedTestDir      = "REGISTRY_SNAPSHOT_DIR"
	seedTestCounts   = "revision=%d packages=%d icons=%d apps=%d requests=%d"
	seedOfflineError = "unexpected network request during offline startup"
)

type offlineMarket struct{ calls atomic.Int32 }

func (r *offlineMarket) Do(*http.Request) (*http.Response, error) {
	r.calls.Add(singleItem)
	return nil, errors.New(seedOfflineError)
}

func seedFixture(t testing.TB) (fstest.MapFS, *catalogHTTP) {
	t.Helper()
	r := marketReader(t)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	p, d := c.Packages[firstIndex], c.Display[firstIndex]
	icon := catalog.ProjectIcon{Repository: p.Repository, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}
	info := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Checked: d.Observed, Release: d.Release}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{icon}, Apps: []catalog.MarketApp{info}}
	var err error
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	data, err := PrepareMarketSeed(t.Context(), github.CatalogReader{HTTP: r})
	mustCatalog(t, err)
	r.calls.Store(emptyCount)
	return fstest.MapFS{MarketSeedFile: {Data: data}}, r
}

// The release job supplies the exact archive that both platform jobs consume.
func TestReleaseMarketOffline(t *testing.T) {
	dir := os.Getenv(seedTestDir)
	if dir == emptyString {
		t.Skip(seedTestDir)
	}
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	a.SetMarketSeed(os.DirFS(dir))
	mustCatalog(t, a.refreshMarket(ctx))
	decoded := a.catalog.artwork
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if decoded == nil || a.catalog.artwork != decoded || len(view.Icons) == emptyCount || len(decoded.icons) != len(view.Icons) {
		t.Fatal(len(view.Icons))
	}
	var apps int
	for _, item := range view.Items {
		if item.Market.ID != emptyString {
			apps++
		}
	}
	t.Logf(seedTestCounts, view.Binding.Revision, len(view.Items), len(view.Icons), apps, offline.calls.Load())
	if !view.Binding.IsMarket() || len(view.Items) == emptyCount || apps == emptyCount || apps != len(decoded.apps) || offline.calls.Load() != emptyCount {
		t.Fatal(view.Binding.Commit, offline.calls.Load())
	}
}

func TestBundledMarketOfflineStart(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	seed, online := seedFixture(t)
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)

	offline := new(offlineMarket)
	now := time.Now().UTC()
	a.catalog.now = func() time.Time { return now }
	a.catalog.reader = offline
	a.SetMarketSeed(seed)
	done := make(chan error, singleItem)
	go func() { done <- a.refreshMarket(ctx) }()
	view, err := a.MarketView(ctx, MarketStart)
	other := <-done
	if offline.calls.Load() != emptyCount || err != nil || other != nil {
		t.Fatal(offline.calls.Load(), err, other)
	}
	if a.CatalogChanges() != singleItem || !view.Binding.IsMarket() || view.Binding.Hash != catalog.Digest(online.data) ||
		!view.Binding.Due.Equal(now.Add(marketPeriod)) || len(view.Items) != singleItem ||
		len(view.Icons) != singleItem || view.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(view.Binding, len(view.Items), len(view.Icons))
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.now = func() time.Time { return now }
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {}})
	a.catalog.reader = offline
	now = now.Add(marketPeriod - time.Second)
	mustCatalog(t, a.refreshMarket(ctx))
	cached, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if cached.Binding.ID != view.Binding.ID || cached.Binding.Hash != view.Binding.Hash || len(cached.Icons) != singleItem || offline.calls.Load() != emptyCount {
		t.Fatal(cached.Binding, offline.calls.Load())
	}
	now = now.Add(time.Second)
	a.catalog.reader = online
	mustCatalog(t, a.refreshMarket(ctx))
	if online.calls.Load() == emptyCount {
		t.Fatal(online.calls.Load())
	}
}

func TestBundledMarketOptOut(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	seed, online := seedFixture(t)
	a.SetMarketSeed(seed)
	prefs := a.Preferences()
	prefs.Recommendations = false
	mustCatalog(t, a.Save(ctx, prefs))
	mustCatalog(t, a.refreshMarket(ctx))
	_, err = a.MarketView(ctx, MarketStart)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	id, err := a.marketSource(ctx)
	if err != nil || id != unsetID || offline.calls.Load() != emptyCount {
		t.Fatal(id, err, offline.calls.Load())
	}
	prefs.Recommendations = true
	mustCatalog(t, a.Save(ctx, prefs))
	view, err := a.MarketView(ctx, MarketResume)
	if err != nil || !view.Binding.IsMarket() || offline.calls.Load() != emptyCount {
		t.Fatal(view.Binding, err, offline.calls.Load())
	}
	a.catalog.reader = online
	online.sha = nextHashChar
	refreshed, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if online.calls.Load() == emptyCount || refreshed.Binding.Commit == view.Binding.Commit || len(refreshed.Icons) != singleItem {
		t.Fatal(online.calls.Load(), refreshed.Binding.Commit)
	}
	// The original bundled commit must never roll back a newer online refresh.
	a.catalog.reader = offline
	mustCatalog(t, a.refreshMarket(ctx))
	cached, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if cached.Binding.Commit != refreshed.Binding.Commit || offline.calls.Load() != emptyCount {
		t.Fatal(cached.Binding.Commit, offline.calls.Load())
	}
}

func TestUnbundledMarketUsesOnlineSync(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	r := marketReader(t)
	a.catalog.reader = r
	a.SetMarketSeed(fstest.MapFS{})
	view, err := a.MarketView(ctx, MarketStart)
	if err != nil || !view.Binding.IsMarket() || r.calls.Load() != marketRequests {
		t.Fatal(err, r.calls.Load())
	}
}

func TestBundledMarketInvalidArchive(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {}})
	_, err = a.MarketView(ctx, MarketStart)
	if !errors.Is(err, zip.ErrFormat) {
		t.Fatal(err)
	}
	id, err := a.marketSource(ctx)
	if err != nil || id != unsetID || offline.calls.Load() != emptyCount {
		t.Fatal(id, err, offline.calls.Load())
	}
	_, online := seedFixture(t)
	a.catalog.reader = online
	view, err := a.MarketView(ctx, MarketRefresh)
	if err != nil || !view.Binding.IsMarket() || online.calls.Load() == emptyCount {
		t.Fatal(err, online.calls.Load())
	}
}

func TestPrepareMarketSeedRejectsInconsistentData(t *testing.T) {
	_, r := seedFixture(t)
	check := func(want error) {
		t.Helper()
		data, err := PrepareMarketSeed(t.Context(), github.CatalogReader{HTTP: r})
		if !errors.Is(err, want) || data != nil {
			t.Fatal(err, len(data))
		}
	}
	r.parent = sampleParent
	check(github.ErrCatalogIdentity)
	r.parent = marketParent
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	pack.Apps[firstIndex].ID = changedText
	var err error
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	check(catalog.ErrInvalid)
	pack.Snapshot = catalog.Digest(nil)
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	check(catalog.ErrChanged)
	r.icons = nil
	check(catalog.ErrInvalid)
}

func TestMarketSeedMissingResources(t *testing.T) {
	_, r := seedFixture(t)
	var complete catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &complete))
	for _, part := range []catalog.IconPack{
		{Icons: complete.Icons},
		{Icons: []catalog.ProjectIcon{}, Apps: complete.Apps},
		{Icons: []catalog.ProjectIcon{}},
	} {
		part.ID, part.Snapshot = complete.ID, complete.Snapshot
		data, err := json.Marshal(part)
		mustCatalog(t, err)
		r.icons = data
		got, err := PrepareMarketSeed(t.Context(), github.CatalogReader{HTTP: r})
		if !errors.Is(err, catalog.ErrInvalid) || got != nil {
			t.Error(len(part.Icons), len(part.Apps), len(got), err)
		}
	}
}

func BenchmarkValidateMarketSeed(b *testing.B) {
	var data []byte
	if dir := os.Getenv(seedTestDir); dir != emptyString {
		var err error
		data, err = fs.ReadFile(os.DirFS(dir), MarketSeedFile)
		mustCatalog(b, err)
	} else {
		seed, _ := seedFixture(b)
		data = seed[MarketSeedFile].Data
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if err := ValidateMarketSeed(data); err != nil {
			b.Fatal(err)
		}
	}
}

func TestMobileMarketCacheRefresh(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	seed, online := seedFixture(t)
	now := time.Now().UTC()
	open := func() *App {
		t.Helper()
		a, err := OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		a.catalog.now = func() time.Time { return now }
		a.catalog.reader = online
		a.SetMarketSeed(seed)
		return a
	}
	a := open()
	start, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	now = now.Add(marketPeriod - time.Second)
	changed, err := a.RefreshMobileMarket(ctx, start.Binding)
	if err != nil || changed || online.calls.Load() != emptyCount {
		t.Fatal(err, changed, online.calls.Load())
	}
	// A new catalog is available but its artwork request fails.
	online.sha = nextHashChar
	now = now.Add(time.Second)
	a.catalog.reader = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, sampleIconsTail) {
			return nil, context.DeadlineExceeded
		}
		return online.Do(req)
	})
	failed, err := a.MarketView(ctx, MarketRefresh)
	if err == nil || failed.Binding.Commit != start.Binding.Commit || !failed.Binding.Success.Equal(start.Binding.Success) ||
		len(failed.Icons) != singleItem || failed.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(err, failed.Binding.Commit, failed.Binding.Success)
	}
	mustCatalog(t, a.Close())
	a = open()
	defer a.Close()
	before := online.calls.Load()
	restored, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	changed, err = a.RefreshMobileMarket(ctx, restored.Binding)
	if err != nil || changed || online.calls.Load() != before || restored.Binding.Commit != start.Binding.Commit || len(restored.Icons) != singleItem {
		t.Fatal(err, changed, restored.Binding.Commit, online.calls.Load())
	}
	updated, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if updated.Binding.Commit == start.Binding.Commit || len(updated.Icons) != singleItem || updated.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(updated.Binding.Commit)
	}
	before = online.calls.Load()
	cached, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if cached.Binding.Commit != updated.Binding.Commit || online.calls.Load() != before || len(cached.Icons) != singleItem {
		t.Fatal(cached.Binding.Commit, online.calls.Load())
	}
}

func TestMobileMarketLimitedRefresh(t *testing.T) {
	ctx := t.Context()
	seed, online := seedFixture(t)
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	a.SetMarketSeed(seed)
	now := time.Now().UTC()
	a.catalog.now = func() time.Time { return now }
	original, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	calls := emptyCount
	a.catalog.reader = fakeAPI(func(req *http.Request) (*http.Response, error) {
		calls++
		h := make(http.Header)
		h.Set(previewTestRetry, previewTestWait)
		return &http.Response{StatusCode: http.StatusTooManyRequests, Header: h, Body: http.NoBody}, nil
	})
	limited, err := a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, network.ErrBudget) || !limited.Binding.Retry.After(now) || !limited.Binding.Success.Equal(original.Binding.Success) || len(limited.Items) != len(original.Items) {
		t.Fatal(err, limited.Binding.Retry, limited.Binding.Success)
	}
	again, err := a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, ErrCatalogWait) || calls != singleItem || !again.Binding.Retry.Equal(limited.Binding.Retry) || len(again.Icons) != len(original.Icons) {
		t.Fatal(err, calls, again.Binding.Retry)
	}
	a.catalog.reader = online
	now = again.Binding.Retry
	restored, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if !restored.Binding.Retry.IsZero() || !restored.Binding.Success.After(original.Binding.Success) || online.calls.Load() == emptyCount {
		t.Fatal(restored.Binding.Retry, restored.Binding.Success, online.calls.Load())
	}
}
