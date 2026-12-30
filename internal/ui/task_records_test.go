package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

func TestTaskRecordScopeAndOpen(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	ctx, dir := t.Context(), t.TempDir()
	db, err := store.Open(filepath.Join(dir, sampleLibraryDb))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	save := func(id, name, state string) {
		t.Helper()
		task := downloader.Task{ID: id, Path: filepath.Join(dir, name), State: state,
			Resource: downloader.Resource{URL: urlGithubComORReleasesDownloadV1AppZip}}
		if err := db.SaveTask(ctx, id, task); err != nil {
			t.Fatal(err)
		}
	}
	save(testA, testCompleteZip, downloader.StateCompleted)
	save(testB, testAppZip, downloader.StateCompleted)
	save(testC, testFailedZip, downloader.StateFailed)
	save(testD, testPausedZip, downloader.StatePaused)
	save(testE, testUnknownZip, downloader.StateCanceled)
	path := filepath.Join(dir, testCompleteZip)
	if err := os.WriteFile(path, []byte(testA), privateFileMode); err != nil {
		t.Fatal(err)
	}
	engine, err := downloader.New(ctx, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Shutdown()
	v.ctx, v.app = ctx, &app.App{Downloads: engine, Library: library.New(db, nil, nil)}
	v.background = func(f func()) { f() }
	v.post = func(f func()) { f() }
	v.refreshTasks(false)
	click(t, tt, wantDownloads)
	clear, confirm := v.tr(keyClearRecords)(), v.tr(keyConfirmClearRecords)()
	before, _ := tt.Find(testCompleteZip)
	click(t, tt, clear)
	if after, ok := tt.Find(testCompleteZip); !ok || before != after {
		t.Fatal(before, after)
	}
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, keyClearRecords+extPng), tt.Image())
	}
	if !tt.HasText(fmt.Sprintf(v.tr(keyClearFailedHint)(), sampleCount4)) {
		t.Fatal(tt.Texts())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(confirm) || len(engine.Tasks()) != sampleCount5 {
		t.Fatal(tt.Texts())
	}
	click(t, tt, clear)
	click(t, tt, wantWaiting)
	if _, shown := tt.Find(v.tr(keyRemoveRecord)()); shown || tt.HasText(confirm) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantFailed)
	if _, shown := tt.Find(v.tr(keyOpenDownload)()); shown {
		t.Fatal(tt.Texts())
	}
	click(t, tt, clear)
	if !tt.HasText(fmt.Sprintf(v.tr(keyClearFailedHint)(), singleItem)) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, wantCompleted)
	click(t, tt, clear)
	if !tt.HasText(fmt.Sprintf(v.tr(keyClearRecordsHint)(), sampleCount2)) {
		t.Fatal(tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(testCompleteZip)
	tt.Frame()
	if tt.HasText(confirm) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, clear)
	// A completion arriving after the prompt must not join the selection.
	next := append(v.tasks.Peek(), downloader.Task{ID: testCompleteZip, Path: path, State: downloader.StateCompleted})
	v.tasks.Set(next)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf(v.tr(keyClearRecordsHint)(), singleItem)) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, confirm)
	if !tt.Checked(wantCompleted) || len(engine.Tasks()) != sampleCount4 || !tt.HasText(v.tr(keyNoTasksFound)()) {
		t.Fatal(tt.Texts(), engine.Tasks())
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != testA {
		t.Fatal(err, data)
	}
	entries, err := db.Library(ctx)
	if err != nil || len(entries) != singleItem || len(entries[firstIndex].History) != singleItem || entries[firstIndex].History[firstIndex].TaskID != testA {
		t.Fatal(err, entries)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type(testAppZip)
	tt.Frame()
	click(t, tt, v.tr(keyOpenDownload)())
	if !tt.HasText(v.tr(keyDownloadGone)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyRemoveRecord)())
	if tasks := engine.Tasks(); len(tasks) != sampleCount3 || tasks[firstIndex].ID != testC || !tt.Checked(wantCompleted) {
		t.Fatal(tasks, tt.Texts())
	}
}

