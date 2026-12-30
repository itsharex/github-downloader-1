package app

import (
	"encoding/json"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

const (
	marketStatsParent = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":"Rust","stargazers_count":0,"topics":["annotation"]}`
	marketStatsTopic  = "annotation"
	marketStatsLang   = "Rust"
)

func TestMarketStatsBundledOffline(t *testing.T) {
	ctx := t.Context()
	_, r := seedFixture(t)
	var c catalog.Catalog
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.data, &c))
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	c.Schema = catalog.SchemaVersion
	d := &c.Display[firstIndex]
	d.Stats = &catalog.RepositoryStats{Stars: new(int64(testMarketStars)), Language: testMarketLanguage, Topics: []string{}, Checked: d.Observed}
	var err error
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	pack.Snapshot = catalog.Digest(r.data)
	pack.Apps[firstIndex].Stars, pack.Apps[firstIndex].Language = new(int64), marketStatsLang
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	data, err := PrepareMarketSeed(ctx, fixtureReader(r))
	mustCatalog(t, err)
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
	view, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	previous := library.Card{Metadata: github.Repository{Topics: []string{marketStatsTopic}}}
	meta := view.Items[firstIndex].SharedCard(previous).Metadata
	if offline.calls.Load() != emptyCount || view.Icons != nil || meta.Stars == nil ||
		*meta.Stars != testMarketStars || meta.Language != testMarketLanguage || meta.Topics == nil || len(meta.Topics) != emptyCount {
		t.Fatal(offline.calls.Load(), len(view.Icons), meta)
	}
	ready := a.AwaitMarketArtwork(ctx, &view)
	if ready == nil || len(ready.Icons) != singleItem || offline.calls.Load() != emptyCount {
		t.Fatal(ready, offline.calls.Load())
	}
	meta = ready.Items[firstIndex].SharedCard(previous).Metadata
	if meta.Stars == nil || *meta.Stars != testMarketStars || meta.Language != testMarketLanguage || meta.Topics == nil || len(meta.Topics) != emptyCount {
		t.Fatal(meta)
	}
}

func TestMarketStatsByObservationTime(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	c.Schema = catalog.SchemaVersion
	d := &c.Display[firstIndex]
	d.Stats = &catalog.RepositoryStats{Stars: new(int64(testMarketStars)), Language: testMarketLanguage, Topics: []string{testMarketLanguage}, Checked: d.Observed}
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	a.catalog.reader = r
	check := func(view CatalogView, stars int64, lang, topic string) {
		t.Helper()
		i := view.Items[firstIndex]
		m := i.SharedCard(library.Card{}).Metadata
		if m.Stars == nil || *m.Stars != stars || m.Language != lang || len(m.Topics) != singleItem || m.Topics[firstIndex] != topic ||
			i.Market.Release != nil || i.Market.Assets != nil || len(view.Icons) != emptyCount {
			t.Fatal(m, i.Market)
		}
	}
	initial, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	check(initial, testMarketStars, testMarketLanguage, testMarketLanguage)
	p := c.Packages[firstIndex]
	a.GitHub.HTTP = &interactiveHTTP{marketStatsParent, catalogRelease, catalogAssets}
	a.GitHub.Account = nil
	choice := CatalogChoice{SourceID: initial.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: initial.Binding.Hash, Commit: initial.Binding.Commit}
	_, err = a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	// A newer publication can contain an older observation for this repository.
	r.sha = nextHashChar
	c.Revision++
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	older, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	check(older, emptyCount, marketStatsLang, marketStatsTopic)
	local, err := a.LocalProjects(ctx, nil)
	mustCatalog(t, err)
	matches := local.Match(ClassifySearch(marketStatsTopic), nil, false)
	if len(matches.Items) != singleItem || matches.Items[firstIndex].Stars != emptyCount || matches.Items[firstIndex].Language != marketStatsLang {
		t.Fatal(matches)
	}
	d.Stats.Checked = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	c.Revision++
	r.sha = sourceHashChar
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	newer, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	check(newer, testMarketStars, testMarketLanguage, testMarketLanguage)
	local, err = a.LocalProjects(ctx, nil)
	mustCatalog(t, err)
	if stale := local.Match(ClassifySearch(marketStatsTopic), nil, false); len(stale.Items) != emptyCount {
		t.Fatal(stale)
	}
	item := newer.Items[firstIndex]
	// The repository can lose its primary language and all its topics.
	card := library.Card{Metadata: github.Repository{FetchedAt: item.MarketStatsChecked().Add(time.Minute), Topics: []string{}}}
	if got := item.SharedCard(card).Metadata; got.Language != emptyString || len(got.Topics) != emptyCount {
		t.Fatal(got)
	}
}

const marketStatsCleared = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":null,"stargazers_count":0,"topics":[]}`

