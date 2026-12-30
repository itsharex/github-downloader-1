package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	statsTestFutureCommit = "c"
	statsTestOtherCommit  = "d"
	statsTestExtra        = `{"future":{"version":42},"future_optional":true,`
	statsTestBrace        = "{"
)

type statsReader struct {
	*indexedMarketReader
	dataStats         []byte
	requests          int
	singleFileArtwork bool
}

func (r *statsReader) RawCatalog(ctx context.Context, name, commit string, kind network.CatalogResource) (*http.Response, error) {
	if kind != network.CatalogStats {
		return r.catalogHTTP.RawCatalog(ctx, name, commit, kind)
	}
	if name != github.ProjectCatalog || commit != strings.Repeat(r.sha, shaLength) {
		return nil, github.ErrCatalog
	}
	r.requests++
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(r.dataStats)), Header: make(http.Header)}, nil
}

func statsFixture(t *testing.T) (*statsReader, publishedStats) {
	t.Helper()
	_, source := seedFixture(t)
	r := &statsReader{indexedMarketReader: &indexedMarketReader{pausedArtwork: &pausedArtwork{catalogHTTP: source}}}
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(source.data, &c))
	pkg := c.Packages[firstIndex]
	return r, publishedStats{ID: pkg.ID, Repository: pkg.Repository, Checked: c.Display[firstIndex].Observed, Stars: new(int64(testMarketStars)), Language: new(testMarketLanguage), Topics: []string{marketStatsTopic}}
}

func (r *statsReader) publish(t *testing.T, row publishedStats, version int) {
	t.Helper()
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	index := marketStatsIndex{ID: c.ID, Snapshot: catalog.Digest(r.data), Version: marketIndexVersion}
	doc := index
	doc.Version, doc.Apps = version, []publishedStats{row}
	var err error
	r.dataStats, err = json.Marshal(doc)
	mustCatalog(t, err)
	r.dataStats = bytes.Replace(r.dataStats, []byte(statsTestBrace), []byte(statsTestExtra), singleItem)
	index.Extensions.Stats = &github.StatsFile{Version: version, Size: len(r.dataStats), SHA256: catalog.Digest(r.dataStats)}
	r.listIndex, err = json.Marshal(index)
	mustCatalog(t, err)
}

func TestMarketStatsExtensionRefreshAndRetry(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r, row := statsFixture(t)
	open := func() *App {
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		a.catalog.reader = r
		return a
	}
	refresh := func(a *App) MarketStats {
		t.Helper()
		v, err := a.MarketList(ctx, MarketRefresh)
		mustCatalog(t, err)
		if v.Binding.Schema != catalog.LegacySchemaVersion || len(v.Items) != singleItem || v.Binding.Commit != strings.Repeat(r.sha, shaLength) || len(v.Icons) != emptyCount {
			t.Fatal(v.Binding.ID, len(v.Items))
		}
		return v.Items[firstIndex].Stats()
	}
	r.publish(t, row, marketStatsVersion)
	a := open()
	old := refresh(a)
	if old.Stars == nil || *old.Stars != testMarketStars || old.Language != testMarketLanguage || len(old.Topics) != singleItem || old.Topics[firstIndex] != marketStatsTopic {
		t.Fatal(old)
	}
	// Only the extension changes. A truncated file cannot replace known fields.
	r.sha = nextHashChar
	row.Checked = old.LanguageAt.Add(time.Hour).UTC().Format(time.RFC3339)
	row.Stars, row.Language, row.Topics = new(int64), new(string), []string{}
	r.publish(t, row, marketStatsVersion)
	valid := r.dataStats
	r.dataStats = valid[singleItem:]
	if got := refresh(a); !got.sameObservation(old) || !a.statsBinding(ctx).Pending {
		t.Fatal(got)
	}
	mustCatalog(t, a.Close())
	// Even after restart, a retry on the same commit must recover all fields.
	a = open()
	defer a.Close()
	descriptor := r.listIndex
	r.listIndex = nil
	r.dataStats = valid
	updated := refresh(a)
	if updated.Stars == nil || *updated.Stars != emptyCount || updated.Language != emptyString || updated.Topics == nil || len(updated.Topics) != emptyCount || a.statsBinding(ctx).Pending {
		t.Fatal(updated)
	}
	requests := r.requests
	r.sha = statsTestFutureCommit
	r.listIndex = descriptor
	if got := refresh(a); !got.sameObservation(updated) || r.requests != requests {
		t.Fatal(got, r.requests)
	}
	// Unknown stats versions cannot poison the binding or require a download.
	r.sha = statsTestOtherCommit
	r.publish(t, row, marketStatsVersion+singleItem)
	if got := refresh(a); !got.sameObservation(updated) || r.requests != requests {
		t.Fatal(got, r.requests)
	}
}

func TestMarketStatsExtensionSeedIndependentOfIcons(t *testing.T) {
	ctx := t.Context()
	r, row := statsFixture(t)
	r.publish(t, row, marketStatsVersion)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	latest := &pack.Apps[firstIndex]
	latest.Stars, latest.Language = new(int64), marketStatsLang
	latest.Checked = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	var err error
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	// Use the legacy single-file artwork transport alongside the new index.
	r.singleFileArtwork = true
	data, err := PrepareMarketSeed(ctx, fixtureReader(r))
	mustCatalog(t, err)
	for _, broken := range []bool{false, true} {
		if broken {
			z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			mustCatalog(t, err)
			for _, f := range z.File {
				if f.Name == seedStats {
					off, err := f.DataOffset()
					mustCatalog(t, err)
					data[off+int64(f.CompressedSize64>>singleItem)] ^= singleItem
				}
			}
			if ValidateMarketSeed(data) == nil {
				t.Fatal(catalog.ErrInvalid)
			}
		}
		a, err := Open(ctx, t.TempDir(), false)
		mustCatalog(t, err)
		offline := new(offlineMarket)
		a.catalog.reader = offline
		a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
		v, err := a.MarketList(ctx, MarketStart)
		mustCatalog(t, err)
		completed := a.AwaitMarketArtwork(ctx, &v)
		if completed == nil || len(completed.Icons) != singleItem || offline.calls.Load() != emptyCount {
			t.Fatal(offline.calls.Load())
		}
		for _, view := range []*CatalogView{&v, completed} {
			got := view.Items[firstIndex].Stats()
			if broken {
				if got.Stars != nil || got.Language != emptyString || got.Topics != nil {
					t.Fatal(got)
				}
			} else if got.Stars == nil || *got.Stars != testMarketStars || got.Language != testMarketLanguage || len(got.Topics) != singleItem || got.Topics[firstIndex] != marketStatsTopic {
				t.Fatal(got)
			}
		}
		mustCatalog(t, a.Close())
	}
}

// Seed generation uses the same index as the live refresh but does not
// block on deliberately paused artwork.
func (r *statsReader) Index(ctx context.Context, commit string) ([]byte, error) {
	if r.singleFileArtwork {
		return nil, &network.StatusError{Status: http.StatusNotFound}
	}
	return r.indexedMarketReader.Index(ctx, commit)
}

func TestMarketStatsExtensionRejectsWrongBinding(t *testing.T) {
	r, row := statsFixture(t)
	var c catalog.Catalog
	mustCatalog(t, json.Unmarshal(r.data, &c))
	index := marketStatsIndex{ID: c.ID, Snapshot: catalog.Digest(r.data), Version: marketIndexVersion}
	doc := index
	doc.Apps = []publishedStats{row}
	check := func(value marketStatsIndex) {
		t.Helper()
		raw, err := json.Marshal(value)
		mustCatalog(t, err)
		index.Extensions.Stats = &github.StatsFile{Version: marketStatsVersion, Size: len(raw), SHA256: catalog.Digest(raw)}
		var update marketStatsUpdate
		err = update.read(index, c.Packages, marketStatsBinding{}, func(github.StatsFile) ([]byte, error) { return raw, nil })
		if err == nil || len(update.values) != emptyCount {
			t.Fatal(value)
		}
	}
	doc.Snapshot = catalog.Digest(nil)
	check(doc)
	doc.Snapshot = index.Snapshot
	doc.Apps[firstIndex].Repository.Owner = wrongMarketOwner
	check(doc)
	doc.Apps = []publishedStats{row, row}
	check(doc)
	doc.Apps = []publishedStats{row}
	doc.Apps[firstIndex].TopicsAt = new(time.Now().UTC().Add(time.Hour))
	check(doc)
}

