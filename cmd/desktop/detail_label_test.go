package main

import (
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"slices"
	"testing"
)

const (
	detailSampleCount = 1234567
	detailSampleStars = "1,234,567"
	detailSampleABI   = "arm64-v8a"
	detailSampleNotes = "## Changes\n- **Fix** a crash\n- [Issue](https://example.com) closed"
	detailSampleFix   = "Fix a crash"
	detailSampleIssue = "Issue closed"
)

func TestProjectLabel(t *testing.T) {
	const (
		originalName = "GitHub Downloader"
		ownRepo      = "Lifei6671/GitHub-Downloader"
		otherRepo    = "another/github-downloader"
		expectedName = "GitTrove"
	)
	if got := projectLabel(ownRepo, originalName); got != expectedName {
		t.Fatal(got)
	}
	if got := projectLabel(otherRepo, originalName); got != originalName {
		t.Fatal(got)
	}
}

func TestDetailLabels(t *testing.T) {
	if got := detailStars(detailSampleCount); got != detailSampleStars {
		t.Fatal(got)
	}
	if got := apkArchitecture(languageChinese, assetmatch.ParseFeatures(detailSampleABI, emptyString).Arch); got != apkTitleArm64 {
		t.Fatal(got)
	}
	if got := detailNotes(detailSampleNotes); !slices.Equal(got, []string{detailSampleFix, detailSampleIssue}) {
		t.Fatal(got)
	}
}
