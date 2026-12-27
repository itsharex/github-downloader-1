package main

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	libraryOldTag            = "v5.2.4"
	librarySampleInstalled   = "5.2.4"
	libraryExpectedRecent    = "最近下载：v5.2.4"
	libraryExpectedUpdate    = "可下载新版：v5.2.9"
	libraryExpectedPackage   = "已下载安装包：v5.2.4"
	libraryExpectedInstalled = "系统安装版本：5.2.4"
	libraryExpectedTracked   = "尚未下载  最新 v5.2.9"
	librarySamplePaused      = "已暂停"
	libraryExpectedPaused    = "已暂停 40%"
	librarySampleBytes       = 40
)

func TestLibraryVersionSummary(t *testing.T) {
	var e app.MobileEntry
	e.Latest = apkSampleTag
	check := func(installed, pkg, want, next string) {
		t.Helper()
		summary, update := libraryVersions(languageChinese, &e, installed, pkg)
		if summary != want || update != next {
			t.Error(summary, update)
		}
	}
	check(emptyString, emptyString, libraryExpectedTracked, emptyString)
	e.History = []store.History{{Tag: libraryOldTag}}
	e.State, e.Tag = library.AndroidUpdate, apkSampleTag
	check(librarySampleInstalled, emptyString, libraryExpectedRecent, libraryExpectedUpdate)
	e.State, e.Latest = library.AndroidCurrent, libraryOldTag
	check(emptyString, libraryOldTag, libraryExpectedPackage, emptyString)
	check(librarySampleInstalled, libraryOldTag, libraryExpectedInstalled, emptyString)
	check(emptyString, emptyString, libraryExpectedRecent, emptyString)
}

func TestLibraryTaskSummary(t *testing.T) {
	var e app.MobileEntry
	e.RepositoryID, e.ReleaseID, e.AssetID = historyRepoID, historyNewestDownload, historyOlderDownload
	task := downloader.Task{State: downloader.StatePaused, Committed: librarySampleBytes, Resource: downloader.Resource{RepositoryID: e.RepositoryID, ReleaseID: e.ReleaseID, AssetID: e.AssetID, Size: percentScale}}
	if !libraryTaskMatches(&e, task) || libraryProgress(languageChinese, librarySamplePaused, task) != libraryExpectedPaused {
		t.Fatal(task)
	}
	task.Resource.Size = first
	if libraryProgress(languageChinese, librarySamplePaused, task) != librarySamplePaused {
		t.Fatal(task)
	}
	for _, state := range []string{downloader.StateCanceled, downloader.StateCompleted} {
		task.State = state
		if libraryTaskMatches(&e, task) {
			t.Fatal(state)
		}
	}
	task.State = downloader.StatePaused
	for _, field := range []*int64{&task.Resource.RepositoryID, &task.Resource.ReleaseID, &task.Resource.AssetID} {
		*field++
		if libraryTaskMatches(&e, task) {
			t.Fatal(task.Resource)
		}
		*field--
	}
}

const (
	bookmarkSamplePath = "Example/Reader"
	bookmarkLinkPath   = "example/reader"
	bookmarkLocalID    = 104
)

func TestBookmarkTargetsOnlyMatchingLibraryEntry(t *testing.T) {
	entry := &app.MobileEntry{Entry: store.Entry{ID: bookmarkLocalID, RepositoryID: historyRepoID, Repo: bookmarkSamplePath}}
	rows := []*app.MobileEntry{entry}
	check := func(id, want int64) {
		t.Helper()
		if got := bookmarkEntryID(rows, id, bookmarkLinkPath); got != want {
			t.Fatal(id, got, want)
		}
	}
	check(historyRepoID, bookmarkLocalID)
	check(historyOtherRepo, first)
	check(first, bookmarkLocalID)
	entry.SharedPath = true
	check(first, first)
	check(historyRepoID, bookmarkLocalID)
	entry.RepositoryID = first
	entry.SharedPath = false
	check(first, first)
	check(historyRepoID, first)
}

func TestManagementVersions(t *testing.T) {
	var e app.MobileEntry
	check := func(main, base, repo string) {
		t.Helper()
		tag, downloaded, latest := managementVersions(&e)
		if tag != main || downloaded != base || latest != repo {
			t.Fatal(tag, downloaded, latest)
		}
	}
	e.State, e.Tag, e.Base, e.Latest = library.AndroidCurrent, libraryOldTag, libraryOldTag, libraryOldTag
	check(libraryOldTag, emptyString, emptyString)
	e.Latest = apkSampleTag
	check(libraryOldTag, emptyString, apkSampleTag)
	e.Tag, e.State = apkSampleTag, library.AndroidUpdate
	check(apkSampleTag, libraryOldTag, emptyString)
	e.Base, e.State = emptyString, library.AndroidAvailable
	check(apkSampleTag, emptyString, emptyString)
}
