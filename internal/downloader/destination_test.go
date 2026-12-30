package downloader

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const automaticFilename = "example.tar.gz"

func TestSameAssetMetadataEditRequiresOfficialEvidence(t *testing.T) {
	original := Resource{URL: fileAppZip, RepositoryID: sampleID1, ReleaseID: sampleID2, AssetID: sampleID3,
		Size: emptyBytes, SHA256: emptyHash(), DigestSource: sourceOfficialAPI, UpdatedAt: sampleV1}
	edited := original
	edited.UpdatedAt = testV2
	if !original.SameAsset(edited) || !edited.SameAsset(original) {
		t.Fatal(edited)
	}
	for _, change := range []func(*Resource){
		func(r *Resource) { r.RepositoryID++ },
		func(r *Resource) { r.ReleaseID = unsetID },
		func(r *Resource) { r.AssetID = unsetID },
		func(r *Resource) { r.Size++ },
		func(r *Resource) { r.Size = unknownSize },
		func(r *Resource) { r.DigestSource = emptyString },
		func(r *Resource) { r.SHA256 = emptyString },
		func(r *Resource) { r.SHA256 = testDigest },
	} {
		other := edited
		change(&other)
		if original.SameAsset(other) || other.SameAsset(original) {
			t.Fatal(other)
		}
	}
}

func TestSelectionReservationsAndIdentity(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4, UpdatedAt: sampleV1}, Name: fileAppZip}
	other := item
	other.Resource.AssetID = sampleID2
	bad := item
	bad.Name = testEscape
	bad.Resource.AssetID = sampleID3
	huge := item
	huge.Resource.Size = math.MaxInt64
	if _, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, huge}); !errors.Is(err, ErrDiskSpace) || len(e.Tasks()) != emptyCount {
		t.Fatal(err, e.Tasks())
	}
	result, err := e.EnqueueBatch(t.Context(), dir, []Selection{item, bad, item, other})
	added := result.Added
	if result.Skipped != wantCount1 || len(result.Failed) != singleItem || result.Failed[firstIndex].Resource.AssetID != sampleID3 {
		t.Fatal(result)
	}
	if retry, err := e.EnqueueBatch(t.Context(), dir, result.Failed); err == nil || len(retry.Added) != emptyCount || len(e.Tasks()) != wantCount2 {
		t.Fatal(retry, err)
	}
	if err == nil || len(added) != wantCount2 || added[firstIndex].Path == added[secondIndex].Path || added[secondIndex].Resource.AssetID != sampleID2 {
		t.Fatal(added, err)
	}
	if err := e.RunQueued(t.Context(), added[firstIndex].ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item, other}); err != nil || len(got) != emptyCount {
		t.Fatal(got, err)
	}
	if err := os.Remove(added[firstIndex].Path); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, sampleCount2)
	for range sampleCount2 {
		go func() {
			got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item})
			if err != nil {
				t.Error(err)
			}
			done <- len(got)
		}()
	}
	if count := <-done + <-done; count != wantCount1 {
		t.Fatal(count)
	}
	item.Resource.UpdatedAt = testV2
	if got, err := e.EnqueueSelection(t.Context(), dir, []Selection{item}); err != nil || len(got) != singleItem {
		t.Fatal(got, err)
	}
}

func TestEnqueueReusesCheckedCopyAndRechecksPending(t *testing.T) {
	e, server, path := fixture(t, http.NotFound)
	ctx := t.Context()
	dir := filepath.Dir(path)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
	if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
		t.Fatal(err)
	}
	e.publishTask(Task{ID: testData, State: StateCompleted, Resource: item.Resource, Path: path, Committed: sampleBytes4, FinalSHA256: digest(testData)})
	got, err := e.EnqueueBatch(ctx, dir, []Selection{item})
	if err != nil || got.Skipped != singleItem || len(got.Reused) != singleItem || got.Reused[firstIndex] != testData {
		t.Fatal(got, err)
	}
	if _, ok := e.Files.paths.Load(path); !ok {
		t.Fatal(path)
	}
	item.Redownload = true
	items := []Selection{item}
	checks := e.CheckCompleted(ctx, items)
	got, err = e.EnqueueBatch(ctx, dir, items)
	if err != nil || len(got.Added) != singleItem {
		t.Fatal(got, err)
	}
	got, err = e.EnqueueCheckedBatch(ctx, dir, items, checks)
	if err != nil || got.Skipped != singleItem || len(got.Reused) != emptyCount {
		t.Fatal(got, err)
	}
}

