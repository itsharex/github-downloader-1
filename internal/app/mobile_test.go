package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	mobileAPKPair     = 2
	mobileDB          = "transfer.db"
	mobileSplitAsset  = "example-split-arm64.apk"
	mobileRouterAsset = "example-openwrt-arm64.apk"
	mobileHomeLog     = "Android homepage: %d of %d packages"
)

func TestMobileHomepageRequiresMatchedAndroidAPK(t *testing.T) {
	for _, tc := range []struct {
		os    catalog.Platform
		match catalog.MatchStatus
		file  string
		want  int
	}{
		{catalog.Android, catalog.Matched, fileTestApk, singleItem},
		{catalog.Android, catalog.Matched, mobileOriginalAsset, emptyCount},
		{catalog.Android, catalog.Matched, mobileSplitAsset, emptyCount},
		{catalog.Android, catalog.Matched, mobileRouterAsset, emptyCount},
		{catalog.Android, catalog.Ambiguous, checkTestAPK, emptyCount},
		{catalog.AnyOS, catalog.Matched, checkTestAPK, emptyCount},
		{catalog.Linux, catalog.Matched, mobileTestAsset, emptyCount},
	} {
		item := CatalogItem{
			Package: catalog.Package{Profiles: []catalog.Profile{{ID: testA, OS: tc.os}, {ID: testB, OS: catalog.Linux}}},
			Display: catalog.Display{Status: catalog.Ready, Release: &catalog.Release{Tag: testV1}, Profiles: []catalog.Result{
				{ID: testB, Status: catalog.Matched, Assets: []catalog.Sample{{Name: mobileTestAsset}}},
				{ID: testA, Status: tc.match, Assets: []catalog.Sample{{Name: tc.file}}},
			}},
		}
		if item.AndroidAPKCount() != tc.want {
			t.Error(tc)
		}
		// An unrelated APK in the optional full release must not qualify a project.
		item.Market.Assets = []catalog.Asset{{Name: checkTestAPK}}
		if item.AndroidAPKCount() != tc.want {
			t.Error(tc, item.Market.Assets)
		}
		item.assetConflict = true
		if item.AndroidAPKCount() != emptyCount {
			t.Error(tc, catalog.ErrChanged)
		}
	}
}

func TestMobileHomepageCountsDistinctPackages(t *testing.T) {
	item := CatalogItem{
		Package: catalog.Package{Profiles: []catalog.Profile{{ID: testA, OS: catalog.Android}, {ID: testB, OS: catalog.Android}}},
		Display: catalog.Display{Status: catalog.Ready, Release: &catalog.Release{Tag: testV1}, Profiles: []catalog.Result{
			{ID: testA, Status: catalog.Matched, Assets: []catalog.Sample{{Name: fileTestApk}}},
			{ID: testB, Status: catalog.Matched, Assets: []catalog.Sample{{Name: fileTestApk}, {Name: mobileSplitAsset}}},
		}},
	}
	if n := item.AndroidAPKCount(); n != singleItem {
		t.Fatal(n)
	}
	profile := &item.Display.Profiles[emptyCount]
	profile.Assets = append(profile.Assets, catalog.Sample{Name: checkTestAPK})
	if n := item.AndroidAPKCount(); n != mobileAPKPair {
		t.Fatal(n)
	}
	item.identityConflict = true
	if n := item.AndroidAPKCount(); n != emptyCount {
		t.Fatal(n)
	}
}

func TestMobileDirectFallbackRequiresTransportFailure(t *testing.T) {
	for _, err := range []error{context.Canceled, github.ErrSubscriptionIdentity, github.ErrReleaseWithdrawn, network.ErrBudget, &network.StatusError{Status: http.StatusTooManyRequests}, &network.StatusError{Status: http.StatusForbidden}, &network.StatusError{Status: http.StatusNotFound}} {
		if DirectAvailable(t.Context(), err) {
			t.Fatal(err)
		}
	}
	if !DirectAvailable(t.Context(), io.ErrUnexpectedEOF) {
		t.Fatal(io.ErrUnexpectedEOF)
	}
}

func TestMobileMarketOfflineAdmission(t *testing.T) {
	dir := os.Getenv(seedTestDir)
	if dir == emptyString {
		t.Skip(seedTestDir)
	}
	ctx := t.Context()
	a, err := OpenMobile(ctx, t.TempDir(), mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	reader := new(offlineMarket)
	a.catalog.reader = reader
	a.SetMarketSeed(os.DirFS(dir))
	view, err := a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	changed, err := a.RefreshMobileMarket(ctx, view.Binding)
	mustCatalog(t, err)
	if changed || a.Network.FallbackEnabled() {
		t.Fatal(view.Binding.ID)
	}
	eligible := emptyCount
	for _, item := range view.Items {
		if item.AndroidAPKCount() > emptyCount {
			eligible++
		}
	}
	t.Logf(mobileHomeLog, eligible, len(view.Items))
	if eligible == emptyCount {
		t.Fatal(ErrSelectAsset)
	}
	for _, item := range view.Items {
		pkg := item.Package
		choice := CatalogChoice{SourceID: view.Binding.ID, PackageID: pkg.ID, Hash: pkg.Hash(), Commit: view.Binding.Commit, Snapshot: view.Binding.Hash}
		if len(item.MarketAssets()) == emptyCount {
			continue
		}
		v, err := a.MobileMarketPreview(ctx, choice, false)
		mustCatalog(t, err)
		for _, asset := range v.Release.Assets {
			if !assetmatch.AndroidCandidate(asset, v.Release.Repo, v.Release.Tag, nil, emptyCount).APK {
				continue
			}
			var selected downloader.Selection
			start := func(s downloader.Selection) error { selected = s; return nil }
			mustCatalog(t, a.AdmitMobile(ctx, v, asset.ID, start))
			if v.Complete || selected.Resource.SHA256 != emptyString || selected.CatalogOrigin == emptyString || selected.Name != asset.Name || selected.Resource.AssetID != asset.ID || reader.calls.Load() != emptyCount {
				t.Fatal(selected.Name)
			}
			task := downloader.Task{Resource: selected.Resource, State: downloader.StatePaused, CatalogOrigin: selected.CatalogOrigin, ExpectedSHA256: selected.ExpectedSHA256}
			mustCatalog(t, a.CheckMobileTransfer(ctx, task))
			pref := a.Preferences()
			pref.Recommendations = false
			mustCatalog(t, a.Save(ctx, pref))
			if !errors.Is(a.AdmitMobile(ctx, v, asset.ID, start), ErrMarketDisabled) || !errors.Is(a.CheckMobileTransfer(ctx, task), ErrMarketDisabled) {
				t.Fatal(asset.Name)
			}
			task.State = downloader.StateFinalizing
			mustCatalog(t, a.CheckMobileTransfer(ctx, task))
			return
		}
	}
	t.Fatal(ErrSelectAsset)
}
