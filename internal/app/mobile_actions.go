package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	mobileScopeFormat  = "%t/%d/%s"
	mobileUpdateFormat = "%d/%s/%d/%d"
	mobileSkipMessage  = "mobile update already saved or queued"
)

var ErrMobileSkip = errors.New(mobileSkipMessage)

func MobileScope(t library.AndroidTarget) string {
	return fmt.Sprintf(mobileScopeFormat, t.Mixed, t.API, strings.Join(t.ABIs, slash))
}

// Only the explicit current-release picker can attach a learning intent.
// History, URL fallback, batch and subscription paths never enter it.
func (a *App) MobileSingle(v MobilePreview, asset github.Asset, t library.AndroidTarget) *store.MobileIntent {
	r := v.Release
	t.Mixed = a.Preferences().Library.IncludePrereleases
	if !v.Complete || r.Cached || r.Draft || r.RepositoryID <= unsetID || r.ID <= unsetID || asset.ID <= unsetID || v.tag != emptyString || r.Prerelease && !t.Mixed || v.plan != nil && (!v.plan.market || v.plan.Choice.History != unsetID || v.plan.MarketSnapshot()) {
		return nil
	}
	c := assetmatch.AndroidCandidate(asset, r.Repo, r.Tag, t.ABIs, t.API)
	if !c.APK || c.Rank < firstIndex || c.Variant == emptyString {
		return nil
	}
	return &store.MobileIntent{Learn: MobileScope(t)}
}

func (e MobileEntry) UpdateKey(now time.Time) string {
	if !e.Tracking || e.Problem != emptyString || e.State != library.AndroidUpdate || !e.Success.Equal(e.Attempt) || e.Success.IsZero() || !now.Before(e.Due) || e.AssetID <= unsetID || e.ReleaseID <= unsetID || e.RepositoryID <= unsetID {
		return emptyString
	}
	return fmt.Sprintf(mobileUpdateFormat, e.RepositoryID, MobileScope(e.Target), e.ReleaseID, e.AssetID)
}

type MobilePlan struct {
	automatic bool
	Entry     MobileEntry
	Preview   MobilePreview
	File      github.Asset
	Account   uint64
}

func (e MobileEntry) match(v MobilePreview, latest bool) (github.Asset, error) {
	r := v.Release
	if !v.Complete || r.Draft || r.Cached || r.RepositoryID != e.RepositoryID || r.ID != e.ReleaseID || r.Tag != e.Tag || (!e.Target.Mixed && r.Prerelease) || latest && e.Latest != r.Tag || e.Rule.Learned == emptyString || e.Rule.Scope != MobileScope(e.Target) {
		return github.Asset{}, ErrSelectAsset
	}
	found := v.PreferredAPK(e.Rule, e.Target)
	if found.ID == unsetID || found.ID != e.AssetID {
		return github.Asset{}, ErrSelectAsset
	}
	return found, nil
}

// PreferredAPK returns no selection if a learned architecture or channel
// is missing, ambiguous or no longer confirmed by an official release.
func (v MobilePreview) PreferredAPK(rule store.MobileRule, target library.AndroidTarget) github.Asset {
	r := v.Release
	if !v.Complete || r.Draft || r.Cached || rule.Learned == emptyString || rule.Scope != MobileScope(target) || r.Prerelease && !target.Mixed {
		return github.Asset{}
	}
	var found github.Asset
	for _, file := range r.Assets {
		c := assetmatch.AndroidCandidate(file, r.Repo, r.Tag, target.ABIs, target.API)
		if !c.APK {
			continue
		}
		arch := assetmatch.ParseFeatures(file.Name, r.Tag).Arch
		if arch == emptyString {
			return github.Asset{}
		}
		if c.Rank < firstIndex || c.Variant != rule.Variant || arch != rule.Arch {
			continue
		}
		if found.ID != unsetID {
			return github.Asset{}
		}
		found = file
	}
	return found
}

func (a *App) mobileTaskExists(e MobileEntry) bool {
	for _, t := range a.Downloads.Tasks() {
		if t.Resource.RepositoryID == e.RepositoryID && t.Resource.AssetID == e.AssetID && t.State != downloader.StateCanceled {
			return true
		}
	}
	return false
}

// A matching, unrestricted catalog head proves both the subscription and
// the catalog selection. A pinned or filtered plan cannot prove the head.
func (a *App) mobileAutomaticPreview(ctx context.Context, e MobileEntry, choice *CatalogChoice) (MobilePreview, error) {
	policy := catalog.Policy{Mode: catalog.Latest, Channel: catalog.Stable}
	if e.Target.Mixed {
		policy.Channel = catalog.Mixed
	}
	if choice != nil && choice.History == unsetID {
		_, _, pkg, err := a.catalogTarget(ctx, *choice)
		if err != nil {
			return MobilePreview{}, err
		}
		if pkg.Policy.Mode == policy.Mode && pkg.Policy.Channel == policy.Channel && len(pkg.Policy.Locked) == emptyCount {
			return a.MobileMarketPreview(network.Background(ctx), *choice, true)
		}
	}
	owner, repo, _ := strings.Cut(e.Repo, slash)
	src, err := a.GitHub.SubscriptionSource(ctx, owner, repo, e.RepositoryID)
	if err != nil {
		return MobilePreview{}, err
	}
	r, err := catalog.OfficialRelease(ctx, src, policy, unsetID)
	if err != nil {
		return MobilePreview{}, err
	}
	if !src.Valid() || r.ID == unsetID {
		return MobilePreview{}, ErrSelectAsset
	}
	r.RepositoryID = e.RepositoryID
	return MobilePreview{Release: r, Complete: true, tag: r.Tag}, nil
}

