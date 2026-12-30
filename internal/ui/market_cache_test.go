package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	fixtureTag        = `{"id":234567,"tag_name":"v1.2.3","published_at":"2026-12-14T10:00:00Z"}`
	fixtureTagName    = "v1.2.3"
	fixtureReleases   = "[" + fixtureLiveRelease + "," + fixtureTag
	fixtureListEnd    = "]"
	fixtureCurrentTag = "v1.2.4"
	fixtureFiles      = `[{"id":345678,"name":"windows-x64.zip","size":1,"state":"uploaded","browser_download_url":"https://github.com/example-owner/example-app/releases/download/v1.2.3/windows-x64.zip"}]`
	fixtureSingle     = fixtureHistory + "/234567"
	fixtureAssets     = fixtureSingle + "/assets"
)

func TestLibraryMenuChecksStableHead(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.ctx, v.app = t.Context(), a
	v.background = func(f func()) { f() }
	v.post = v.background
	prefs := a.Preferences()
	prefs.Library.IncludePrereleases = false
	if err := a.Save(v.ctx, prefs); err != nil {
		t.Fatal(err)
	}
	v.prefs.Set(prefs)
	v.market.view.Set(view)
	if err := a.AddMarketApp(v.ctx, v.market.choice(item)); err != nil {
		t.Fatal(err)
	}
	cards, err := a.Library.Cards(v.ctx, prefs.Library)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ShareMarketSnapshots(v.ctx, view, cards, false); err != nil {
		t.Fatal(err)
	}
	v.cardView = view
	v.cards.Set(cards)
	checks := emptyCount
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case fixtureRoot:
			return projectResponse(http.StatusOK, fixtureRepo), nil
		case fixtureHistory:
			return projectResponse(http.StatusOK, fixtureReleases+fixtureListEnd), nil
		case fixtureLatest:
			checks++
			return projectResponse(http.StatusOK, fixtureLiveRelease), nil
		default:
			return nil, network.ErrBudget
		}
	})
	v.page.Set(pageLibrary)
	tt.Frame()
	click(t, tt, v.tr(keySeeVersions)())
	click(t, tt, v.tr(keyReleaseVersions)())
	cards, err = a.Library.Cards(v.ctx, prefs.Library)
	if err != nil || len(cards) != singleItem || checks != singleItem || cards[firstIndex].Latest.Tag != fixtureCurrentTag {
		t.Fatal(err, checks, tt.Texts())
	}
	v.cards.Set(cards)
	tt.Frame()
	trailingCheck(t, tt, ui.RoleButton, fixtureCurrentTag)
}

func TestLibrarySelectionFollowsConfirmedHead(t *testing.T) {
	_, v := shellFixture(t)
	version := github.Release{ID: sampleID8, Tag: testV200}
	head := ui.NewSignalFunc(&library.Card{Latest: github.Release{ID: sampleID2, Tag: testV1}}, nil)
	selected := ui.NewSignal(librarySelection{release: &version})
	request := ui.NewSignal(detailReleaseRequest{})
	tt := ui.NewTester(func() {
		v.appReleasePicker(testOR, sampleID1, head.Get, func() github.Release {
			if r := selected.Get().release; r != nil {
				return *r
			}
			return head.Get().Latest
		}, selected, request)
	}, testDIP820, testDIP600)
	t.Cleanup(tt.Close)
	tt.Frame()
	if selected.Peek().release == nil {
		t.Fatal(version.Tag)
	}
	head.Set(&library.Card{Latest: version})
	tt.Frame()
	if selected.Peek().release != nil {
		t.Fatal(version.Tag)
	}
	// The tag lookup may also complete after the latest endpoint.
	selected.Set(librarySelection{release: &version})
	tt.Frame()
	if selected.Peek().release != nil {
		t.Fatal(version.Tag)
	}
}

