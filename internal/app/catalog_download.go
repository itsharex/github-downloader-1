package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	catalogBase    = 10
	catalogBits    = 64
	noCatalogFiles = "select an official asset"
)

var ErrSelectAsset = errors.New(noCatalogFiles)

// CatalogRefreshError keeps both failures for invalidation while letting the UI
// explain why the online check failed, even when no local release exists.
type CatalogRefreshError struct {
	Cause error
	local error
}

func (e *CatalogRefreshError) Error() string   { return errors.Join(e.Cause, e.local).Error() }
func (e *CatalogRefreshError) Unwrap() []error { return []error{e.Cause, e.local} }

type CatalogChoice struct {
	SourceID         int64
	PackageID, Hash  string
	Snapshot, Commit string
	Profile          string
	History          int64
	HistoryTag       string
}

type CatalogOrigin struct {
	History                         int64 `json:",omitempty"`
	Local                           bool  `json:",omitempty"`
	SourceID                        int64
	Source, UUID, Commit, Snapshot  string
	Revision                        int32
	Schema, Match                   int
	PackageID, Hash, Profile, Group string
	Rules                           []string
	Manual                          bool
}
type CatalogFile struct {
	Asset            github.Asset
	Expected         string
	Rules, Conflicts []string
}
type CatalogPlan struct {
	Choice                     CatalogChoice
	Origin                     CatalogOrigin
	RepoID, ReleaseID          int64
	Owner, Repo, Tag, Provider string
	Prerelease                 bool
	PublishedAt                time.Time
	Files                      []CatalogFile
	Result                     catalog.Result
	// Display-only. Rechecking the same files does not change the plan seal.
	CheckedAt    time.Time `json:"-"`
	Cached       bool      `json:"-"`
	fallback     bool
	seal         string
	market       bool
	meta         github.Repository
	releaseNotes string
	observed     time.Time
}

// Keep the classification from the same validated snapshot as the package.
type selectedCatalog struct {
	binding    store.CatalogSource
	display    catalog.Display
	categories []catalog.Category
}

