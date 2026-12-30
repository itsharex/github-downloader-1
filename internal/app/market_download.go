package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	MarketSnapshotProvider = "catalog_snapshot"
	marketUploaded         = "uploaded"
	marketPathSeparators   = "/\\"
)

func (p CatalogPlan) MarketSnapshot() bool { return p.Provider == MarketSnapshotProvider }

func (a *App) checkMarketIdentity(ctx context.Context, row store.CatalogPackage, p catalog.Package) error {
	if row.VerifiedRepo == store.CatalogIdentityConflict {
		return github.ErrSubscriptionIdentity
	}
	repo := p.Repository.Owner + slash + p.Repository.Name
	id := p.Repository.NumericID()
	current, path, problem, err := a.Store.MarketIdentity(ctx, repo, id, library.IdentityChanged)
	if err != nil {
		return err
	}
	if current != unsetID && (current != id || !strings.EqualFold(repo, path) || problem == library.IdentityChanged) {
		return github.ErrSubscriptionIdentity
	}
	return a.GitHub.CheckRepositoryIdentity(ctx, p.Repository.Owner, p.Repository.Name, id)
}

// Called under catalog.mu. Only the pinned project catalog can substitute
// its published observation for an interactive repository lookup.
func (a *App) marketItem(ctx context.Context, c CatalogChoice) (selectedCatalog, CatalogItem, error) {
	selected, row, p, err := a.catalogTarget(ctx, c)
	s := selected.binding
	if err != nil {
		return selected, CatalogItem{}, err
	}
	if a.catalog.closed || !s.IsMarket() || s.Name != github.ProjectCatalog {
		return selected, CatalogItem{}, store.ErrCatalogStale
	}
	if err := a.checkMarketIdentity(ctx, row, p); err != nil {
		return selected, CatalogItem{}, err
	}
	item, err := decodeCatalogItem(row)
	if err != nil || item.Display.Hash() != row.DisplayHash {
		return selected, CatalogItem{}, ErrCatalogRevision
	}
	record := a.marketRecord(selected, p)
	item.Market, item.assetConflict = record.info, record.assetConflict
	if a.independentMarketStats(ctx, s) {
		item.Market.Stars, item.Market.Language = nil, emptyString
	}
	item.useDisplayStats()
	return selected, item, nil
}

// Caller holds catalog.mu. Use the latest published artwork without waiting
// for the UI to re-read the list.
func (a *App) marketRecord(selected selectedCatalog, p catalog.Package) marketRecord {
	s, saved := selected.binding, a.catalog.artwork
	if s.IsMarket() && s.Name == github.ProjectCatalog && saved.matches(s, a.Store.ArtworkRevision()) {
		return saved.record(p, selected.display)
	}
	return marketRecord{}
}

type marketAssetChecksums map[string]catalog.Asset

func retainsMarketDigest(prior, expected, official string) bool {
	return prior == emptyString || strings.EqualFold(prior, expected) || strings.EqualFold(prior, official)
}

func marketChecksums(info catalog.MarketApp, repo catalog.Repository, r github.Release) marketAssetChecksums {
	h := info.Release
	if h == nil || info.Repository != repo || h.ID != strconv.FormatInt(r.ID, catalogBase) ||
		h.Tag != r.Tag || h.Prerelease != r.Prerelease {
		return nil
	}
	files := make(marketAssetChecksums, len(info.Assets))
	for _, f := range info.Assets {
		if f.SHA != emptyString {
			files[f.ID] = f
		}
	}
	return files
}

// A matching snapshot can supply a missing expectation, never an official digest.
func (files marketAssetChecksums) expected(id, name string, size int64, official, locked string) (string, error) {
	f, ok := files[id]
	if !ok || f.Name != name || f.Size != size {
		return locked, nil
	}
	if official != emptyString && !strings.EqualFold(official, f.SHA) ||
		locked != emptyString && !strings.EqualFold(locked, f.SHA) {
		return emptyString, catalog.ErrChanged
	}
	if official == emptyString && locked == emptyString {
		return f.SHA, nil
	}
	return locked, nil
}

