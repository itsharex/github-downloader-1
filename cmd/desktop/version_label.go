package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	labelHistoryCount  = "android_history_count"
	labelHistorySingle = "android_history_single"
	historySpacing     = "  "
)

// The list may omit embedded assets. Never represent that as zero APKs.
func versionMetadata(language string, r github.Release) string {
	var date string
	if !r.PublishedAt.IsZero() {
		date = r.PublishedAt.UTC().Format(time.DateOnly)
	}
	if r.ListedAPKs == nil {
		return date
	}
	var count int
	for _, name := range r.ListedAPKs {
		if assetmatch.StandaloneAPK(github.Asset{Name: name}, r.Repo, r.Tag) {
			count++
		}
	}
	label := labelHistoryCount
	if count == one {
		label = labelHistorySingle
	}
	return strings.TrimSpace(date + historySpacing + fmt.Sprintf(locales.T(language, label), count))
}

// MobileLibrary returns the completed downloads newest first. Use numeric
// identities so a reused path or a retagged release cannot take this badge.
func recentRelease(entries []*app.MobileEntry, repositoryID int64) int64 {
	if repositoryID != first {
		for _, e := range entries {
			if e.RepositoryID == repositoryID && len(e.History) > first {
				return e.History[first].ReleaseID
			}
		}
	}
	return first
}
