package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	artworkDB    = "artwork.db"
	artworkCount = 300
	artworkOwner = "demo"
	artworkName  = "repo%d"
)

func artworkFixture(t testing.TB) (*App, CatalogView) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), artworkDB))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	a := &App{Store: db}
	source := store.CatalogSource{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: github.ProjectCatalog, Commit: strings.Repeat(sourceHashChar, shaLength), Hash: catalog.Digest(nil), UUID: store.MarketCatalog}
	view := CatalogView{Binding: source}
	pack := catalog.IconPack{ID: source.UUID, Snapshot: source.Hash}
	for i := range artworkCount {
		id := fmt.Sprint(i + singleItem)
		repo := catalog.Repository{ID: id, Owner: artworkOwner, Name: fmt.Sprintf(artworkName, i)}
		pack.Icons = append(pack.Icons, catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))})
		view.Items = append(view.Items, CatalogItem{Package: catalog.Package{ID: id, Repository: repo}})
	}
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Put(t.Context(), marketIconCacheKey, marketIconCache{Commit: source.Commit, Data: data}); err != nil {
		t.Fatal(err)
	}
	a.marketArtwork(t.Context(), &view, MarketCached, false)
	if len(view.Icons) != artworkCount {
		t.Fatal(len(view.Icons))
	}
	return a, view
}
func TestMarketArtworkSnapshotReplacement(t *testing.T) {
	a, view := artworkFixture(t)
	cached := a.catalog.artwork
	if cached == nil {
		t.Fatal(view.Binding.Commit)
	}
	clear(view.Icons)
	a.marketArtwork(t.Context(), &view, MarketCached, false)
	if a.catalog.artwork != cached || len(view.Icons) != artworkCount {
		t.Fatal(len(view.Icons))
	}
	// The same commit can have its local sidecar replaced.
	pack := catalog.IconPack{ID: view.Binding.UUID, Snapshot: view.Binding.Hash, Icons: []catalog.ProjectIcon{}}
	data, err := json.Marshal(pack)
	mustCatalog(t, err)
	mustCatalog(t, a.Store.Put(t.Context(), marketIconCacheKey, marketIconCache{Commit: view.Binding.Commit, Data: data}))
	view.Icons = nil
	a.marketArtwork(t.Context(), &view, MarketCached, false)
	if a.catalog.artwork == cached || len(view.Icons) != emptyCount {
		t.Fatal(len(view.Icons))
	}
}

func TestMarketArtworkRestartOffline(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	_, online := seedFixture(t)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(online.icons, &pack))
	info := &pack.Apps[firstIndex]
	info.Stars, info.Language = new(int64(testMarketStars)), testMarketLanguage
	online.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	a.catalog.reader = online
	first, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	id := first.Items[firstIndex].Package.Repository.NumericID()
	icon := first.Icons[id]
	if icon.Data == emptyString || first.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(first.Binding)
	}
	// The new list reached disk, but its artwork never finished downloading.
	online.sha = nextHashChar
	mustCatalog(t, a.RefreshCatalog(ctx, true, first.Binding.ID))
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	initial, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	view := a.AwaitMarketArtwork(ctx, &initial)
	if view == nil || initial.ArtworkReady == nil || initial.Icons != nil {
		t.Fatal(initial.ArtworkReady, initial.Icons)
	}
	a.catalog.wg.Wait()
	if view.Binding.Commit == first.Binding.Commit || view.Icons[id] != icon ||
		view.Items[firstIndex].Market.ID != emptyString || offline.calls.Load() == emptyCount ||
		a.catalog.artwork.matches(view.Binding, a.Store.ArtworkRevision()) {
		t.Fatal(view.Binding.Commit, view.Icons, view.Items[firstIndex].Market.ID, offline.calls.Load())
	}
	item := view.Items[firstIndex]
	meta := item.SharedCard(library.Card{}).Metadata
	if meta.Stars == nil || *meta.Stars != testMarketStars || meta.Language != testMarketLanguage ||
		item.Market.Release != nil || item.Market.Assets != nil || item.Market.Checked != emptyString {
		t.Fatal(meta, item.Market)
	}
	*meta.Stars = emptyCount
	repeated, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if stars := repeated.Items[firstIndex].Market.Stars; stars == nil || *stars != testMarketStars {
		t.Fatal(stars)
	}
	info.Stars = new(int64(singleItem))
	online.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	a.catalog.reader = online
	fresh, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	current := fresh.Items[firstIndex].Market
	if fresh.Icons[id] != icon || current.ID == emptyString || current.Stars == nil || *current.Stars != singleItem {
		t.Fatal(fresh.Binding)
	}
}