// Keep catalog provenance across preview and submission. An unavailable
// catalog cannot turn a stored market selection into a direct download.
func (a *App) PlanMobile(ctx context.Context, e MobileEntry, latest bool, choice *CatalogChoice) (MobilePlan, error) {
	p := MobilePlan{Entry: e, Account: a.GitHub.AccountGeneration()}
	if !e.Tracking || e.Rule.Learned == emptyString || e.Rule.Scope != MobileScope(e.Target) {
		return p, ErrSelectAsset
	}
	var origin string
	var learned bool
	for _, h := range e.History {
		if h.TaskID == e.Rule.Learned {
			origin = h.CatalogOrigin
			learned = true
			break
		}
	}
	if !learned {
		return p, ErrSelectAsset
	}
	if origin != emptyString {
		var o CatalogOrigin
		if !a.Preferences().Recommendations || choice == nil || json.Unmarshal([]byte(origin), &o) != nil || choice.SourceID != o.SourceID || choice.PackageID != o.PackageID || choice.Hash != o.Hash {
			return p, ErrMarketDisabled
		}
	} else {
		choice = nil
	}
	var err error
	if latest {
		if e.Rule.Authorization == emptyString {
			return p, ErrSelectAsset
		}
		// A recent check can rule out a download, never authorize one.
		// Respect its retry deadline too, including on Wi-Fi changes.
		now := time.Now()
		if now.Before(e.Due) && (e.UpdateKey(now) == emptyString || e.Tag != e.Latest) {
			return p, ErrSelectAsset
		}
		if now.Before(e.Due) && a.mobileTaskExists(e) {
			return p, ErrMobileSkip
		}
		p.Preview, err = a.mobileAutomaticPreview(ctx, e, choice)
		if err != nil {
			return p, err
		}
		r := p.Preview.Release
		if !p.Preview.Complete || p.Preview.Stale || r.Cached || r.RepositoryID != e.RepositoryID {
			return p, ErrSelectAsset
		}
		target := e.Target
		target.Variant, target.Arch = e.Rule.Variant, e.Rule.Arch
		e.AndroidVersion = target.Compare(r, e.History)
		if e.State != library.AndroidUpdate {
			return p, ErrSelectAsset
		}
		e.Latest = r.Tag
		p.Entry = e
		p.automatic = true
	} else if e.UpdateKey(time.Now()) == emptyString {
		return p, ErrSelectAsset
	}

	for _, h := range e.History {
		if h.ReleaseID == e.ReleaseID && h.AssetID == e.AssetID {
			return p, ErrMobileSkip
		}
	}
	if a.mobileTaskExists(e) {
		return p, ErrMobileSkip
	}
	if choice != nil && p.Preview.plan == nil {
		c := *choice
		if !latest && e.Tag != e.Latest {
			c.History, c.HistoryTag = e.ReleaseID, e.Tag
		}
		if latest {
			ctx = network.Background(ctx)
		}
		p.Preview, err = a.MobileMarketPreview(ctx, c, true)
	} else if !latest {
		owner, repo, _ := strings.Cut(e.Repo, slash)
		p.Preview, err = a.MobileRepository(ctx, github.Query{Owner: owner, Repo: repo, Tag: e.Tag}, e.RepositoryID, true)
	}
	if err != nil {
		return p, err
	}
	p.File, err = e.match(p.Preview, latest)
	return p, err
}
func (a *App) SubmitMobile(ctx context.Context, p MobilePlan, policy store.MobilePolicy, start func(downloader.Selection) error) error {
	e := p.Entry
	if policy.Automatic != p.automatic || !policy.Automatic && e.UpdateKey(time.Now()) == emptyString || a.GitHub.AccountGeneration() != p.Account || e.Target.Mixed != a.Preferences().Library.IncludePrereleases || policy.Automatic && (e.Tag != e.Latest || e.Rule.Authorization == emptyString) {
		return ErrSelectAsset
	}
	data, err := json.Marshal(e.MobileCheck)
	if err != nil {
		return err
	}
	return a.AdmitMobile(ctx, p.Preview, p.File.ID, func(s downloader.Selection) error {
		s.Mobile = &store.MobileIntent{HistoryCount: len(e.History), Rule: e.Rule, Policy: policy, Check: data}
		return start(s)
	})
}
