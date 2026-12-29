package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type MobileProblem string

const (
	mobileVersionLimit = 5
	mobileRoundLimit   = 5
	mobileFullReview   = fullReviewDays * hoursPerDay * time.Hour
	// A full scan needs identity, release and at least one asset page.
	MobileCheckMinSends               = 3
	mobileDeadline                    = 45 * time.Second
	mobileBackoff                     = 15 * time.Minute
	mobileLimitMessage                = "mobile release scan incomplete"
	MobileDeferred      MobileProblem = "deferred"
	MobileManual        MobileProblem = "manual"
	MobileUnavailable   MobileProblem = "unavailable"
	MobileLimited       MobileProblem = "limited"
)

var errMobileLimit = errors.New(mobileLimitMessage)

type MobileCheck struct {
	library.AndroidVersion
	Target                library.AndroidTarget
	Attempt, Success, Due time.Time
	Problem               MobileProblem
}
type MobileEntry struct {
	store.Entry
	Rule store.MobileRule
	MobileCheck
}

// InstallHistory prefers the exact checked release over the most recent
// download, which may be a downgrade or a file for another platform.
func (e MobileEntry) InstallHistory() (store.History, bool) {
	for _, h := range e.History {
		if e.State == library.AndroidCurrent {
			if e.AssetID != h.AssetID || e.ReleaseID != h.ReleaseID {
				continue
			}
		} else if e.State != emptyString && e.State != library.AndroidReview {
			return store.History{}, false
		}
		_, repo, _ := strings.Cut(e.Repo, slash)
		return h, h.ContentURI != emptyString && assetmatch.StandaloneAPK(github.Asset{Name: h.OriginalName}, repo, h.Tag)
	}
	return store.History{}, false
}

