package library

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/sys/windows"
)

func iconExeFixture(t *testing.T) (string, []byte) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, testExe)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, privateFileMode); err != nil {
		t.Fatal(err)
	}
	name, convertErr := windows.UTF16PtrFromString(file)
	if convertErr != nil {
		t.Fatal(convertErr)
	}
	h, _, err := kernel.NewProc(testBeginUpdateResourceW).Call(uintptr(unsafe.Pointer(name)), sampleCount1)
	if h == wantCount0 {
		t.Fatal(err)
	}
	group := []byte{sampleCount0, sampleCount0, sampleCount1, sampleCount0, sampleCount1, sampleCount0, sampleCount64, sampleCount64, sampleCount0, sampleCount0, sampleCount1, sampleCount0, sampleCount32, sampleCount0, sampleCount0, sampleCount0, sampleCount0, sampleCount0, sampleCount1, sampleCount0}
	frame := iconFixture(t, sampleCount64, sampleCount64)
	binary.LittleEndian.PutUint32(group[sampleCount14:], uint32(len(frame)))
	for typ, data := range map[windows.ResourceID][]byte{windows.RT_GROUP_ICON: group, windows.RT_ICON: frame} {
		if ok, _, err := kernel.NewProc(testUpdateResourceW).Call(h, uintptr(typ), sampleCount1, sampleCount0, uintptr(unsafe.Pointer(&data[firstIndex])), uintptr(len(data))); ok == wantCount0 {
			t.Fatal(err)
		}
	}
	if ok, _, err := kernel.NewProc(testEndUpdateResourceW).Call(h, sampleCount0); ok == wantCount0 {
		t.Fatal(err)
	}

	return file, frame
}

func TestProjectIconPreventsPackageExtraction(t *testing.T) {
	file, _ := iconExeFixture(t)
	project := iconFixture(t, sampleCount48, sampleCount48)
	var calls int
	i := iconsForTest(t, func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case sampleCount1:
			return iconResponse(http.StatusOK, testReadme, []byte(testLogoAppIconPng)), nil
		case sampleCount2:
			return iconResponse(http.StatusOK, testFirst, project), nil
		default:
			t.Fatal(msgUnexpectedRequest, calls)
			return nil, nil
		}
	})
	var card Card
	card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, testOwnerRepo, testDev
	card.History = []store.History{{Path: file, TaskID: testDownload1}}
	for _, task := range []string{testDownload1, testSecond} {
		card.History[firstIndex].TaskID = task
		data, err := i.RefreshVisible(t.Context(), card, nil)
		rec, _, loadErr := i.cached(t.Context(), card.ID, card.Repo, false)
		if err != nil || loadErr != nil || rec.Embedded || rec.FileKey != emptyString || !bytes.Equal(data, project) || calls != sampleCount2 {
			t.Fatal(err, loadErr, rec, calls)
		}
	}
}

func TestDownloadedIconAfterProjectMiss(t *testing.T) {
	file, frame := iconExeFixture(t)
	for _, downloaded := range []bool{false, true} {
		calls := emptyCount
		i := iconsForTest(t, func(*http.Request) (*http.Response, error) {
			calls++
			return iconResponse(http.StatusNotFound, emptyString, nil), nil
		})
		var card Card
		card.ID, card.Repo, card.Metadata.DefaultBranch = sampleCount1, testOwnerRepo, testDev
		if !downloaded {
			if data, err := i.RefreshVisible(t.Context(), card, nil); err != nil || len(data) != emptyCount {
				t.Fatal(err, len(data))
			}
		}
		card.History = []store.History{{Path: file, TaskID: testDownload1}}
		data, err := i.RefreshVisible(t.Context(), card, nil)
		if err != nil || !bytes.Equal(data, frame) || calls != sampleCount1 {
			t.Fatal(err, len(data), calls)
		}
	}
}