func TestMarketStatsExtensionMixedFieldAge(t *testing.T) {
	_, row := statsFixture(t)
	now := time.Now().UTC().Truncate(time.Second)
	row.Checked = now.Format(time.RFC3339)
	row.TopicsAt = new(now.Add(-time.Hour))
	row.Language = nil
	older, err := row.observation()
	mustCatalog(t, err)
	latest := older
	latest.Language, latest.LanguageAt = testMarketLanguage, now.Add(-time.Minute)
	latest.Stars, latest.StarsAt = new(int64), latest.LanguageAt
	latest.Topics, latest.TopicsAt = []string{}, latest.LanguageAt
	got := latest.Merge(older)
	if !got.StarsAt.Equal(now) || *got.Stars != testMarketStars || got.Language != testMarketLanguage || got.Topics == nil || len(got.Topics) != emptyCount {
		t.Fatal(got)
	}
}

func TestMarketStatsUpgradeOnUnchangedCommit(t *testing.T) {
	ctx := t.Context()
	r, row := statsFixture(t)
	r.publish(t, row, marketStatsVersion)
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	// Reuse a catalog imported by a client unaware of the extension index.
	a.catalog.reader = r.catalogHTTP
	prior, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	a.catalog.reader = r
	for range sampleCount2 {
		got, err := a.MarketList(ctx, MarketRefresh)
		mustCatalog(t, err)
		stats := got.Items[firstIndex].Stats()
		if got.Binding.Commit != prior.Binding.Commit || r.requests != singleItem || len(stats.Topics) != singleItem || stats.Topics[firstIndex] != marketStatsTopic {
			t.Fatal(stats, r.requests)
		}
	}
}

type rawOnlyMarket struct {
	*statsReader
	api, web int
}

func (r *rawOnlyMarket) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host != githubHost {
		r.api++
		return nil, github.ErrCatalog
	}
	r.web++
	return submissionResponse(fmt.Sprintf(marketBranchPage, store.MarketRepository, store.MarketOwner, github.ProjectCatalog, strings.Repeat(r.sha, shaLength))), nil
}

func TestMarketStatsAndArtworkIndependentWithoutAPI(t *testing.T) {
	ctx := t.Context()
	for _, badStats := range []bool{false, true} {
		for _, badIcons := range []bool{false, true} {
			a, err := Open(ctx, t.TempDir(), true)
			mustCatalog(t, err)
			source, row := statsFixture(t)
			r := &rawOnlyMarket{statsReader: source}
			r.publish(t, row, marketStatsVersion)
			r.singleFileArtwork = true
			valid := r.dataStats
			if badStats {
				r.dataStats = valid[singleItem:]
			}
			if badIcons {
				r.iconErr = context.DeadlineExceeded
			}
			a.catalog.reader = r
			v, err := a.MarketView(ctx, MarketRefresh)
			mustCatalog(t, err)
			if r.api != emptyCount || r.web != marketIdentityAttempts || r.requests != singleItem || r.iconRequests.Load() != singleItem ||
				len(v.Items) != singleItem || (len(v.Icons) == emptyCount) != badIcons || a.statsBinding(ctx).Pending != badStats ||
				(len(v.Items[firstIndex].Stats().Topics) == emptyCount) != badStats {
				t.Fatal(badStats, badIcons, r.api, r.web, r.requests, r.iconRequests.Load(), len(v.Items), len(v.Icons))
			}
			r.dataStats, r.iconErr = valid, nil
			v, err = a.MarketView(ctx, MarketRefresh)
			mustCatalog(t, err)
			wantStats, wantIcons := singleItem, int32(singleItem)
			if badStats {
				wantStats++
			}
			if badIcons {
				wantIcons++
			}
			if r.api != emptyCount || r.web != marketIdentityAttempts+singleItem || len(v.Icons) != singleItem || len(v.Items[firstIndex].Stats().Topics) != singleItem ||
				r.requests != wantStats || r.iconRequests.Load() != wantIcons {
				t.Fatal(badStats, badIcons, r.api, r.web, r.requests, r.iconRequests.Load(), len(v.Icons))
			}
			mustCatalog(t, a.Close())
		}
	}
}

func TestMarketCanonicalNameNeverUsesSubscriptionAPI(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	source, row := statsFixture(t)
	source.publish(t, row, marketStatsVersion)
	source.singleFileArtwork = true
	r := &rawOnlyMarket{statsReader: source}
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	s, err := a.Store.CatalogSource(ctx, v.Binding.ID)
	mustCatalog(t, err)
	c, err := readSnapshot(s)
	mustCatalog(t, err)
	items, err := indexSource(c)
	mustCatalog(t, err)
	s.Name = strings.ToUpper(github.ProjectCatalog)
	mustCatalog(t, a.Store.ReplaceCatalog(ctx, s, items))
	v, err = a.MarketView(ctx, MarketRefresh)
	if err != nil || r.api != emptyCount || v.Binding.Name != github.ProjectCatalog || r.web != marketIdentityAttempts+singleItem {
		t.Fatal(err, r.api, r.web, v.Binding.Name)
	}
}

// Simulate a Raw edge learning about a published file later than the branch.
type recoveringMarket struct {
	*rawOnlyMarket
	missing network.CatalogResource
	index   []byte
	parts   [][]byte
}

func (r *recoveringMarket) CatalogIndex(context.Context, string) ([]byte, error) {
	if r.missing == network.CatalogRootIndex {
		return nil, &network.StatusError{Status: http.StatusNotFound}
	}
	return r.listIndex, nil
}
func (r *recoveringMarket) Index(context.Context, string) ([]byte, error) {
	if r.missing == network.CatalogIconIndex || r.singleFileArtwork {
		return nil, &network.StatusError{Status: http.StatusNotFound}
	}
	return r.index, nil
}
func (r *recoveringMarket) IconPart(_ context.Context, _ string, n int, digest string) ([]byte, error) {
	if catalog.Digest(r.parts[n]) != digest {
		return nil, network.ErrMarketFile
	}
	return r.parts[n], nil
}

func TestMarketEmptyArtworkRetriesAndKeepsPreviousPack(t *testing.T) {
	ctx := t.Context()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	r := &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src}, missing: network.CatalogIconIndex}
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	refresh := func() CatalogView {
		t.Helper()
		v, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		return v
	}
	first := refresh()
	if len(first.Icons) == emptyCount {
		t.Fatal(first.Binding.Commit)
	}
	icons := src.icons
	src.sha, src.icons = nextHashChar, nil
	missing := refresh()
	var cached marketIconCache
	mustCatalog(t, a.Store.Get(ctx, marketIconCacheKey, &cached))
	if cached.Commit != first.Binding.Commit || !bytes.Equal(cached.Data, icons) || len(missing.Icons) == emptyCount {
		t.Error(cached.Commit, len(cached.Data), len(missing.Icons))
	}
	// An older client may already have persisted the temporary double 404.
	mustCatalog(t, a.Store.Put(ctx, marketIconCacheKey, marketIconCache{Commit: missing.Binding.Commit}))
	src.icons = icons
	repaired := refresh()
	if repaired.Binding.Commit != missing.Binding.Commit || len(repaired.Icons) == emptyCount {
		t.Fatal(repaired.Binding.Commit, len(repaired.Icons))
	}
}

const mixedMarketDescriptors = `"icons":%s,"listings":{"size":"invalid"},` + testStatsField