func (a *App) catalogTarget(ctx context.Context, c CatalogChoice) (selectedCatalog, store.CatalogPackage, catalog.Package, error) {
	s, err := a.Store.CatalogSource(ctx, c.SourceID)
	selected := selectedCatalog{binding: s}
	var row store.CatalogPackage
	var p catalog.Package
	if err != nil {
		return selected, row, p, err
	}
	if s.ID != c.SourceID || s.Reason == github.ErrCatalogIdentity.Error() || c.Snapshot != emptyString && (s.Hash != c.Snapshot || s.Commit != c.Commit) {
		return selected, row, p, store.ErrCatalogStale
	}
	if s.Reason == catalog.ErrVersion.Error() {
		return selected, row, p, catalog.ErrVersion
	}
	snapshot, err := readSnapshot(s)
	if err != nil {
		return selected, row, p, err
	}
	selected.categories = snapshot.Categories
	for _, d := range snapshot.Display {
		if d.ID == c.PackageID {
			selected.display = d
			break
		}
	}
	row, err = a.Store.CatalogItem(ctx, c.SourceID, c.PackageID)
	if err != nil {
		return selected, row, p, err
	}
	if err = json.Unmarshal(row.Definition, &p); err != nil {
		return selected, row, p, err
	}
	if p.ID != c.PackageID || row.Hash != c.Hash || p.Hash() != c.Hash {
		return selected, row, p, store.ErrCatalogStale
	}
	return selected, row, p, nil
}
func (a *App) catalogUpstream(ctx context.Context, c CatalogChoice) (selectedCatalog, catalog.Package, *github.SubscriptionSource, github.Repository, error) {
	selected, row, p, err := a.catalogTarget(ctx, c)
	s := selected.binding
	if err != nil {
		return selected, p, nil, github.Repository{}, err
	}
	repo := p.Repository
	id, err := strconv.ParseInt(repo.ID, catalogBase, catalogBits)
	if err != nil {
		return selected, p, nil, github.Repository{}, err
	}
	src, meta, err := a.GitHub.CatalogSource(ctx, repo.Owner, repo.Name, id)
	if s.IsMarket() && (github.RepositoryUnavailable(err) || github.ReleaseAccessDenied(err)) {
		// The public parent can no longer be confirmed. A release endpoint's
		// 404, in contrast, only concerns that particular release.
		err = errors.Join(err, github.ErrSubscriptionIdentity)
	}
	if err == nil || errors.Is(err, github.ErrSubscriptionIdentity) && s.IsMarket() {
		verified := id
		if err != nil {
			verified = store.CatalogIdentityConflict
			err = errors.Join(err, a.GitHub.InvalidateRepositoryRelease(ctx, repo.Owner, repo.Name, id))
			a.Library.Notify()
		}
		var stats MarketStats
		if report, ok := ctx.Value(marketStatsObserver{}).(func(string, MarketStats)); ok {
			defer func() {
				if stats.ID != unsetID {
					report(p.ID, stats)
				}
			}()
		}
		a.catalog.mu.Lock()
		defer a.catalog.mu.Unlock()
		current, readErr := a.Store.CatalogItem(ctx, s.ID, row.ID)
		if readErr != nil {
			return selected, p, nil, meta, errors.Join(err, readErr)
		}
		if current.Hash != row.Hash {
			return selected, p, nil, meta, errors.Join(err, store.ErrCatalogStale)
		}
		if current.VerifiedRepo != verified {
			if update := a.Store.VerifyCatalogItem(ctx, s.ID, row, verified); update != nil {
				return selected, p, nil, meta, errors.Join(err, update)
			}
			a.catalog.changes.Add(singleItem)
		}
		if err == nil && s.IsMarket() {
			if update := a.Store.ResolveRemovedConflict(ctx, id, library.IdentityChanged); update != nil {
				return selected, p, nil, meta, update
			}
			stats, err = a.saveMarketStats(ctx, p.ID, meta)
			if err != nil {
				return selected, p, nil, meta, err
			}
		}
	}
	return selected, p, src, meta, err
}
func (a *App) AddCatalogApp(ctx context.Context, c CatalogChoice, category int64) error {
	_, _, src, meta, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return err
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if !src.Valid() || a.catalog.closed {
		return store.ErrCatalogStale
	}
	if _, _, _, err = a.catalogTarget(ctx, c); err != nil {
		return err
	}
	entry := store.StarEntry{ID: meta.ID, Repo: meta.FullName, Metadata: meta, Fetched: a.catalogNow()}
	result, err := a.Store.ImportBatch(ctx, []store.StarEntry{entry}, category, src.Valid)
	if err != nil {
		return err
	}
	if result.Conflicts > emptyCount {
		return github.ErrSubscriptionIdentity
	}
	a.Library.Notify()
	if result.Skipped > emptyCount {
		return library.ErrAlreadyAdded
	}
	return nil
}

// CatalogHistoryPage keeps the verified parent and preview scoped to the
// menu request. A newer candidate can be checked without a second parent
// lookup, and mixed channels can also reuse the first page.
type CatalogHistoryPage struct {
	github.ReleaseListPage
	RefreshLatest func(context.Context) (CatalogPlan, error)
}

func (a *App) CatalogHistory(ctx context.Context, c CatalogChoice, page int) (CatalogHistoryPage, error) {
	selected, p, src, _, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return CatalogHistoryPage{}, err
	}
	if p.Policy.Mode == catalog.Pinned || page < singleItem || page > github.MaxPickerPage {
		return CatalogHistoryPage{}, catalog.ErrChanged
	}
	rows, more, err := src.ReleasePage(ctx, github.ReleasesPageSize, page)
	if err != nil {
		return CatalogHistoryPage{}, err
	}
	rows = slices.DeleteFunc(slices.Clone(rows), func(r github.Release) bool { return r.Draft || r.Prerelease && p.Policy.Channel != catalog.Mixed })
	for j := range rows {
		rows[j].Body = emptyString
	}
	result := CatalogHistoryPage{ReleaseListPage: github.ReleaseListPage{Items: rows, Number: page, Size: github.ReleasesPageSize, More: more && page < github.MaxPickerPage}}
	if selected.binding.IsMarket() && len(rows) != emptyCount {
		result.RefreshLatest = func(ctx context.Context) (CatalogPlan, error) {
			if !src.Valid() {
				return CatalogPlan{}, github.ErrSubscriptionIdentity
			}
			return a.previewCatalogSource(ctx, c, false, selected, p, src)
		}
	}
	return result, nil
}

