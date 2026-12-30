package downloader

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedLocalFileChecks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), fileAppZip)
	if err := os.WriteFile(path, []byte(testData), privateFileMode); err != nil {
		t.Fatal(err)
	}
	// The cache only accepts completed clock ticks. Wait for this real
	// filesystem to expose a stable change token before measuring reuse.
	waitForToken := func() {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		deadline := time.Now().Add(time.Second)
		for {
			if _, reliable := fileChangeTime(f); reliable {
				return
			}
			if time.Now().After(deadline) {
				t.SkipNow()
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitForToken()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	var checks localFile
	var reads atomic.Int32
	read := func(ctx context.Context, f *os.File) (string, error) {
		reads.Add(singleItem)
		return fileDigest(ctx, f)
	}
	inspect := func(want bool) {
		var wg sync.WaitGroup
		for range sampleCount3 {
			wg.Go(func() {
				if stamp, err := checks.check(ctx, path, sampleBytes4, digest(testData), read); err != nil || (stamp.info != nil) != want {
					t.Error(stamp, err)
				}
			})
		}
		wg.Wait()
	}
	inspect(true)
	if reads.Load() != singleItem {
		t.Fatal(reads.Load())
	}
	// Preserve size and last-write time when replacing the file.
	other := filepath.Join(filepath.Dir(path), testAnother)
	if err := os.WriteFile(other, []byte(testEvil), privateFileMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(other, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	waitForToken()
	inspect(false)
	if reads.Load() != wantCount2 {
		t.Fatal(reads.Load())
	}
}
