//go:build darwin || linux

package downloader

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	testContentURI    = "content://media/external_primary/downloads/17"
	testPriorURI      = "content://media/external_primary/downloads/12"
	testMediaURL      = "https://github.com/sample/repo/releases/download/v1/asset.bin"
	testNumberedName  = "asset (1).bin"
	testRecordFail    = "CREATE TRIGGER fail BEFORE INSERT ON download_history BEGIN SELECT RAISE(ABORT,'full'); END"
	testRecordRestore = "DROP TRIGGER fail"
	testLostToken     = "unregistered"
	testMediaOwner    = "sample"
	testMediaRepo     = "repo"
	testMediaFile     = "pending"
)

// Exercise real descriptor ownership and the real store. Only the resolver
// and its visibility/acknowledgement failures are simulated.
type mediaFixture struct {
	row                                MediaEntry
	path                               string
	inserts, releases, deletes, writes int
	denied                             bool
}

func (f *mediaFixture) call(action MediaAction, m Publication) (MediaEntry, error) {
	switch action {
	case MediaFind:
		if f.denied {
			return MediaEntry{}, os.ErrPermission
		}
	case MediaInsert:
		f.inserts++
		f.row = MediaEntry{URI: testContentURI, Name: mediaPrefix + m.Token + filepath.Ext(m.OriginalName), Pending: true}
	case MediaWrite, MediaRead:
		flags := unix.O_RDONLY
		if action == MediaWrite {
			f.writes++
			flags = unix.O_RDWR | unix.O_CREAT | unix.O_TRUNC
		}
		fd, err := unix.Open(f.path, flags, privateFileMode)
		return MediaEntry{FD: fd, Available: reserveBytes + sampleSize4096}, err
	case MediaRename:
		f.row.Name = m.OriginalName
	case MediaRelease:
		f.releases++
		f.row.Pending = false
		f.row.Name = testNumberedName
		return MediaEntry{}, os.ErrDeadlineExceeded
	case MediaDelete:
		f.deletes++
		f.row = MediaEntry{}
		return MediaEntry{}, os.Remove(f.path)
	}
	return f.row, nil
}

func requireMedia(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func privateAsset(t *testing.T) (*Engine, Task, *mediaFixture) {
	t.Helper()
	e, _, path := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error(ReasonNetwork) })
	dir := filepath.Dir(path)
	f := &mediaFixture{path: filepath.Join(dir, testMediaFile)}
	e.Media = f.call
	r := Resource{URL: testMediaURL, Owner: testMediaOwner, Repo: testMediaRepo, Size: int64(len(testData)), SHA256: digest(testData), DigestSource: sourceOfficialWeb}
	task, err := e.EnqueueForGrant(t.Context(), Selection{Resource: r, Name: testAssetBin}, dir, Publication{TargetVariant: testGood})
	requireMedia(t, err)
	requireMedia(t, os.WriteFile(task.TempPath, []byte(testData), privateFileMode))
	task.State = StateFinalizing
	task.Committed = r.Size
	task.FinalSHA256 = r.SHA256
	requireMedia(t, e.save(t.Context(), task))
	return e, task, f
}