func (a *App) AddMarketApp(ctx context.Context, c CatalogChoice) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	return a.addMarketAppLocked(ctx, c)
}

func (a *App) addMarketAppLocked(ctx context.Context, c CatalogChoice) error {
	selected, item, err := a.marketItem(ctx, c)
	if err != nil {
		return err
	}
	// Artwork is revocable. Never promote its display-only observations
	// to repository metadata that can outlive the pack.
	items := []CatalogItem{{Package: item.Package, Display: item.Display}}
	items[firstIndex].useDisplayStats()
	if err := a.loadStats(ctx, items, false); err != nil {
		return err
	}
	item = items[firstIndex]
	p := item.Package
	id := p.Repository.NumericID()
	cached, err := a.repositoryCache(ctx, []int64{id})
	if err != nil {
		return err
	}
	meta := cached[id].Metadata
	name := p.Repository.Owner + slash + p.Repository.Name
	stats := item.Stats().WithLibrary(meta)
	checked := stats.oldestObservation()
	if meta.ID == unsetID {
		meta = github.Repository{ID: id, FullName: name, Description: p.Description, FetchedAt: checked}
	} else if meta.FullName != name || !stats.sameFields(meta) {
		// A 304 would revalidate the original URL and body, not this merged copy.
		meta.FullName = name
		meta.ETag, meta.LastModified = emptyString, emptyString
		if !checked.IsZero() && checked.Before(meta.FetchedAt) {
			meta.FetchedAt = checked
		}
	}
	meta.Stars, meta.Language, meta.Topics = stats.Stars, stats.Language, stats.Topics
	entry := store.StarEntry{ID: id, Repo: name, Metadata: meta, Fetched: meta.FetchedAt}
	category := selected.bookmarkCategory(p.Category, a.Preferences().Language)
	result, err := a.Store.ImportMarket(ctx, entry, category)
	if err != nil {
		return err
	}
	if result.Conflicts > emptyCount {
		return github.ErrSubscriptionIdentity
	}
	if result.Skipped > emptyCount {
		return library.ErrAlreadyAdded
	}
	a.Library.Notify()
	return nil
}

func (i *CatalogItem) MarketChecked() time.Time {
	stamp := i.Market.Checked
	if stamp == emptyString {
		stamp = i.Display.Observed
	}
	checked, _ := time.Parse(time.RFC3339, stamp)
	return checked
}

// MarketStatsChecked keeps older repository statistics independent of release freshness.
func (i *CatalogItem) MarketStatsChecked() time.Time {
	if !i.cachedStatsAt.IsZero() {
		return i.cachedStatsAt
	}
	if i.Market.Stars != nil || i.Market.Language != emptyString {
		checked, _ := time.Parse(time.RFC3339, i.Market.Checked)
		return checked
	}
	return time.Time{}
}

// The catalog supplies the localized product copy. Keep repository data
// intact when the publisher omits a field.
func (i *CatalogItem) SharedCard(c library.Card) library.Card {
	return i.SharedCardWithStats(c, MarketStats{})
}

func (i *CatalogItem) SharedCardWithStats(c library.Card, current MarketStats) library.Card {
	c.DisplayName = i.Package.Name
	stats := i.Stats()
	if current.ID != unsetID && current.matches(i.Package.Repository) {
		stats = stats.Merge(current)
	}
	c.Metadata = stats.RepositoryMetadata(c.Metadata)
	if i.Package.Description != emptyString {
		c.Metadata.Description = i.Package.Description
	}
	return c
}

// RepositoryMetadata combines display fields without advancing the freshness of
// the GitHub API cache. A missing field is not a zero star count.
func (s MarketStats) RepositoryMetadata(meta github.Repository) github.Repository {
	stats := s.WithLibrary(meta)
	meta.Stars, meta.Language, meta.Topics = stats.Stars, stats.Language, stats.Topics
	return meta
}