func TestMarketMenuAcceptsOfficialMaintenanceRelease(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	_, v := shellWithTheme(t, false)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(view)
	choice := d.choice(item)
	choice.Profile = deviceProfile(item)
	now := time.Now()
	head := github.Release{ID: sampleID8, Tag: testV200, PublishedAt: now.Add(-time.Hour)}
	next := github.Release{ID: sampleID2, Tag: fixtureCurrentTag, PublishedAt: now}
	card := &library.Card{Latest: head}
	page := app.CatalogHistoryPage{ReleaseListPage: github.ReleaseListPage{Items: []github.Release{next}}}
	plan := app.CatalogPlan{Choice: choice, RepoID: item.Package.Repository.NumericID(), ReleaseID: next.ID, Tag: next.Tag, PublishedAt: now, CheckedAt: now}
	page.RefreshLatest = func(context.Context) (app.CatalogPlan, error) { return plan, nil }
	d.refreshMenuHead(item, choice, page, func() *library.Card { return card })
	if got := d.live[item.Package.ID]; got == nil || got.tag != next.Tag {
		t.Fatal(got)
	}
	if app.NewerMenuRelease(head, next) {
		t.Error(head.Tag, next.Tag)
	}
	// A late response must not overwrite a newer check of the same card.
	delete(d.live, item.Package.ID)
	page.RefreshLatest = func(context.Context) (app.CatalogPlan, error) {
		card.Checked = now.Add(time.Minute)
		return plan, nil
	}
	d.refreshMenuHead(item, choice, page, func() *library.Card { return card })
	if got := d.live[item.Package.ID]; got != nil {
		t.Fatal(got)
	}
}

func TestMenuRechecksRepublishedTag(t *testing.T) {
	head := github.Release{ID: sampleID8, Tag: fixtureTagName, PublishedAt: time.Now()}
	newer := head
	newer.ID = sampleID2
	newer.PublishedAt = head.PublishedAt.Add(time.Hour)
	if !app.NewerMenuRelease(newer, head) || app.NewerMenuRelease(head, newer) {
		t.Fatal(head, newer)
	}
	newer.ID = head.ID
	if app.NewerMenuRelease(newer, head) {
		t.Fatal(newer)
	}
}

func TestMarketMenuRechecksRepublishedSnapshot(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	_, v := shellWithTheme(t, false)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(view)
	choice := d.choice(item)
	choice.Profile = deviceProfile(item)
	card := func() *library.Card {
		c := d.marketCardData(item, nil)
		return &c
	}
	head := card().Latest
	next := github.Release{ID: sampleID2, Tag: head.Tag, PublishedAt: head.PublishedAt.Add(time.Hour)}
	page := app.CatalogHistoryPage{ReleaseListPage: github.ReleaseListPage{Items: []github.Release{next}}}
	checks := emptyCount
	page.RefreshLatest = func(context.Context) (app.CatalogPlan, error) {
		checks++
		return app.CatalogPlan{Choice: choice, RepoID: item.Package.Repository.NumericID(), ReleaseID: next.ID,
			Tag: next.Tag, PublishedAt: next.PublishedAt, CheckedAt: next.PublishedAt}, nil
	}
	d.refreshMenuHead(item, choice, page, card)
	d.refreshMenuHead(item, choice, page, card)
	if got := card().Latest; checks != singleItem || got.ID != next.ID || got.Tag != head.Tag {
		t.Fatal(checks, got)
	}
}

const artworkDetailPreview = "market-detail-artwork"

func completedMarketArtwork(t *testing.T, view *app.CatalogView) *app.CatalogView {
	t.Helper()
	next := *view
	next.Items = slices.Clone(view.Items)
	item := &next.Items[firstIndex]
	sample := item.Display.Profiles[firstIndex].Assets[firstIndex]
	item.Market = catalog.MarketApp{
		ID: item.Package.ID, Repository: item.Package.Repository,
		Checked: item.Display.Observed, Release: item.Display.Release,
		Assets: []catalog.Asset{
			{ID: sample.ID, Name: sample.Name, Size: sample.Size},
			{ID: otherMarketAsset, Name: testWindowsX64Exe, Size: sample.Size},
		},
	}
	if err := item.Market.Validate(item.Package, item.Display); err != nil {
		t.Fatal(err)
	}
	return &next
}

func TestMarketDetailReceivesArtworkAssets(t *testing.T) {
	a, view := libraryMarketFixture(t)
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	item := &view.Items[firstIndex]
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	sample := item.Display.Profiles[firstIndex].Assets[firstIndex]
	if !tt.HasText(sample.Name) || tt.HasText(testWindowsX64Exe) {
		t.Fatal(tt.Texts())
	}
	mounted, selected := d.view.Peek(), d.item.Peek()
	d.applyArtwork(completedMarketArtwork(t, mounted))
	tt.Frame()
	if !tt.HasText(testWindowsX64Exe) || !tt.HasText(sample.Name) || !tt.Checked(v.tr(keyReleaseAssets)()) ||
		d.item.Peek() != selected || d.view.Peek() != mounted || len(selected.Market.Assets) != emptyCount {
		t.Fatal(tt.Texts(), d.item.Peek() == selected, d.view.Peek() == mounted, len(selected.Market.Assets))
	}
	menuPreview(t, tt, artworkDetailPreview)
}