func TestMediaHistoryFailureReconcilesOnce(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	conn, err := sql.Open(legacyDriver, filepath.Join(filepath.Dir(task.Path), databaseFilename))
	requireMedia(t, err)
	defer conn.Close()
	_, err = conn.ExecContext(ctx, testRecordFail)
	requireMedia(t, err)
	if err = e.Run(ctx, task.ID, nil); err == nil || f.row.Pending || !e.Tasks()[firstIndex].Media.Intent {
		t.Fatal(err, e.Tasks())
	}
	if err = e.Cancel(ctx, task.ID); !errors.Is(err, ErrPublishing) {
		t.Fatal(err)
	}
	if _, err = os.Stat(task.TempPath); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, testRecordRestore)
	requireMedia(t, err)
	recovered, err := New(ctx, e.db, nil)
	requireMedia(t, err)
	recovered.Media = f.call
	requireMedia(t, recovered.RecoverMedia(ctx))
	requireMedia(t, recovered.RecoverMedia(ctx))
	done := recovered.Tasks()[firstIndex]
	if !done.Verified() || done.Media.URI != testContentURI || done.Path != task.Path || done.Media.Name != testNumberedName || f.releases != singleIncrement || f.inserts != singleIncrement {
		t.Fatal(done, f)
	}
	if _, err = os.Stat(task.TempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	entries, err := e.db.Library(ctx)
	requireMedia(t, err)
	if len(entries) != singleIncrement || len(entries[firstIndex].History) != singleIncrement {
		t.Fatal(entries)
	}
	h := entries[firstIndex].History[firstIndex]
	if h.TargetVariant != testGood || h.Path != emptyString || h.ContentURI != testContentURI || h.DisplayName != testNumberedName || h.OriginalName != testAssetBin || h.OriginalURL != task.Resource.URL || h.FinalSHA256 != task.FinalSHA256 {
		t.Fatal(h)
	}
	paths, err := e.db.HistoryPaths(ctx)
	if err != nil || len(paths) != emptyCount {
		t.Fatal(paths, err)
	}
	requireMedia(t, recovered.ClearCompleted(ctx))
	if len(recovered.Tasks()) != emptyCount {
		t.Fatal(recovered.Tasks())
	}
}

func TestUnknownMediaIsNotCanceledOrCompleted(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	task.Media.URI = testPriorURI
	task.Media.Token = testLostToken
	task.Media.Intent = true
	task.Media.Name = testAssetBin
	requireMedia(t, e.save(ctx, task))
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	f.denied = true
	requireMedia(t, e.RecheckMedia(ctx, task.ID, true))
	recovered, err := New(ctx, e.db, nil)
	requireMedia(t, err)
	recovered.Media = f.call
	requireMedia(t, recovered.RecoverMedia(ctx))
	requireMedia(t, recovered.ClearCompleted(ctx))
	ended := recovered.Tasks()[firstIndex]
	if ended.State != StateUnknown || ended.Media.Ended.IsZero() || ended.Media.Cleanup || ended.Media.URI != testPriorURI || f.inserts+f.deletes+f.releases != emptyCount {
		t.Fatal(ended, f)
	}
	entries, err := e.db.Library(ctx)
	if err != nil || len(entries) != emptyCount {
		t.Fatal(entries, err)
	}
	next, err := recovered.EnqueueForGrant(ctx, Selection{Resource: task.Resource, Name: testAssetBin}, filepath.Dir(task.Path), Publication{})
	requireMedia(t, err)
	if next.ID == task.ID || next.Media.Token != emptyString || next.Path != task.Path {
		t.Fatal(next)
	}
	requireMedia(t, recovered.ForgetUnknown(ctx, ended))
	if left := recovered.Tasks(); len(left) != singleIncrement || left[firstIndex].ID != next.ID {
		t.Fatal(left)
	}
}

func TestMediaMissingBeforeReleaseNeedsExplicitSave(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	task.Media.Token = testLostToken
	requireMedia(t, e.save(ctx, task))
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	if err := e.Cancel(ctx, task.ID); !errors.Is(err, ErrPublishing) || f.deletes != emptyCount {
		t.Fatal(err, f)
	}
	task.Media.URI = testPriorURI
	requireMedia(t, e.save(ctx, task))
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	// A relocated row is unavailable for sharing, but recovery must not
	// treat it as permission to allocate a second public copy.
	f.row = MediaEntry{Moved: true}
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	if got := e.Tasks()[firstIndex].Media; !got.Review || got.URI != testPriorURI || got.Replaces != emptyString {
		t.Fatal(got)
	}
	f.row = MediaEntry{Missing: true}
	requireMedia(t, e.save(ctx, task))
	requireMedia(t, e.RecoverMedia(ctx))
	if f.inserts != emptyCount || e.Tasks()[firstIndex].Media.Replaces != testPriorURI {
		t.Fatal(f, e.Tasks())
	}
	requireMedia(t, os.WriteFile(task.TempPath, []byte(testEvil), privateFileMode))
	if err := e.Run(ctx, task.ID, nil); !errors.Is(err, ErrPrivateCopy) || f.inserts != emptyCount {
		t.Fatal(err, f)
	}
	requireMedia(t, os.WriteFile(task.TempPath, []byte(testData), privateFileMode))
	requireMedia(t, e.Run(ctx, task.ID, nil))
	if f.inserts != singleIncrement || f.releases != singleIncrement || e.Tasks()[firstIndex].Media.Token == testLostToken {
		t.Fatal(f)
	}
}