func (a *App) MobileLibrary(ctx context.Context, target library.AndroidTarget) ([]MobileEntry, error) {
	entries, err := a.Store.Library(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := a.Store.MobileRules(ctx)
	if err != nil {
		return nil, err
	}
	states, err := a.Store.MobileChecks(ctx)
	if err != nil {
		return nil, err
	}
	target.Mixed = a.Preferences().Library.IncludePrereleases
	rows := make([]MobileEntry, emptyCount, len(entries))
	for _, e := range entries {
		var state MobileCheck
		if data := states[e.ID]; data != nil {
			if err = json.Unmarshal(data, &state); err != nil {
				return nil, err
			}
			if state.Target.API != target.API || state.Target.Mixed != target.Mixed || !slices.Equal(state.Target.ABIs, target.ABIs) {
				state = MobileCheck{}
			}
		}
		rows = append(rows, MobileEntry{e, rules[e.RepositoryID], state})
	}
	return rows, nil
}

func (a *App) ProveMobile(ctx context.Context, e store.Entry, h store.History) error {
	q, err := github.Parse(h.OriginalURL)
	if err != nil || !strings.EqualFold(q.Owner+slash+q.Repo, e.Repo) || e.SharedPath || h.FinalSHA256 == emptyString || q.AssetURL != h.OriginalURL {
		return store.ErrUnconfirmedHistory
	}
	ctx, cancel := context.WithTimeout(ctx, mobileDeadline)
	defer cancel()
	v, err := a.MobileRepository(ctx, q, e.RepositoryID, true)
	if err != nil {
		return err
	}
	r := v.Release
	if !v.Complete || r.RepositoryID <= unsetID || r.Cached {
		return store.ErrUnconfirmedHistory
	}
	for _, f := range r.Assets {
		if f.URL == h.OriginalURL && f.Name == h.OriginalName && f.Size == h.Size && strings.EqualFold(f.SHA256(), h.FinalSHA256) {
			h.ReleaseID, h.AssetID, h.Tag, h.Prerelease, h.UpdatedAt = r.ID, f.ID, r.Tag, r.Prerelease, f.UpdatedAt
			h.TargetOS, h.TargetArch, _ = assetmatch.DisplayTarget(f, r.Tag, r.Repo)
			h.TargetVariant = assetmatch.ParseFeatures(f.Name, r.Tag).Template
			return a.Store.ProveMobile(ctx, e, r.RepositoryID, h)
		}
	}
	return store.ErrUnconfirmedHistory
}

func scanMobile(ctx context.Context, src *github.SubscriptionSource, target library.AndroidTarget, e store.Entry, prior github.Release, observed *[]github.Release) (library.AndroidVersion, error) {
	if prior.ID != unsetID {
		src.CompareHead(prior)
	}
	var result library.AndroidVersion
	pages := emptyCount
	seen := map[int64]string{}
	tags := map[string]int64{}
	visit := func(r github.Release) error {
		if result.Checked >= mobileVersionLimit {
			return errMobileLimit
		}
		if seen[r.ID] != emptyString || tags[r.Tag] != unsetID {
			return github.ErrSubscriptionPage
		}
		seen[r.ID], tags[r.Tag] = r.Tag, r.ID
		if result.Checked == emptyCount {
			result.Latest = r.Tag
			if src.HeadMatched() {
				result = target.Compare(prior, e.History)
				result.Latest, result.Checked = r.Tag, singleItem
				return nil
			}
		}
		scan := src.NewAssetScan(r, network.SubscriptionAssetPageSize)
		for {
			if pages >= mobileAssetPages {
				return errMobileLimit
			}
			pages++
			more, err := src.ReadAssets(ctx, &scan)
			if err != nil {
				return err
			}
			if !more {
				break
			}
		}
		if scan.Status != github.AssetsComplete {
			return github.ErrSubscriptionPage
		}
		r.Assets = scan.Assets
		r.AssetsScanned = true
		*observed = append(*observed, r)
		v := target.Compare(r, e.History)
		v.Latest, v.Checked = result.Latest, result.Checked+singleItem
		result = v
		return nil
	}
	var anchor github.Release
	if !target.Mixed {
		r, err := src.Release(ctx, unsetID)
		var status *network.StatusError
		if err == nil {
			anchor = r
			if err = visit(r); err != nil || result.State != library.AndroidMissing {
				return result, err
			}
		} else if !errors.As(err, &status) || status.Status != http.StatusNotFound {
			return result, err
		}
	}
	anchored := target.Mixed
	for page := mobileFirstPage; page <= mobileMenuPages; page++ {
		list, more, err := src.FreshReleasePage(ctx, github.ReleasesPageSize, page)
		if err != nil {
			return result, err
		}
		for _, r := range list {
			if !target.Mixed && r.Prerelease {
				continue
			}
			if !anchored {
				if anchor.ID == unsetID {
					return result, github.ErrSubscriptionPage
				}
				if r.ID == anchor.ID && r.Tag == anchor.Tag {
					anchored = true
					continue
				}
				if r.ID == anchor.ID || r.Tag == anchor.Tag {
					return result, github.ErrSubscriptionPage
				}
				continue
			}
			if err = visit(r); err != nil || result.State != library.AndroidMissing {
				return result, err
			}
		}
		if !more {
			if !anchored && anchor.ID != unsetID {
				return result, github.ErrSubscriptionPage
			}
			if result.Checked == emptyCount {
				result.State = library.AndroidEmpty
				if slices.ContainsFunc(e.History, func(h store.History) bool { return h.ReleaseID != unsetID && (target.Mixed || !h.Prerelease) }) {
					result.State = library.AndroidChanged
				}
			}
			return result, nil
		}
	}
	return result, errMobileLimit
}

func (s *MobileCheck) record(now time.Time, period time.Duration, v library.AndroidVersion, err error, partial bool) {
	s.Attempt = now
	s.Due = now.Add(period)
	switch {
	case err == nil:
		s.Success, s.AndroidVersion, s.Problem = now, v, emptyString
	case errors.Is(err, network.ErrRoundLimit) && partial:
		s.Problem = MobileDeferred
		s.Due = now.Add(time.Minute)
	case errors.Is(err, network.ErrRoundLimit) || errors.Is(err, errMobileLimit):
		s.Problem = MobileManual
	case errors.Is(err, network.ErrBudget) || !network.RetryAt(err).IsZero():
		s.Problem = MobileLimited
		s.Due = network.RetryAt(err)
		if !s.Due.After(now) {
			s.Due = now.Add(mobileBackoff)
		}
	default:
		s.Problem = MobileUnavailable
		s.Due = now.Add(mobileBackoff)
	}
}

// Only an already verified head can be checked by tag. In particular,
// never settle a missing APK or an older compatible fallback this way.
func (a *App) mobileCheckHead(ctx context.Context, owner, repo string, row MobileEntry, device library.AndroidTarget) (github.Release, library.AndroidVersion) {
	var none library.AndroidVersion
	if row.Problem != emptyString || row.SharedPath || a.GitHub.CheckRepositoryIdentity(ctx, owner, repo, row.RepositoryID) != nil {
		return github.Release{}, none
	}
	head, ok := a.GitHub.CachedRepositoryRelease(ctx, owner, repo, row.RepositoryID, emptyString, device.Mixed)
	if !ok || !head.AssetsScanned || head.LegacyOrder || !time.Now().Before(head.FetchedAt.Add(mobileFullReview)) {
		return github.Release{}, none
	}
	v := device.Compare(head, row.History)
	switch v.State {
	case library.AndroidAvailable, library.AndroidCurrent:
	case library.AndroidUpdate:
		// A tag alone cannot establish a new update.
		if row.State != v.State || row.ReleaseID != v.ReleaseID || row.AssetID != v.AssetID || row.Latest != head.Tag {
			return github.Release{}, none
		}
	default:
		return github.Release{}, none
	}
	v.Latest, v.Checked = head.Tag, singleItem
	return head, v
}

// A positive id denotes a foreground single-repository request. Automatic
// maintenance shares one send allowance across every due repository.
func (a *App) CheckMobile(ctx context.Context, target library.AndroidTarget, id int64, manual bool) error {
	return a.checkMobile(ctx, target, id, manual, false)
}

// MobileSubscriptionUpdates runs only on an eligible Wi-Fi opportunity.
// When library checks are off, keep the same deadlines for authorized
// subscriptions without checking the rest of the library.
func (a *App) MobileSubscriptionUpdates(ctx context.Context, target library.AndroidTarget) ([]MobileEntry, error) {
	if !a.Preferences().Library.Auto {
		if err := a.checkMobile(ctx, target, unsetID, false, true); err != nil {
			return nil, err
		}
	}
	rows, err := a.MobileLibrary(ctx, target)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return slices.DeleteFunc(rows, func(e MobileEntry) bool {
		return e.Rule.Authorization == emptyString || e.Tag != e.Latest || e.UpdateKey(now) == emptyString
	}), nil
}

func (a *App) checkMobile(ctx context.Context, target library.AndroidTarget, id int64, manual, subscriptionsOnly bool) error {
	group := id == unsetID
	auto := group && !manual
	a.prefs.mu.RLock()
	policy, generation := a.prefs.value.Library, a.prefs.mobileGeneration
	a.prefs.mu.RUnlock()
	if auto && !policy.Auto && !subscriptionsOnly {
		return nil
	}
	account, revision := a.GitHub.AccountGeneration(), a.CatalogChanges()
	target.Mixed = policy.IncludePrereleases
	rows, err := a.MobileLibrary(ctx, target)
	if err != nil {
		return err
	}
	slices.SortStableFunc(rows, func(x, y MobileEntry) int {
		if (x.Problem == MobileDeferred) != (y.Problem == MobileDeferred) {
			if x.Problem == MobileDeferred {
				return -singleItem
			}
			return singleItem
		}
		return cmp.Or(x.Due.Compare(y.Due), x.Attempt.Compare(y.Attempt), cmp.Compare(x.ID, y.ID))
	})
	var allowance *network.MetadataAllowance
	source := a.GitHub.HistoryPreviewSource
	if group {
		ctx, allowance = network.WithMetadataAllowance(ctx, mobileRoundLimit)
		if auto {
			source = a.GitHub.SubscriptionSource
		}
	}
	var problem error
	for _, row := range rows {
		if row.RepositoryID == unsetID || !row.Tracking || group && row.Due.After(time.Now()) || !group && row.ID != id {
			continue
		}
		if subscriptionsOnly && (row.Rule.Authorization == emptyString || row.Rule.Scope != MobileScope(target)) {
			continue
		}
		if group && allowance.Remaining() == emptyCount {
			break
		}
		owner, repo, _ := strings.Cut(row.Repo, slash)
		device := target
		if row.Rule.Scope == MobileScope(target) {
			device.Variant, device.Arch = row.Rule.Variant, row.Rule.Arch
		}
		head, v := a.mobileCheckHead(ctx, owner, repo, row, device)
		light := !target.Mixed && head.ID != unsetID
		if auto && !light && allowance.Remaining() < MobileCheckMinSends {
			break
		}
		partial := group && allowance.Remaining() < mobileRoundLimit
		ticket, err := a.Store.BeginMobileCheck(ctx, row.Entry)
		if err != nil {
			return err
		}
		abort := func(cause error) error {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer stop()
			if err := a.Store.CancelMobileCheck(cleanup, row.ID, ticket); err != nil {
				return errors.Join(cause, err)
			}
			return cause
		}
		started := time.Now().UTC()
		req, cancel := context.WithTimeout(ctx, mobileDeadline)
		var src *github.SubscriptionSource
		var scanErr error
		var observed []github.Release
		if light {
			var tag string
			tag, scanErr = a.GitHub.CheckLatest(req, owner, repo)
			if scanErr == nil && tag != head.Tag {
				light = false
				head = github.Release{}
				// The probe used part of this round. If the full scan cannot
				// finish, defer it with a full allowance and no second probe.
				partial = group
				if group && allowance.Remaining() < MobileCheckMinSends {
					scanErr = network.ErrRoundLimit
				}
			}
		}
		if !light && scanErr == nil {
			src, scanErr = source(req, owner, repo, row.RepositoryID)
			if scanErr == nil {
				v, scanErr = scanMobile(req, src, device, row.Entry, head, &observed)
			}
		}
		cancel()
		if ctx.Err() != nil {
			return abort(ctx.Err())
		}
		if scanErr == nil && (light || src.HeadMatched()) {
			// A concurrent withdrawal must also invalidate the fast path.
			scanErr = a.GitHub.CheckRepositoryRelease(ctx, head, emptyString, target.Mixed)
		}
		row.Target = target
		row.record(time.Now().UTC(), time.Duration(policy.CheckHours)*time.Hour, v, scanErr, partial)
		data, err := json.Marshal(row.MobileCheck)
		if err != nil {
			return abort(err)
		}
		a.catalog.mu.Lock()
		a.prefs.mu.RLock()
		if generation != a.prefs.mobileGeneration || revision != a.CatalogChanges() || account != a.GitHub.AccountGeneration() {
			err = context.Canceled
		} else {
			err = a.Store.FinishMobileCheck(ctx, row.ID, ticket, data)
			if err == nil && scanErr == nil && src != nil {
				latest := github.FirstPublished(observed)
				if src.HeadMatched() {
					latest = head
				}
				err = src.PublishHistory(ctx, started, latest, manual)
			}
			// Only the winning attempt can publish evidence for open download dialogs.
			// Do not replace a newer response or publish partial asset pages.
			for i, r := range observed {
				if err != nil || scanErr != nil {
					break
				}
				old, ok := a.GitHub.CachedRepositoryRelease(ctx, owner, repo, row.RepositoryID, r.Tag, false)
				if ok && old.FetchedAt.After(r.FetchedAt) {
					continue
				}
				if ok && r.Body == emptyString && r.ID == old.ID {
					r.Body = old.Body
				}
				// An unchanged scheduled check need not renew a fresh detail.
				unchanged := !manual && ok && old.AssetsScanned && old.ID == r.ID && old.Prerelease == r.Prerelease &&
					sameMobileFiles(old.Assets, r.Assets) && a.GitHub.MobilePreviewFresh(ctx, owner, repo, old.FetchedAt)
				if unchanged && i == firstIndex {
					head, found := a.GitHub.CachedRepositoryRelease(ctx, owner, repo, row.RepositoryID, emptyString, target.Mixed)
					unchanged = found && head.ID == r.ID && head.Tag == r.Tag && head.FetchedAt.Equal(old.FetchedAt)
				}
				if unchanged {
					continue
				}
				err = a.GitHub.SaveRepositoryRelease(ctx, row.RepositoryID, r, r.Tag, false)
				// Only the first scan is the official head of this channel.
				// A later, compatible APK must remain an exact-tag lookup.
				if err == nil && i == firstIndex {
					err = a.GitHub.SaveRepositoryRelease(ctx, row.RepositoryID, r, emptyString, target.Mixed)
				}
			}
		}
		a.prefs.mu.RUnlock()
		a.catalog.mu.Unlock()
		if err != nil {
			return abort(err)
		}
		if scanErr != nil {
			problem = scanErr
			if row.Problem == MobileLimited || errors.Is(scanErr, network.ErrRoundLimit) {
				break
			}
		}
	}
	return problem
}
