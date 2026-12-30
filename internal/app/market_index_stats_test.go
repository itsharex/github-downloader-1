package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

type indexedMarketReader struct {
	*pausedArtwork
	listIndex []byte
}

func (r *indexedMarketReader) CatalogIndex(context.Context, string) ([]byte, error) {
	return r.listIndex, nil
}

func (r *indexedMarketReader) Index(ctx context.Context, _ string) ([]byte, error) {
	r.callsIndex.Add(singleItem)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestMarketV1CatalogIndexWithoutArtwork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), marketPartWait)
	defer cancel()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := &indexedMarketReader{pausedArtwork: &pausedArtwork{catalogHTTP: marketReader(t)}}
	a.catalog.reader = r
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	p := c.Packages[firstIndex]
	app := catalog.MarketApp{ID: p.ID, Repository: p.Repository, Stars: new(int64(testMarketStars)), Language: testMarketLanguage, Checked: c.Display[firstIndex].Observed}
	index := struct {
		Version int `json:"version"`
		catalog.IconPack
	}{singleItem, catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Apps: []catalog.MarketApp{app}}}
	for _, count := range []int64{testMarketStars, emptyCount} {
		index.Apps[firstIndex].Stars = new(count)
		r.listIndex, err = json.Marshal(index)
		mustCatalog(t, err)
		view, err := a.MarketList(ctx, MarketRefresh)
		mustCatalog(t, err)
		item := view.Items[firstIndex]
		meta := item.SharedCard(library.Card{}).Metadata
		if meta.Stars == nil || *meta.Stars != count || meta.Language != index.Apps[firstIndex].Language ||
			len(view.Icons) != emptyCount || item.Market.Release != nil || item.Market.Assets != nil {
			t.Fatal(meta, item.Market)
		}
		r.sha = nextHashChar
		index.Apps[firstIndex].Language = emptyString
		index.Apps[firstIndex].Checked = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	}
}

func TestMobileSearchParentSurvivesReleaseFailure(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	v, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	q := github.Query{Owner: p.Repository.Owner, Repo: p.Repository.Name}
	a.GitHub.HTTP = &interactiveHTTP{parent: marketStatsParent}
	a.GitHub.Account = nil
	var observed MarketStats
	request := WithMarketStats(ctx, func(key string, stats MarketStats) {
		if key != p.ID {
			t.Fatal(key)
		}
		observed = stats
	})
	if _, err := a.MobileRepository(request, q, p.Repository.NumericID(), true); err == nil {
		t.Fatal(catalog.ErrInvalid)
	}
	v, err = a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	for _, s := range []MarketStats{observed, v.Items[firstIndex].Stats()} {
		if s.Stars == nil || *s.Stars != emptyCount || s.Language != marketStatsLang || len(s.Topics) != singleItem || s.Topics[firstIndex] != marketStatsTopic {
			t.Fatal(s)
		}
	}
}