func TestMediaCancellationBoundary(t *testing.T) {
	for _, gate := range []MediaAction{MediaRename, MediaRelease} {
		t.Run(string(gate), func(t *testing.T) {
			e, task, f := privateAsset(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			e.Media = func(op MediaAction, m Publication) (MediaEntry, error) {
				if op == gate {
					cancel()
				}
				return f.call(op, m)
			}
			err := e.Run(ctx, task.ID, nil)
			if gate == MediaRename {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				requireMedia(t, e.Cancel(t.Context(), task.ID))
				if f.deletes != singleIncrement || f.releases != emptyCount || e.Tasks()[firstIndex].State != StateCanceled {
					t.Fatal(f, e.Tasks())
				}
			} else if err != nil || e.Tasks()[firstIndex].State != StateCompleted || f.deletes != emptyCount || f.releases != singleIncrement {
				t.Fatal(err, f, e.Tasks())
			}
		})
	}
}

func TestMediaLegacyPrivateFileWaitsForUser(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	task.State = StateCompleted
	task.Media = Publication{}
	requireMedia(t, os.Rename(task.TempPath, task.Path))
	requireMedia(t, e.save(ctx, task))
	requireMedia(t, e.RecoverMedia(ctx))
	if e.Tasks()[firstIndex].State != StateFinalizing || f.inserts != emptyCount {
		t.Fatal(e.Tasks())
	}
	requireMedia(t, e.Run(ctx, task.ID, nil))
	if f.inserts != singleIncrement || e.Tasks()[firstIndex].Media.OriginalName != testAssetBin {
		t.Fatal(e.Tasks())
	}
}

func TestMediaPublishedContentMismatchNeverReissued(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	task.Media.Token = testLostToken
	task.Media.URI = testPriorURI
	task.Media.Name = testAssetBin
	task.Media.Intent = true
	f.row = MediaEntry{URI: testPriorURI, Name: testAssetBin}
	requireMedia(t, e.save(ctx, task))
	requireMedia(t, os.WriteFile(f.path, []byte(testEvil), privateFileMode))
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	requireMedia(t, os.WriteFile(f.path, []byte(testData), privateFileMode))
	requireMedia(t, e.RecheckMedia(ctx, task.ID, true))
	if e.Tasks()[firstIndex].State != StateCompleted || f.inserts+f.writes+f.deletes+f.releases != emptyCount {
		t.Fatal(e.Tasks(), f)
	}
}

func TestMediaMoveLeftStalePendingRow(t *testing.T) {
	for _, gate := range []MediaAction{MediaRename, MediaRelease} {
		t.Run(string(gate), func(t *testing.T) {
			testStalePendingRow(t, gate)
		})
	}
}

func testStalePendingRow(t *testing.T, gate MediaAction) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	e.Media = func(action MediaAction, m Publication) (MediaEntry, error) {
		if action == gate {
			requireMedia(t, os.Rename(f.path, task.Path))
			return MediaEntry{}, os.ErrExist
		}
		return f.call(action, m)
	}
	if err := e.Run(ctx, task.ID, nil); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	if err := e.RecoverMedia(ctx); !errors.Is(err, ErrMediaUnclear) {
		t.Fatal(err)
	}
	if err := e.Run(ctx, task.ID, nil); !errors.Is(err, ErrMediaUnclear) || f.writes != singleIncrement || f.releases+f.deletes != emptyCount {
		t.Fatal(err, f)
	}
	if data, err := os.ReadFile(task.Path); err != nil || string(data) != testData {
		t.Fatal(err, data)
	}
}

func TestMediaReleaseKeepsVerifiedPendingBytes(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	e.Media = func(action MediaAction, m Publication) (MediaEntry, error) {
		if action == MediaRelease {
			return MediaEntry{}, os.ErrDeadlineExceeded
		}
		return f.call(action, m)
	}
	if err := e.Run(ctx, task.ID, nil); !errors.Is(err, ErrPublishing) {
		t.Fatal(err)
	}
	pending := e.Tasks()[firstIndex]
	if pending.Media.Intent || pending.Media.Review || !f.row.Pending {
		t.Fatal(pending, f)
	}
	e.Media = f.call
	requireMedia(t, e.Run(ctx, task.ID, nil))
	if e.Tasks()[firstIndex].State != StateCompleted || f.inserts != singleIncrement || f.writes != singleIncrement || f.releases != singleIncrement {
		t.Fatal(e.Tasks(), f)
	}
}