// WithLibrary selects the latest known value independently for each field.
func (s MarketStats) WithLibrary(meta github.Repository) MarketStats {
	if meta.Stars != nil && (s.Stars == nil || meta.FetchedAt.After(s.StarsAt)) {
		s.Stars, s.StarsAt = meta.Stars, meta.FetchedAt
	}
	// A complete GitHub response can explicitly clear language. Legacy
	// imports may have just a star count without ever observing language.
	missingLanguage := meta.Language == emptyString && meta.Topics == nil && meta.DefaultBranch == emptyString
	if !missingLanguage && (s.Language == emptyString && s.LanguageAt.IsZero() || meta.FetchedAt.After(s.LanguageAt)) {
		s.Language, s.LanguageAt = meta.Language, meta.FetchedAt
	}
	if meta.Topics != nil && (s.Topics == nil || meta.FetchedAt.After(s.TopicsAt)) {
		s.Topics, s.TopicsAt = meta.Topics, meta.FetchedAt
	}
	return s
}

// MarketAssets returns the complete snapshot candidates when available. The
// optional sidecar may omit a long list, but a pinned release still has its
// full allowlist. Never substitute locks for a conflicting sidecar or a missing release.
func (i *CatalogItem) MarketAssets() []catalog.Asset {
	if i.assetConflict {
		return nil
	}
	if len(i.Market.Assets) == emptyCount && i.Display.Release != nil && i.Package.Policy.Mode == catalog.Pinned {
		return i.Package.Policy.Locked
	}
	return i.Market.Assets
}

func marketReleaseKey(policy catalog.Policy, c CatalogChoice) (string, bool) {
	if c.History != unsetID {
		return c.HistoryTag, false
	}
	if policy.Mode == catalog.Pinned {
		return policy.Tag, false
	}
	return emptyString, policy.Channel == catalog.Mixed
}

// Use a verified release or the offline snapshot first. A cache miss requests
// one official lookup, shared by the details and quick download dialogs.
func (a *App) PreviewMarketDownload(ctx context.Context, c CatalogChoice) (CatalogPlan, error) {
	plan, err := a.localMarketDownload(ctx, c, false)
	if err != nil || plan.ReleaseID != unsetID {
		return plan, err
	}
	return a.PreviewCatalogDownload(ctx, c)
}

// EnqueueRelease keeps the library's direct download action. A catalog release
// must still match the displayed revision, selected files and current repository.
func (a *App) EnqueueRelease(ctx context.Context, dir string, items []downloader.Selection, view *CatalogView) (downloader.BatchResult, error) {
	if len(items) == emptyCount || !RequiresMarketValidation(items[firstIndex].Resource) {
		return a.Downloads.EnqueueBatch(ctx, dir, items)
	}
	checks := a.Downloads.CheckCompleted(ctx, items)
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	checked, err := a.librarySnapshotSelections(ctx, view, items)
	if err != nil {
		return downloader.BatchResult{Failed: items}, err
	}
	result, err := a.Downloads.EnqueueCheckedBatch(ctx, dir, checked, checks)
	if len(result.Failed) != emptyCount {
		// Validation may have upgraded an attachment to an official digest.
		// Retry the original snapshot picks, even if validation reordered them.
		// Generated archives pass through unchanged and share the zero ID.
		original := make(map[int64]int, len(items))
		for i, pick := range items {
			if pick.Resource.AssetID != unsetID {
				original[pick.Resource.AssetID] = i
			}
		}
		for i, failed := range result.Failed {
			if n, ok := original[failed.Resource.AssetID]; ok {
				result.Failed[i] = items[n]
			}
		}
	}
	return result, err
}

// RequiresMarketValidation also covers a library preview of an official
// release borrowed from the market's tracking channel.
func RequiresMarketValidation(r downloader.Resource) bool {
	return r.DigestSource == MarketSnapshotProvider || r.MarketCommit != emptyString
}

// CheckSnapshotResume validates the same selection as a new library download.
func (a *App) CheckSnapshotResume(ctx context.Context, view *CatalogView, pick downloader.Selection, taskID string) error {
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	items, err := a.librarySnapshotSelections(ctx, view, []downloader.Selection{pick})
	if err != nil {
		return err
	}
	return a.checkPendingResume(items[firstIndex], taskID)
}