func TestMarketMenuUpdatesSnapshot(t *testing.T) {
	a, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	parents, checks, assets := emptyCount, emptyCount, emptyCount
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case fixtureRoot:
			parents++
			return projectResponse(http.StatusOK, fixtureRepo), nil
		case fixtureHistory:
			return projectResponse(http.StatusOK, fixtureReleases+fixtureListEnd), nil
		case fixtureLatest:
			checks++
			return projectResponse(http.StatusOK, fixtureLiveRelease), nil
		case fixtureLiveAssets:
			assets++
			return projectResponse(http.StatusOK, fixtureLiveFiles), nil
		case fixtureSingle:
			return projectResponse(http.StatusOK, fixtureTag), nil
		case fixtureAssets:
			return projectResponse(http.StatusOK, fixtureFiles), nil
		default:
			return nil, network.ErrBudget
		}
	})
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.app, v.ctx = a, t.Context()
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, item.Package.Name)
	click(t, tt, v.tr(keyReleaseAssets)())
	if head := d.marketCardData(item, nil).Latest; head.Tag != fixtureTagName {
		t.Fatal(head.Tag)
	}
	before := parents
	click(t, tt, v.tr(keyReleaseVersions)())
	tt.Frame()
	if head := d.marketCardData(item, nil).Latest; head.Tag != fixtureCurrentTag || parents != before+singleItem || checks != singleItem || assets != singleItem {
		t.Fatal(head.Tag, parents-before, checks, assets, tt.Texts())
	}
	trailingCheck(t, tt, ui.RoleButton, fixtureCurrentTag)
	if !tt.Checked(v.tr(keyReleaseAssets)()) || !tt.HasText(fixtureBinary) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, fixtureTagName)
	tt.Frame()
	d.applyArtwork(completedMarketArtwork(t, d.view.Peek()))
	tt.Frame()
	if tt.HasText(testWindowsX64Exe) || !tt.HasText(fixtureBinary) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseVersions)())
	tt.Frame()
	trailingCheck(t, tt, ui.RoleButton, fixtureTagName)
	if head := d.marketCardData(item, nil).Latest; head.Tag != fixtureCurrentTag || checks != singleItem || assets != singleItem {
		t.Fatal(head.Tag, checks, assets)
	}
	plan, err := a.PreviewMarketDownload(t.Context(), d.choice(item))
	if err != nil || plan.Tag != fixtureCurrentTag || !plan.Cached || checks != singleItem {
		t.Fatal(err, plan.Tag, plan.Cached, checks)
	}
}