func TestFailedRecordDiscardConfirmation(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(true)
	v.tasks.Set([]downloader.Task{{ID: testA, State: downloader.StateFailed, Path: testFailedZip, Committed: sampleBytes100}})
	click(t, tt, wantDownloads)
	click(t, tt, v.tr(keyRemoveRecord)())
	if !tt.HasText(v.tr(keyConfirmClearRecords)()) || !tt.Focused(v.tr(keyKeepTask)()) {
		t.Fatal(tt.Texts())
	}
	tt.Key(noModifiers, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(v.tr(keyConfirmClearRecords)()) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyRemoveRecord)())
	updated := v.tasks.Peek()[firstIndex]
	updated.Generation++
	v.tasks.Set([]downloader.Task{updated})
	tt.Frame()
	if tt.HasText(v.tr(keyConfirmClearRecords)()) {
		t.Fatal(tt.Texts())
	}
}

func TestTaskRecordExit(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		tt, v := shellFixture(t)
		tt.SetReduceMotion(reduced)
		v.page.Set(pageDownloads)
		first := downloader.Task{ID: testA, State: downloader.StateCompleted, Path: testCompleteZip}
		second := downloader.Task{ID: testB, State: downloader.StateFailed, Path: testFailedZip}
		v.tasks.Set([]downloader.Task{first, second})
		tt.Frame()
		tt.Advance(time.Second)
		position := func(name string) float32 {
			t.Helper()
			rect, ok := tt.Find(testFailedZip)
			if !ok {
				t.Fatal(tt.Texts())
			}
			if dir := os.Getenv(testStitchPreview); !reduced && dir != emptyString {
				savePreview(t, filepath.Join(dir, name+extPng), tt.Image())
			}
			return rect.Y
		}
		start := position(testA)
		v.tasks.Set([]downloader.Task{second})
		tt.Frame()
		tt.Advance(testMilliseconds50 * time.Millisecond)
		mid := position(testB)
		// Incoming snapshots cannot interrupt the collapse or bring the row back.
		v.tasks.Set([]downloader.Task{second})
		tt.Frame()
		tt.Advance(testMilliseconds300 * time.Millisecond)
		end := position(testC)
		if mid >= start || mid < end || (mid == end) != reduced || tt.HasText(testCompleteZip) {
			t.Fatal(reduced, start, mid, end, tt.Texts())
		}
	}
}

func TestTaskRecordOverlappingExits(t *testing.T) {
	tt, v := shellFixture(t)
	tt.SetReduceMotion(false)
	v.page.Set(pageDownloads)
	tasks := []downloader.Task{
		{ID: testA, State: downloader.StateCompleted, Path: testCompleteZip},
		{ID: testB, State: downloader.StateCompleted, Path: testAppZip},
		{ID: testC, State: downloader.StateCanceled, Path: testUnknownZip},
	}
	v.tasks.Set(tasks)
	tt.Frame()
	tt.Advance(time.Second)
	v.tasks.Set(tasks[secondIndex:])
	tt.Frame()
	tt.Advance(testMilliseconds50 * time.Millisecond)
	v.tasks.Set(nil)
	tt.Frame()
	tt.Advance(testMilliseconds50 * time.Millisecond)
	if tt.HasText(v.tr(keyEmpty)()) {
		t.Fatal(tt.Texts())
	}
	tt.Advance(testMilliseconds300 * time.Millisecond)
	if !tt.HasText(v.tr(keyEmpty)()) {
		t.Fatal(tt.Texts())
	}
}

func TestTaskFileFeedback(t *testing.T) {
	var job func()
	v := &desktopShell{post: func(f func()) { f() }, background: func(f func()) { job = f }}
	tt := ui.NewTester(func() {
		v.window, v.language = ui.Current(), ui.NewSignal(languageChinese)
		v.taskFileButton(iconExternalLink, keyOpenDownload, func() error { return nil })
	}, testDIP100, testDIP100)
	defer tt.Close()
	tt.Frame()
	label := v.tr(keyOpenDownload)()
	before, _ := tt.Find(label)
	click(t, tt, label)
	if info, ok := tt.AccessNamed(label); !ok || !info.Busy || !info.Disabled || job == nil {
		t.Fatal(info)
	}
	job()
	tt.Frame()
	if info, ok := tt.AccessNamed(label); !ok || info.Busy || info.Disabled || !slices.Contains(tt.Announcements(), v.tr(keyDownloadOpened)()) {
		t.Fatal(info, tt.Texts())
	}
	tt.Advance(resultDuration + time.Second)
	if after, ok := tt.Find(label); !ok || after != before {
		t.Fatal(before, after)
	}
}
