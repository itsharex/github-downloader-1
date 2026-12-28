package main

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

func apkChoices(r github.Release, q github.Query, abis []string, api int, recommended int64) ([]github.Asset, int64) {
	var files []github.Asset
	for _, a := range r.Assets {
		switch {
		case q.AssetURL != emptyString:
			if a.URL == q.AssetURL {
				files = append(files, a)
			}
		case assetmatch.AndroidCandidate(a, r.Repo, r.Tag, abis, api).APK:
			files = append(files, a)
		}
	}
	rank := func(a github.Asset) int {
		n := assetmatch.AndroidCandidate(a, r.Repo, r.Tag, abis, api).Rank
		if n < first {
			return len(abis) + one
		}
		return n
	}
	slices.SortStableFunc(files, func(a, b github.Asset) int { return cmp.Compare(rank(a), rank(b)) })

	if !slices.ContainsFunc(files, func(a github.Asset) bool { return a.ID == recommended }) {
		recommended = first
	}
	return files, recommended
}

// Unknown or ambiguous builds always need an explicit choice.
func singleAPK(files []github.Asset, recommended int64) bool {
	return len(files) == one && recommended != first && files[first].ID == recommended
}

type historyFilter uint8

const (
	historyAll historyFilter = iota
	historyStable
	historyPre
)

func (kind historyFilter) selectRows(rows []github.Release) []github.Release {
	if kind == historyAll {
		return rows
	}
	var matches []github.Release
	for _, r := range rows {
		if r.Prerelease == (kind == historyPre) {
			matches = append(matches, r)
		}
	}
	return matches
}

// Keep the full release available, with APKs before other platforms' files.
// Never reorder the cached release or discard attachments with unknown ABIs.
func mobileAttachments(r github.Release, abis []string, api int) []github.Asset {
	files, _ := apkChoices(r, github.Query{}, abis, api, first)
	if len(files) == first {
		return r.Assets
	}
	for _, a := range r.Assets {
		if !assetmatch.AndroidCandidate(a, r.Repo, r.Tag, abis, api).APK {
			files = append(files, a)
		}
	}
	return files
}

type detailTab uint8

const (
	detailIntro detailTab = iota
	detailChangelog
	detailAssets
	detailTabCount
)

func sectionHighlight(dock ui.Rect, gap, lead, tail float32) ui.Rect {
	step := (dock.W + gap) / float32(detailTabCount)
	l, r := min(lead, tail), max(lead, tail)
	dock.X += step * l
	dock.W = step*(one+r-l) - gap
	return dock
}
