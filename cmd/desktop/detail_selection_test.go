package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	detailTestABI        = "arm64-v8a"
	detailTestSDK        = 34
	detailTestRepo       = "weather"
	detailTestURL        = "https://github.com/test/weather/releases/download/v5.2.9/weather.apk"
	detailTestUnexpected = "unexpected APK choice: %v, recommendation %d"
	detailTestHistory    = "wrong release order or filter: %v"
)

func TestDetailQuickAPK(t *testing.T) {
	abis := []string{detailTestABI}
	universal := github.Asset{ID: historyNewestDownload, Name: apkSampleUniversal, URL: detailTestURL}
	native := github.Asset{ID: historyOlderDownload, Name: apkSampleBare}
	unknown := github.Asset{ID: historyOlderDownload, Name: apkSampleUnknown}
	for _, tc := range []struct {
		files    []github.Asset
		complete bool
		target   int64
		quick    bool
	}{
		{[]github.Asset{universal}, true, universal.ID, true},
		{[]github.Asset{universal, native}, true, native.ID, false},
		{[]github.Asset{native}, false, first, false},
		{[]github.Asset{unknown}, true, first, false},
	} {
		r := github.Release{ID: historyRepoID, Tag: apkSampleTag, Repo: detailTestRepo, Assets: tc.files}
		best := assetmatch.RecommendAndroid(r, tc.complete, abis, detailTestSDK)
		got, id := apkChoices(r, github.Query{}, abis, detailTestSDK, best)
		if tc.target != id || len(got) != len(tc.files) || id != first && got[first].ID != id || singleAPK(got, id) != tc.quick {
			t.Fatalf(detailTestUnexpected, got, id)
		}
	}
	r := github.Release{ID: historyRepoID, Tag: apkSampleTag, Repo: detailTestRepo, Assets: []github.Asset{native, universal}}
	got, id := apkChoices(r, github.Query{AssetURL: detailTestURL}, abis, detailTestSDK, native.ID)
	if len(got) != one || got[first].ID != universal.ID || singleAPK(got, id) {
		t.Fatalf(detailTestUnexpected, got, id)
	}
}
func TestDetailHistoryFilters(t *testing.T) {
	rows := []github.Release{{ID: historyNewestDownload, Prerelease: true}, {ID: historyOlderDownload}}
	for filter, want := range map[historyFilter]int64{historyStable: historyOlderDownload, historyPre: historyNewestDownload} {
		got := filter.selectRows(rows)
		if len(got) != one || got[first].ID != want {
			t.Fatalf(detailTestHistory, got)
		}
	}
	if all := historyAll.selectRows(rows); len(all) != len(rows) || all[first].ID != historyNewestDownload || all[one].ID != historyOlderDownload {
		t.Fatalf(detailTestHistory, all)
	}
}

func TestMobileAttachmentOrder(t *testing.T) {
	const other = "desktop.zip"
	r := github.Release{Repo: detailTestRepo, Assets: []github.Asset{{Name: other}, {Name: apkSampleUniversal}, {Name: apkSampleBare}}}
	ordered := mobileAttachments(r, []string{detailTestABI}, detailTestSDK)
	if len(ordered) != len(r.Assets) || ordered[first].Name != apkSampleBare || ordered[one].Name != apkSampleUniversal || ordered[len(ordered)-one].Name != other || r.Assets[first].Name != other {
		t.Fatal(ordered)
	}
}

func TestSectionHighlightMovesContinuously(t *testing.T) {
	const (
		inset      = 4
		slotWidth  = 100
		barWidth   = (slotWidth+inset)*float32(detailTabCount) - inset
		badSection = "unexpected highlight for tab %d: %+v"
		badStretch = "highlight jumped or crossed the leading edge: %+v"
	)
	bar := ui.Rect{X: inset, W: barWidth}
	for tab := range detailTabCount {
		slot := float32(tab)
		r := sectionHighlight(bar, inset, slot, slot)
		if r.X != bar.X+(slotWidth+inset)*slot || r.W != slotWidth {
			t.Fatalf(badSection, tab, r)
		}
	}
	mid := sectionHighlight(bar, inset, one, navHalf)
	if mid.W <= slotWidth || mid.X <= bar.X || mid.X+mid.W > bar.X+bar.W || mid != sectionHighlight(bar, inset, navHalf, one) {
		t.Fatalf(badStretch, mid)
	}
}