func (p CatalogPlan) Repository() github.Repository { return p.meta }

// ReleaseNotes returns the available public changelog without fetching history.
func (p CatalogPlan) ReleaseNotes() string { return p.releaseNotes }

// PreviewRelease keeps the changelog and its freshness together for both clients.
func (p CatalogPlan) PreviewRelease() github.Release {
	r := p.release()
	r.RepositoryID, r.PublishedAt, r.Body = p.RepoID, p.PublishedAt, p.releaseNotes
	r.Cached, r.FetchedAt, r.Fallback = p.Cached, p.CheckedAt, p.fallback
	return r
}

func (p CatalogPlan) fingerprint() string {
	raw, _ := json.Marshal(p)
	return catalog.Digest(raw)
}
func (a *App) PreviewCatalogDownload(ctx context.Context, c CatalogChoice) (CatalogPlan, error) {
	return a.previewCatalogDownload(ctx, c, false)
}

func (a *App) previewCatalogDownload(ctx context.Context, c CatalogChoice, cacheCustom bool) (CatalogPlan, error) {
	selected, p, src, _, err := a.catalogUpstream(ctx, c)
	if err != nil {
		return a.catalogPreviewFailure(ctx, selected.binding, c, err)
	}
	return a.previewCatalogSource(ctx, c, cacheCustom, selected, p, src)
}

func (a *App) catalogPreviewFailure(ctx context.Context, s store.CatalogSource, c CatalogChoice, err error) (CatalogPlan, error) {
	if s.IsMarket() && s.Name == github.ProjectCatalog && github.CanReuseRelease(ctx, err) {
		// Re-read local identity, policy and assets after the failed call.
		// Returning the error alongside the plan keeps the failure visible.
		plan, readErr := a.localMarketDownload(ctx, c, true)
		if readErr == nil {
			plan.fallback = true
			return plan, err
		}
		return CatalogPlan{}, &CatalogRefreshError{Cause: err, local: readErr}
	}
	return CatalogPlan{}, err
}

func (a *App) previewCatalogSource(ctx context.Context, c CatalogChoice, cacheCustom bool, selected selectedCatalog, p catalog.Package, src *github.SubscriptionSource) (CatalogPlan, error) {
	s := selected.binding
	market := s.IsMarket() && s.Name == github.ProjectCatalog
	r, err := catalog.OfficialRelease(ctx, src, p.Policy, c.History)
	if err == nil && r.ID == unsetID {
		err = github.ErrReleaseWithdrawn
	}
	if err != nil {
		if market {
			err = a.marketReleaseFailure(ctx, p, c, err)
		}
		return a.catalogPreviewFailure(ctx, s, c, err)
	}
	meta := src.Parent
	if !src.Valid() {
		return CatalogPlan{}, github.ErrSubscriptionIdentity
	}
	if c.History != unsetID && c.HistoryTag != emptyString && c.HistoryTag != r.Tag {
		return CatalogPlan{}, catalog.ErrChanged
	}
	if market || cacheCustom {
		// Publish the complete official scan. A catalog lock may intentionally
		// select just one of the release's files for this download.
		tag, mixed := marketReleaseKey(p.Policy, c)
		if c.History != unsetID {
			tag = r.Tag
		}
		if err := a.GitHub.SaveRepositoryRelease(ctx, meta.ID, r, tag, mixed); err != nil {
			return CatalogPlan{}, err
		}
		if market && tag == emptyString {
			a.Library.Notify()
		}
	}
	plan, err := a.officialCatalogPlan(selected, p, c, r)
	plan.meta = meta
	return plan, err
}