func TestMarketIndependentDescriptors(t *testing.T) {
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	descriptor, err := json.Marshal(github.MarketFile{Version: marketIndexVersion, Size: len(src.icons), SHA256: catalog.Digest(src.icons)})
	mustCatalog(t, err)
	commit := strings.Repeat(src.sha, shaLength)
	index := bytes.Replace(src.listIndex, []byte(testStatsField), fmt.Appendf(nil, mixedMarketDescriptors, descriptor), singleItem)
	reader := fixtureReader(src)
	reader.Proof = publicationProof(github.CatalogFile{CatalogBinding: github.CatalogBinding{Commit: commit}, CatalogIndex: index}, catalog.Digest(src.data))
	if reader.Proof.IconsIndex != nil {
		t.Fatal(reader.Proof.IconsIndex)
	}
	if _, err := reader.MarketListings(t.Context(), commit); !errors.Is(err, github.ErrCatalog) {
		t.Error(err)
	}
	if data, err := reader.MarketIcons(t.Context(), commit); err != nil || !bytes.Equal(data, src.icons) {
		t.Fatal(err, len(data))
	}
	// Keep valid JSON and the exact declared length, changing only the hash.
	src.icons = bytes.Replace(src.icons, []byte(row.ID), []byte(strings.ToUpper(row.ID)), singleItem)
	if _, err := reader.MarketIcons(t.Context(), commit); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
}

func TestMarketRecoversUnmarkedIndexProof(t *testing.T) {
	ctx := t.Context()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	descriptor, err := json.Marshal(github.MarketFile{Version: marketIndexVersion, Size: len(src.icons), SHA256: catalog.Digest(src.icons)})
	mustCatalog(t, err)
	src.listIndex = bytes.Replace(src.listIndex, []byte(testStatsField), fmt.Appendf(nil, testIconField, descriptor), singleItem)
	r := &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src}, missing: network.CatalogRootIndex}
	r.singleFileArtwork = true
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	first, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	r.missing = network.CatalogIconIndex
	original := src.listIndex
	src.listIndex = bytes.Replace(original, []byte(first.Binding.Hash), []byte(catalog.Digest(nil)), singleItem)
	conflict, err := a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, catalog.ErrChanged) || !conflict.Binding.Success.Equal(first.Binding.Success) || conflict.Binding.Hash != first.Binding.Hash {
		t.Fatal(err, conflict.Binding.Success, conflict.Binding.Hash)
	}
	src.listIndex = original
	next, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	proof, err := a.marketProof(ctx, next.Binding.Commit)
	mustCatalog(t, err)
	if first.Binding.Commit != next.Binding.Commit || proof.Commit != next.Binding.Commit || proof.Icons == nil ||
		proof.Icons.Verify(src.icons) != nil || len(next.Items[firstIndex].Stats().Topics) == emptyCount {
		t.Fatal(proof, next.Binding.Commit)
	}
}

func TestMarketTemporaryMissingIndexRepairsAfterRestart(t *testing.T) {
	for _, kind := range []network.CatalogResource{network.CatalogRootIndex, network.CatalogIconIndex} {
		t.Run(string(kind), func(t *testing.T) {
			ctx, dir := t.Context(), t.TempDir()
			src, row := statsFixture(t)
			src.publish(t, row, marketStatsVersion)
			var full catalog.IconPack
			mustCatalog(t, json.Unmarshal(src.icons, &full))
			padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
			r := &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src}, missing: kind,
				index: marketPartIndex(t, full, padding, src.icons), parts: [][]byte{padding, src.icons}}
			legacy := full
			legacy.Icons = []catalog.ProjectIcon{}
			var err error
			src.icons, err = json.Marshal(legacy)
			mustCatalog(t, err)
			refresh := func() CatalogView {
				a, e := Open(ctx, dir, true)
				mustCatalog(t, e)
				a.catalog.reader = r
				v, e := a.MarketView(ctx, MarketRefresh)
				mustCatalog(t, e)
				mustCatalog(t, a.Close())
				return v
			}
			first := refresh()
			if len(first.Items) != singleItem || (len(first.Icons) == emptyCount) != (kind == network.CatalogIconIndex) ||
				(len(first.Items[firstIndex].Stats().Topics) == emptyCount) != (kind == network.CatalogRootIndex) {
				t.Fatal(kind, len(first.Items), len(first.Icons))
			}
			r.missing = emptyString
			repaired := refresh()
			if r.api != emptyCount || first.Binding.Commit != repaired.Binding.Commit || len(repaired.Icons) != singleItem ||
				len(repaired.Items[firstIndex].Stats().Topics) != singleItem || r.requests != singleItem {
				t.Fatal(kind, r.api, r.requests, len(repaired.Icons))
			}
		})
	}
}

const (
	testTreeRef           = `"refInfo":`
	testTreeMarker        = `"tree":{"items":[{"name":"catalog-index.sha256-%[1]s","path":"catalog-index.sha256-%[1]s","contentType":"file"}]},` + testTreeRef
	testStatsField        = `"stats":`
	testUnknownStatsField = `"unknown_stats":`
	testIconField         = `"icons":%s,` + testStatsField
	testPackFields        = `"icons_index":%s,` + testIconField
)

// Missing the first index must not permanently lose the other descriptors
// when a subsequent check reuses the base snapshot and only updates metadata.
type proofRecoveryReader struct {
	*recoveringMarket
	rootCalls, iconCalls int
	corruptRoot          bool
}

func (r *proofRecoveryReader) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host != githubHost || !network.IsMarketRequest(req.Context()) {
		return nil, github.ErrCatalog
	}
	page := fmt.Sprintf(marketBranchPage, store.MarketRepository, store.MarketOwner, github.ProjectCatalog, strings.Repeat(r.sha, shaLength))
	marker := fmt.Sprintf(testTreeMarker, catalog.Digest(r.listIndex))
	return submissionResponse(strings.Replace(page, testTreeRef, marker, singleItem)), nil
}

func (r *proofRecoveryReader) Metadata(ctx context.Context, commit string, kind network.CatalogResource, digest string) ([]byte, error) {
	if !network.IsMarketRequest(ctx) || commit != strings.Repeat(r.sha, shaLength) {
		return nil, github.ErrCatalog
	}
	var data []byte
	switch kind {
	case network.CatalogRootIndex:
		r.rootCalls++
		if r.rootCalls == singleItem {
			return nil, network.TLSTimeout
		}
		data = r.listIndex
		if r.corruptRoot {
			data = data[singleItem:]
		}
	case network.CatalogLegacyIcons:
		r.iconCalls++
		data = r.icons
	case network.CatalogStats:
		data = r.dataStats
	default:
		return nil, github.ErrCatalog
	}
	if digest != catalog.Digest(data) {
		return nil, network.ErrMarketFile
	}
	return data, nil
}

func TestMarketRejectsCorruptRootOnSameCommit(t *testing.T) {
	ctx := t.Context()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	r := &proofRecoveryReader{recoveringMarket: &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src}, missing: network.CatalogIconIndex}}
	r.iconErr = network.TLSTimeout
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	first, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	rejectCorruptRoot := func(prior CatalogView) {
		t.Helper()
		calls := r.rootCalls
		r.corruptRoot = true
		next, err := a.MarketView(ctx, MarketRefresh)
		if !errors.Is(err, network.ErrMarketFile) || r.rootCalls != calls+singleItem ||
			next.Binding.Reason == emptyString || !next.Binding.Success.Equal(prior.Binding.Success) ||
			next.Binding.Hash != prior.Binding.Hash || len(next.Items) != singleItem {
			t.Fatal(err, r.rootCalls, next.Binding.Reason, next.Binding.Success, len(next.Items))
		}
		r.corruptRoot = false
	}
	rejectCorruptRoot(first)
	recovered, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if recovered.Binding.Reason != emptyString || r.rootCalls != sampleCount3 || len(recovered.Items) != singleItem || len(recovered.Items[firstIndex].Stats().Topics) == emptyCount {
		t.Fatal(recovered.Binding.Reason, r.rootCalls)
	}
	// A previous run may have persisted the proof but not the stats binding.
	mustCatalog(t, a.Store.Put(ctx, marketStatsIndexKey, marketStatsBinding{}))
	rejectCorruptRoot(recovered)
}

