package main

import (
	"fmt"
	"strings"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	labelLibraryRecent      = "android_library_recent"
	labelLibraryUpdate      = "android_library_update"
	labelLibraryLatest      = "android_library_latest"
	labelLibraryPackage     = "android_library_package"
	labelLibraryInstalled   = "android_library_installed"
	labelLibraryProgress    = "android_library_progress"
	labelLibraryDownloading = "android_library_downloading"
	labelNever              = "android_never"
	percentScale            = 100
)

// A checked release may have multiple artifacts. A different download must
// not replace its update or install action.
func libraryTaskMatches(e *app.MobileEntry, t downloader.Task) bool {
	r := t.Resource
	return e.RepositoryID != first && r.RepositoryID == e.RepositoryID &&
		(e.ReleaseID == first || e.ReleaseID == r.ReleaseID) &&
		(e.AssetID == first || e.AssetID == r.AssetID) &&
		t.State != downloader.StateCompleted && t.State != downloader.StateCanceled
}

func libraryProgress(language, status string, t downloader.Task) string {
	if t.Resource.Size <= first {
		return status
	}
	n := max(t.Transferred, t.Committed)
	return fmt.Sprintf(locales.T(language, labelLibraryProgress), status, int(float64(n)/float64(t.Resource.Size)*percentScale))
}

// An APK in Downloads does not prove whether Android installed it. Only a
// package version reported by the device is presented as installed.
func libraryVersions(language string, e *app.MobileEntry, installed, packageTag string) (summary, update string) {
	if e.State == library.AndroidUpdate {
		update = fmt.Sprintf(locales.T(language, labelLibraryUpdate), e.Tag)
	} else if installed != emptyString {
		return fmt.Sprintf(locales.T(language, labelLibraryInstalled), installed), emptyString
	} else if packageTag != emptyString {
		return fmt.Sprintf(locales.T(language, labelLibraryPackage), packageTag), emptyString
	}
	summary = locales.T(language, labelNever)
	if len(e.History) > first {
		recent := e.History[first].Tag
		summary = fmt.Sprintf(locales.T(language, labelLibraryRecent), recent)
		if recent == e.Latest {
			return summary, update
		}
	}
	if update == emptyString && e.Latest != emptyString {
		summary += historySpacing + fmt.Sprintf(locales.T(language, labelLibraryLatest), e.Latest)
	}
	return summary, update
}

// Bookmarks address a local library entry, not the GitHub numeric ID.
// Only use the path for links that have no ID and no known previous owner.
func bookmarkEntryID(rows []*app.MobileEntry, repositoryID int64, path string) int64 {
	for _, e := range rows {
		if e.RepositoryID == first {
			continue
		}
		if e.RepositoryID == repositoryID || (repositoryID == first && !e.SharedPath && strings.EqualFold(e.Repo, path)) {
			return e.ID
		}
	}
	return first
}

// Only collapse equivalent versions. A repository's latest release may
// have no APK, and the device's installed package is observed separately.
func managementVersions(e *app.MobileEntry) (tag, downloaded, latest string) {
	tag, downloaded, latest = e.Tag, e.Base, e.Latest
	if downloaded == tag {
		downloaded = emptyString
	}
	if latest == tag || latest == downloaded {
		latest = emptyString
	}
	return
}