func (a *App) marketReleaseFailure(ctx context.Context, p catalog.Package, c CatalogChoice, cause error) error {
	tag, mixed := marketReleaseKey(p.Policy, c)
	var status *network.StatusError
	if c.History != unsetID && errors.As(cause, &status) && status.Status == http.StatusNotFound {
		cause = errors.Join(cause, github.ErrReleaseWithdrawn)
	}
	missing := errors.Is(cause, github.ErrReleaseWithdrawn)
	repo := p.Repository
	var err error
	switch {
	case github.ReleaseAccessDenied(cause):
		err = a.GitHub.InvalidateRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID())
	case missing && mixed:
		err = a.GitHub.RecordEmptyReleases(ctx, repo.Owner, repo.Name, repo.NumericID(), time.Now())
	case missing && (c.History == unsetID || tag != emptyString):
		err = a.GitHub.WithdrawRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag)
	default:
		return cause
	}
	a.Library.Notify()
	return errors.Join(cause, err)
}

func (a *App) officialCatalogPlan(selected selectedCatalog, p catalog.Package, c CatalogChoice, r github.Release) (CatalogPlan, error) {
	r, err := p.Policy.Restrict(r)
	if err != nil {
		return CatalogPlan{}, err
	}
	a.catalog.mu.Lock()
	info := a.marketRecord(selected, p).info
	a.catalog.mu.Unlock()
	plan, err := catalogPlan(selected.binding, p, c, r, info)
	plan.CheckedAt, plan.Cached = r.FetchedAt, r.Cached
	plan.releaseNotes = r.Body
	return plan, err
}
func catalogPlan(s store.CatalogSource, p catalog.Package, c CatalogChoice, r github.Release, info catalog.MarketApp) (CatalogPlan, error) {
	repoID := p.Repository.NumericID()
	origin := CatalogOrigin{History: c.History, Local: s.Local, SourceID: s.ID, Source: s.Name, UUID: s.UUID, Commit: s.Commit, Snapshot: s.Hash, Revision: s.Revision, Schema: s.Schema, Match: s.Match, PackageID: p.ID, Hash: c.Hash}
	plan := CatalogPlan{market: s.IsMarket() && s.Name == github.ProjectCatalog, Origin: origin, Choice: c, RepoID: repoID, ReleaseID: r.ID, Owner: r.Owner, Repo: r.Repo, Tag: r.Tag, Provider: r.Provider, Prerelease: r.Prerelease, PublishedAt: r.PublishedAt, observed: r.FetchedAt}
	files, err := catalogFiles(p, r, info)
	if err != nil {
		return CatalogPlan{}, err
	}
	plan.Files = files
	return plan.bindProfile(p, r, c.Profile)
}

func catalogLocks(p catalog.Package) map[string]string {
	locks := make(map[string]string, len(p.Policy.Locked))
	for _, lock := range p.Policy.Locked {
		locks[lock.ID] = lock.SHA
	}
	return locks
}

func catalogFiles(p catalog.Package, r github.Release, info catalog.MarketApp) ([]CatalogFile, error) {
	locks := catalogLocks(p)
	checksums := marketChecksums(info, p.Repository, r)
	var files []CatalogFile
	for _, file := range r.Assets {
		id := strconv.FormatInt(file.ID, catalogBase)
		expected, err := checksums.expected(id, file.Name, file.Size, file.SHA256(), locks[id])
		if err != nil {
			return nil, err
		}
		files = append(files, CatalogFile{Asset: file, Expected: expected})
	}
	return files, nil
}

