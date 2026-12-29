package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketIconCacheKey = store.MarketArtworkKey
	marketIconEvent    = "market_icons"
	marketIconTimeout  = 90 * time.Second
)

type marketIconCache struct {
	Commit string
	Data   []byte
}

func readMarketArtwork(ctx context.Context, reader github.CatalogReader, commit, id, snapshot string, cached, index []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(network.MarketRequest(ctx), marketIconTimeout)
	defer cancel()
	if index == nil {
		var err error
		index, err = reader.MarketIconIndex(ctx, commit)
		if err != nil {
			return nil, err
		}
	} else {
		network.RouteStep(ctx, network.MarketIndexReuse, time.Now(), nil)
	}
	if index == nil {
		return reader.MarketIcons(ctx, commit)
	}
	return catalog.JoinIconParts(ctx, index, id, snapshot, cached, func(ctx context.Context, n int, digest string) ([]byte, error) {
		part := network.WithRoutePart(ctx, n)
		data, err := reader.MarketIconPart(part, commit, n, digest)
		network.RouteResult(part, network.MarketPartDone, err)
		return data, err
	})
}

// On Android the icon pack also supplies the offline APK list. Stage it
// before replacing a working catalog, so a failed part cannot split revisions.
func (a *App) mobileMarketArtwork(ctx context.Context, next store.CatalogSource, index []byte) ([]byte, error) {
	var cache marketIconCache
	if err := a.Store.Get(ctx, marketIconCacheKey, &cache); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	data, err := readMarketArtwork(ctx, a.marketReader(), next.Commit, next.UUID, next.Hash, cache.Data, index)
	if err != nil {
		return nil, err
	}
	pack, err := catalog.ReadIcons(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if pack.ID != next.UUID || pack.Snapshot != next.Hash {
		return nil, catalog.ErrChanged
	}
	return json.Marshal(marketIconCache{Commit: next.Commit, Data: data})
}

type marketRecord struct {
	info          catalog.MarketApp
	assetConflict bool
}

// Keep decoded artwork only for the matching on-disk cache generation.
type artworkSnapshot struct {
	commit, hash, uuid string
	revision           uint64
	icons              map[catalog.Repository]catalog.ProjectIcon
	apps               map[string]catalog.MarketApp
}

type artworkLoad struct {
	commit string
	cancel context.CancelFunc
}

// Called with catalog.mu held after the matching list was committed.
func (a *App) acceptMarketIndexLocked(p CatalogPreview) {
	if run := a.catalog.artworkRun; run != nil && run.commit != p.binding.Commit {
		a.stopArtworkLocked()
	}
	a.catalog.indexCommit, a.catalog.iconIndex = p.binding.Commit, p.iconIndex
}

func (a *App) stopArtworkLocked() {
	if run := a.catalog.artworkRun; run != nil {
		run.cancel()
		a.catalog.artworkRun = nil
	}
}

func decodeArtwork(s store.CatalogSource, data []byte, revision uint64) (*artworkSnapshot, error) {
	if len(data) == emptyCount {
		return nil, nil
	}
	pack, err := catalog.ReadIcons(bytes.NewReader(data))
	if err != nil || pack.ID != s.UUID || pack.Snapshot != s.Hash {
		return nil, errors.Join(ErrCatalogRevision, err)
	}
	return indexArtwork(s, pack, revision), nil
}

func (a *App) marketArtwork(ctx context.Context, v *CatalogView, mode MarketLoad, async bool) {
	s := v.Binding
	if ctx.Err() != nil || s.Name != github.ProjectCatalog || !github.ValidCommit(s.Commit) {
		return
	}
	start := time.Now()
	revision := a.Store.ArtworkRevision()
	a.catalog.mu.Lock()
	previous := a.catalog.artwork
	pending := a.catalog.artworkRun != nil && a.catalog.artworkRun.commit == s.Commit
	a.catalog.mu.Unlock()
	if previous.matches(s, revision) {
		applyArtwork(v, previous)
		if mode == MarketRefresh {
			network.RouteStep(ctx, network.MarketIconCache, start, nil)
		}
		return
	}
	if async && pending {
		applyCachedIcons(v, previous)
		return
	}
	var cache marketIconCache
	err := a.Store.Get(ctx, marketIconCacheKey, &cache)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.RecordEvent(marketIconEvent, err)
	}
	if err == nil && cache.Commit == s.Commit {
		saved, err := decodeArtwork(s, cache.Data, revision)
		if err != nil {
			a.RecordEvent(marketIconEvent, err)
			return
		}
		if saved != nil {
			applyArtwork(v, saved)
			a.catalog.mu.Lock()
			if revision == a.Store.ArtworkRevision() {
				a.catalog.artwork = saved
			}
			a.catalog.mu.Unlock()
		}
		if mode == MarketRefresh {
			network.RouteStep(ctx, network.MarketIconCache, start, nil)
		}
		return
	}
	if !s.Enabled || s.Reason != emptyString || !a.Preferences().Recommendations {
		return
	}
	if mode != MarketRefresh {
		ctx = network.Background(ctx)
	}
	ctx = network.WithRouteLog(ctx, emptyString, a.recordRoute)
	a.catalog.mu.Lock()
	if a.catalog.closed || ctx.Err() != nil || !a.Preferences().Recommendations || revision != a.Store.ArtworkRevision() {
		a.catalog.mu.Unlock()
		return
	}
	var index []byte
	if a.catalog.indexCommit == s.Commit {
		index = a.catalog.iconIndex
	}
	if async {
		defer a.catalog.mu.Unlock()
		applyCachedIcons(v, previous)
		if a.catalog.artworkRun != nil || v.Changes != a.CatalogChanges() {
			return
		}
		// The UI cancels its request as soon as the list is posted. The app
		// owns this work until refresh supersedes it, opt-out or shutdown.
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		run := &artworkLoad{commit: s.Commit, cancel: cancel}
		a.catalog.artworkRun = run
		a.catalog.wg.Go(func() {
			defer cancel()
			defer func() {
				a.catalog.mu.Lock()
				if a.catalog.artworkRun == run {
					a.catalog.artworkRun = nil
				}
				a.catalog.mu.Unlock()
			}()
			a.fetchArtwork(work, s, revision, cache.Data, index, true)
		})
		return
	}
	a.catalog.mu.Unlock()
	saved := a.fetchArtwork(ctx, s, revision, cache.Data, index, false)
	if saved != nil {
		applyArtwork(v, saved)
	}
}