// Caller holds catalog.mu. Rebuild the plan from the displayed revision.
func (a *App) librarySnapshotSelections(ctx context.Context, view *CatalogView, items []downloader.Selection) ([]downloader.Selection, error) {
	if !view.OfficialMarket() || view.marketSession != a.catalog.marketSession || !a.Preferences().Recommendations {
		return nil, store.ErrCatalogStale
	}
	first := items[firstIndex].Resource
	if first.MarketCommit != emptyString && first.MarketCommit != view.Binding.Commit {
		return nil, store.ErrCatalogStale
	}
	var choice CatalogChoice
	var displayed catalog.MarketApp
	for _, item := range view.Items {
		if item.Package.Repository.NumericID() == first.RepositoryID {
			displayed = item.Market
			s := view.Binding
			choice = CatalogChoice{SourceID: s.ID, Snapshot: s.Hash, Commit: s.Commit, PackageID: item.Package.ID, Hash: item.Package.Hash()}
			break
		}
	}
	if choice.PackageID == emptyString {
		return nil, store.ErrCatalogStale
	}
	selected, item, err := a.marketItem(ctx, choice)
	s := selected.binding
	if err != nil {
		return nil, err
	}
	var plan CatalogPlan
	if first.MarketCommit != emptyString {
		// The verified release may differ from the bundled snapshot. Rebuild
		// from the same market channel, never from the user's tracked head.
		r, ok := a.cachedMarketPreview(ctx, &item)
		if !ok || item.assetConflict {
			return nil, catalog.ErrChanged
		}
		plan, err = catalogPlan(s, item.Package, choice, r, item.Market)
	} else {
		plan, err = marketSnapshotPlan(s, item, choice)
	}
	if err != nil {
		return nil, err
	}
	files := make(map[int64]github.Asset, len(plan.Files))
	for _, f := range plan.Files {
		files[f.Asset.ID] = f.Asset
	}
	var ids []int64
	var archives []downloader.Selection
	original := make(map[int64]downloader.Selection, len(items))
	for _, pick := range items {
		r := pick.Resource
		if r.RepositoryID != plan.RepoID || r.ReleaseID != plan.ReleaseID || r.Tag != plan.Tag || r.Prerelease != plan.Prerelease {
			return nil, catalog.ErrChanged
		}
		// The standard release list also offers GitHub's generated source archives.
		if r.AssetID == unsetID {
			archives = append(archives, pick)
			continue
		}
		file, ok := files[r.AssetID]
		if !ok || pick.Name != file.Name || r.URL != file.URL || r.Size != file.Size ||
			r.SHA256 != emptyString && file.SHA256() == emptyString ||
			!r.SameAsset(ReleaseResource(plan.RepoID, plan.release(), file)) {
			return nil, catalog.ErrChanged
		}
		ids = append(ids, r.AssetID)
		original[r.AssetID] = pick
	}
	checked, err := a.validatedCatalogSelections(ctx, plan, ids)
	if err != nil {
		return nil, err
	}
	// The library can supply just a resource and name. Check both the
	// displayed observation and any explicit constraint on the original pick.
	prior := marketChecksums(displayed, item.Package.Repository, plan.release())
	for n := range checked {
		current := &checked[n]
		r := current.Resource
		pick := original[r.AssetID]
		if !retainsMarketDigest(pick.ExpectedSHA256, current.ExpectedSHA256, r.SHA256) {
			return nil, catalog.ErrChanged
		}
		id := strconv.FormatInt(r.AssetID, catalogBase)
		if f, ok := prior[id]; ok && f.Name == current.Name && f.Size == r.Size && !retainsMarketDigest(f.SHA, current.ExpectedSHA256, r.SHA256) {
			return nil, catalog.ErrChanged
		}
		current.Redownload = pick.Redownload
	}
	return append(checked, archives...), nil
}