func singlePackReader(t *testing.T) *proofRecoveryReader {
	t.Helper()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	return describeSinglePack(t, src)
}

func describeSinglePack(t *testing.T, src *statsReader) *proofRecoveryReader {
	t.Helper()
	src.icons = append(src.icons, samplePadding...)
	descriptor, err := json.Marshal(github.MarketFile{Version: marketIndexVersion, Size: len(src.icons), SHA256: catalog.Digest(src.icons)})
	mustCatalog(t, err)
	src.listIndex = bytes.Replace(src.listIndex, []byte(testStatsField), fmt.Appendf(nil, testIconField, descriptor), singleItem)
	return &proofRecoveryReader{recoveringMarket: &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src}, missing: network.CatalogIconIndex}}
}

// Keep the JSON, snapshot and declared length valid, changing only its digest.
func changedPack(data []byte) []byte {
	return append([]byte(samplePadding), data[:len(data)-singleItem]...)
}

func TestMarketRejectsConflictingCachedPack(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := singlePackReader(t)
	valid := r.icons
	r.icons = changedPack(valid)
	open := func() *App {
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		a.catalog.reader = r
		return a
	}
	a := open()
	first, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(first.Icons) != singleItem || first.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(first.Binding.Commit)
	}
	// The official root recovers. Both the legacy cache and the new
	// download conflict with its single-file descriptor.
	refresh, err := a.MarketList(ctx, MarketRefresh)
	mustCatalog(t, err)
	ready := a.AwaitMarketArtwork(ctx, &refresh)
	if refresh.ArtworkRevocations != first.ArtworkRevocations+singleItem ||
		ready != nil || len(refresh.Icons) != emptyCount || r.iconCalls != singleItem {
		t.Error(ready != nil, len(refresh.Icons), r.iconCalls)
	}
	check := func(a *App) {
		t.Helper()
		v, err := a.MarketView(ctx, MarketCached)
		mustCatalog(t, err)
		if len(v.Icons) != emptyCount || v.Items[firstIndex].Market.ID != emptyString || a.catalog.artwork.matches(v.Binding, a.Store.ArtworkRevision()) {
			t.Error(len(v.Icons), v.Items[firstIndex].Market.ID)
		}
	}
	check(a)
	mustCatalog(t, a.Close())
	a = open()
	defer a.Close()
	check(a)
	r.icons = valid
	recovered, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(recovered.Icons) != singleItem || recovered.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(recovered.Binding.Commit)
	}
}

type refreshingPackReader struct {
	*proofRecoveryReader
	refresh func() error
}

func (r *refreshingPackReader) RawCatalog(ctx context.Context, name, commit string, kind network.CatalogResource) (*http.Response, error) {
	if kind == network.CatalogLegacyIcons {
		// Publish the recovered root between starting the old Raw request
		// and returning its bytes, without relying on goroutine timing.
		if err := r.refresh(); err != nil {
			return nil, err
		}
	}
	return r.proofRecoveryReader.RawCatalog(ctx, name, commit, kind)
}

func TestMarketRejectsLateUnverifiedPack(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := &refreshingPackReader{proofRecoveryReader: singlePackReader(t)}
	r.icons = changedPack(r.icons)
	a.catalog.reader = r
	mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
	source, err := a.Store.CatalogSource(ctx)
	mustCatalog(t, err)
	r.refresh = func() error { return a.RefreshCatalog(ctx, true, source.ID) }
	v, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	proof, err := a.marketProof(ctx, source.Commit)
	mustCatalog(t, err)
	if proof.Icons == nil || len(v.Icons) != emptyCount || a.Store.ArtworkRevision() != emptyCount || a.catalog.artwork != nil {
		t.Fatal(proof.Icons, len(v.Icons), a.Store.ArtworkRevision())
	}
}

func TestMarketSeedRejectsChangedSinglePack(t *testing.T) {
	ctx := t.Context()
	r := singlePackReader(t)
	r.rootCalls = singleItem
	data, err := PrepareMarketSeed(ctx, fixtureReader(r))
	mustCatalog(t, err)
	checkRejectedSeedArtwork(t, data, seedIcons, changedPack(r.icons), network.ErrMarketFile)
}

func checkRejectedSeedArtwork(t *testing.T, data []byte, name string, replacement []byte, want error) {
	t.Helper()
	data = replaceSeedEntry(t, data, name, replacement)
	if err := ValidateMarketSeed(data); !errors.Is(err, want) {
		t.Error(name, err)
	}
	checkRejectedSeedImport(t, data, false)
	checkRejectedSeedImport(t, data, true)
}

func replaceSeedEntry(t *testing.T, data []byte, name string, replacement []byte) []byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	mustCatalog(t, err)
	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	for _, f := range z.File {
		if f.Name != name {
			mustCatalog(t, out.Copy(f))
			continue
		}
		if replacement == nil {
			continue
		}
		w, err := out.Create(name)
		mustCatalog(t, err)
		_, err = w.Write(replacement)
		mustCatalog(t, err)
	}
	mustCatalog(t, out.Close())
	return buf.Bytes()
}

func checkRejectedSeedImport(t *testing.T, data []byte, upgrade bool) {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	if upgrade {
		// The previous client committed the list without a root index.
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		r := partitionedPackReader(t)
		r.missing, r.singleFileArtwork = network.CatalogRootIndex, true
		a.catalog.reader = r
		mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
		mustCatalog(t, a.Close())
	}
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
	v, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	if a.AwaitMarketArtwork(ctx, &v) != nil || len(v.Items) != singleItem || offline.calls.Load() != emptyCount {
		t.Error(upgrade, v.Binding.Commit, offline.calls.Load())
	}
}

func partitionedPackReader(t *testing.T) *recoveringMarket {
	t.Helper()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	src.icons = append(src.icons, samplePadding...)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(src.icons, &pack))
	padding := bytes.Repeat([]byte(samplePadding), catalog.IconPartBytes)
	r := &recoveringMarket{rawOnlyMarket: &rawOnlyMarket{statsReader: src},
		index: marketPartIndex(t, pack, padding, src.icons), parts: [][]byte{padding, src.icons}}
	describe := func(data []byte) []byte {
		t.Helper()
		b, err := json.Marshal(github.MarketFile{Version: marketIndexVersion, Size: len(data), SHA256: catalog.Digest(data)})
		mustCatalog(t, err)
		return b
	}
	fields := fmt.Appendf(nil, testPackFields, describe(r.index), describe(src.icons))
	src.listIndex = bytes.Replace(src.listIndex, []byte(testStatsField), fields, singleItem)
	return r
}

func TestMarketSeedKeepsAssembledPackWithCompatibilityDigest(t *testing.T) {
	r := partitionedPackReader(t)
	data, err := PrepareMarketSeed(t.Context(), fixtureReader(r))
	mustCatalog(t, err)
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	mustCatalog(t, err)
	art, err := readSeedFile(z, seedIcons, catalog.MaxIconsBytes)
	mustCatalog(t, err)
	if !bytes.Equal(art, append(bytes.Clone(r.parts[firstIndex]), r.icons...)) {
		t.Fatal(len(art))
	}
	checkRejectedSeedArtwork(t, data, seedIcons, changedPack(art), catalog.ErrChanged)
	checkRejectedSeedArtwork(t, data, seedIconIndex, append(r.index, samplePadding...), network.ErrMarketFile)
	checkRejectedSeedArtwork(t, data, seedIconIndex, nil, fs.ErrNotExist)
}