func TestFilteredReleasePage(t *testing.T) {
	for _, lang := range []string{languageChinese, languageEnglish} {
		_, v := shellWithTheme(t, false)
		v.ctx, v.app = t.Context(), &app.App{}
		v.background = func(f func()) { f() }
		v.post = v.background
		v.language.Set(lang)
		current := github.Release{Owner: testO, Repo: testR, Tag: testV2}
		load := func(_ context.Context, _ github.Release, n, size int) (github.ReleaseListPage, error) {
			page := github.ReleaseListPage{Number: n, Size: size, More: n == firstMenuPage}
			if !page.More {
				page.Items = []github.Release{current}
			}
			return page, nil
		}
		tt := ui.NewTester(func() {
			v.releasePopover(ui.Button(v.tr(keyReleaseVersions)), func() github.Release { return current }, func() bool { return false },
				func(github.Release) { t.Fatal(current.Tag) }, load, func(_ github.ReleaseListPage, err error) bool { return err == nil }, v.wideDetail)
		}, testDIP820, testDIP600)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(true)
		tt.Frame()
		click(t, tt, v.tr(keyReleaseVersions)())
		tt.Frame()
		if tt.HasExactText(v.tr(keyReleaseNoVersions)()) || !tt.HasExactText(v.tr(keyReleaseNext)()) {
			t.Fatal(tt.Texts())
		}
		menuPreview(t, tt, t.Name()+hyphen+lang)
		click(t, tt, v.tr(keyReleaseNext)())
		tt.Frame()
		if !tt.HasExactText(current.Tag) || tt.HasExactText(v.tr(keyReleaseNoVersions)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestMarketRefreshIconMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		loading := ui.NewSignal(false)
		tt := ui.NewTester(func() {
			v := desktopShell{window: ui.Current()}
			ui.DynamicOn(loading.Get, v.marketRefreshIcon)
		}, testDIP32, testDIP32)
		t.Cleanup(tt.Close)
		tt.SetReduceMotion(reduced)
		tt.Frame()
		idle := tt.Image()
		loading.Set(true)
		tt.Frame()
		first := tt.Image()
		before := tt.Stats()
		tt.Advance(testMilliseconds100 * time.Millisecond)
		tt.Frame()
		after := tt.Stats()
		if bytes.Equal(first.Pix, tt.Image().Pix) != reduced || before.Arranged != after.Arranged {
			t.Fatal(reduced, before, after)
		}
		loading.Set(false)
		tt.Frame()
		tt.Advance(testMilliseconds200 * time.Millisecond)
		tt.Frame()
		if !bytes.Equal(idle.Pix, tt.Image().Pix) {
			t.Fatal(reduced, tt.Stats())
		}
	}
}

const (
	marketTestSetup       = "MarkerOn_2.62.0_x64-setup.exe"
	marketTestMSI         = "MarkerOn_2.62.0_x64_zh-CN.msi"
	marketTestPortable    = "MarkerOn_2.62.0_x64_portable.zip"
	marketTestSetupAlt    = "MarkerOn_2.62.0_x64-full-setup.exe"
	marketTestSetupSecond = "MarkerOn_2.62.0_x64-pro-setup.exe"
	marketTestMSIX        = "MarkerOn_2.62.0_x64.msix"
	marketTestName        = "MarkerOn"
	marketTestOwner       = "ifer47"
	marketTestTag         = "v2.62.0"
)

func TestLibraryAndMarketShareInstaller(t *testing.T) {
	if runtime.GOOS != systemWindows || runtime.GOARCH != archAmd64 {
		t.Skip(runtime.GOOS, runtime.GOARCH)
	}
	for _, ambiguous := range []bool{false, true} {
		_, view := libraryMarketFixture(t)
		i := &view.Items[firstIndex]
		i.Package.Profiles, i.Display.Profiles, i.Market.Assets = nil, nil, nil
		i.Package.Name, i.Package.Repository.Name = marketTestName, marketTestName
		i.Display.Release.Tag = marketTestTag
		names := []string{marketTestMSI, marketTestPortable, marketTestSetup}
		if ambiguous {
			names = append(names, marketTestSetupSecond)
		}
		for n, name := range names {
			id := fmt.Sprint(n + singleItem)
			i.Package.Profiles = append(i.Package.Profiles, catalog.Profile{ID: id, OS: catalog.Windows, Arch: catalog.X64})
			i.Display.Profiles = append(i.Display.Profiles, catalog.Result{ID: id, Status: catalog.Matched, Count: singleItem, Assets: []catalog.Sample{{ID: id, Name: name, Size: int64(n+singleItem) * million}}})
		}
		r := snapshotRelease(i)
		rel := r.identity(i)
		rel.Assets = r.displayAssets()
		file := r.installer()
		c := library.Card{Entry: store.Entry{ID: sampleID1, RepositoryID: rel.RepositoryID, Repo: marketRepo(i.Package)}, Snapshot: &rel}
		if !ambiguous {
			if file.Name != marketTestSetup {
				t.Fatal(file)
			}
			c.History = []store.History{{TaskID: testA, ReleaseID: rel.ID, Tag: rel.Tag, AssetID: file.ID, Size: file.Size, Path: testCDownloadsAppExe}}
		}
		tt, v := shellWithTheme(t, false)
		tt.SetReduceMotion(true)
		tt.Resize(testDIP1440, testDIP900)
		v.market.view.Set(view)
		v.cardView = view
		v.cards.Set([]library.Card{c})
		v.page.Set(pageLibrary)
		tt.Frame()
		if got := v.libraryCard(c, false).RecommendedBytes; got != file.Size {
			t.Fatal(got, file)
		}
		v.inspecting.Set(appInspection{id: c.ID})
		tt.Frame()
		tt.Advance(time.Second)
		if ambiguous {
			if file.Name != emptyString || tt.HasExactText(v.tr(keyDetailInstaller)()) {
				t.Fatal(tt.Texts())
			}
			click(t, tt, v.tr(keyMarketDownload)())
			if v.market.quick.Peek() == nil || !tt.HasExactText(v.tr(keyMarketPath)()) {
				t.Fatal(tt.Texts())
			}
			continue
		}
		if !tt.HasExactText(marketTestSetup) || !tt.HasExactText(v.tr(keyDownloadAgain)()) {
			t.Fatal(tt.Texts())
		}
		click(t, tt, v.tr(keyReleaseAssets)())
		if !tt.HasExactText(v.tr(keyAssetDownloaded)()) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestMarketWindowsInstallerChoice(t *testing.T) {
	if runtime.GOOS != systemWindows || runtime.GOARCH != archAmd64 {
		t.Skip(runtime.GOOS, runtime.GOARCH)
	}
	var item app.CatalogItem
	item.Package.Name = marketTestName
	item.Package.Repository = catalog.Repository{Owner: marketTestOwner, Name: marketTestName}
	item.Market.Assets = []catalog.Asset{{ID: fmt.Sprint(sampleID5), Name: marketTestMSIX}}
	item.Display.Release = &catalog.Release{Tag: marketTestTag}
	add := func(name string, id string) {
		item.Package.Profiles = append(item.Package.Profiles, catalog.Profile{ID: id, OS: catalog.Windows, Arch: catalog.X64})
		item.Display.Profiles = append(item.Display.Profiles, catalog.Result{ID: id, Status: catalog.Matched, Count: singleItem, Assets: []catalog.Sample{{ID: id, Name: name}}})
	}
	add(marketTestMSI, fmt.Sprint(sampleID1))
	add(marketTestPortable, fmt.Sprint(sampleID2))
	add(marketTestSetup, fmt.Sprint(sampleID3))
	r := snapshotRelease(&item)
	if len(r.files) != len(item.Package.Profiles)+singleItem || !r.files[firstIndex].recommended || r.files[firstIndex].Name != marketTestSetup {
		t.Fatal(r.files)
	}
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	v.page.Set(pageMarket)
	v.market.view.Set(&app.CatalogView{Items: []app.CatalogItem{item}})
	tt.Frame()
	q := v.market.startQuick(&item, r, nil)
	q.dir.Set(testCDownloads)
	showQuickFixture(q, r)
	tt.Frame()
	tt.Frame()
	if q.selected.Len() != emptyCount || !tt.HasExactText(v.tr(keyReleaseRecommended)()) {
		t.Fatal(q.selected.Keys(), tt.Texts())
	}
	for _, f := range r.files {
		if !tt.HasExactText(f.Name) || f.recommended != (f.Name == marketTestSetup) {
			t.Fatal(f, tt.Texts())
		}
	}
	menuPreview(t, tt, marketTestName)
	item.Package.Profiles[firstIndex].Product = marketTestMSI
	if got := deviceProfile(&item); got != emptyString {
		t.Fatal(got)
	}
	item.Package.Profiles[firstIndex].Product = emptyString
	add(marketTestSetupAlt, fmt.Sprint(sampleID4))
	if got := deviceProfile(&item); got != emptyString {
		t.Fatal(got)
	}
	item.Display.Profiles[len(item.Display.Profiles)-singleItem].Assets[firstIndex].Name = marketTestSetupSecond
	if got := deviceProfile(&item); got != emptyString {
		t.Fatal(got)
	}
}

func TestLibraryHistoryMatchesSelectedFiles(t *testing.T) {
	_, view := libraryMarketFixture(t)
	item := &view.Items[firstIndex]
	item.Package.Profiles = []catalog.Profile{{
		ID: testGenericTarget, OS: catalog.Platform(runtime.GOOS), Arch: catalog.Architecture(runtime.GOARCH),
		Rules: []assetmatch.Rule{{ID: testGenericTarget, Enabled: true, Policy: assetmatch.All, Extension: zipFormat}},
	}}
	r := snapshotRelease(item).identity(item)
	r.ID, r.Tag = sampleID8, testOlderRelease
	r.Assets = []github.Asset{{ID: sampleID2, Name: testAppZip, Size: sampleBytes100}}
	s := selectLibraryRelease(t.Context(), item, r)
	if s.market == nil || s.market.installer().ID != sampleID2 {
		t.Fatal(s, r)
	}
	r.Assets = append(r.Assets, github.Asset{ID: sampleID3, Name: testWinX64Zip, Size: sampleBytes100})
	s = selectLibraryRelease(t.Context(), item, r)
	if s.market == nil || s.market.installer().Name != emptyString {
		t.Fatal(s, r)
	}
	refreshed := *item
	refreshed.Market.Stars = new(int64)
	if !s.matches(&refreshed) {
		t.Error(refreshed.Package.ID)
	}
	refreshed.Package.Policy.Mode = catalog.Pinned
	if s.matches(&refreshed) {
		t.Fatal(refreshed.Package.Policy)
	}
	tt, v := shellFixture(t)
	v.market.view.Set(view)
	v.page.Set(pageLibrary)
	tt.Frame()
	q := v.market.startQuick(s.item, s.market, nil)
	if q == nil || q.history != r.ID || q.historyTag != r.Tag {
		t.Fatal(q)
	}
	item.Package.Policy.Mode = catalog.Pinned
	if selectLibraryRelease(t.Context(), item, r).market != nil {
		t.Fatal(r)
	}
}

func TestMarketInstallerUsesSelectedRelease(t *testing.T) {
	_, v := projectDefaultFixture(t, languageChinese)
	a, ctx := v.app, v.ctx
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	c.Source.ID = fixtureCatalogID
	p := &c.Packages[firstIndex]
	universal, native := &p.Profiles[firstIndex], &p.Profiles[secondIndex]
	universal.OS, universal.Arch = catalog.Mac, catalog.Universal
	universal.Rules[firstIndex].Extension = sampleDmg
	universal.Rules[firstIndex].Include = []string{string(catalog.Universal)}
	name := boltNativeARM
	if runtime.GOARCH == archAmd64 {
		name, native.Arch = boltNativeX64, catalog.X64
	}
	native.Rules[firstIndex].Include = []string{name}
	sample := &c.Display[firstIndex].Profiles[firstIndex].Assets[firstIndex]
	sample.Name, sample.Format = boltUniversal, sampleDmg
	saveMarketFixture(t, a, c)
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	v.market.view.Set(&view)
	item := &view.Items[firstIndex]
	// The catalog only saw Universal. The current release has both installers,
	// and the historical one only has the native installer.
	for _, history := range []bool{false, true} {
		choice := v.market.choice(item)
		r := github.Release{Owner: p.Repository.Owner, Repo: p.Repository.Name, ID: sampleID1, Tag: testV2,
			Provider: sourceOfficialAPI, PublishedAt: time.Now().Add(-time.Hour), FetchedAt: time.Now(),
			Assets: []github.Asset{{ID: sampleID2, Name: boltUniversal}, {ID: sampleID3, Name: name}}}
		if history {
			r.ID, r.Tag, r.Assets = sampleID4, testV1, r.Assets[singleItem:]
			choice.History, choice.HistoryTag = r.ID, r.Tag
		}
		for n := range r.Assets {
			f := &r.Assets[n]
			f.Size, f.State = sampleBytes100, sampleUploaded
			f.URL = githubBaseURL + marketRepo(*p) + pathReleasesDownload + r.Tag + pathSlash + f.Name
		}
		if err := a.GitHub.SaveRepositoryRelease(ctx, p.Repository.NumericID(), r, choice.HistoryTag, false); err != nil {
			t.Fatal(err)
		}
		got, err := v.market.marketRelease(ctx, item, choice, false)
		if err != nil {
			t.Fatal(err)
		}
		first := got.files[firstIndex]
		if runtime.GOOS != systemDarwin {
			if first.recommended {
				t.Fatal(first)
			}
			continue
		}
		if !first.recommended || first.Name != name || len(got.files) != len(r.Assets) ||
			got.plan.Choice.Profile != native.ID || got.plan.Origin.Profile != native.ID || got.plan.Result.ID != native.ID {
			t.Error(r.Tag, got.files, got.plan.Choice.Profile)
			continue
		}
		result, err := a.EnqueueCatalog(ctx, *got.plan, []int64{first.ID}, t.TempDir())
		if err != nil || len(result.Added) != singleItem {
			t.Fatal(result, err)
		}
		var origin app.CatalogOrigin
		if err := json.Unmarshal([]byte(result.Added[firstIndex].CatalogOrigin), &origin); err != nil ||
			origin.Profile != native.ID || origin.Manual || len(origin.Rules) != singleItem || origin.Rules[firstIndex] != native.Rules[firstIndex].ID {
			t.Fatal(origin, err)
		}
	}
}

func TestMarketTrackedReleaseUsesProfileTargets(t *testing.T) {
	tt, v := projectDefaultFixture(t, languageChinese)
	a, ctx := v.app, v.ctx
	a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var c catalog.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	p := c.Packages[firstIndex]
	rule := &p.Profiles[firstIndex].Rules[firstIndex]
	rule.Extension, rule.Include = sampleExe, nil
	display := c.Display[firstIndex]
	display.Profiles[firstIndex].Assets[firstIndex].Name = testArke0123SetupExe
	view := &app.CatalogView{Source: c.Source, Items: []app.CatalogItem{{Package: p, Display: display}}}
	v.market.view.Set(view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseWindows)())
	click(t, tt, v.tr(keyReleaseAmd64)())
	if !tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}

	repo := p.Repository
	id := repo.NumericID()
	if _, err := a.Store.AddRepository(ctx, marketRepo(p), id, uncategorizedID, github.Repository{ID: id, FullName: marketRepo(p)}); err != nil {
		t.Fatal(err)
	}
	r := github.Release{Owner: repo.Owner, Repo: repo.Name, ID: sampleID1, Tag: testV2, Provider: sourceOfficialAPI,
		PublishedAt: time.Now().Add(-time.Hour), FetchedAt: time.Now(), Assets: []github.Asset{
			{ID: sampleID2, Name: testArke0123SetupExe}, {ID: sampleID3, Name: testLinuxArm64},
		}}
	for n := range r.Assets {
		r.Assets[n].URL = githubBaseURL + marketRepo(p) + pathReleasesDownload + r.Tag + pathSlash + r.Assets[n].Name
	}
	publish := func(release github.Release) {
		t.Helper()
		if err := a.GitHub.SaveRepositoryRelease(ctx, id, release, emptyString, false); err != nil {
			t.Fatal(err)
		}
		// Stop the observer once it publishes the cached official release.
		run, cancel := context.WithTimeout(ctx, testSeconds5*time.Second)
		defer cancel()
		v.ctx = run
		v.post = func(fn func()) {
			fn()
			if cards := v.cards.Peek(); len(cards) != emptyCount && cards[firstIndex].Latest.Tag == release.Tag {
				cancel()
			}
		}
		a.Library.Notify()
		v.observeLibrary()
		v.ctx, v.post = ctx, v.background
		tt.Frame()
		if !tt.HasExactText(p.Name) || !tt.HasExactText(release.Tag) {
			t.Fatal(tt.Texts())
		}
	}
	withoutFiles := r
	withoutFiles.ID, withoutFiles.Tag, withoutFiles.Assets = sampleID4, testV1, nil
	withoutFiles.FetchedAt = r.FetchedAt.Add(-time.Minute)
	publish(withoutFiles)
	click(t, tt, v.tr(keyReleaseArm64)())
	if tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseAmd64)())
	publish(r)
	click(t, tt, v.tr(keyReleaseArm64)())
	if tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyReleaseLinux)())
	if !tt.HasExactText(p.Name) {
		t.Fatal(tt.Texts())
	}
}