// WithMarketProfile binds the selected device rule to the same verified files.
// Never refresh the release or accept a modified plan while changing profiles.
func (plan CatalogPlan) WithMarketProfile(pkg catalog.Package, id string) (CatalogPlan, error) {
	if plan.fingerprint() != plan.seal || pkg.Hash() != plan.Choice.Hash {
		return CatalogPlan{}, catalog.ErrChanged
	}
	r := plan.release()
	plan.Files = slices.Clone(plan.Files)
	for i, file := range plan.Files {
		r.Assets = append(r.Assets, file.Asset)
		plan.Files[i].Rules, plan.Files[i].Conflicts = nil, nil
	}
	return plan.bindProfile(pkg, r, id)
}

func (plan CatalogPlan) bindProfile(pkg catalog.Package, r github.Release, id string) (CatalogPlan, error) {
	plan.Choice.Profile, plan.Origin.Profile = id, id
	plan.Origin.Group, plan.Result = emptyString, catalog.Result{}
	if id != emptyString {
		i := slices.IndexFunc(pkg.Profiles, func(v catalog.Profile) bool { return v.ID == id })
		if i < emptyCount {
			return CatalogPlan{}, catalog.ErrChanged
		}
		profile := pkg.Profiles[i]
		group, rules := profile.SelectGroup(r.Tag, r.Prerelease)
		result, preview, err := catalog.MatchProfile(profile.ID, group, rules, r, true)
		if err != nil {
			return CatalogPlan{}, err
		}
		plan.Origin.Group, plan.Result = group, result
		indices := make(map[int64]int, len(plan.Files))
		for n, file := range plan.Files {
			indices[file.Asset.ID] = n
		}
		for _, candidate := range preview.Matches {
			f := &plan.Files[indices[candidate.Asset.ID]]
			f.Rules, f.Conflicts = candidate.Rules, candidate.Conflicts
		}
	}
	plan.seal = plan.fingerprint()
	return plan, nil
}

type MarketDownloadAction uint8

const (
	MarketDownload MarketDownloadAction = iota
	MarketDownloadAndBookmark
	MarketDownloadAgain
)

type MarketDownloadResult struct {
	downloader.BatchResult
	BookmarkErr error
}

func (a *App) EnqueueCatalog(ctx context.Context, p CatalogPlan, ids []int64, dir string) (downloader.BatchResult, error) {
	result, err := a.EnqueueMarket(ctx, p, ids, dir, MarketDownload)
	return result.BatchResult, err
}

// EnqueueMarket finishes an optional bookmark before the caller can start
// any new task. A bookmark failure does not invalidate admitted downloads.
func (a *App) EnqueueMarket(ctx context.Context, p CatalogPlan, ids []int64, dir string, action MarketDownloadAction) (MarketDownloadResult, error) {
	var result MarketDownloadResult
	if len(ids) == emptyCount {
		return result, ErrSelectAsset
	}
	if p.fingerprint() != p.seal {
		return result, catalog.ErrChanged
	}
	ids = slices.Clone(ids)
	current := p
	if !p.market {
		var err error
		current, err = a.PreviewCatalogDownload(ctx, p.Choice)
		if err != nil {
			return result, err
		}
		// Display-only revisions never change the provenance of an open preview.
		if p.Origin.UUID != current.Origin.UUID || p.Origin.Schema != current.Origin.Schema || p.Origin.Match != current.Origin.Match {
			return result, store.ErrCatalogStale
		}
		current.Origin = p.Origin
		if current.fingerprint() != p.seal {
			return result, catalog.ErrChanged
		}
	}
	items, err := current.selections(ids)
	if err != nil {
		return result, err
	}
	if action == MarketDownloadAgain {
		for n := range items {
			items[n].Redownload = true
		}
	}
	checks := a.Downloads.CheckCompleted(ctx, items)
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	if err := a.validateCatalogSelection(ctx, current, items); err != nil {
		return result, err
	}
	result.BatchResult, err = a.Downloads.EnqueueCheckedBatch(ctx, dir, items, checks)
	if action == MarketDownloadAndBookmark && current.market && len(result.Added) > emptyCount {
		// Admission is durable. Finish the local write under the same catalog
		// lock even if the dialog closes or a later file fails admission.
		result.BookmarkErr = a.addMarketAppLocked(context.WithoutCancel(ctx), current.Choice)
	}
	return result, err
}

