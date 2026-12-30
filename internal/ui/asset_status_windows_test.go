package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

func TestAssetLockedCopy(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.ctx = t.Context()
	v.background = func(fn func()) { fn() }
	v.post = v.background
	path := filepath.Join(t.TempDir(), testWinX64Zip)
	if err := os.WriteFile(path, []byte(sampleOk), privateFileMode); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(sampleOk))
	a := github.Asset{ID: sampleID2, Name: testWinX64Zip, Size: sampleBytes2}
	r := github.Release{Owner: testO, Repo: testR, Tag: testV2, Assets: []github.Asset{a}}
	done := downloader.Task{ID: testA, Path: path, State: downloader.StateCompleted, FinalSHA256: hex.EncodeToString(hash[:]), Resource: downloader.Resource{AssetID: a.ID, Size: a.Size}}
	v.showTestRelease(r)
	v.tasks.Set([]downloader.Task{done})
	tt.Frame()
	if !tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, emptyCount, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, emptyCount)
	if err != nil {
		t.Fatal(err)
	}
	v.showTestRelease(r)
	tt.Frame()
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	if !v.assetFiles.unreadable.PeekHas(testA) || tt.HasExactText(v.tr(keyAssetRetry)()) || tt.HasExactText(v.tr(keyDownload)()) || !tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	tt.Frame()
	if v.assetFiles.unreadable.PeekHas(testA) || !tt.HasExactText(v.tr(keyAssetDownloaded)()) {
		t.Fatal(tt.Texts())
	}
}
