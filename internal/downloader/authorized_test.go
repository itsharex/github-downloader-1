package downloader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"path/filepath"
	"testing"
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