// Only carry artwork across revisions. Attachment data stays bound to its list.
func applyCachedIcons(v *CatalogView, previous *artworkSnapshot) {
	if previous == nil {
		return
	}
	v.Icons = make(map[int64]catalog.ProjectIcon)
	for _, item := range v.Items {
		repo := item.Package.Repository
		if icon, ok := previous.icons[repo]; ok {
			v.Icons[repo.NumericID()] = icon
		}
	}
}

func (a *App) fetchArtwork(ctx context.Context, s store.CatalogSource, revision uint64, cached, index []byte, async bool) *artworkSnapshot {
	start := time.Now()
	data, err := readMarketArtwork(ctx, a.marketReader(), s.Commit, s.UUID, s.Hash, cached, index)
	network.RouteStep(ctx, network.MarketIconRead, start, err)
	defer func() {
		network.RouteResult(ctx, network.MarketIconsDone, err)
		if err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrCatalogStale) {
			a.RecordEvent(marketIconEvent, err)
		}
	}()
	if err != nil {
		return nil
	}
	start = time.Now()
	saved, err := decodeArtwork(s, data, revision+singleItem)
	network.RouteStep(ctx, network.MarketIconVerify, start, err)
	if err != nil {
		return nil
	}
	start = time.Now()
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return nil
	}
	if a.catalog.closed || !a.Preferences().Recommendations || revision != a.Store.ArtworkRevision() {
		err = store.ErrCatalogStale
		return nil
	}
	current, err := a.Store.CatalogSource(ctx, s.ID)
	if err != nil {
		return nil
	}
	if current.Commit != s.Commit || current.Hash != s.Hash || !current.Enabled || current.Reason != emptyString {
		err = store.ErrCatalogStale
		return nil
	}
	err = a.Store.Put(ctx, marketIconCacheKey, marketIconCache{Commit: s.Commit, Data: data})
	network.RouteStep(ctx, network.MarketIconSave, start, err)
	if err != nil {
		return nil
	}
	a.catalog.artwork = saved
	if async {
		a.catalog.changes.Add(singleItem)
	}
	return saved
}

func indexArtwork(s store.CatalogSource, pack catalog.IconPack, revision uint64) *artworkSnapshot {
	saved := &artworkSnapshot{commit: s.Commit, hash: s.Hash, uuid: s.UUID, revision: revision,
		icons: make(map[catalog.Repository]catalog.ProjectIcon, len(pack.Icons)), apps: make(map[string]catalog.MarketApp, len(pack.Apps))}
	for _, i := range pack.Icons {
		saved.icons[i.Repository] = i
	}
	for _, info := range pack.Apps {
		saved.apps[info.ID] = info
	}
	return saved
}

func (saved *artworkSnapshot) matches(s store.CatalogSource, revision uint64) bool {
	return saved != nil && saved.revision == revision && saved.commit == s.Commit && saved.hash == s.Hash && saved.uuid == s.UUID
}

func (saved *artworkSnapshot) record(p catalog.Package, d catalog.Display) marketRecord {
	info, ok := saved.apps[p.ID]
	if !ok {
		return marketRecord{}
	}
	if err := info.Validate(p, d); err != nil {
		return marketRecord{assetConflict: err == catalog.ErrChanged}
	}
	return marketRecord{info: info}
}

// Return independently mutable views. Download validation reads the same
// immutable artwork snapshot even while a dialog keeps its original view.
func applyArtwork(v *CatalogView, saved *artworkSnapshot) {
	v.Icons = make(map[int64]catalog.ProjectIcon, len(saved.icons))
	for j := range v.Items {
		item := &v.Items[j]
		repo := item.Package.Repository
		if icon, ok := saved.icons[repo]; ok {
			v.Icons[repo.NumericID()] = icon
		}
		record := saved.record(item.Package, item.Display)
		item.assetConflict = record.assetConflict
		if info := record.info; info.ID != emptyString {
			item.Market = info
			item.Market.Assets = slices.Clone(info.Assets)
			if info.Release != nil {
				release := *info.Release
				item.Market.Release = &release
			}
			if info.Stars != nil {
				stars := *info.Stars
				item.Market.Stars = &stars
			}
		}
	}
}
