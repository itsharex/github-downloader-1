package library

import (
	"runtime"
	"slices"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	targetWindows      = "windows"
	targetMac          = "darwin"
	targetLinux        = "linux"
	targetAndroid      = "android"
	targetIOS          = "ios"
	targetIPA          = "app.ipa"
	targetARMv7        = "armv7"
	targetX86          = "386"
	targetAPKArmv7     = "app-armeabi-v7a.apk"
	targetAPKX86       = "app-x86.apk"
	targetOther        = "other"
	targetWinSetup     = "app-windows-x64.exe"
	targetMacPackage   = "app-macos-arm64.dmg"
	targetUniversal    = "app-macos-universal.dmg"
	targetUniversal2   = "app-macos-universal2.zip"
	targetUniversalDMG = "app-universal.dmg"
	targetUniversalPkg = "app-universal2.pkg"
	targetLinuxPackage = "app-linux-x86_64.tar.gz"
	targetAPK          = "app-android-arm64-v8a.apk"
	targetSymbols      = "app-windows-arm64-debug.zip"
	targetSource       = "app-linux-arm64-source.zip"
	targetChecksum     = "app-windows-arm64.exe.sha256"
	targetSignature    = "app-windows-arm64.exe.sig"
)

func TestFilterReleaseTargets(t *testing.T) {
	cards := []Card{
		{Entry: store.Entry{ID: sampleID1, Repo: sampleOOld}, Latest: github.Release{Assets: []github.Asset{
			{Name: targetWinSetup}, {Name: targetMacPackage}, {Name: targetLinuxPackage},
			{Name: targetSymbols}, {Name: targetSource}, {Name: targetChecksum}, {Name: targetSignature},
		}}},
		{Entry: store.Entry{ID: sampleID2, Repo: sampleOPin, Pinned: true, Subscribed: true}, Latest: github.Release{Assets: []github.Asset{{Name: targetAPK}, {Name: targetIPA}, {Name: targetAPKArmv7}, {Name: targetAPKX86}}}},
		{Entry: store.Entry{ID: sampleID3, History: []store.History{{Path: targetWinSetup}}}},
	}
	IndexTargets(cards, nil, emptyString)
	for _, tc := range []struct {
		filter Filter
		count  int
		id     int64
	}{
		{Filter{}, sampleCount3, unsetID},
		{Filter{Target: Target{Arch: targetARM}}, sampleCount2, unsetID},
		{Filter{Target: Target{System: targetWindows}}, singleItem, sampleID1},
		{Filter{Target: Target{targetWindows, targetARM}}, emptyCount, unsetID},
		{Filter{Target: Target{targetMac, targetARM}}, singleItem, sampleID1},
		{Filter{Target: Target{targetLinux, targetARM}}, emptyCount, unsetID},
		{Filter{Target: Target{targetLinux, targetX64}}, singleItem, sampleID1},
		{Filter{Target: Target{targetAndroid, targetARM}}, singleItem, sampleID2},
		{Filter{Target: Target{targetAndroid, targetARMv7}}, singleItem, sampleID2},
		{Filter{Target: Target{targetAndroid, targetX86}}, singleItem, sampleID2},
		{Filter{Target: Target{targetAndroid, targetX64}}, emptyCount, unsetID},
		{Filter{Target: Target{targetIOS, targetOther}}, singleItem, sampleID2},
		{Filter{Target: Target{targetIOS, targetARM}}, emptyCount, unsetID},
		{Filter{Target: Target{targetOther, targetARM}}, emptyCount, unsetID},
		{Filter{Target: Target{targetOther, targetOther}}, emptyCount, unsetID},
		{Filter{Target: Target{Arch: targetARM}, Subscribed: true}, singleItem, sampleID2},
		{Filter{Target: Target{Arch: targetARM}, Search: sampleOOld}, singleItem, sampleID1},
	} {
		got := tc.filter.Apply(cards)
		if len(got) != tc.count || tc.id != unsetID && got[firstIndex].ID != tc.id {
			t.Error(tc.filter, got)
		}
	}
}