func TestEnqueueRechecksCopiesAfterDigestUpgrade(t *testing.T) {
	for _, tc := range []struct{ present, official bool }{
		{false, true}, {true, true}, {false, false}, {true, false},
	} {
		e, server, path := fixture(t, http.NotFound)
		ctx := t.Context()
		dir := filepath.Dir(path)
		item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
		if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
			t.Fatal(err)
		}
		older := filepath.Join(dir, testTest)
		if tc.present {
			if err := os.WriteFile(older, []byte(testTest), privateFileMode); err != nil {
				t.Fatal(err)
			}
		}
		e.publishTask(Task{ID: testData, State: StateCompleted, Resource: item.Resource, Path: path, Committed: sampleBytes4, FinalSHA256: digest(testData), CompletedAt: time.Now()})
		e.publishTask(Task{ID: testTest, State: StateCompleted, Resource: item.Resource, Path: older, Committed: sampleBytes4, FinalSHA256: digest(testTest)})
		checks := e.CheckCompleted(ctx, []Selection{item})
		if tc.official {
			item.Resource.SHA256, item.Resource.DigestSource = digest(testTest), sourceOfficialAPI
		} else {
			item.ExpectedSHA256, item.CatalogOrigin = digest(testTest), sampleCatalogOrigin
		}
		got, err := e.EnqueueCheckedBatch(ctx, dir, []Selection{item}, checks)
		if err != nil {
			t.Fatal(err)
		}
		if tc.present {
			if len(got.Reused) != singleItem || got.Reused[firstIndex] != testTest || len(got.Added) != emptyCount {
				t.Error(tc, got)
			}
		} else if len(got.Added) != singleItem || got.Skipped != emptyCount {
			t.Error(tc, got)
		}
	}
}

func TestEnqueueRejectsChangedPrecheckedCopy(t *testing.T) {
	for n, change := range []func(string) error{
		os.Remove,
		func(path string) error {
			return os.WriteFile(path, []byte(testEvil), privateFileMode)
		},
		func(path string) error {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			other := filepath.Join(filepath.Dir(path), testAnother)
			if err := os.WriteFile(other, []byte(testEvil), privateFileMode); err != nil {
				return err
			}
			if err := os.Chtimes(other, info.ModTime(), info.ModTime()); err != nil {
				return err
			}
			return os.Rename(other, path)
		},
	} {
		e, server, path := fixture(t, http.NotFound)
		item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
		if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
			t.Fatal(err)
		}
		e.publishTask(Task{ID: testData, State: StateCompleted, Resource: item.Resource, Path: path, Committed: sampleBytes4, FinalSHA256: digest(testData)})
		ctx, items := t.Context(), []Selection{item}
		checks := e.CheckCompleted(ctx, items)
		if err := change(path); err != nil {
			t.Fatal(err)
		}
		got, err := e.EnqueueCheckedBatch(ctx, filepath.Dir(path), items, checks)
		if err != nil || len(got.Added) != singleItem || got.Skipped != emptyCount || len(got.Reused) != emptyCount {
			t.Error(n, got, err, checks.byID[testData].stamp)
		}
	}
}

func TestEnqueueReusesOlderCopyAfterMove(t *testing.T) {
	e, server, path := fixture(t, http.NotFound)
	dir := filepath.Dir(path)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
	latest := Task{ID: testData, State: StateCompleted, Resource: item.Resource, Path: path, Committed: sampleBytes4, FinalSHA256: digest(testData), CompletedAt: time.Now()}
	older := latest
	older.ID, older.Path, older.CompletedAt = testTest, filepath.Join(dir, testTest), time.Time{}
	for _, task := range []Task{latest, older} {
		if err := os.WriteFile(task.Path, []byte(testData), privateFileMode); err != nil {
			t.Fatal(err)
		}
		e.publishTask(task)
	}
	ctx, items := t.Context(), []Selection{item}
	checks := e.CheckCompleted(ctx, items)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got, err := e.EnqueueCheckedBatch(ctx, dir, items, checks)
	if err != nil || len(got.Reused) != singleItem || got.Reused[firstIndex] != older.ID || len(got.Added) != emptyCount {
		t.Fatal(got, err)
	}
}

func TestEnqueueSkipsConcurrentCompletion(t *testing.T) {
	e, server, path := fixture(t, http.NotFound)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
	ctx, items := t.Context(), []Selection{item}
	checks := e.CheckCompleted(ctx, items)
	e.publishTask(Task{ID: testData, State: StateCompleted, Resource: item.Resource, Path: path, Committed: sampleBytes4, FinalSHA256: digest(testData)})
	got, err := e.EnqueueCheckedBatch(ctx, filepath.Dir(path), items, checks)
	if err != nil || got.Skipped != singleItem || len(got.Added) != emptyCount || len(got.Reused) != emptyCount {
		t.Fatal(got, err)
	}
}

