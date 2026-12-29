package main

import (
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	historyRepoID         = 22
	historyOtherRepo      = 23
	historyNewestDownload = 123
	historyOlderDownload  = 456
	historyDate           = "2026-12-18"
	historySplit          = "weather-split-arm64.apk"
	historyRouter         = "openwrt-arm64.apk"
	historyTwo            = historyDate + "  2 个 APK 安装包"
	historyOne            = historyDate + "  1 APK"
	historyZero           = historyDate + "  0 个 APK 安装包"
)

func TestVersionMetadata(t *testing.T) {
	date, err := time.Parse(time.DateOnly, historyDate)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		language string
		files    []string
		want     string
	}{
		{languageChinese, nil, historyDate},
		{languageChinese, []string{}, historyZero},
		{apkSampleEnglish, []string{apkSampleBare, historySplit, historyRouter}, historyOne},
		{languageChinese, []string{apkSampleBare, apkSampleFoss, historySplit, historyRouter}, historyTwo},
	} {
		row := github.Release{PublishedAt: date, Tag: apkSampleTag, ListedAPKs: tc.files}
		if got := versionMetadata(tc.language, row); got != tc.want {
			t.Error(tc, got)
		}
	}
}

func TestRecentReleaseUsesCompletedDownloadIdentity(t *testing.T) {
	history := []store.History{{ReleaseID: historyNewestDownload}, {ReleaseID: historyOlderDownload}}
	rows := []*app.MobileEntry{
		{Entry: store.Entry{History: history}},
		{Entry: store.Entry{RepositoryID: historyOtherRepo}},
		{Entry: store.Entry{RepositoryID: historyRepoID, History: history}},
	}
	if recentRelease(rows, historyRepoID) != historyNewestDownload || recentRelease(rows, first) != first || recentRelease(rows, historyOtherRepo) != first {
		t.Fatal(rows)
	}
}
