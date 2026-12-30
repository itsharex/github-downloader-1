package downloader

import (
	"cmp"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

const changeTimeWait = 20 * time.Millisecond

// FileDigest is for checking a local copy, not proof of official verification.
// Older completed tasks may only have the expected checksum.
func (t Task) FileDigest() string {
	return cmp.Or(t.FinalSHA256, t.Resource.SHA256, t.ExpectedSHA256)
}

// LocalFiles shares completed-file checks across views. A check serializes
// reads of one path only. Always reopen the path before reusing its digest.
type LocalFiles struct {
	paths sync.Map // path -> *localFile
}

type localFile struct {
	mu sync.Mutex
	fileStamp
	sum string
}

// A stamp is captured from the same handle used to verify the bytes.
type fileStamp struct {
	info    os.FileInfo
	changed int64
}

func (s fileStamp) same(info os.FileInfo, changed int64) bool {
	return s.info != nil && changed == s.changed && info.Size() == s.info.Size() &&
		info.ModTime().Equal(s.info.ModTime()) && os.SameFile(info, s.info)
}

// Recheck metadata at admission without hashing under either queue lock.
func (s fileStamp) current(path string) (ok bool, err error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false, err
	}
	if s.changed == emptyCount {
		return s.same(info, emptyCount), nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err = f.Stat()
	if err != nil {
		return false, err
	}
	changed, _ := fileChangeTime(f)
	return s.same(info, changed), nil
}

// Matches checks a published copy, including records left after clearing a task.
// Legacy downloads without a digest can only be checked by type and size.
func (files *LocalFiles) Matches(ctx context.Context, path string, size int64, digest string) (bool, error) {
	stamp, err := files.check(ctx, path, size, digest)
	return stamp.info != nil, err
}

func (files *LocalFiles) check(ctx context.Context, path string, size int64, digest string) (fileStamp, error) {
	entry, _ := files.paths.LoadOrStore(path, new(localFile))
	stamp, err := entry.(*localFile).check(ctx, path, size, digest, fileDigest)
	if errors.Is(err, os.ErrNotExist) {
		return fileStamp{}, nil
	}
	return stamp, err
}

func (c *localFile) check(ctx context.Context, path string, size int64, digest string, read func(context.Context, *os.File) (string, error)) (matched fileStamp, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	info, err := os.Lstat(path)
	if err != nil {
		c.info = nil
		return fileStamp{}, err
	}
	if !info.Mode().IsRegular() || size >= emptyBytes && info.Size() != size {
		return fileStamp{}, nil
	}
	if digest == emptyString {
		return fileStamp{info: info}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return fileStamp{}, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			matched = fileStamp{}
			err = errors.Join(err, closeErr)
		}
	}()
	// On Windows a stat on the handle captures the file ID at this point.
	// A path-only stat could resolve that ID after the file was replaced.
	info, err = f.Stat()
	if err != nil {
		return fileStamp{}, err
	}
	changed, reliable := fileChangeTime(f)
	// Windows can assign two writes the same change time within one
	// clock tick. Let a just-written file settle before reading its bytes.
	if !reliable && changed > emptyCount {
		deadline := time.Now().Add(changeTimeWait)
		for !reliable && time.Now().Before(deadline) && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
			changed, reliable = fileChangeTime(f)
		}
	}
	stamp := fileStamp{info, changed}
	sum := c.sum
	if !reliable || !c.same(info, changed) {
		sum, err = read(ctx, f)
		if err != nil {
			return fileStamp{}, err
		}
		if reliable {
			if after, ok := fileChangeTime(f); !ok || after != changed {
				return fileStamp{}, nil
			}
			c.fileStamp, c.sum = stamp, sum
		}
	}
	if !strings.EqualFold(sum, digest) {
		return fileStamp{}, nil
	}
	return stamp, nil
}