func TestExplicitRedownload(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	dir := t.TempDir()
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4}, Name: fileAppZip}
	enqueue := func(want int) []Task {
		t.Helper()
		added, err := e.EnqueueSelection(t.Context(), dir, []Selection{item})
		if err != nil || len(added) != want {
			t.Fatal(added, err)
		}
		return added
	}
	original := enqueue(singleItem)[firstIndex]
	if err := e.RunQueued(t.Context(), original.ID, nil); err != nil {
		t.Fatal(err)
	}
	enqueue(emptyCount)
	item.Redownload = true
	duplicate := enqueue(singleItem)[firstIndex]
	enqueue(emptyCount)
	if duplicate.ID == original.ID || duplicate.Path == original.Path || duplicate.Resource != original.Resource {
		t.Fatal(original, duplicate)
	}
	if err := e.RunQueued(t.Context(), duplicate.ID, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{original.Path, duplicate.Path} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != testTest {
			t.Fatal(path, err)
		}
	}
}

func TestCancelSnapshot(t *testing.T) {
	e, server, _ := fixture(t, http.NotFound)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4, UpdatedAt: sampleV1}, Name: fileAppZip}
	added, err := e.EnqueueSelection(t.Context(), t.TempDir(), []Selection{item})
	if err != nil {
		t.Fatal(err)
	}
	shown := added[firstIndex]
	stale := shown
	stale.Generation++
	if err := e.CancelSnapshot(t.Context(), stale); err != nil || e.Tasks()[firstIndex].State != shown.State {
		t.Fatal(err, e.Tasks())
	}
	stale = shown
	stale.State = StatePaused
	if err := e.CancelSnapshot(t.Context(), stale); err != nil || e.Tasks()[firstIndex].State != shown.State {
		t.Fatal(err, e.Tasks())
	}
	shown.State = StateDownloading
	live := shown
	live.Transferred = sampleCount1
	if err := e.save(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(shown.TempPath, sampleOccupied), directoryMode); err != nil {
		t.Fatal(err)
	}
	if err := e.CancelSnapshot(t.Context(), shown); !errors.Is(err, ErrCancelCleanup) || e.Tasks()[firstIndex].State != StateCanceled {
		t.Fatal(err, e.Tasks())
	}
	if err := e.CancelSnapshot(t.Context(), shown); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(shown.TempPath, sampleOccupied)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(shown.TempPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shown.TempPath, []byte(testX), privateFileMode); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(t.Context(), e.db, e.http)
	if err != nil || reopened.Tasks()[firstIndex].Error != emptyString {
		t.Fatal(err)
	}
	if _, err := os.Stat(shown.TempPath); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestAutomaticDestinations(t *testing.T) {
	e, server, _ := fixture(t, func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(testTest)); err != nil {
			t.Error(err)
		}
	})
	r := Resource{URL: server.URL, Size: sampleBytes4}
	dir := filepath.Join(t.TempDir(), applicationName)
	for _, bad := range []string{emptyString, parentDir, testEscape, testAB, testAB2, testAB3, testTrailing, testA} {
		if _, err := e.EnqueueIn(t.Context(), r, dir, bad); err == nil {
			t.Fatalf(msgAccepted, bad)
		}
	}
	first, err := e.EnqueueIn(t.Context(), r, dir, automaticFilename)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path != filepath.Join(dir, automaticFilename) {
		t.Fatal(first.Path)
	}
	if err := e.RunQueued(t.Context(), first.ID, nil); err != nil {
		t.Fatal(err)
	}
	results := make(chan string, sampleCount2)
	for range sampleCount2 {
		go func() {
			task, err := e.EnqueueIn(t.Context(), r, dir, automaticFilename)
			if err != nil {
				t.Error(err)
			}
			results <- filepath.Base(task.Path)
		}()
	}
	names := map[string]bool{<-results: true, <-results: true}
	if !names[testExample1TarGz] || !names[testExample2TarGz] {
		t.Fatal(names)
	}
	if data, err := os.ReadFile(first.Path); err != nil || string(data) != testTest {
		t.Fatalf(msgExistingFileChanged, data, err)
	}
}

const (
	fileAppZip     = "app.zip"
	sampleOccupied = "occupied"
	sampleV1       = "v1"
)

func TestCancelTransferFollowsPhaseWithinGeneration(t *testing.T) {
	e, server, _ := fixture(t, http.NotFound)
	item := Selection{Resource: Resource{URL: server.URL, AssetID: sampleID1, Size: sampleBytes4, UpdatedAt: sampleV1}, Name: fileAppZip}
	added, err := e.EnqueueSelection(t.Context(), t.TempDir(), []Selection{item})
	if err != nil {
		t.Fatal(err)
	}
	shown := added[firstIndex]
	live := shown
	live.State = StateDownloading
	live.Transferred = sampleCount1
	if err := e.save(t.Context(), live); err != nil {
		t.Fatal(err)
	}
	stale := shown
	stale.Generation++
	if err := e.CancelTransfer(t.Context(), stale); err != nil || e.Tasks()[firstIndex].State != StateDownloading {
		t.Fatal(err, e.Tasks())
	}
	if err := e.CancelTransfer(t.Context(), shown); err != nil || e.Tasks()[firstIndex].State != StateCanceled {
		t.Fatal(err, e.Tasks())
	}
}