func TestMacUniversalReleaseTargets(t *testing.T) {
	for _, name := range []string{targetUniversal, targetUniversal2, targetUniversalDMG, targetUniversalPkg} {
		r := github.Release{Assets: []github.Asset{{Name: name}}}
		cards := []Card{{Latest: r}, {Snapshot: &r}}
		IndexTargets(cards, nil, emptyString)
		for _, arch := range []string{targetARM, targetX64} {
			filter := Filter{Target: Target{System: targetMac, Arch: arch}}
			if got := filter.Apply(cards); len(got) != len(cards) {
				t.Error(name, arch, len(got))
			}
		}
		for _, target := range []Target{{targetMac, targetOther}, {targetMac, targetX86}, {targetWindows, targetARM}} {
			if got := (Filter{Target: target}).Apply(cards); len(got) != emptyCount {
				t.Error(name, target, len(got))
			}
		}
	}
}

func TestTargetRefreshOnSameRelease(t *testing.T) {
	old := []Card{{Entry: store.Entry{ID: sampleID1}, Latest: github.Release{ID: sampleID2, Tag: testV1, Assets: []github.Asset{{Name: targetWinSetup}}}}}
	IndexTargets(old, nil, emptyString)
	next := slices.Clone(old)
	next[firstIndex].Latest.Assets = []github.Asset{{Name: targetMacPackage}}
	IndexTargets(next, old, emptyString)
	win := Filter{Target: Target{targetWindows, targetX64}}
	mac := Filter{Target: Target{targetMac, targetARM}}
	if len(win.Apply(old)) != singleItem || len(win.Apply(next)) != emptyCount || len(mac.Apply(next)) != singleItem {
		t.Fatal(old, next)
	}
}

func TestRecommendedBytesFollowDisplayRelease(t *testing.T) {
	assets := []github.Asset{{Name: targetWinSetup, Size: sampleCount2}, {Name: targetMacPackage, Size: sampleCount2}, {Name: targetLinuxPackage, Size: sampleCount2}}
	r := github.Release{ID: sampleID2, Tag: testV1, Assets: assets}
	cards := []Card{{Entry: store.Entry{ID: sampleID1}, Latest: r}}
	IndexTargets(cards, nil, emptyString)
	if (runtime.GOOS == targetWindows && runtime.GOARCH == targetX64 || runtime.GOOS == targetMac && runtime.GOARCH == targetARM || runtime.GOOS == targetLinux && runtime.GOARCH == targetX64) && cards[firstIndex].RecommendedBytes != sampleCount2 {
		t.Fatal(cards)
	}
	next := slices.Clone(cards)
	snapshot := r
	snapshot.Assets = []github.Asset{{Name: targetChecksum, Size: sampleCount3}}
	next[firstIndex].Snapshot = &snapshot
	IndexTargets(next, cards, emptyString)
	if next[firstIndex].RecommendedBytes != emptyCount {
		t.Fatal(next)
	}
}

const (
	targetChinese    = "zh-Hans"
	targetEnglish    = "en"
	targetDBX        = "dbx"
	targetDBXTag     = "v0.6.79"
	targetDBXEnglish = "DBX_0.6.79_x64_en-US.msi"
	targetDBXSetup   = "DBX_0.6.79_x64-setup.exe"
)

func TestRecommendedBytesFollowLanguage(t *testing.T) {
	if runtime.GOOS != targetWindows || runtime.GOARCH != targetX64 {
		t.Skip(targetWinSetup)
	}
	r := github.Release{ID: sampleID2, Repo: targetDBX, Tag: targetDBXTag, Assets: []github.Asset{{ID: sampleID1, Name: targetDBXEnglish, Size: sampleCount2}, {ID: sampleID2, Name: targetDBXSetup, Size: sampleCount3}}}
	cards := []Card{{Entry: store.Entry{ID: sampleID1}, Latest: r}}
	IndexTargets(cards, nil, targetChinese)
	next := slices.Clone(cards)
	IndexTargets(next, cards, targetEnglish)
	if cards[firstIndex].RecommendedBytes != sampleCount3 || next[firstIndex].RecommendedBytes != sampleCount2 {
		t.Fatal(cards, next)
	}
}
