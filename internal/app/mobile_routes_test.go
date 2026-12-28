package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	mobilePrefix        = "https://Mirror.invalid:443/gh"
	mobileNormalized    = "https://mirror.invalid/gh/"
	mobileChanged       = "https://mirror.invalid/files/"
	mobileBadHTTP       = "http://mirror.invalid/"
	mobileBadUser       = "https://user@mirror.invalid/"
	mobileBadQuery      = "https://mirror.invalid/?target={url}"
	mobileBadPath       = "https://mirror.invalid/{path}"
	mobileBadIP         = "https://127.0.0.1/"
	mobileBadPort       = "https://mirror.invalid:8443/"
	mobileBadTraversal  = "https://mirror.invalid/%2e%2e/"
	mobileBadDuplicate  = "https://" + network.RelayHost + "/"
	badMobileConsent    = "unexpected relay authorization"
	badMobileOrigin     = "unconfirmed or changed catalog accepted"
	mobileOriginalAsset = "windows-x64.zip"
	mobileTestAsset     = "example-arm64.apk"
)

func TestMobileChannelConsent(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	prefs := a.Preferences()
	for _, raw := range []string{emptyString, mobileBadUser, mobileBadHTTP, mobileBadQuery, mobileBadIP, mobileBadPort, mobileBadPath, mobileBadTraversal, mobileBadDuplicate} {
		if prefs.SetMobileChannel(PrefixChannel, raw) == nil || !slices.Equal(prefs.Relays, network.DefaultRelays()) {
			t.Fatal(badMobileConsent, raw)
		}
	}
	mustCatalog(t, prefs.SetMobileChannel(PrefixChannel, mobilePrefix))
	prefix := prefs.Relays[len(prefs.Relays)-singleItem]
	if prefix.Endpoint.Base() != mobileNormalized || !prefix.Enabled || a.Network.FallbackEnabled() {
		t.Fatal(badMobileConsent)
	}
	for _, r := range prefs.Relays {
		if r.Enabled != (prefix.ID == r.ID) {
			t.Fatal(badMobileConsent)
		}
	}
	mustCatalog(t, prefs.SetMobileChannel(PrefixChannel, mobileNormalized))
	draft := MobileSettings{WiFi: true, Fallback: true, Policy: store.MobilePolicy{Alerts: true}}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(a.SaveMobile(canceled, prefs, draft), context.Canceled) || a.Network.FallbackEnabled() {
		t.Fatal(badMobileConsent)
	}
	mustCatalog(t, a.SaveMobile(ctx, prefs, draft))
	mustCatalog(t, a.Close())
	a, err = OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer a.Close()
	prefs = a.Preferences()
	var wifi bool
	mustCatalog(t, a.Store.Get(ctx, MobileWiFiKey, &wifi))
	policy, err := a.Store.MobilePolicy(ctx)
	mustCatalog(t, err)
	if !wifi || policy != draft.Policy || !a.Network.FallbackEnabled() || prefs.Relays[len(prefs.Relays)-singleItem] != prefix {
		t.Fatal(badMobileConsent)
	}
	mustCatalog(t, prefs.SetMobileChannel(PrefixChannel, mobileChanged))
	if prefs.Relays[len(prefs.Relays)-singleItem].ID == prefix.ID {
		t.Fatal(badMobileConsent)
	}
	mustCatalog(t, prefs.SetMobileChannel(DirectChannel, emptyString))
	mustCatalog(t, a.SaveMobile(ctx, prefs, draft))
	for _, r := range a.Preferences().Relays {
		if r.Enabled {
			t.Fatal(badMobileConsent)
		}
	}
	prefs.Relays[firstIndex].Enabled = true
	mustCatalog(t, prefs.SetMobileChannel(BuiltinChannels, emptyString))
	draft.Fallback = false
	mustCatalog(t, a.SaveMobile(ctx, prefs, draft))
	if a.Network.FallbackEnabled() || !a.Preferences().Relays[firstIndex].Enabled {
		t.Fatal(badMobileConsent)
	}
}

func TestMobileProxyRestore(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	keys := map[string][]byte{}
	vault := func(op auth.VaultOp, key string, data []byte) ([]byte, error) {
		switch op {
		case auth.VaultSave:
			keys[key] = slices.Clone(data)
		case auth.VaultRemove:
			delete(keys, key)
		case auth.VaultLoad:
			if _, ok := keys[key]; !ok {
				return nil, auth.ErrStorage
			}
		}
		return keys[key], nil
	}
	open := func() *App {
		a, err := OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		mustCatalog(t, a.RestoreMobileProxy(ctx, vault))
		return a
	}
	a := open()
	ep, err := network.ParseProxy(testProxyAddress)
	mustCatalog(t, err)
	settings := ProxySettings{Endpoint: ep, Enabled: true, Authenticate: true}
	mustCatalog(t, a.SaveProxy(ctx, settings, network.ProxyLogin{Username: testLoginName, Password: testLoginPassword}))
	if len(keys) != singleItem || !a.Network.ProxyEnabled() {
		t.Fatal(msgProxyState)
	}
	mustCatalog(t, a.Close())
	a = open()
	if got, locked := a.ProxySettings(); got != settings || locked {
		t.Fatal(msgProxyState)
	}
	bound := network.New(nil, false)
	defer bound.Close()
	a.Network.ApplyProxyTo(bound)
	if !bound.ProxyEnabled() {
		t.Fatal(msgProxyState)
	}
	mustCatalog(t, a.Close())
	clear(keys)
	a = open()
	defer a.Close()
	a.Network.ApplyProxyTo(bound)
	if _, locked := a.ProxySettings(); !locked || !bound.ProxyEnabled() {
		t.Fatal(msgProxyState)
	}
	if err = a.SaveProxy(ctx, settings, network.ProxyLogin{}); !errors.Is(err, network.ErrProxyCredentials) {
		t.Fatal(err)
	}
	mustCatalog(t, a.SaveProxy(ctx, ProxySettings{}, network.ProxyLogin{}))
	a.Network.ApplyProxyTo(bound)
	if bound.ProxyEnabled() || a.Network.ProxyEnabled() {
		t.Fatal(msgProxyState)
	}
}