// Caller holds catalog.mu through admission or the pending-task check.
func (a *App) validatedCatalogSelections(ctx context.Context, p CatalogPlan, ids []int64) ([]downloader.Selection, error) {
	items, err := p.selections(ids)
	if err != nil {
		return nil, err
	}
	if err := a.validateCatalogSelection(ctx, p, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (p CatalogPlan) release() github.Release {
	return github.Release{ID: p.ReleaseID, Tag: p.Tag, Owner: p.Owner, Repo: p.Repo, Provider: p.Provider, Prerelease: p.Prerelease}
}

func (p CatalogPlan) selections(ids []int64) ([]downloader.Selection, error) {
	chosen := map[int64]bool{}
	for _, id := range ids {
		chosen[id] = true
	}
	r := p.release()
	var items []downloader.Selection
	for _, file := range p.Files {
		if !chosen[file.Asset.ID] {
			continue
		}
		delete(chosen, file.Asset.ID)
		origin := p.Origin
		origin.Rules = file.Rules
		origin.Manual = len(file.Rules) == emptyCount
		data, err := json.Marshal(origin)
		if err != nil {
			return nil, err
		}
		items = append(items, downloader.Selection{Resource: ReleaseResource(p.RepoID, r, file.Asset), Name: file.Asset.Name, ExpectedSHA256: file.Expected, CatalogOrigin: string(data)})
	}
	if len(chosen) != emptyCount {
		return nil, ErrSelectAsset
	}
	return items, nil
}

// Called under catalog.mu before a new batch or a market dialog retry.
func (a *App) validateCatalogSelection(ctx context.Context, p CatalogPlan, items []downloader.Selection) error {
	if a.catalog.closed {
		return store.ErrCatalogStale
	}
	selected, row, pkg, err := a.catalogTarget(ctx, p.Choice)
	s := selected.binding
	if err != nil || !p.market {
		return err
	}
	if !s.IsMarket() || s.Name != p.Origin.Source || s.Hash != p.Origin.Snapshot || s.Commit != p.Origin.Commit {
		return store.ErrCatalogStale
	}
	if err := a.checkMarketIdentity(ctx, row, pkg); err != nil {
		return err
	}
	if err := a.checkMarketRelease(ctx, p, pkg.Policy); err != nil {
		return err
	}
	// The optional file list may have arrived since the preview opened.
	record := a.marketRecord(selected, pkg)
	var available map[string]catalog.Asset
	if p.MarketSnapshot() {
		if record.assetConflict {
			return catalog.ErrChanged
		}
		current := CatalogItem{Package: pkg, Display: selected.display, Market: record.info}
		entries := current.snapshotAssets()
		available = make(map[string]catalog.Asset, len(entries))
		for _, asset := range entries {
			available[asset.ID] = asset
		}
	}
	if err := a.checkMarketSelection(ctx, p, items); err != nil {
		return err
	}
	// Only the current policy can lock a checksum. A preview may still
	// contain an expectation from artwork that has since been rejected.
	locks := catalogLocks(pkg)
	checksums := marketChecksums(record.info, pkg.Repository, p.release())
	for i := range items {
		item := &items[i]
		res := item.Resource
		id := strconv.FormatInt(res.AssetID, catalogBase)
		if available != nil {
			if asset, ok := available[id]; !ok || asset.Name != item.Name || asset.Size != res.Size {
				return catalog.ErrChanged
			}
		}
		expected, err := checksums.expected(id, item.Name, res.Size, res.SHA256, locks[id])
		if err != nil {
			return err
		}
		if !retainsMarketDigest(item.ExpectedSHA256, expected, res.SHA256) {
			return catalog.ErrChanged
		}
		item.ExpectedSHA256 = expected
	}
	return nil
}