func TestMarketSharedReleaseDialogs(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	raw, err := os.ReadFile(catalogSample)
	if err != nil {
		t.Fatal(err)
	}
	var source catalog.Catalog
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	source.Source.ID = fixtureCatalogID
	saveMarketFixture(t, a, source)
	a.Library.Icons = library.NewIcons(a.Store, &marketIconFixture{}, t.TempDir())
	view, err := a.CatalogView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	item := &view.Items[firstIndex]
	p := item.Package
	repo := p.Repository
	checked := time.Now().Add(-time.Minute)
	asset := github.Asset{ID: sampleID2, Name: testWinX64Zip, State: sampleUploaded, Size: sampleBytes20,
		URL: githubBaseURL + marketRepo(p) + pathReleasesDownload + testV2 + pathSlash + testWinX64Zip}
	linux := github.Asset{ID: sampleID3, Name: testSampleLinuxAarch64TarGz, State: sampleUploaded, Size: sampleBytes20,
		URL: githubBaseURL + marketRepo(p) + pathReleasesDownload + testV2 + pathSlash + testSampleLinuxAarch64TarGz}
	r := github.Release{Owner: repo.Owner, Repo: repo.Name, ID: sampleID1, Tag: testV2, Provider: sourceOfficialAPI,
		PublishedAt: checked.Add(-time.Hour), FetchedAt: checked, Assets: []github.Asset{asset, linux}}
	if err := a.GitHub.SaveRepositoryRelease(ctx, repo.NumericID(), r, emptyString, false); err != nil {
		t.Fatal(err)
	}
	requests := emptyCount
	a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		if requests == emptyCount && req.URL.Path != fixtureRoot {
			t.Error(req.URL.Path)
		}
		requests++
		return nil, network.ErrBudget
	})
	tt, v := shellWithTheme(t, false)
	tt.SetReduceMotion(true)
	tt.Resize(testDIP1440, testDIP900)
	v.app, v.ctx = a, ctx
	v.background = func(f func()) { f() }
	v.post = v.background
	d := v.market
	d.view.Set(&view)
	v.page.Set(pageMarket)
	tt.Frame()
	click(t, tt, p.Name)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseAssets)())
	hit := d.live[p.ID]
	// The README checks its parent. The cached release must not trigger a second request.
	if requests != singleItem || hit == nil || hit.tag != r.Tag || !tt.HasExactText(v.tr(keyCached)()) ||
		!tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	click(t, tt, v.tr(catLive)())
	tt.Frame()
	if requests != sampleCount2 || !tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	tt.Frame()
	if err := a.GitHub.InvalidateReleasePreview(ctx, r.Owner, r.Repo); err != nil {
		t.Fatal(err)
	}
	prefs := v.prefs.Peek()
	prefs.Directory = t.TempDir()
	v.prefs.Set(prefs)
	click(t, tt, v.tr(keyMarketDownload)())
	tt.Frame()
	q := d.quick.Peek()
	if requests != sampleCount3 || q == nil || q.release.Peek() == nil || !q.release.Peek().plan.Cached ||
		!tt.HasExactText(v.tr(catLimited)()) || !tt.HasText(date(checked)) || !tt.HasExactText(asset.Name) {
		t.Fatal(requests, tt.Texts())
	}
	q.filter.os.Set(catalog.Android)
	tt.Frame()
	if !tt.HasExactText(v.tr(keyMarketNoFilter)()) || tt.HasExactText(v.tr(keyMarketNoFiles)()) {
		t.Fatal(tt.Texts())
	}
	// Hold the refresh until the UI has rendered the pending state.
	q.filter.os.Set(catalog.Windows)
	q.filter.arch.Set(catalog.X64)
	tt.Frame()
	before := q.release.Peek()
	label := v.tr(catLive)()
	button, ok := tt.Find(label)
	if !ok || !tt.HasExactText(v.tr(keyReleaseUnverified)()) {
		t.Fatal(tt.Texts())
	}
	var refresh func()
	v.background = func(f func()) { refresh = f }
	tt.SetReduceMotion(false)
	click(t, tt, label)
	tt.Advance(testMilliseconds100 * time.Millisecond)
	tt.Frame()
	busy, ok := tt.AccessNamed(label)
	if !ok || !busy.Busy || !busy.Disabled || refresh == nil || q.release.Peek() != before ||
		!tt.HasExactText(asset.Name) || !tt.HasExactText(r.Tag) {
		t.Fatal(busy, tt.Texts())
	}
	if _, duplicate := tt.AccessNamed(v.tr(catLoading)()); duplicate {
		t.Fatal(tt.Texts())
	}
	menuPreview(t, tt, keyMarketRefreshing)
	tt.Advance(testMilliseconds200 * time.Millisecond)
	tt.Frame()
	if current, found := tt.Find(label); !found || current != button {
		t.Fatal(current, button)
	}
	v.background = v.post
	refresh()
	tt.Frame()
	if idle, found := tt.AccessNamed(label); !found || idle.Busy || idle.Disabled || !tt.HasExactText(asset.Name) {
		t.Fatal(idle, tt.Texts())
	}
	if q.filter.os.Peek() != catalog.Windows || q.filter.arch.Peek() != catalog.X64 || tt.HasExactText(linux.Name) {
		t.Fatal(q.filter.os.Peek(), q.filter.arch.Peek(), tt.Texts())
	}
	tt.SetReduceMotion(true)
	// A permanent move while refreshing the quick dialog also invalidates
	// the detail behind it. Neither may restore the catalog's older files.
	d.quick.Set(nil)
	tt.Frame()
	click(t, tt, p.Name)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseAssets)())
	tt.Frame()
	click(t, tt, v.tr(keyDownload)())
	tt.Frame()
	a.GitHub.HTTP = releaseHTTPFunc(func(*http.Request) (*http.Response, error) {
		return projectResponse(http.StatusMovedPermanently, emptyString), nil
	})
	click(t, tt, v.tr(catLive)())
	tt.Frame()
	if d.live[p.ID] != nil || d.quick.Peek() == nil || d.quick.Peek().release.Peek() != nil {
		t.Fatal(tt.Texts())
	}
	d.quick.Set(nil)
	tt.Frame()
	if !tt.HasText(v.tr(keyMarketBack)()) || tt.HasExactText(asset.Name) || tt.HasExactText(v.tr(keyMarketSnapshot)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyMarketBack)())
	click(t, tt, p.Name)
	tt.Frame()
	if !tt.HasText(v.tr(catRepo)()) || tt.HasExactText(v.tr(keyMarketSnapshot)()) || tt.HasExactText(asset.Name) {
		t.Fatal(tt.Texts())
	}
}