// A zero plan without an error requests an upstream check. Following a
// transient failure, read only local data and retain the original check time.
func (a *App) localMarketDownload(ctx context.Context, c CatalogChoice, allowExpired bool) (CatalogPlan, error) {
	a.catalog.mu.Lock()
	selected, item, err := a.marketItem(ctx, c)
	s := selected.binding
	a.catalog.mu.Unlock()
	if err != nil {
		return CatalogPlan{}, err
	}
	p := item.Package
	if c.History != unsetID && (p.Policy.Mode == catalog.Pinned || c.HistoryTag == emptyString) {
		return CatalogPlan{}, catalog.ErrChanged
	}
	repo := p.Repository
	tag, mixed := marketReleaseKey(p.Policy, c)
	if r, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed); ok {
		if !allowExpired && !a.GitHub.PreviewFresh(ctx, repo.Owner, repo.Name, r.FetchedAt) {
			return CatalogPlan{}, nil
		}
		if c.History != unsetID && r.ID != c.History || validatedMarketAssets(r) == nil {
			return CatalogPlan{}, catalog.ErrChanged
		}
		return a.officialCatalogPlan(selected, p, c, r)
	}
	if err := ctx.Err(); err != nil {
		return CatalogPlan{}, err
	}
	if c.History != unsetID {
		return CatalogPlan{}, nil
	}
	plan, err := marketSnapshotPlan(s, item, c)
	if err == nil {
		err = a.checkMarketRelease(ctx, plan, p.Policy)
	}
	// A catalog observation may lack the entire release or all its files.
	// Only the initial preview can go online, never a fallback after failure.
	if !allowExpired && (errors.Is(err, github.ErrReleaseWithdrawn) || err == nil && len(plan.Files) == emptyCount) {
		if !a.GitHub.RecentlyMissingRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed) {
			return CatalogPlan{}, nil
		}
	}
	if err != nil {
		return CatalogPlan{}, err
	}
	return plan, nil
}

func (a *App) checkMarketRelease(ctx context.Context, plan CatalogPlan, policy catalog.Policy) error {
	tag, mixed := marketReleaseKey(policy, plan.Choice)
	r := github.Release{Owner: plan.Owner, Repo: plan.Repo, RepositoryID: plan.RepoID, Tag: plan.Tag, FetchedAt: plan.observed}
	return a.GitHub.CheckRepositoryRelease(ctx, r, tag, mixed)
}