func TestDownloadedExeIconBeforeNetwork(t *testing.T) {
	file, frame := iconExeFixture(t)
	i := iconsForTest(t, func(*http.Request) (*http.Response, error) { t.Fatal(msgUnexpectedNetworkRequest); return nil, nil })
	var card Card
	card.ID, card.Repo = sampleCount1, testOwnerApp
	card.History = []store.History{{Path: file, TaskID: testDownload1}}
	ctx := t.Context()
	got, err := i.RefreshVisible(ctx, card, nil)
	if err != nil || !bytes.Equal(got, frame) {
		t.Fatal(msgMissingEmbeddedImage, len(got), err)
	}
	manual, err := i.SetLocal(ctx, sampleCount1, card.Repo, iconFixture(t, sampleCount48, sampleCount48))
	if err != nil {
		t.Fatal(err)
	}
	card.Metadata.DefaultBranch = testMain
	if data, err := i.RefreshVisible(ctx, card, nil); err != nil || !bytes.Equal(manual, data) {
		t.Fatal(msgManualIconLost, err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if data, err := i.SetLocal(ctx, sampleCount1, card.Repo, nil); err != nil || !bytes.Equal(got, data) {
		t.Fatal(msgCachedIconLost, err)
	}
	if data, err := i.RefreshVisible(ctx, card, nil); err != nil || !bytes.Equal(got, data) {
		t.Fatal(msgReReadMissingFile, err)
	}
}

func TestMSIProductIcon(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	file := filepath.Join(dir, testTestMsi)
	icon := filepath.Join(dir, testLogoIcoMSIProductIcon)
	frame := iconFixture(t, sampleCount64, sampleCount64)
	if err := os.WriteFile(icon, icoFixture(frame, sampleCount64), privateFileMode); err != nil {
		t.Fatal(err)
	}
	name, convertErr := windows.UTF16PtrFromString(file)
	if convertErr != nil {
		t.Fatal(convertErr)
	}
	closeHandle := func(handle uintptr) {
		t.Helper()
		if rc, _, err := closeMSI.Call(handle); rc != wantCount0 {
			t.Error(rc, err)
		}
	}
	var db uint32
	if rc, _, callErr := openDatabase.Call(uintptr(unsafe.Pointer(name)), sampleCount3, uintptr(unsafe.Pointer(&db))); rc != wantCount0 {
		t.Fatal(msgCreate, rc, callErr)
	}
	func() {
		defer closeHandle(uintptr(db))
		exec := func(sql string, record uintptr) {
			t.Helper()
			query, convertErr := windows.UTF16PtrFromString(sql)
			if convertErr != nil {
				t.Fatal(convertErr)
			}
			var view uint32
			if rc, _, callErr := openView.Call(uintptr(db), uintptr(unsafe.Pointer(query)), uintptr(unsafe.Pointer(&view))); rc != wantCount0 {
				t.Fatal(msgOpen, sql, rc, callErr)
			}
			defer closeHandle(uintptr(view))
			if rc, _, callErr := executeView.Call(uintptr(view), record); rc != wantCount0 {
				t.Fatal(msgExecute, sql, rc, callErr)
			}
		}
		exec(testSQLMSIProductIconCreateProperty, sampleCount0)
		exec(testSQLMSIProductIconCreateIcon, sampleCount0)
		exec(testSQLMSIProductIconInsertProperty, sampleCount0)
		record, _, createErr := msi.NewProc(testMsiCreateRecord).Call(sampleCount1)
		if record == wantCount0 {
			t.Fatal(createErr)
		}
		defer closeHandle(record)
		p, convertErr := windows.UTF16PtrFromString(icon)
		if convertErr != nil {
			t.Fatal(convertErr)
		}
		if rc, _, callErr := msi.NewProc(testMsiRecordSetStreamW).Call(record, sampleCount1, uintptr(unsafe.Pointer(p))); rc != wantCount0 {
			t.Fatal(msgStream, rc, callErr)
		}
		exec(testSQLMSIProductIconInsertIcon, record)
		if rc, _, callErr := msi.NewProc(testMsiDatabaseCommit).Call(uintptr(db)); rc != wantCount0 {
			t.Fatal(msgCommit, rc, callErr)
		}
	}()
	if got := packageIcon(file); !bytes.Equal(got, frame) {
		t.Fatal(msgMSIProductIconMissing, len(got))
	}
}
