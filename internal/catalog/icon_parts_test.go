package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestIconIndexBoundsAndDigests(t *testing.T) {
	const (
		testID  = "96893f84-8b64-4537-aec9-70cef06f4ec2"
		padding = "x"
		tail    = "end"
	)
	head := bytes.Repeat([]byte(padding), IconPartBytes)
	last := []byte(tail)
	all := append(bytes.Clone(head), last...)
	index := iconIndex{Version: iconIndexVersion, ID: testID, Snapshot: Digest(nil), Size: len(all), SHA: Digest(all), Parts: []string{Digest(head), Digest(last)}}
	var requests atomic.Int32
	check := func(m iconIndex, expected error) {
		t.Helper()
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		data, err := JoinIconParts(t.Context(), raw, testID, index.Snapshot, nil, func(_ context.Context, n int, hash string) ([]byte, error) {
			if hash != m.Parts[n] {
				t.Error(n, hash)
			}
			requests.Add(one)
			return [][]byte{head, last}[n], nil
		})
		if !errors.Is(err, expected) || (expected == nil && !bytes.Equal(data, all)) || (expected != nil && data != nil) {
			t.Fatal(m, err)
		}
	}
	for _, change := range []func(*iconIndex){
		func(i *iconIndex) { i.Size = MaxIconsBytes + one },
		func(i *iconIndex) { i.Size = IconPartBytes },
		func(i *iconIndex) { i.Snapshot = i.SHA },
		func(i *iconIndex) { i.ID = empty },
		func(i *iconIndex) { i.Version++ },
		func(i *iconIndex) { i.Parts = i.Parts[:one] },
		func(i *iconIndex) { i.Parts = []string{Digest(head), tail} },
	} {
		bad := index
		change(&bad)
		check(bad, ErrInvalid)
	}
	if requests.Load() != zero {
		t.Fatal(requests.Load())
	}
	bad := index
	bad.SHA = Digest(last)
	check(bad, ErrChanged)
	bad = index
	bad.Parts = []string{Digest(last), Digest(head)}
	check(bad, ErrChanged)
	check(index, nil)
}

func TestMarketShardConcurrency(t *testing.T) {
	const (
		batches = 2
		parts   = iconWorkers * batches
		delay   = time.Second
	)
	synctest.Test(t, func(t *testing.T) {
		data := make([]byte, parts*IconPartBytes)
		idx := iconIndex{Version: iconIndexVersion, Snapshot: Digest(nil), Size: len(data)}
		for n := range parts {
			block := data[n*IconPartBytes : (n+one)*IconPartBytes]
			block[zero] = byte(n)
			idx.Parts = append(idx.Parts, Digest(block))
		}
		idx.SHA = Digest(data)
		index, err := json.Marshal(idx)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		got, err := JoinIconParts(t.Context(), index, idx.ID, idx.Snapshot, nil, func(_ context.Context, n int, _ string) ([]byte, error) {
			time.Sleep(delay)
			return data[n*IconPartBytes : (n+one)*IconPartBytes], nil
		})
		if err != nil || !bytes.Equal(got, data) || time.Since(start) != batches*delay {
			t.Fatal(err, time.Since(start))
		}
	})
}