// Desktop tasks outlive subscription changes. Only recheck a catalog-only
// checksum against the publication that supplied it, never a newer release.
func (a *App) checkDesktopCatalogTask(ctx context.Context, t downloader.Task) error {
	r := t.Resource
	if t.ExpectedSHA256 == emptyString || strings.EqualFold(t.ExpectedSHA256, r.SHA256) {
		return nil
	}
	var origin CatalogOrigin
	if err := json.Unmarshal([]byte(t.CatalogOrigin), &origin); err != nil {
		return err
	}
	if origin.Local || origin.Source != github.ProjectCatalog || origin.UUID != store.MarketCatalog {
		return nil
	}
	s, err := a.Store.CatalogSource(ctx, origin.SourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !s.IsMarket() || s.Commit != origin.Commit || s.Hash != origin.Snapshot {
		return nil
	}
	if err := a.restoreLocalArtwork(ctx, s); err != nil {
		return err
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	choice := CatalogChoice{SourceID: s.ID, Commit: s.Commit, Snapshot: s.Hash, PackageID: origin.PackageID, Hash: origin.Hash, History: origin.History}
	if choice.History != unsetID {
		choice.HistoryTag = r.Tag
	}
	// The destination may have been renamed to resolve a file conflict.
	u, err := url.Parse(r.URL)
	if err != nil {
		return downloader.ErrAssetChanged
	}
	plan := CatalogPlan{market: true, Origin: origin, Choice: choice, Provider: r.DigestSource, Owner: r.Owner, Repo: r.Repo,
		RepoID: r.RepositoryID, ReleaseID: r.ReleaseID, Tag: r.Tag, Prerelease: r.Prerelease, observed: t.CreatedAt}
	picks := []downloader.Selection{{Name: path.Base(u.Path), Resource: r, ExpectedSHA256: t.ExpectedSHA256}}
	err = a.validateCatalogSelection(ctx, plan, picks)
	if errors.Is(err, catalog.ErrChanged) {
		return downloader.ErrAssetChanged
	}
	return err
}

// CheckMarketResume rechecks the open dialog against local data without
// changing the saved task or relying on an earlier UI snapshot.
func (a *App) CheckMarketResume(ctx context.Context, plan CatalogPlan, assetID int64, taskID string) error {
	if !plan.market || plan.fingerprint() != plan.seal {
		return catalog.ErrChanged
	}
	a.catalog.mu.Lock()
	defer a.catalog.mu.Unlock()
	items, err := a.validatedCatalogSelections(ctx, plan, []int64{assetID})
	if err != nil {
		return err
	}
	return a.checkPendingResume(items[firstIndex], taskID)
}

func (a *App) checkPendingResume(item downloader.Selection, taskID string) error {
	for _, task := range a.Downloads.Tasks() {
		if task.ID == taskID && (task.State == downloader.StatePaused || task.State == downloader.StateFailed) &&
			item.MatchesPending(task) {
			return nil
		}
	}
	return downloader.ErrAssetChanged
}

// UpdatedMarketPlan returns a newer local observation of the displayed tag.
// A one-click recommendation depends on the full set of assets, whereas a
// manual selection only needs its chosen files to remain available.
func (a *App) UpdatedMarketPlan(ctx context.Context, plan CatalogPlan) (*CatalogPlan, error) {
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, plan.Owner, plan.Repo, plan.RepoID, plan.Tag, false)
	if !ok || !r.FetchedAt.After(plan.observed) {
		return nil, ctx.Err()
	}
	if r.ID != plan.ReleaseID || r.Prerelease != plan.Prerelease || validatedMarketAssets(r) == nil {
		return nil, catalog.ErrChanged
	}
	a.catalog.mu.Lock()
	selected, item, err := a.marketItem(ctx, plan.Choice)
	a.catalog.mu.Unlock()
	if err != nil {
		return nil, err
	}
	next, err := a.officialCatalogPlan(selected, item.Package, plan.Choice, r)
	if err != nil {
		return nil, err
	}
	return &next, nil
}

// An open plan can outlive a refresh in search, the library or the market.
// Look up the selected tag across both heads without requiring a network read.
func (a *App) checkMarketSelection(ctx context.Context, plan CatalogPlan, items []downloader.Selection) error {
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, plan.Owner, plan.Repo, plan.RepoID, plan.Tag, false)
	if !ok || r.FetchedAt.Before(plan.observed) {
		return ctx.Err()
	}
	if r.ID != plan.ReleaseID || r.Prerelease != plan.Prerelease {
		return catalog.ErrChanged
	}
	byID := validatedMarketAssets(r)
	for i := range items {
		item := &items[i]
		asset := byID[item.Resource.AssetID]
		if asset == nil || asset.Name != item.Name {
			return catalog.ErrChanged
		}
		current := ReleaseResource(plan.RepoID, r, *asset)
		if !item.Resource.SameAsset(current) ||
			item.ExpectedSHA256 != emptyString && current.SHA256 != emptyString && !strings.EqualFold(item.ExpectedSHA256, current.SHA256) {
			return catalog.ErrChanged
		}
		// Only the locally verified GitHub response can supply official provenance.
		if current.SHA256 != emptyString && item.Resource.SHA256 == emptyString {
			item.Resource = current
		}
	}
	return nil
}

// Other entry points may have cached an embedded Release response. Apply
// the same file identity checks as the market's paginated asset scan.
func validatedMarketAssets(r github.Release) map[int64]*github.Asset {
	if r.PublishedAt.IsZero() {
		return nil
	}
	byID := make(map[int64]*github.Asset, len(r.Assets))
	for i := range r.Assets {
		file := &r.Assets[i]
		if file.ID <= unsetID || byID[file.ID] != nil || file.State != marketUploaded ||
			strings.TrimSpace(file.Name) == emptyString || strings.ContainsAny(file.Name, marketPathSeparators) {
			return nil
		}
		u, err := url.Parse(file.URL)
		if err != nil || !strings.HasSuffix(u.Path, slash+file.Name) {
			return nil
		}
		byID[file.ID] = file
	}
	return byID
}