func TestMarketStatsLegacyAfterSingleRefresh(t *testing.T) {
	ctx := t.Context()
	_, r := seedFixture(t)
	a, _, choice := openMarketCase(t, r)
	a.GitHub.HTTP = &interactiveHTTP{marketStatsParent, catalogRelease, catalogAssets}
	_, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	info := &pack.Apps[firstIndex]
	info.Checked = time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	info.Stars, info.Language = new(int64(testMarketStars)), testMarketLanguage
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	r.sha = nextHashChar
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	m := v.Items[firstIndex].SharedCard(library.Card{}).Metadata
	if m.Stars == nil || *m.Stars != testMarketStars || m.Language != testMarketLanguage || len(m.Topics) != singleItem || m.Topics[firstIndex] != marketStatsTopic {
		t.Error(m)
	}
	local, err := a.LocalProjects(ctx, nil)
	mustCatalog(t, err)
	rows := local.Match(ClassifySearch(marketStatsTopic), nil, false).Items
	if len(rows) != singleItem || rows[firstIndex].Stars != testMarketStars || rows[firstIndex].Language != testMarketLanguage {
		t.Error(rows)
	}
}

func TestMarketStatsClearedLanguage(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	a.GitHub.HTTP = &interactiveHTTP{marketStatsCleared, catalogRelease, catalogAssets}
	_, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	v, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	previous := library.Card{Metadata: github.Repository{ID: p.Repository.NumericID(), Language: marketStatsLang, Topics: []string{marketStatsTopic}, FetchedAt: time.Now().Add(-time.Hour)}}
	m := v.Items[firstIndex].SharedCard(previous).Metadata
	if m.Language != emptyString || m.Topics == nil || len(m.Topics) != emptyCount || m.Stars == nil || *m.Stars != emptyCount {
		t.Fatal(m)
	}
}

func TestMarketStatsOptionalStarByField(t *testing.T) {
	ctx := t.Context()
	r := marketReader(t)
	a, _, choice := openMarketCase(t, r)
	a.GitHub.HTTP = &interactiveHTTP{marketStatsParent, catalogRelease, catalogAssets}
	_, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	c.Schema = catalog.SchemaVersion
	c.Display[firstIndex].Stats = &catalog.RepositoryStats{Language: testMarketLanguage, Topics: []string{}, Checked: time.Now().Add(time.Minute).UTC().Format(time.RFC3339)}
	c.Revision++
	r.sha = nextHashChar
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	item := v.Items[firstIndex]
	m := item.SharedCard(library.Card{}).Metadata
	if m.Stars == nil || *m.Stars != emptyCount || m.Language != testMarketLanguage || m.Topics == nil || len(m.Topics) != emptyCount {
		t.Error(m)
	}
	// A more recent library star count still beats the single refresh.
	card := library.Card{Metadata: github.Repository{Stars: new(int64(testMarketStars)), FetchedAt: time.Now()}}
	if got := item.SharedCard(card).Metadata; got.Stars == nil || *got.Stars != testMarketStars || got.Language != testMarketLanguage {
		t.Error(got)
	}
}

func TestMarketStatsImportMixedObservations(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	id := p.Repository.NumericID()
	name := p.Repository.Owner + slash + p.Repository.Name
	middle := time.Now().UTC().Add(-time.Hour)
	older, newer := middle.Add(-time.Minute), middle.Add(time.Minute)
	published := MarketStats{
		ID: id, FullName: name, Stars: new(int64), StarsAt: older,
		Language: marketStatsLang, LanguageAt: newer, Topics: []string{}, TopicsAt: newer,
	}
	mustCatalog(t, a.savePublishedStats(ctx, map[string]MarketStats{p.ID: published}))
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	_, err := a.saveMarketStats(ctx, p.ID, github.Repository{
		ID: id, FullName: name, Stars: new(int64(testMarketStars)), Language: testMarketLanguage,
		Topics: []string{marketStatsTopic}, FetchedAt: middle,
	})
	mustCatalog(t, err)
	v, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	saved := v.Repositories[id].Metadata
	got := v.Items[firstIndex].Stats().WithLibrary(saved)
	if !saved.FetchedAt.Equal(older) || got.Stars == nil || *got.Stars != testMarketStars ||
		got.Language != marketStatsLang || got.Topics == nil || len(got.Topics) != emptyCount {
		t.Fatal(saved, got)
	}
}

func TestMarketStatsReimportDropsStaleValidators(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	id := p.Repository.NumericID()
	name := p.Repository.Owner + slash + p.Repository.Name
	older := time.Now().UTC().Add(-time.Hour)
	api := github.Repository{ID: id, FullName: name, Stars: new(int64(testMarketStars)), FetchedAt: older,
		Language: testMarketLanguage, Topics: []string{marketStatsTopic}, ETag: sampleETag, LastModified: sampleETag}
	entry, err := a.Store.AddRepository(ctx, name, id, unsetID, api)
	mustCatalog(t, err)
	mustCatalog(t, a.Store.RemoveEntry(ctx, entry))
	published := MarketStats{ID: id, FullName: name, Topics: []string{}, TopicsAt: older.Add(time.Minute)}
	mustCatalog(t, a.savePublishedStats(ctx, map[string]MarketStats{p.ID: published}))
	mustCatalog(t, a.AddMarketApp(ctx, choice))
	rows, err := a.repositoryCache(ctx, []int64{id})
	mustCatalog(t, err)
	saved := rows[id].Metadata
	if saved.ETag != emptyString || saved.LastModified != emptyString || !saved.FetchedAt.Equal(older) ||
		saved.Topics == nil || len(saved.Topics) != emptyCount || saved.Language != testMarketLanguage {
		t.Fatal(saved)
	}
}

