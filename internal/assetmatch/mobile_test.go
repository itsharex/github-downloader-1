package assetmatch

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	mobileRepo      = "Bettbox"
	mobileTag       = "v1.20.6"
	mobileBase      = "Bettbox-1.20.6-android-"
	mobileARM       = mobileBase + "arm64-v8a.apk"
	mobileOther     = mobileBase + "standard-arm64-v8a.apk"
	mobile32        = mobileBase + "armeabi-v7a.apk"
	mobileUniversal = mobileBase + "universal.apk"
	mobileUnknown   = mobileBase + "release.apk"
	mobileDebug     = mobileBase + "debug-arm64-v8a.apk"
	mobileSplitAPK  = mobileBase + "split-arm64-v8a.apk"
	mobileFuture    = mobileBase + "minSdk39-arm64-v8a.apk"
	mobileAlpine    = "alpine-aarch64.apk"
	mobileRouter    = "openwrt-arm64.apk"
	mobileAPI       = 36
	mobileID        = 1
	mobileNext      = 2
)

func TestMobileRecommendation(t *testing.T) {
	if !StandaloneAPK(github.Asset{Name: mobileARM}, mobileRepo, mobileTag) || StandaloneAPK(github.Asset{Name: mobileSplitAPK}, mobileRepo, mobileTag) {
		t.Fatal(mobileSplitAPK)
	}
	arm := []string{tokenArm64V8a}
	old := []string{tokenArmeabiV7a}
	for _, tc := range []struct {
		abis  []string
		files []string
		want  int64
	}{
		{arm, []string{mobileARM}, mobileID},
		{arm, []string{mobileARM, mobileOther}, emptyCount},
		{arm, []string{mobileUniversal, mobileARM}, mobileNext},
		{old, []string{mobileARM, mobile32}, mobileNext},
		{old, []string{mobileARM}, emptyCount},
		{arm, []string{mobileUniversal}, mobileID},
		{arm, []string{mobileUnknown}, emptyCount},
		{arm, []string{mobileSplitAPK}, emptyCount},
		{arm, []string{mobileFuture}, emptyCount},
		{arm, []string{mobileDebug}, emptyCount},
	} {
		r := github.Release{Repo: mobileRepo, Tag: mobileTag, ID: mobileID}
		for i, name := range tc.files {
			r.Assets = append(r.Assets, github.Asset{ID: int64(i + mobileID), Name: name})
		}
		if got := RecommendAndroid(r, true, tc.abis, mobileAPI); got != tc.want || RecommendAndroid(r, false, tc.abis, mobileAPI) != emptyCount {
			t.Error(tc, got, ParseFeatures(tc.files[firstIndex], mobileTag))
		}
	}
	for _, name := range []string{mobileRouter, mobileAlpine} {
		if AndroidCandidate(github.Asset{Name: name}, mobileRepo, mobileTag, arm, mobileAPI).APK {
			t.Error(name)
		}
	}
}