// Use the same policy and attachment set for library display and download planning.
func marketSnapshotRelease(item CatalogItem) (github.Release, error) {
	p, h := item.Package, item.Display.Release
	if item.assetConflict {
		return github.Release{}, catalog.ErrChanged
	}
	if h == nil {
		return github.Release{}, github.ErrReleaseWithdrawn
	}
	id, err := strconv.ParseInt(h.ID, catalogBase, catalogBits)
	if err != nil {
		return github.Release{}, err
	}
	published, err := time.Parse(time.RFC3339, h.Published)
	if err != nil {
		return github.Release{}, err
	}
	r := github.Release{ID: id, Tag: h.Tag, Owner: p.Repository.Owner, Repo: p.Repository.Name, Prerelease: h.Prerelease, Provider: MarketSnapshotProvider, PublishedAt: published}
	r.FetchedAt, err = time.Parse(time.RFC3339, item.Display.Observed)
	if err != nil {
		return github.Release{}, err
	}
	for _, asset := range item.snapshotAssets() {
		n, e := strconv.ParseInt(asset.ID, catalogBase, catalogBits)
		if e != nil {
			return github.Release{}, e
		}
		r.Assets = append(r.Assets, github.Asset{ID: n, Name: asset.Name, Size: asset.Size, CatalogSHA256: asset.SHA})
	}
	r, err = github.CatalogRelease(r)
	if err != nil {
		return github.Release{}, err
	}
	return p.Policy.Restrict(r)
}

// Preview and admission must agree on the bounded samples available when
// the optional full file list is absent or has been rejected.
func (item *CatalogItem) snapshotAssets() []catalog.Asset {
	if entries := item.MarketAssets(); len(entries) != emptyCount {
		return entries
	}
	var entries []catalog.Asset
	seen := map[string]bool{}
	for _, profile := range item.Display.Profiles {
		for _, sample := range profile.Assets {
			if !seen[sample.ID] {
				seen[sample.ID] = true
				entries = append(entries, catalog.Asset{ID: sample.ID, Name: sample.Name, Size: sample.Size})
			}
		}
	}
	return entries
}

// SnapshotComparison preserves the release identity without treating a
// partial display sample as the complete list of downloadable files.
func (i *CatalogItem) SnapshotComparison() (github.Release, error) {
	if i.identityConflict {
		return github.Release{}, github.ErrSubscriptionIdentity
	}
	r, err := marketSnapshotRelease(*i)
	if err != nil {
		return github.Release{}, err
	}
	return i.comparisonRelease(r), nil
}

func (i *CatalogItem) comparisonRelease(r github.Release) github.Release {
	if len(i.MarketAssets()) == emptyCount {
		r.Assets = nil
	}
	return r
}

func marketSnapshotPlan(s store.CatalogSource, item CatalogItem, c CatalogChoice) (CatalogPlan, error) {
	p := item.Package
	r, err := marketSnapshotRelease(item)
	if err != nil {
		return CatalogPlan{}, err
	}
	return catalogPlan(s, p, c, r, item.Market)
}

// MatchesCard excludes provisional entries and stale paths after a repository move.
func (i *CatalogItem) MatchesCard(c library.Card) bool {
	p := i.Package.Repository
	return !i.identityConflict && c.Problem != library.IdentityChanged && c.RepositoryID > unsetID &&
		c.RepositoryID == p.NumericID() && strings.EqualFold(c.Repo, p.Owner+slash+p.Name)
}

func (i *CatalogItem) MatchesTracking(mixed bool) bool {
	p := i.Package.Policy
	return p.Mode == catalog.Latest && (p.Channel == catalog.Mixed) == mixed
}