func TestMobileCustomSourceAdmission(t *testing.T) {
	ctx := t.Context()
	a, _, _ := setupCatalog(t)
	defer a.Close()
	view, err := a.CatalogView(ctx)
	mustCatalog(t, err)
	pkg := view.Items[firstIndex].Package
	c := CatalogChoice{SourceID: view.Binding.ID, Snapshot: view.Binding.Hash, Commit: view.Binding.Commit, PackageID: pkg.ID, Hash: pkg.Hash()}
	files := strings.ReplaceAll(catalogAssets, mobileOriginalAsset, mobileTestAsset)
	upstream := &interactiveHTTP{catalogParent, catalogRelease, files}
	a.GitHub.HTTP = upstream
	v, err := a.MobileMarketPreview(ctx, c, true)
	mustCatalog(t, err)
	id := v.Release.Assets[firstIndex].ID
	var task downloader.Task
	start := func(s downloader.Selection) error {
		task = downloader.Task{Resource: s.Resource, CatalogOrigin: s.CatalogOrigin, ExpectedSHA256: s.ExpectedSHA256}
		return nil
	}
	if !errors.Is(a.AdmitMobile(ctx, v, id, start), catalog.ErrChanged) {
		t.Fatal(badMobileOrigin)
	}
	upstream.files = strings.ReplaceAll(files, catalogAssetKey, catalogReplacement)
	cached, err := a.MobileMarketPreview(ctx, c, false)
	mustCatalog(t, err)
	if !cached.Complete || !cached.Release.Cached || cached.Release.Assets[firstIndex].ID != id {
		t.Fatal(badMobileOrigin, cached.Release)
	}
	if _, err = a.ConfirmMobileSource(ctx, cached); !errors.Is(err, catalog.ErrChanged) {
		t.Fatal(badMobileOrigin, err)
	}
	upstream.files = files
	checked, err := a.ConfirmMobileSource(ctx, v)
	mustCatalog(t, err)
	mustCatalog(t, a.AdmitMobile(ctx, checked, id, start))
	if task.CatalogOrigin == emptyString || task.Resource.AssetID != id {
		t.Fatal(badMobileOrigin)
	}
	mustCatalog(t, a.CheckMobileTransfer(ctx, task))
	mustCatalog(t, a.ChangeCatalog(ctx, view.Binding, false))
	if !errors.Is(a.AdmitMobile(ctx, checked, id, start), store.ErrCatalogStale) || !errors.Is(a.CheckMobileTransfer(ctx, task), store.ErrCatalogStale) {
		t.Fatal(badMobileOrigin)
	}
	current, err := a.Store.CatalogSource(ctx, view.Binding.ID)
	mustCatalog(t, err)
	mustCatalog(t, a.ChangeCatalog(ctx, current, true))
	if a.CheckMobileTransfer(ctx, task) == nil {
		t.Fatal(badMobileOrigin)
	}
}

func TestMobileParallelPreference(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	a, err := OpenMobile(ctx, dir, mobileDB)
	mustCatalog(t, err)
	defer func() {
		if a != nil {
			mustCatalog(t, a.Close())
		}
	}()
	p := a.Preferences()
	if p.MaxActive != MinActive {
		t.Fatal(p.MaxActive)
	}
	for _, count := range []int{MobileSingle, DefaultMaxActive, MinActive} {
		p.MaxActive = count
		mustCatalog(t, a.SaveMobile(ctx, p, MobileSettings{}))
		p = a.Preferences()
		p.Theme = themeDark
		mustCatalog(t, a.SaveMobile(ctx, p, MobileSettings{WiFi: true}))
		mustCatalog(t, a.Close())
		a, err = OpenMobile(ctx, dir, mobileDB)
		mustCatalog(t, err)
		p = a.Preferences()
		if p.MaxActive != count {
			t.Fatal(count, p.MaxActive)
		}
	}
	for _, count := range []int{UnlimitedActive, DefaultMaxActive + unitStep} {
		p.MaxActive = count
		if a.SaveMobile(ctx, p, MobileSettings{}) == nil {
			t.Fatal(count)
		}
	}
	p.MaxActive = MobileSingle
	if p.valid(false) {
		t.Fatal(p.MaxActive)
	}
}
