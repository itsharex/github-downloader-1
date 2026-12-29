package downloader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

type cancelOnRead struct {
	cancel context.CancelFunc
	reads  int
}

func (r *cancelOnRead) Read(b []byte) (int, error) {
	r.reads++
	r.cancel()
	return len(b), nil
}

func TestHashPrefixStopsBetweenBlocks(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &cancelOnRead{cancel: cancel}
	if err := hashPrefix(ctx, sha256.New(), r, (transferBufferKiB<<kibShift)+unitStep); !errors.Is(err, context.Canceled) || r.reads != singleIncrement {
		t.Fatal(err, r.reads)
	}
	if err := hashPrefix(t.Context(), sha256.New(), bytes.NewReader(nil), unitStep); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
}

func TestBindingLossPersistsResumableCheckpoint(t *testing.T) {
	ctx := t.Context()
	e, server, path := fixture(t, nil)
	e.http = &retryClient{err: &net.OpError{Err: network.ErrBinding}}
	task, err := e.Enqueue(ctx, Resource{URL: server.URL, Size: sampleSize4096}, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.prepareRun(ctx, task.ID, nil, false, false, nil, singleIncrement)(); !errors.Is(err, network.ErrBinding) {
		t.Fatal(err)
	}
	reopened, err := New(ctx, e.db, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Shutdown()
	got := reopened.Tasks()[firstIndex]
	if got.State != StatePaused || got.GrantJob != singleIncrement || got.Generation != task.Generation || got.Error != emptyString {
		t.Fatal(got)
	}
}

// A socket can fail before ConnectivityManager delivers the new network.
// The old writer must relinquish the checkpoint without committing a failure.
func TestGrantLostAfterSocketFailure(t *testing.T) {
	const callbackDelay = 100 * time.Millisecond
	for _, revoked := range []bool{false, true} {
		e, server, path := fixture(t, nil)
		synctest.Test(t, func(t *testing.T) {
			failure := &net.OpError{Err: net.ErrClosed}
			e.http = &retryClient{err: failure}
			ctx, cancel := context.WithCancel(t.Context())
			task, err := e.Enqueue(ctx, Resource{URL: server.URL, Size: sampleSize4096}, path)
			if err != nil {
				t.Fatal(err)
			}
			if revoked {
				time.AfterFunc(callbackDelay, cancel)
			}
			err = e.prepareRun(ctx, task.ID, nil, false, false, nil, singleIncrement)()
			cancel()
			got := e.Tasks()[firstIndex]
			if revoked {
				if !errors.Is(err, context.Canceled) || got.State != StatePaused || got.Error != emptyString {
					t.Fatal(err, got)
				}
			} else if !errors.Is(err, failure) || got.State != StateFailed || got.Error != ReasonNetwork {
				t.Fatal(err, got)
			}
		})
	}
}

func TestAuthorizedVolumeReservesOnlyAdmittedRemainder(t *testing.T) {
	const (
		firstTask  = "first"
		secondTask = "second"
		firstPath  = "first.zip"
		secondPath = "second.zip"
	)
	dir := t.TempDir()
	v, err := DiskUsage(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan struct{})
	waiting := make(chan struct{})
	active := Task{ID: firstTask, Path: filepath.Join(dir, firstPath), Resource: Resource{Size: int64(v.Total)}}
	next := Task{ID: secondTask, Path: filepath.Join(dir, secondPath), Resource: Resource{Size: sampleSize4096}}
	e := Engine{tasks: map[string]Task{firstTask: active, secondTask: next}, running: map[string]*running{firstTask: {ready: ready}, secondTask: {ready: waiting}}}
	if !e.volumeReady(secondTask) {
		t.Fatal(next)
	}
	close(ready)
	if e.volumeReady(secondTask) {
		t.Fatal(active)
	}
	active.Committed = active.Resource.Size
	e.tasks[firstTask] = active
	if !e.volumeReady(secondTask) {
		t.Fatal(next)
	}
}