func TestMarketArtworkColdCache(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	_, a.catalog.reader = seedFixture(t)
	first, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	initial, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	delivered := a.AwaitMarketArtwork(ctx, &initial)
	id := first.Items[firstIndex].Package.Repository.NumericID()
	if initial.ArtworkReady == nil || initial.Icons != nil || initial.Items[firstIndex].Market.ID != emptyString ||
		delivered == nil || delivered.Icons[id] != first.Icons[id] || delivered.Items[firstIndex].Market.ID == emptyString ||
		delivered.Changes == a.CatalogChanges() || offline.calls.Load() != emptyCount {
		t.Fatal(initial.ArtworkReady, initial.Icons, delivered, offline.calls.Load())
	}
}

func TestMarketArtworkRefreshRepairsCorruptCache(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	_, online := seedFixture(t)
	a.catalog.reader = online
	first, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	broken := marketIconCache{Commit: first.Binding.Commit, Data: []byte(testMarketSVG)}
	mustCatalog(t, a.Store.Put(ctx, marketIconCacheKey, broken))
	refresh, err := a.MarketList(ctx, MarketRefresh)
	mustCatalog(t, err)
	repaired := a.AwaitMarketArtwork(ctx, &refresh)
	var cached marketIconCache
	mustCatalog(t, a.Store.Get(ctx, marketIconCacheKey, &cached))
	if refresh.Binding.Commit != broken.Commit || repaired == nil || len(repaired.Icons) != singleItem ||
		repaired.Items[firstIndex].Market.ID == emptyString || !bytes.Equal(cached.Data, online.icons) {
		t.Fatal(refresh.Binding.Commit, repaired, len(cached.Data))
	}
}

func TestMarketArtworkCachedStatsWithoutIcon(t *testing.T) {
	_, online := seedFixture(t)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(online.icons, &pack))
	info := pack.Apps[firstIndex]
	info.Stars, info.Language = new(int64(testMarketStars)), testMarketLanguage
	info.Assets = []catalog.Asset{{Name: testMarketExtra}}
	checked, err := time.Parse(time.RFC3339, info.Checked)
	mustCatalog(t, err)
	observed := checked.Add(time.Hour)
	source := store.CatalogSource{UUID: pack.ID, Commit: strings.Repeat(sourceHashChar, shaLength), Hash: pack.Snapshot}
	p := catalog.Package{ID: info.ID, Repository: info.Repository}
	for _, bad := range []bool{false, true} {
		cached := info
		if bad {
			cached.Repository.Owner = wrongMarketOwner
		}
		pack.Icons, pack.Apps = nil, []catalog.MarketApp{cached}
		previous := indexArtwork(source, pack, emptyCount)
		view := CatalogView{Items: []CatalogItem{{Package: p, Display: catalog.Display{Observed: observed.Format(time.RFC3339)}}}}
		applyCachedPresentation(&view, previous)
		item := view.Items[firstIndex]
		if bad {
			if item.Market.Stars != nil || item.Market.Language != emptyString {
				t.Fatal(item.Market)
			}
			continue
		}
		if item.Market.Stars == nil || *item.Market.Stars != testMarketStars || item.Market.Language != testMarketLanguage ||
			item.Market.Release != nil || item.Market.Assets != nil || !item.MarketChecked().Equal(observed) {
			t.Fatal(item.Market)
		}
		var local library.Card
		local.Metadata.FetchedAt, local.Metadata.Stars = checked.Add(time.Minute), new(int64(singleItem))
		meta := item.SharedCard(local).Metadata
		if *meta.Stars != singleItem || meta.Language != testMarketLanguage {
			t.Fatal(meta)
		}
	}
}

func TestMarketArtworkPreviousSnapshotIdentity(t *testing.T) {
	a, view := artworkFixture(t)
	a.catalog.artwork = nil
	view.Binding.Enabled = true
	view.Binding.Reason = wrongMarketOwner
	view.Binding.Commit = strings.Repeat(nextHashChar, shaLength)
	view.Binding.Hash = catalog.Digest([]byte(artworkName))
	repo := &view.Items[firstIndex].Package.Repository
	repo.Owner = wrongMarketOwner
	view.Icons = nil
	a.marketArtwork(t.Context(), &view, MarketCached, false)
	if len(view.Icons) != artworkCount-singleItem || view.Icons[repo.NumericID()].Data != emptyString {
		t.Fatal(len(view.Icons))
	}
	view.Binding.UUID = wrongMarketOwner
	view.Icons = nil
	a.marketArtwork(t.Context(), &view, MarketCached, false)
	if len(view.Icons) != emptyCount {
		t.Fatal(len(view.Icons))
	}
}

func BenchmarkMarketArtworkCached(b *testing.B) {
	a, view := artworkFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		view.Icons = nil
		a.marketArtwork(b.Context(), &view, MarketCached, false)
		if len(view.Icons) != artworkCount {
			b.Fatal(len(view.Icons))
		}
	}
}