func TestMarketPartitionedCacheAfterRestart(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := partitionedPackReader(t)
	data, err := PrepareMarketSeed(ctx, fixtureReader(r))
	mustCatalog(t, err)
	offline := new(offlineMarket)
	a, err := Open(ctx, dir, false)
	mustCatalog(t, err)
	a.catalog.reader = offline
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
	first, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if len(first.Icons) != singleItem || first.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(first.Binding.Commit)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = offline
	view, err := a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if len(view.Icons) != singleItem || view.Items[firstIndex].Market.ID == emptyString {
		t.Fatal(view.Binding.Commit)
	}
	var cache marketIconCache
	mustCatalog(t, a.Store.Get(ctx, marketIconCacheKey, &cache))
	if !bytes.Equal(cache.Index, r.index) {
		t.Fatal(len(cache.Index))
	}
	cache.Data = changedPack(cache.Data)
	mustCatalog(t, a.Store.Put(ctx, marketIconCacheKey, cache))
	view, err = a.MarketView(ctx, MarketCached)
	mustCatalog(t, err)
	if len(view.Icons) != emptyCount || view.Items[firstIndex].Market.ID != emptyString || offline.calls.Load() != emptyCount {
		t.Fatal(view.Binding.Commit, offline.calls.Load())
	}
}

func TestMarketRecoversPartitionedProof(t *testing.T) {
	for _, compatibility := range []bool{true, false} {
		ctx := t.Context()
		r := partitionedPackReader(t)
		r.missing = network.CatalogRootIndex
		r.singleFileArtwork = compatibility
		validIndex, validPack := r.index, r.icons
		r.icons = changedPack(validPack)
		if !compatibility {
			var pack catalog.IconPack
			mustCatalog(t, json.Unmarshal(r.icons, &pack))
			r.parts[singleItem] = r.icons
			r.index = marketPartIndex(t, pack, r.parts[firstIndex], r.icons)
		}
		a, err := Open(ctx, t.TempDir(), true)
		mustCatalog(t, err)
		a.catalog.reader = r
		if compatibility {
			first, err := a.MarketView(ctx, MarketRefresh)
			mustCatalog(t, err)
			if first.Items[firstIndex].Market.ID == emptyString {
				t.Fatal(first.Binding.Commit)
			}
		} else {
			// Only the old partition index has been read so far.
			mustCatalog(t, a.bindMarket(ctx, MarketRefresh))
		}
		r.missing = emptyString
		v, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		if len(v.Icons) != emptyCount || v.Items[firstIndex].Market.ID != emptyString {
			t.Error(compatibility, len(v.Icons), v.Items[firstIndex].Market.ID)
		}
		r.index, r.icons, r.parts[singleItem], r.singleFileArtwork = validIndex, validPack, validPack, false
		fresh, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		if len(fresh.Icons) != singleItem || fresh.Items[firstIndex].Market.ID == emptyString {
			t.Error(compatibility, fresh.Binding.Commit)
		}
		mustCatalog(t, a.Close())
	}
}

func TestMarketDesktopQueueRejectsRevokedDigest(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := singlePackReader(t)
	old, _, sum := marketChecksumReader(t)
	r.icons = old.icons
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	c := CatalogChoice{SourceID: v.Binding.ID, Snapshot: v.Binding.Hash, Commit: v.Binding.Commit, PackageID: p.ID, Hash: p.Hash()}
	plan, err := a.PreviewMarketDownload(ctx, c)
	mustCatalog(t, err)
	queued, err := a.EnqueueMarket(ctx, plan, []int64{plan.Files[firstIndex].Asset.ID}, t.TempDir(), MarketDownload)
	mustCatalog(t, err)
	task := queued.Added[firstIndex]
	if task.ExpectedSHA256 != sum || task.Resource.SHA256 != emptyString {
		t.Fatal(task)
	}
	mustCatalog(t, a.checkDesktopCatalogTask(ctx, task))
	mustCatalog(t, a.RefreshCatalog(ctx, true, c.SourceID))
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	if startup := a.Downloads.StartupTasks(); len(startup) != singleItem || startup[firstIndex].ID != task.ID {
		t.Fatal(startup)
	}
	// Stop on resolving so even a missing admission check cannot send a request.
	for _, prepare := range []func(context.Context, string, func(downloader.Task)) func() error{
		a.Downloads.PrepareQueued, a.Downloads.PrepareQueued, a.Downloads.PrepareRestartQueued,
	} {
		work, cancel := context.WithCancel(ctx)
		run := prepare(work, task.ID, func(downloader.Task) { cancel() })
		err := run()
		cancel()
		saved := a.Downloads.Tasks()[firstIndex]
		if !errors.Is(err, downloader.ErrAssetChanged) || saved.State != downloader.StateFailed ||
			saved.ResumeOnStartup || saved.Generation != task.Generation || offline.calls.Load() != emptyCount {
			t.Fatal(err, saved.State, saved.Generation, offline.calls.Load())
		}
	}
	rel := plan.release()
	rel.Provider, rel.PublishedAt, rel.FetchedAt = sourceOfficialAPI, plan.PublishedAt, time.Now()
	asset := plan.Files[firstIndex].Asset
	asset.State, asset.Digest = marketUploaded, marketDigestPrefix+sum
	rel.Assets = []github.Asset{asset}
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, plan.RepoID, rel, rel.Tag, false))
	mustCatalog(t, a.checkDesktopCatalogTask(ctx, task))
	s, err := a.Store.CatalogSource(ctx, c.SourceID)
	mustCatalog(t, err)
	mustCatalog(t, a.Store.RemoveCatalog(ctx, s))
	mustCatalog(t, a.checkDesktopCatalogTask(ctx, task))
}

func TestMarketRejectsRevokedPlanDigest(t *testing.T) {
	ctx := t.Context()
	r := singlePackReader(t)
	old, _, sum := marketChecksumReader(t)
	r.icons = old.icons
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	a.GitHub.Account, a.GitHub.HTTP = nil, &marketTransport{}
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	file := plan.Files[firstIndex]
	if file.Expected != sum {
		t.Fatal(file)
	}
	queued, err := a.EnqueueMarket(ctx, plan, []int64{file.Asset.ID}, t.TempDir(), MarketDownload)
	mustCatalog(t, err)
	task := queued.Added[firstIndex]
	a.Downloads.Shutdown()
	a.Downloads, err = downloader.New(ctx, a.Store, a.GitHub.HTTP.(*marketTransport))
	mustCatalog(t, err)
	mustCatalog(t, a.CheckMarketResume(ctx, plan, file.Asset.ID, task.ID))
	task = a.Downloads.Tasks()[firstIndex]
	mustCatalog(t, a.CheckMobileTransfer(ctx, task))
	view, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	fresh, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if fresh.Files[firstIndex].Expected != emptyString {
		t.Fatal(fresh.Files)
	}
	if err = a.CheckMarketResume(ctx, plan, file.Asset.ID, task.ID); !errors.Is(err, catalog.ErrChanged) {
		t.Error(err)
	}
	pick := downloader.Selection{Resource: task.Resource, Name: file.Asset.Name}
	if err = a.CheckMobileTransfer(ctx, task); !errors.Is(err, downloader.ErrAssetChanged) {
		t.Error(err)
	}
	for _, expected := range []string{sum, emptyString} {
		oldPick := pick
		oldPick.ExpectedSHA256 = expected
		displayed := &v
		if expected != emptyString {
			// The library may have refreshed while the inspector kept the old file.
			displayed = &view
		}
		result, err := a.EnqueueRelease(ctx, t.TempDir(), []downloader.Selection{oldPick}, displayed)
		if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount || len(result.Failed) != singleItem {
			t.Error(expected, err, len(result.Added), len(result.Failed))
		}
	}
	if err = a.CheckSnapshotResume(ctx, &view, pick, task.ID); !errors.Is(err, downloader.ErrAssetChanged) {
		t.Error(err)
	}
	result, err := a.EnqueueMarket(ctx, plan, []int64{file.Asset.ID}, t.TempDir(), MarketDownload)
	if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount {
		t.Fatal(err, len(result.Added))
	}
	// Matching official evidence can independently confirm the original bytes.
	rel := plan.release()
	rel.Provider, rel.PublishedAt, rel.FetchedAt = sourceOfficialAPI, plan.PublishedAt, time.Now()
	file.Asset.State, file.Asset.Digest = marketUploaded, marketDigestPrefix+sum
	rel.Assets = []github.Asset{file.Asset}
	mustCatalog(t, a.GitHub.SaveRepositoryRelease(ctx, plan.RepoID, rel, rel.Tag, false))
	mustCatalog(t, a.CheckMobileTransfer(ctx, task))
	mustCatalog(t, a.CheckSnapshotResume(ctx, &v, pick, task.ID))
}