func TestMarketStatsRetainLatestPublishedFieldsAcrossRestart(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	r := marketReader(t)
	a.catalog.reader = r
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	c.Schema = catalog.SchemaVersion
	d := &c.Display[firstIndex]
	stamp, err := time.Parse(time.RFC3339, d.Observed)
	mustCatalog(t, err)
	d.Stats = &catalog.RepositoryStats{Stars: new(int64(testMarketStars)), Language: testMarketLanguage, Topics: []string{marketStatsTopic}, Checked: d.Observed}
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	_, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	// A newer observation explicitly clears language and topics but omits stars.
	d.Stats = &catalog.RepositoryStats{Topics: []string{}, Checked: stamp.Add(time.Hour).Format(time.RFC3339)}
	c.Revision++
	r.sha = nextHashChar
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	check := func(v CatalogView) {
		t.Helper()
		m := v.Items[firstIndex].SharedCard(library.Card{}).Metadata
		if m.Stars == nil || *m.Stars != testMarketStars || m.Language != emptyString || m.Topics == nil || len(m.Topics) != emptyCount {
			t.Error(m)
		}
	}
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	check(v)
	// A subsequent publication carrying a stale observation cannot undo that clear.
	d.Stats = &catalog.RepositoryStats{Stars: new(int64), Language: marketStatsLang, Topics: []string{marketStatsTopic}, Checked: stamp.Add(-time.Hour).Format(time.RFC3339)}
	c.Revision++
	r.sha = sourceHashChar
	r.data, err = json.Marshal(c)
	mustCatalog(t, err)
	v, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	check(v)
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = new(offlineMarket)
	v, err = a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	check(v)
	local, err := a.LocalProjects(ctx, nil)
	mustCatalog(t, err)
	if got := local.Match(ClassifySearch(marketStatsTopic), nil, false); len(got.Items) != emptyCount {
		t.Error(got)
	}
}

func TestMarketStatsPartialLegacyProjection(t *testing.T) {
	ctx := t.Context()
	_, r := seedFixture(t)
	a, p, _ := openMarketCase(t, r)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	info := &pack.Apps[firstIndex]
	info.Stars, info.Language = new(int64(testMarketStars)), testMarketLanguage
	mustCatalog(t, a.saveLegacyMarketStats(ctx, pack))
	info.ID = wrongMarketOwner
	info.Stars = new(int64)
	mustCatalog(t, a.saveLegacyMarketStats(ctx, pack))
	items := []CatalogItem{{Package: p}}
	mustCatalog(t, a.loadMarketStats(ctx, items))
	stats := items[firstIndex].Stats()
	if stats.Stars == nil || *stats.Stars != testMarketStars || stats.Language != testMarketLanguage {
		t.Fatal(stats)
	}
	p.Repository.Owner = wrongMarketOwner
	items = []CatalogItem{{Package: p}}
	mustCatalog(t, a.loadMarketStats(ctx, items))
	if got := items[firstIndex].Stats(); got.Stars != nil || got.Language != emptyString {
		t.Fatal(got)
	}
}

func TestMarketStatsSearchPageAge(t *testing.T) {
	ctx := t.Context()
	a, p, choice := openMarketCase(t, marketReader(t))
	repo := p.Repository
	a.GitHub.HTTP = &interactiveHTTP{marketStatsCleared, catalogRelease, catalogAssets}
	old := time.Now().Add(-time.Hour)
	_, err := a.PreviewCatalogDownload(ctx, choice)
	mustCatalog(t, err)
	local, err := a.LocalProjects(ctx, nil)
	mustCatalog(t, err)
	row := github.SearchResult{ID: repo.NumericID(), Owner: repo.Owner, Repo: repo.Name, Stars: testMarketStars, Language: marketStatsLang}
	pages := []github.SearchPage{{Items: []github.SearchResult{row}, FetchedAt: old}}
	check := func(stars int, language string) {
		t.Helper()
		got := local.Match(ClassifySearch(repo.Name), pages, false)
		if len(got.Items) != singleItem || !got.Items[firstIndex].Market || !got.Items[firstIndex].Online ||
			got.Items[firstIndex].Stars != stars || got.Items[firstIndex].Language != language || pages[firstIndex].Items[firstIndex] != row {
			t.Fatal(got, pages)
		}
	}
	check(emptyCount, emptyString)
	pages[firstIndex].FetchedAt = time.Now().Add(time.Hour)
	check(testMarketStars, marketStatsLang)
}
