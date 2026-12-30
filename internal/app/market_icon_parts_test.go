package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lifei6671/github-downloader/internal/network"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	sampleFirstPart   = "/contents/icons-0.part"
	sampleSecondPart  = "/contents/icons-1.part"
	samplePartCount   = 2
	sampleIndexFormat = 1
	samplePadding     = " "
)

type marketPartsReader struct {
	*catalogHTTP
	files    map[string][]byte
	requests atomic.Int32
}

func (r *marketPartsReader) CatalogIndex(context.Context, string) ([]byte, error) {
	return []byte(fmt.Sprintf(marketIndexOnly, catalog.Digest(r.data))), nil
}
func (r *marketPartsReader) Catalog(_ context.Context, commit, digest string) ([]byte, error) {
	if commit != strings.Repeat(r.sha, shaLength) || catalog.Digest(r.data) != digest {
		return nil, github.ErrCatalog
	}
	return r.data, nil
}
func (r *marketPartsReader) Index(_ context.Context, commit string) ([]byte, error) {
	if commit != strings.Repeat(r.sha, shaLength) {
		return nil, github.ErrCatalog
	}
	r.requests.Add(singleItem)
	return r.files[sampleIconIndex], nil
}
func (r *marketPartsReader) IconPart(_ context.Context, commit string, n int, digest string) ([]byte, error) {
	if commit != strings.Repeat(r.sha, shaLength) {
		return nil, github.ErrCatalog
	}
	r.requests.Add(singleItem)
	data := r.files[[...]string{sampleFirstPart, sampleSecondPart}[n]]
	if catalog.Digest(data) != digest {
		return nil, network.ErrMarketFile
	}
	return data, nil
}

func TestMarketIconPartsAtomicCache(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := &marketPartsReader{catalogHTTP: marketReader(t)}
	a.catalog.reader = r
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	repo := c.Packages[firstIndex].Repository
	icon := catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}
	pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{icon}}
	raw, err := json.Marshal(pack)
	mustCatalog(t, err)
	padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
	bundle := append(bytes.Clone(padding), raw...)
	index := marketPartIndex(t, pack, padding, raw)
	r.files = map[string][]byte{sampleIconIndex: index, sampleFirstPart: padding, sampleSecondPart: raw}
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if r.requests.Load() != singleItem+samplePartCount || view.Icons[repo.NumericID()] != icon {
		t.Fatal(r.requests.Load(), view.Icons)
	}
	before := r.requests.Load()
	cached, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if r.requests.Load() != before || cached.Icons[repo.NumericID()] != icon {
		t.Fatal(r.requests.Load())
	}
	// An icons-only publication still works online, but is incomplete for
	// offline distribution. The next commit adds the missing release data.
	if data, err := PrepareMarketSeed(ctx, fixtureReader(r)); err != catalog.ErrInvalid || data != nil {
		t.Fatal(err, len(data))
	}
	before = r.requests.Load()
	r.sha = nextHashChar
	p, d := c.Packages[firstIndex], c.Display[firstIndex]
	pack.Apps = []catalog.MarketApp{{ID: p.ID, Repository: repo, Checked: d.Observed, Release: d.Release}}
	updated, err := json.Marshal(pack)
	mustCatalog(t, err)
	r.files[sampleIconIndex] = marketPartIndex(t, pack, padding, updated)
	// The second part still serves the old bytes. Do not downgrade to legacy.
	r.icons = updated
	failed, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	var stored marketIconCache
	mustCatalog(t, a.Store.Get(ctx, marketIconCacheKey, &stored))
	if len(failed.Icons) != singleItem || failed.Icons[repo.NumericID()] != icon ||
		len(failed.Items) != singleItem || failed.Items[firstIndex].Market.ID != emptyString || stored.Commit != view.Binding.Commit ||
		!bytes.Equal(stored.Data, bundle) || r.requests.Load() != before+samplePartCount {
		t.Fatal(failed.Icons, stored.Commit, r.requests.Load())
	}
	if data, err := PrepareMarketSeed(ctx, fixtureReader(r)); err == nil || data != nil {
		t.Fatal(err, len(data))
	}
	before = r.requests.Load()
	r.files[sampleSecondPart] = updated
	retry, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if retry.Icons[repo.NumericID()] != icon || r.requests.Load() != before+samplePartCount {
		t.Fatal(r.requests.Load())
	}
	data, err := PrepareMarketSeed(ctx, fixtureReader(r))
	mustCatalog(t, err)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	mustCatalog(t, err)
	art, err := readSeedFile(z, seedIcons, catalog.MaxIconsBytes)
	mustCatalog(t, err)
	if !bytes.Equal(art, append(padding, updated...)) {
		t.Fatal(len(art))
	}
}