func TestMarketRejectsRevokedSnapshotFileWithoutDigest(t *testing.T) {
	ctx := t.Context()
	r := singlePackReader(t)
	old, _, _ := marketChecksumReader(t)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(old.icons, &pack))
	info := &pack.Apps[firstIndex]
	info.Assets = append(info.Assets, catalog.Asset{ID: catalogReplacement, Name: testMarketExtra, Size: singleItem})
	var err error
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	a.GitHub.Account, a.GitHub.HTTP = nil, &marketTransport{}
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	file := plan.Files[secondIndex]
	if file.Expected != emptyString || file.Asset.Name != testMarketExtra {
		t.Fatal(file)
	}
	_, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	fresh, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	if len(fresh.Files) != singleItem || fresh.Files[firstIndex].Asset.ID == file.Asset.ID {
		t.Fatal(fresh.Files)
	}
	result, err := a.EnqueueMarket(ctx, plan, []int64{file.Asset.ID}, t.TempDir(), MarketDownload)
	if !errors.Is(err, catalog.ErrChanged) || len(result.Added) != emptyCount {
		t.Fatal(err, len(result.Added))
	}
}

func TestMarketRejectedArtworkDoesNotReturn(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := singlePackReader(t)
	r.icons = changedPack(r.icons)
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	a.catalog.reader = r
	first, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	rejected, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(first.Icons) != singleItem || len(rejected.Icons) != emptyCount {
		t.Fatal(len(first.Icons), len(rejected.Icons))
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	r.sha = nextHashChar
	next, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if next.Binding.Commit == first.Binding.Commit || len(next.Icons) != emptyCount {
		t.Fatal(next.Binding.Commit, len(next.Icons))
	}
}

func TestMarketAsyncRejectionClearsMountedSnapshot(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := conflictingStatsReader(t)
	r.listIndex = bytes.Replace(r.listIndex, []byte(testStatsField), []byte(testUnknownStatsField), singleItem)
	a.catalog.reader = r
	view, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(view.Icons) != singleItem || view.Items[firstIndex].Stats().Language != marketStatsLang {
		t.Fatal(view.Items[firstIndex].Stats())
	}
	// A list can already be mounted when the optional cache read rejects
	// its pack. The completion must carry the removal even without a replacement.
	done := make(chan struct{})
	view.ArtworkReady = done
	proof, err := a.artworkProof(ctx, view.Binding)
	mustCatalog(t, err)
	mustCatalog(t, a.discardArtwork(ctx, view.Binding, a.Store.ArtworkRevision(), proof))
	close(done)
	next := a.AwaitMarketArtwork(ctx, &view)
	if next == nil || next.ArtworkRevocations == view.ArtworkRevocations || len(next.Icons) != emptyCount ||
		next.Items[firstIndex].Stats().Language != emptyString || next.Items[firstIndex].Market.Release != nil ||
		view.Items[firstIndex].Stats().Language != marketStatsLang {
		t.Fatal(next)
	}
}

func TestMarketRejectedArtworkStats(t *testing.T) {
	for _, independent := range []bool{true, false} {
		checkRejectedArtworkStats(t, independent)
	}
}

func checkRejectedArtworkStats(t *testing.T, independent bool) {
	t.Helper()
	ctx := t.Context()
	r := singlePackReader(t)
	if !independent {
		// An older root can authenticate the icon pack without publishing stats.
		r.listIndex = bytes.Replace(r.listIndex, []byte(testStatsField), []byte(testUnknownStatsField), singleItem)
	}
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	info := &pack.Apps[firstIndex]
	info.Stars, info.Language = new(int64), marketStatsLang
	var err error
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if stats := v.Items[firstIndex].Stats(); stats.Language != marketStatsLang {
		t.Fatal(stats)
	}
	for _, mode := range []MarketLoad{MarketRefresh, MarketCached} {
		v, err = a.MarketView(ctx, mode)
		mustCatalog(t, err)
		stats := v.Items[firstIndex].Stats()
		if len(v.Icons) != emptyCount || independent && (stats.Stars == nil || *stats.Stars != testMarketStars || stats.Language != testMarketLanguage || len(stats.Topics) != singleItem) ||
			!independent && (stats.Stars != nil || stats.Language != emptyString || stats.Topics != nil) {
			t.Error(independent, mode, stats)
		}
	}
}

const (
	testSeedCheckpoint    = "authenticated seed checkpoint"
	testEarlierCheckpoint = "earlier checkpoint"
)

func TestMarketSeedPromotesSignedArchive(t *testing.T) {
	ctx := t.Context()
	r := singlePackReader(t)
	r.rootCalls = singleItem
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	s := v.Binding
	proof, err := a.marketProof(ctx, s.Commit)
	mustCatalog(t, err)
	saved, err := a.marketRelease(ctx)
	mustCatalog(t, err)
	if proof.Commit != s.Commit || saved.Head != emptyString || a.statsBinding(ctx).Pending {
		t.Fatal(proof, saved.Head)
	}
	// Exercise the post-verification persistence boundary. Signature checks
	// are covered with a disposable signing key in TestMarketSignedDiscovery.
	p := CatalogPreview{binding: s, proof: proof}
	p.binding.MarketProof, err = json.Marshal(proof)
	mustCatalog(t, err)
	p.binding.MarketRelease = &store.MarketRelease{Commit: s.Commit, Head: testSeedCheckpoint, Index: r.listIndex}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	mustCatalog(t, a.acceptSeedMetadataLocked(ctx, &s, p, proof, saved))
	mustCatalog(t, a.Store.Get(ctx, store.MarketReleaseKey, &saved))
	if saved.Head != testSeedCheckpoint || saved.Commit != s.Commit || !bytes.Equal(saved.Index, r.listIndex) {
		t.Fatal(saved.Head)
	}
	p.binding.Generation = s.Generation
	p.binding.MarketRelease.Head = testEarlierCheckpoint
	mustCatalog(t, a.acceptSeedMetadataLocked(ctx, &s, p, proof, saved))
	mustCatalog(t, a.Store.Get(ctx, store.MarketReleaseKey, &saved))
	if saved.Head != testSeedCheckpoint {
		t.Fatal(saved.Head)
	}
}

func TestMarketSeedRepairsPendingStatsOffline(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	src.singleFileArtwork = true
	data, err := PrepareMarketSeed(ctx, fixtureReader(src))
	mustCatalog(t, err)
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	src.dataStats = src.dataStats[singleItem:]
	a.catalog.reader = src
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if b := a.statsBinding(ctx); !b.Pending || b.Commit != v.Binding.Commit {
		t.Fatal(b)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
	v, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	if stats := v.Items[firstIndex].Stats(); stats.Language != testMarketLanguage ||
		len(stats.Topics) != singleItem || a.statsBinding(ctx).Pending || offline.calls.Load() != emptyCount {
		t.Fatal(stats, a.statsBinding(ctx), offline.calls.Load())
	}
}

func TestMarketSeedAfterRefreshTimeout(t *testing.T) {
	ctx := t.Context()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	old, _, sum := marketChecksumReader(t)
	var pack, withFiles catalog.IconPack
	mustCatalog(t, json.Unmarshal(src.icons, &pack))
	mustCatalog(t, json.Unmarshal(old.icons, &withFiles))
	pack.Apps = withFiles.Apps
	var err error
	src.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	seed := describeSinglePack(t, src)
	seed.rootCalls = singleItem
	data, err := PrepareMarketSeed(ctx, fixtureReader(seed))
	mustCatalog(t, err)
	for _, cold := range []bool{false, true} {
		dir := t.TempDir()
		a, err := OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		a.catalog.reader = old
		v, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		s := v.Binding
		p := v.Items[firstIndex].Package
		c := CatalogChoice{SourceID: s.ID, PackageID: p.ID, Hash: p.Hash(), Commit: s.Commit, Snapshot: s.Hash}
		plan, err := a.PreviewMarketDownload(ctx, c)
		mustCatalog(t, err)
		items, err := plan.selections([]int64{plan.Files[firstIndex].Asset.ID})
		mustCatalog(t, err)
		pick := items[firstIndex]
		if pick.ExpectedSHA256 != sum {
			t.Fatal(pick)
		}
		s.Reason = context.DeadlineExceeded.Error()
		mustCatalog(t, a.Store.CheckCatalog(ctx, s))
		mustCatalog(t, a.Close())
		a, err = OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		offline := new(offlineMarket)
		a.catalog.reader = offline
		a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
		if cold {
			task := downloader.Task{State: downloader.StatePaused, Resource: pick.Resource, ExpectedSHA256: sum, CatalogOrigin: pick.CatalogOrigin}
			if err := a.CheckMobileTransfer(ctx, task); err != nil {
				t.Error(err)
			}
		}
		v, err = a.MarketView(ctx, MarketStart)
		mustCatalog(t, err)
		if len(v.Icons) != singleItem || v.Binding.Reason != s.Reason || offline.calls.Load() != emptyCount {
			t.Error(cold, len(v.Icons), v.Binding.Reason, offline.calls.Load())
		}
		mustCatalog(t, a.Close())
	}
}

func TestMarketUpgradeRestoresSeedMetadata(t *testing.T) {
	ctx := t.Context()
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(src.icons, &pack))
	pack.Apps[firstIndex].Language = marketStatsLang
	var err error
	src.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	seed := describeSinglePack(t, src)
	seed.rootCalls = singleItem
	data, err := PrepareMarketSeed(ctx, fixtureReader(seed))
	mustCatalog(t, err)
	for _, cached := range []bool{true, false} {
		dir := t.TempDir()
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		prior := partitionedPackReader(t)
		prior.missing, prior.singleFileArtwork = network.CatalogRootIndex, true
		old, _, sum := marketChecksumReader(t)
		prior.icons = old.icons
		a.catalog.reader = prior
		if cached {
			_, err = a.MarketView(ctx, MarketRefresh)
		} else {
			err = a.bindMarket(ctx, MarketRefresh)
		}
		mustCatalog(t, err)
		mustCatalog(t, a.Close())
		offline := new(offlineMarket)
		for _, mode := range []MarketLoad{MarketStart, MarketCached} {
			a, err = Open(ctx, dir, false)
			mustCatalog(t, err)
			a.catalog.reader = offline
			if mode == MarketStart {
				a.SetMarketSeed(fstest.MapFS{MarketSeedFile: {Data: data}})
			}
			v, err := a.MarketView(ctx, mode)
			mustCatalog(t, err)
			proof, err := a.marketProof(ctx, v.Binding.Commit)
			mustCatalog(t, err)
			item := v.Items[firstIndex]
			p := item.Package
			choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
			plan, err := a.PreviewMarketDownload(ctx, choice)
			mustCatalog(t, err)
			if proof.Icons == nil || proof.Icons.Verify(src.icons) != nil || len(v.Icons) != singleItem ||
				plan.Files[firstIndex].Expected == sum || offline.calls.Load() != emptyCount {
				t.Error(cached, mode, proof, len(v.Icons), plan.Files[firstIndex].Expected, offline.calls.Load())
			}
			if stats := item.Stats(); stats.Language != testMarketLanguage || len(stats.Topics) != singleItem || !a.independentMarketStats(ctx, v.Binding) {
				t.Error(cached, mode, stats)
			}
			mustCatalog(t, a.Close())
		}
	}
}

func TestMobileColdMarketResume(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	r, _, sum := marketChecksumReader(t)
	a.catalog.reader = r
	v, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	p := v.Items[firstIndex].Package
	choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
	plan, err := a.PreviewMarketDownload(ctx, choice)
	mustCatalog(t, err)
	items, err := plan.selections([]int64{plan.Files[firstIndex].Asset.ID})
	mustCatalog(t, err)
	item := items[firstIndex]
	if item.ExpectedSHA256 != sum || item.Resource.SHA256 != emptyString {
		t.Fatal(item)
	}
	task := downloader.Task{Resource: item.Resource, ExpectedSHA256: sum, CatalogOrigin: item.CatalogOrigin, State: downloader.StatePaused}
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	offline := new(offlineMarket)
	a.catalog.reader = offline
	mustCatalog(t, a.CheckMobileTransfer(ctx, task))
	task.ExpectedSHA256 = catalog.Digest(nil)
	if err := a.CheckMobileTransfer(ctx, task); !errors.Is(err, downloader.ErrAssetChanged) || offline.calls.Load() != emptyCount {
		t.Fatal(err, offline.calls.Load())
	}
}

func conflictingStatsReader(t *testing.T) *proofRecoveryReader {
	t.Helper()
	r := singlePackReader(t)
	var pack catalog.IconPack
	mustCatalog(t, json.Unmarshal(r.icons, &pack))
	info := &pack.Apps[firstIndex]
	at, err := time.Parse(time.RFC3339, info.Checked)
	mustCatalog(t, err)
	info.Checked = at.Add(time.Hour).UTC().Format(time.RFC3339)
	info.Stars, info.Language = new(int64), marketStatsLang
	r.icons, err = json.Marshal(pack)
	mustCatalog(t, err)
	return r
}

func TestMarketBackgroundRecoveryInvalidatesArtwork(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := conflictingStatsReader(t)
	r.listIndex = bytes.Replace(r.listIndex, []byte(testStatsField), []byte(testUnknownStatsField), singleItem)
	a, err := Open(ctx, dir, true)
	mustCatalog(t, err)
	a.catalog.reader = r
	first, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if len(first.Icons) != singleItem || first.Items[firstIndex].Stats().Language != marketStatsLang {
		t.Fatal(first.Binding.Commit)
	}
	// Maintenance may never open the corresponding list or start an icon read.
	mustCatalog(t, a.RefreshCatalog(ctx, true, first.Binding.ID))
	items := []CatalogItem{{Package: first.Items[firstIndex].Package}}
	mustCatalog(t, a.loadMarketStats(ctx, items))
	if stats := items[firstIndex].Stats(); stats.Language != emptyString || stats.Stars != nil {
		t.Error(stats)
	}
	mustCatalog(t, a.Close())
	a, err = Open(ctx, dir, true)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = r
	r.sha = nextHashChar
	next, err := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	if first.Binding.Commit == next.Binding.Commit || len(next.Icons) != emptyCount || next.Items[firstIndex].Stats().Language != emptyString {
		t.Fatal(next.Binding.Commit, len(next.Icons), next.Items[firstIndex].Stats())
	}
}

func TestMarketBookmarkExcludesProvisionalStats(t *testing.T) {
	ctx := t.Context()
	for _, restart := range []bool{false, true} {
		dir := t.TempDir()
		a, err := Open(ctx, dir, true)
		mustCatalog(t, err)
		r := conflictingStatsReader(t)
		a.catalog.reader = r
		v, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		p := v.Items[firstIndex].Package
		if restart {
			mustCatalog(t, a.Close())
			a, err = Open(ctx, dir, true)
			mustCatalog(t, err)
			a.catalog.reader = r
		}
		choice := CatalogChoice{SourceID: v.Binding.ID, PackageID: p.ID, Hash: p.Hash(), Snapshot: v.Binding.Hash, Commit: v.Binding.Commit}
		mustCatalog(t, a.AddMarketApp(ctx, choice))
		next, err := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, err)
		meta := next.Repositories[p.Repository.NumericID()].Metadata
		got := next.Items[firstIndex].Stats().WithLibrary(meta)
		if got.Language != testMarketLanguage || got.Stars == nil || *got.Stars != testMarketStars || len(got.Topics) != singleItem {
			t.Error(restart, got)
		}
		mustCatalog(t, a.Close())
	}
}