// Check every displayed attachment, including the bounded samples in older
// catalogs. Keep any official digest upgrades local to this comparison.
func (a *App) checkSnapshotAssets(ctx context.Context, r github.Release) error {
	plan := CatalogPlan{Owner: r.Owner, Repo: r.Repo, RepoID: r.RepositoryID,
		Tag: r.Tag, ReleaseID: r.ID, Prerelease: r.Prerelease, observed: r.FetchedAt}
	items := make([]downloader.Selection, len(r.Assets))
	for n, file := range r.Assets {
		items[n] = downloader.Selection{Resource: ReleaseResource(r.RepositoryID, r, file),
			Name: file.Name, ExpectedSHA256: file.CatalogSHA256}
	}
	return a.checkMarketSelection(ctx, plan, items)
}

// An official detail fetched from the market may belong to another channel.
// Reuse it for preview and manual download without changing the tracked head.
func (a *App) cachedMarketPreview(ctx context.Context, i *CatalogItem) (github.Release, bool) {
	repo := i.Package.Repository
	tag, mixed := marketReleaseKey(i.Package.Policy, CatalogChoice{})
	r, ok := a.GitHub.CachedRepositoryRelease(ctx, repo.Owner, repo.Name, repo.NumericID(), tag, mixed)
	if !ok || r.FetchedAt.Before(i.MarketChecked()) || validatedMarketAssets(r) == nil {
		return github.Release{}, false
	}
	r, err := i.Package.Policy.Restrict(r)
	return r, err == nil
}

// ShareMarketSnapshots runs on the library observer, never the scheduler. It
// reads local cache and revocations without fetching or writing a GitHub release.
func (a *App) ShareMarketSnapshots(ctx context.Context, view *CatalogView, cards []library.Card, mixed bool) error {
	if !view.OfficialMarket() || view.Binding.Reason == github.ErrCatalogIdentity.Error() || view.Binding.Reason == catalog.ErrVersion.Error() {
		return nil
	}
	byID := make(map[int64]*library.Card, len(cards))
	for n := range cards {
		c := &cards[n]
		if c.Latest.Tag == emptyString && c.Candidate == emptyString && !c.SharedPath {
			byID[c.RepositoryID] = c
		}
	}
	for n := range view.Items {
		i := &view.Items[n]
		repo := i.Package.Repository
		c := byID[repo.NumericID()]
		if c == nil || !i.MatchesCard(*c) || i.assetConflict {
			continue
		}
		if err := a.GitHub.CheckRepositoryIdentity(ctx, repo.Owner, repo.Name, c.RepositoryID); err != nil {
			if errors.Is(err, github.ErrSubscriptionIdentity) {
				continue
			}
			return err
		}
		// A market release can be previewed even when it cannot establish
		// the head of the user's tracking channel. Check its own revocations.
		tag, marketMixed := marketReleaseKey(i.Package.Policy, CatalogChoice{})
		sameScope := i.MatchesTracking(mixed)
		var r github.Release
		var cached bool
		if !sameScope {
			r, cached = a.cachedMarketPreview(ctx, i)
		}
		if cached {
			files, err := catalogFiles(i.Package, r, i.Market)
			if err != nil {
				continue
			}
			r.MarketCommit = view.Binding.Commit
			for n, file := range files {
				r.Assets[n].CatalogSHA256 = file.Expected
			}
		} else {
			var err error
			r, err = marketSnapshotRelease(*i)
			if err != nil {
				continue
			}
		}
		r.RepositoryID = c.RepositoryID
		err := a.GitHub.CheckRepositoryRelease(ctx, r, tag, marketMixed)
		if err == nil {
			err = a.checkSnapshotAssets(ctx, r)
		}
		if errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || errors.Is(err, catalog.ErrChanged) {
			continue
		}
		if err != nil {
			return err
		}
		c.Snapshot = &r
		if sameScope && len(c.History) != emptyCount {
			policy := library.Schedule{IncludePrereleases: mixed}
			c.State = policy.Version(i.comparisonRelease(r), c.History)
		}
	}
	return nil
}