func marketPartIndex(t *testing.T, pack catalog.IconPack, padding, last []byte) []byte {
	t.Helper()
	data := append(bytes.Clone(padding), last...)
	index, err := json.Marshal(struct {
		Version int      `json:"version"`
		ID      string   `json:"catalog_id"`
		Hash    string   `json:"snapshot_hash"`
		Size    int      `json:"size"`
		SHA     string   `json:"sha256"`
		Parts   []string `json:"parts"`
	}{sampleIndexFormat, pack.ID, pack.Snapshot, len(data), catalog.Digest(data), []string{catalog.Digest(padding), catalog.Digest(last)}})
	mustCatalog(t, err)
	return index
}

const marketPartWait = 5 * time.Second

type pausedArtwork struct {
	*catalogHTTP
	index      []byte
	parts      [][]byte
	callsIndex atomic.Int32
	entered    chan int
	unblock    chan struct{}
}

func (*pausedArtwork) CatalogIndex(context.Context, string) ([]byte, error) {
	return nil, nil
}
func (r *pausedArtwork) Index(context.Context, string) ([]byte, error) {
	r.callsIndex.Add(singleItem)
	return r.index, nil
}
func (r *pausedArtwork) Catalog(_ context.Context, _, digest string) ([]byte, error) {
	if catalog.Digest(r.data) != digest {
		return nil, github.ErrCatalog
	}
	return r.data, nil
}
func (r *pausedArtwork) IconPart(ctx context.Context, _ string, n int, _ string) ([]byte, error) {
	select {
	case r.entered <- n:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-r.unblock:
		return r.parts[n], nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestMarketDownloadAfterBackgroundArtwork(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		ctx := t.Context()
		reader, _, sum := marketChecksumReader(t)
		var pack catalog.IconPack
		mustCatalog(t, json.Unmarshal(reader.icons, &pack))
		if conflict {
			pack.Apps[firstIndex].Assets[firstIndex].Size++
		}
		body, err := json.Marshal(pack)
		mustCatalog(t, err)
		padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
		r := &pausedArtwork{catalogHTTP: reader, entered: make(chan int, samplePartCount), unblock: make(chan struct{}),
			index: marketPartIndex(t, pack, padding, body), parts: [][]byte{padding, body}}
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		t.Cleanup(func() { mustCatalog(t, a.Close()) })
		a.catalog.reader = r
		a.GitHub.Account, a.GitHub.HTTP = nil, &marketTransport{}
		view, err := a.MarketList(ctx, MarketRefresh)
		mustCatalog(t, err)
		p := view.Items[firstIndex].Package
		choice := CatalogChoice{SourceID: view.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: view.Binding.Hash, Commit: view.Binding.Commit}
		plan, err := a.PreviewMarketDownload(ctx, choice)
		mustCatalog(t, err)
		file := plan.Files[firstIndex]
		if !plan.MarketSnapshot() || file.Expected != emptyString {
			t.Fatal(plan)
		}
		// Keep the dialog open. No second MarketList call publishes the metadata.
		close(r.unblock)
		a.catalog.wg.Wait()
		if a.CatalogChanges() == view.Changes || len(view.Items[firstIndex].Market.Assets) != emptyCount {
			t.Fatal(view.Changes, a.CatalogChanges())
		}
		result, err := a.EnqueueMarket(ctx, plan, []int64{file.Asset.ID}, t.TempDir(), MarketDownload)
		if conflict {
			if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount {
				t.Error(result, err)
			}
			continue
		}
		mustCatalog(t, err)
		task := result.Added[firstIndex]
		if task.ExpectedSHA256 != sum || task.Resource.SHA256 != emptyString {
			t.Error(task)
		}
	}
}

func TestMarketListPublishesBeforeArtwork(t *testing.T) {
	for _, disable := range []bool{false, true} {
		a, err := Open(t.Context(), t.TempDir(), true)
		mustCatalog(t, err)
		t.Cleanup(func() { mustCatalog(t, a.Close()) })
		r := &pausedArtwork{catalogHTTP: marketReader(t), entered: make(chan int, samplePartCount), unblock: make(chan struct{})}
		a.catalog.reader = r
		var c catalog.Catalog
		mustCatalog(t, json.Unmarshal(r.data, &c))
		repo := c.Packages[firstIndex].Repository
		icon := catalog.ProjectIcon{Repository: repo, SVG: true, Data: base64.StdEncoding.EncodeToString([]byte(testMarketSVG))}
		pack := catalog.IconPack{ID: c.ID, Snapshot: catalog.Digest(r.data), Icons: []catalog.ProjectIcon{icon}}
		body, err := json.Marshal(pack)
		mustCatalog(t, err)
		padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
		r.index = marketPartIndex(t, pack, padding, body)
		r.parts = [][]byte{padding, body}
		ctx, cancel := context.WithTimeout(t.Context(), marketPartWait)
		view, err := a.MarketList(ctx, MarketRefresh)
		cancel()
		mustCatalog(t, err)
		if len(view.Items) != singleItem || len(view.Icons) != emptyCount || view.ArtworkReady == nil {
			t.Fatal(view.Icons)
		}
		seen := make(map[int]bool)
		for range samplePartCount {
			select {
			case n := <-r.entered:
				seen[n] = true
			case <-time.After(marketPartWait):
				t.Fatal(seen)
			}
		}
		if len(seen) != samplePartCount || r.callsIndex.Load() != singleItem {
			t.Fatal(seen, r.callsIndex.Load())
		}
		waiting, err := a.MarketList(t.Context(), MarketCached)
		mustCatalog(t, err)
		if waiting.ArtworkReady != view.ArtworkReady || a.AwaitMarketArtwork(ctx, &view) != nil {
			t.Fatal(view.Changes)
		}
		if disable {
			p := a.Preferences()
			p.Recommendations = false
			mustCatalog(t, a.Save(t.Context(), p))
		} else {
			close(r.unblock)
		}
		a.catalog.wg.Wait()
		if len(r.entered) != emptyCount || len(view.Icons) != emptyCount {
			t.Fatal(r.entered, view.Icons)
		}
		if disable {
			if a.Store.ArtworkRevision() != emptyCount || a.AwaitMarketArtwork(t.Context(), &view) != nil {
				t.Fatal(a.Store.ArtworkRevision())
			}
			continue
		}
		delivered := a.AwaitMarketArtwork(t.Context(), &view)
		if delivered == nil || delivered.Icons[repo.NumericID()] != icon || delivered.ArtworkReady != nil || len(view.Icons) != emptyCount {
			t.Fatal(view.Changes)
		}
		next, err := a.MarketList(t.Context(), MarketCached)
		mustCatalog(t, err)
		if next.Changes == view.Changes || next.Icons[repo.NumericID()] != icon || r.callsIndex.Load() != singleItem {
			t.Fatal(next.Changes, next.Icons)
		}
		data, err := os.ReadFile(filepath.Join(a.LogDirectory(), pathDesktopLog))
		mustCatalog(t, err)
		dec := json.NewDecoder(bytes.NewReader(data))
		var id string
		stages := make(map[network.RouteStage]int)
		for dec.More() {
			var record struct{ Route network.RouteEvent }
			mustCatalog(t, dec.Decode(&record))
			e := record.Route
			if e.ID == emptyString {
				continue
			}
			if id == emptyString {
				id = e.ID
			}
			if e.ID != id || e.DurationMS < emptyCount || e.ElapsedMS < e.DurationMS || e.Stage == network.MarketPartDone && e.Part == nil {
				t.Fatal(e, id)
			}
			stages[e.Stage]++
		}
		if stages[network.MarketPartDone] != samplePartCount || stages[network.MarketIndexReuse] != singleItem || stages[network.MarketReady] != singleItem || stages[network.MarketIconSave] != singleItem {
			t.Fatal(stages)
		}
	}
}