func TestMarketRecoversTrustedDescriptorsOnSameCommit(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	r := singlePackReader(t)
	r.iconErr = network.TLSTimeout
	for round := range sampleCount3 {
		a, e := Open(ctx, dir, true)
		mustCatalog(t, e)
		a.catalog.reader = r
		v, e := a.MarketView(ctx, MarketRefresh)
		mustCatalog(t, e)
		if len(v.Items) != singleItem || (len(v.Icons) == emptyCount) != (round == firstIndex) || (len(v.Items[firstIndex].Stats().Topics) == emptyCount) != (round == firstIndex) {
			t.Fatal(round, len(v.Icons))
		}
		mustCatalog(t, a.Close())
	}
	if r.rootCalls != sampleCount2 || r.iconCalls != singleItem {
		t.Fatal(r.rootCalls, r.iconCalls)
	}
}

type limitedHeadRelay struct{ *proofRecoveryReader }

const relayWaitDay = "86400"

func (*limitedHeadRelay) Head(_ context.Context, _ func([]byte) error) ([]byte, error) {
	err := network.CheckStatus(&http.Response{StatusCode: http.StatusTooManyRequests, Header: http.Header{previewTestRetry: {relayWaitDay}}})
	var status *network.StatusError
	if errors.As(err, &status) {
		status.RelayID = network.RelayID
	}
	return nil, err
}

