package library

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testAndroidSingle  = 1
	testAndroidRepo    = "sample"
	testAndroidABI     = "arm64-v8a"
	testAndroidAPI     = 36
	testAndroidOld     = "v2.1"
	testAndroidBest    = "v2.2"
	testAndroidNew     = "v2.3"
	testAndroidFirst   = 21
	testAndroidSecond  = 22
	testAndroidThird   = 23
	testAndroidAPK     = "sample-android-arm64-v8a.apk"
	testAndroidOther   = "sample-foss-android-arm64-v8a.apk"
	testAndroidDesktop = "windows"
)

func TestAndroidBaselineSurvivesDowngrade(t *testing.T) {
	target := AndroidTarget{ABIs: []string{testAndroidABI}, API: testAndroidAPI}
	file := github.Asset{ID: testAndroidSecond, Name: testAndroidAPK}
	history := func(id int64, tag string) store.History {
		os, arch, _ := assetmatch.DisplayTarget(file, tag, testAndroidRepo)
		return store.History{ReleaseID: id, AssetID: id, Tag: tag, OriginalName: file.Name, TargetOS: os, TargetArch: arch, TargetVariant: assetmatch.ParseFeatures(file.Name, tag).Template}
	}
	best := history(testAndroidSecond, testAndroidBest)
	old := history(testAndroidFirst, testAndroidOld)
	windows := store.History{ReleaseID: testAndroidThird, AssetID: testAndroidThird, TargetOS: testAndroidDesktop, Tag: testAndroidNew}
	r := github.Release{ID: best.ReleaseID, Repo: testAndroidRepo, Tag: best.Tag, Assets: []github.Asset{file}}
	check := func(state AndroidState, rows ...store.History) AndroidVersion {
		t.Helper()
		v := target.Compare(r, rows)
		if v.State != state {
			t.Fatal(v, state, rows)
		}
		return v
	}
	if v := check(AndroidCurrent, old, windows, best); v.Base != best.Tag {
		t.Fatal(v)
	}
	check(AndroidUpdate, old, windows)
	r.Assets = append(r.Assets, github.Asset{ID: testAndroidThird, Name: testAndroidOther})
	check(AndroidCurrent, old, best)
	check(AndroidUpdate, old)
	r.Assets = r.Assets[:testAndroidSingle]
	r.Assets[firstIndex].Name = testAndroidOther
	check(AndroidReview, old)
	r.Assets = nil
	check(AndroidChanged, best)
	r.ID, r.Tag = windows.ReleaseID, windows.Tag
	check(AndroidMissing, old, windows)
	windows.TargetOS = emptyString
	check(AndroidReview, old, windows)
	windows.ReleaseID = best.ReleaseID
	check(AndroidChanged, windows)
}