func TestClearRecordsKeepsMediaUntilCleanup(t *testing.T) {
	ctx := t.Context()
	e, task, _ := privateAsset(t)
	requireMedia(t, e.Run(ctx, task.ID, nil))
	// Restore the checkpoint between publication and private file cleanup.
	done := e.Tasks()[firstIndex]
	done.Media.Cleanup = true
	requireMedia(t, os.WriteFile(done.TempPath, []byte(testData), privateFileMode))
	requireMedia(t, e.save(ctx, done))
	removed, err := e.ClearRecords(ctx, e.Tasks())
	if err != nil || removed != emptyCount || len(e.Tasks()) != singleIncrement {
		t.Fatal(removed, err, e.Tasks())
	}
	requireMedia(t, e.RecoverMedia(ctx))
	if _, err := os.Stat(done.TempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	removed, err = e.ClearRecords(ctx, e.Tasks())
	if err != nil || removed != singleIncrement {
		t.Fatal(removed, err)
	}
}

func TestSavedMediaAfterClearRechecksContentBeforeShare(t *testing.T) {
	ctx := t.Context()
	e, task, f := privateAsset(t)
	requireMedia(t, e.Run(ctx, task.ID, nil))
	requireMedia(t, e.ClearCompleted(ctx))
	files, err := e.SavedMedia(ctx)
	requireMedia(t, err)
	saved := files[testMediaURL]
	if len(saved) != singleIncrement || saved[firstIndex].Media.TargetVariant != testGood {
		t.Fatal(files)
	}
	shares := emptyCount
	e.Media = func(action MediaAction, target Publication) (MediaEntry, error) {
		if action == MediaShare {
			shares++
		}
		return f.call(action, target)
	}
	check := func(want error) {
		if err := e.CheckSaved(ctx, saved[firstIndex], true); !errors.Is(err, want) {
			t.Fatal(err, want)
		}
	}
	check(nil)
	if err := e.CheckInstall(ctx, saved[firstIndex]); !errors.Is(err, ErrInvalidAPK) {
		t.Fatal(err)
	}
	f.denied = true
	check(ErrMediaUnclear)
	f.denied = false
	f.row.Pending = true
	check(ErrMediaUnclear)
	f.row.Pending = false
	original := f.row
	f.row.Name = emptyString
	check(ErrMediaUnclear)
	f.row.Name = testAssetBin
	check(ErrMediaMissing)
	f.row.URI = testPriorURI
	check(ErrMediaUnclear)
	f.row = MediaEntry{Moved: true}
	check(ErrMediaMissing)
	f.row = original
	requireMedia(t, os.WriteFile(f.path, make([]byte, len(testData)), privateFileMode))
	check(ErrMediaMissing)
	if err := e.CheckInstall(ctx, saved[firstIndex]); !errors.Is(err, ErrMediaMissing) {
		t.Fatal(err)
	}
	if shares != singleIncrement {
		t.Fatal(shares)
	}
}

func TestCorruptCompleteCheckpointCannotUseDefaultNetwork(t *testing.T) {
	e, task, f := privateAsset(t)
	client := &retryClient{err: context.Canceled}
	e.http = client
	task.State = StatePaused
	task.PrefixSHA256, task.FinalSHA256 = task.FinalSHA256, emptyString
	requireMedia(t, e.save(t.Context(), task))
	requireMedia(t, os.Truncate(task.TempPath, emptyBytes))
	if err := e.Run(t.Context(), task.ID, nil); !errors.Is(err, ErrPrivateCopy) {
		t.Fatal(err)
	}
	got := e.Tasks()[firstIndex]
	if client.calls != emptyCount || f.inserts != emptyCount || got.Committed != emptyBytes || got.Generation <= task.Generation || got.State != StateFailed {
		t.Fatal(f.inserts, got)
	}
}