func TestMarketRelayLimitIsNotCatalogDeadline(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), true)
	mustCatalog(t, err)
	defer a.Close()
	r := singlePackReader(t)
	r.rootCalls = singleItem
	a.catalog.reader = &limitedHeadRelay{r}
	now := time.Now().UTC()
	a.catalog.now = func() time.Time { return now }
	if err = a.bindMarket(ctx, MarketStart); !errors.Is(err, network.ErrBudget) || !a.catalog.marketRetry.Equal(now.Add(marketFirstRetry)) {
		t.Error(err, a.catalog.marketRetry)
	}
	a.catalog.reader = r
	_, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	a.catalog.reader = &limitedHeadRelay{r}
	limited, err := a.MarketView(ctx, MarketRefresh)
	if !errors.Is(err, network.ErrBudget) || !limited.Binding.Retry.IsZero() {
		t.Error(err, limited.Binding.Retry)
	}
	a.Network.SetFallbackEnabled(false)
	a.catalog.reader = r
	_, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
}

type unavailableDiscovery struct{ *rawOnlyMarket }

func (r *unavailableDiscovery) Do(req *http.Request) (*http.Response, error) {
	if req.URL.Host != githubHost {
		r.api++
		return nil, github.ErrCatalog
	}
	r.web++
	return nil, io.ErrUnexpectedEOF
}

func TestMarketRepairOnDiscoveryOutage(t *testing.T) {
	testMarketRepairOnDiscoveryOutage(t, false)
}

func TestMarketListRepairOnDiscoveryOutage(t *testing.T) {
	testMarketRepairOnDiscoveryOutage(t, true)
}

func marketDiscoveryOutageFixture(t *testing.T) (*App, *rawOnlyMarket, CatalogView) {
	t.Helper()
	ctx, dir := t.Context(), t.TempDir()
	a, e := Open(ctx, dir, true)
	mustCatalog(t, e)
	src, row := statsFixture(t)
	src.publish(t, row, marketStatsVersion)
	r := &rawOnlyMarket{statsReader: src}
	r.singleFileArtwork = true
	valid := r.dataStats
	r.dataStats = valid[singleItem:]
	r.iconErr = context.DeadlineExceeded
	a.catalog.reader = r
	initial, e := a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, e)
	if len(initial.Icons) != emptyCount || !a.statsBinding(ctx).Pending {
		t.Fatal(initial.Binding.Commit)
	}
	mustCatalog(t, a.Close())
	r.iconErr = nil
	r.dataStats = valid
	a, e = Open(ctx, dir, true)
	mustCatalog(t, e)
	t.Cleanup(func() { mustCatalog(t, a.Close()) })
	a.catalog.reader = &unavailableDiscovery{r}
	return a, r, initial
}

func TestMobileMarketStartupRepairOnDiscoveryOutage(t *testing.T) {
	ctx := t.Context()
	a, r, initial := marketDiscoveryOutageFixture(t)
	now := initial.Binding.Due.Add(time.Second)
	a.catalog.now = func() time.Time { return now }
	start, err := a.MarketList(ctx, MarketStart)
	mustCatalog(t, err)
	if next := a.AwaitMarketArtwork(ctx, &start); next != nil {
		start = *next
	}
	if len(start.Items) != singleItem || len(start.Items[firstIndex].Stats().Topics) != emptyCount {
		t.Fatal(start.Items)
	}
	reload, refreshErr := a.RefreshMobileMarket(ctx, start.Binding)
	fresh, err := a.MarketList(ctx, MarketCached)
	mustCatalog(t, err)
	if !reload || !errors.Is(refreshErr, github.ErrMarketDiscovery) || fresh.Binding.Reason == emptyString ||
		fresh.Binding.Commit != start.Binding.Commit || fresh.Binding.Hash != start.Binding.Hash ||
		!fresh.Binding.Success.Equal(start.Binding.Success) || len(fresh.Items) != singleItem ||
		len(fresh.Items[firstIndex].Stats().Topics) != singleItem || a.statsBinding(ctx).Pending || r.api != emptyCount {
		t.Fatal(reload, refreshErr, fresh.Binding.Commit, fresh.Items)
	}
	// A later outage without proof must not reuse the preceding repair.
	mustCatalog(t, a.Store.Put(ctx, marketProofKey, github.MarketProof{}))
	now = fresh.Binding.Due.Add(time.Second)
	if reload, err = a.RefreshMobileMarket(ctx, fresh.Binding); reload || !errors.Is(err, github.ErrMarketDiscovery) {
		t.Fatal(reload, err)
	}
}

func testMarketRepairOnDiscoveryOutage(t *testing.T, async bool) {
	ctx := t.Context()
	a, r, initial := marketDiscoveryOutageFixture(t)
	load := a.MarketView
	if async {
		load = a.MarketList
	}
	v, e := load(ctx, MarketRefresh)
	if async {
		if !errors.Is(e, github.ErrMarketDiscovery) || len(v.Items) != singleItem || len(v.Items[firstIndex].Stats().Topics) != singleItem {
			t.Fatal(e, v.Items)
		}
		next := a.AwaitMarketArtwork(ctx, &v)
		if next == nil {
			t.Fatal(v.Binding.Commit)
		}
		v = *next
	}
	if !errors.Is(e, github.ErrMarketDiscovery) || v.Binding.Reason == emptyString ||
		v.Binding.Commit != initial.Binding.Commit || !v.Binding.Success.Equal(initial.Binding.Success) || r.api != emptyCount ||
		len(v.Icons) != singleItem || len(v.Items) != singleItem || len(v.Items[firstIndex].Stats().Topics) != singleItem || a.statsBinding(ctx).Pending {
		t.Fatal(e, v.Binding.Commit, v.Binding.Success, initial.Binding.Success, r.api, len(v.Icons), a.statsBinding(ctx))
	}
}
