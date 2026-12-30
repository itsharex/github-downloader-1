package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/lifei6671/github-downloader/internal/store"
)

// EnqueueIn uses a single untrusted filename under the user's chosen directory.
// Pending tasks reserve names even before publication creates the final file.
func (e *Engine) EnqueueIn(ctx context.Context, r Resource, dir, name string) (Task, error) {
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	return e.enqueueIn(ctx, r, dir, name, reservedPaths(e.Tasks()))
}

// EnqueueForGrant reserves the private destination without opting into
// desktop startup recovery. The caller serializes confirmations by asset.
func (e *Engine) EnqueueForGrant(ctx context.Context, selection Selection, dir string, target Publication) (Task, error) {
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	path, err := destinationPath(ctx, dir, selection.Name, reservedPaths(e.Tasks()))
	if err != nil {
		return Task{}, err
	}
	t, err := prepareTask(selection.Resource, path, false)
	if err != nil {
		return Task{}, err
	}
	t.Media = Publication{OriginalName: selection.Name, TargetOS: target.TargetOS, TargetArch: target.TargetArch, TargetVariant: target.TargetVariant}
	t.ExpectedSHA256, t.CatalogOrigin = selection.ExpectedSHA256, selection.CatalogOrigin
	if in := selection.Mobile; in != nil {
		r := t.Resource
		t.Media.Automatic = in.Policy.Automatic
		if err = e.db.EnqueueMobile(ctx, t.ID, t, r.RepositoryID, r.ReleaseID, r.AssetID, *in); err != nil {
			return Task{}, err
		}
		e.publishTask(t)
		return t, nil
	}
	return t, e.save(ctx, t)
}

// Selection binds the suggested filename to the exact release asset.
type Selection struct {
	Mobile         *store.MobileIntent `json:"-"`
	Redownload     bool                `json:"-"`
	CatalogOrigin  string
	ExpectedSHA256 string
	Resource       Resource
	Name           string
}

func (r Resource) officialDigest() bool {
	return (r.DigestSource == sourceOfficialAPI || r.DigestSource == sourceOfficialWeb) && len(r.SHA256) == sha256HexLength
}

// SameAsset rejects republished assets even if the original URL is reused.
func (r Resource) SameAsset(other Resource) bool {
	if r.RepositoryID != unsetID && other.RepositoryID != unsetID && r.RepositoryID != other.RepositoryID ||
		r.Owner != emptyString && other.Owner != emptyString && !strings.EqualFold(r.Owner, other.Owner) ||
		r.Repo != emptyString && other.Repo != emptyString && !strings.EqualFold(r.Repo, other.Repo) ||
		r.Tag != emptyString && other.Tag != emptyString && r.Tag != other.Tag ||
		r.ReleaseID != unsetID && other.ReleaseID != unsetID && r.ReleaseID != other.ReleaseID ||
		r.Size >= emptyBytes && other.Size >= emptyBytes && r.Size != other.Size ||
		r.SHA256 != emptyString && other.SHA256 != emptyString && !strings.EqualFold(r.SHA256, other.SHA256) {
		return false
	}
	// A description edit changes updated_at without changing the file.
	// Only matching official digests and a known identity prove that case.
	if r.UpdatedAt != emptyString && other.UpdatedAt != emptyString && r.UpdatedAt != other.UpdatedAt {
		return r.ReleaseID > unsetID && r.ReleaseID == other.ReleaseID && r.AssetID > unsetID && r.AssetID == other.AssetID &&
			r.Size >= emptyBytes && r.Size == other.Size && r.officialDigest() && other.officialDigest()
	}
	if r.AssetID != unsetID && other.AssetID != unsetID {
		return r.AssetID == other.AssetID
	}
	// A URL alone cannot connect an unverified download to a known
	// repository after an owner/name was reused.
	if r.RepositoryID != other.RepositoryID {
		return false
	}
	return r.URL != emptyString && r.URL == other.URL
}

// MatchesPending checks whether the original task already enforces this
// selection's constraints. Never change a running task's trust or checkpoint.
func (s Selection) MatchesPending(t Task) bool {
	return s.Resource.SameAsset(t.Resource) && s.acceptsDigests(t.Resource, t.ExpectedSHA256)
}

func (s Selection) acceptsDigests(old Resource, expected string) bool {
	// Rebuilding a catalog selection can revoke its only checksum. A paused
	// task must still have independent evidence for that original expectation.
	if s.CatalogOrigin != emptyString && expected != emptyString && s.ExpectedSHA256 == emptyString &&
		s.Resource.SHA256 == emptyString && !strings.EqualFold(expected, old.SHA256) {
		return false
	}
	// An existing official digest already enforces the same catalog checksum.
	if expected == emptyString && old.officialDigest() {
		expected = old.SHA256
	}
	if s.ExpectedSHA256 != emptyString && !strings.EqualFold(s.ExpectedSHA256, expected) {
		return false
	}
	if s.Resource.SHA256 == emptyString {
		return true
	}
	// An equal catalog expectation checks the same bytes without gaining official trust.
	if expected != emptyString {
		return strings.EqualFold(s.Resource.SHA256, expected)
	}
	return strings.EqualFold(s.Resource.SHA256, old.SHA256)
}

type BatchResult struct {
	Reused  []string // verified completed task IDs, excluding pending duplicates
	Added   []Task
	Failed  []Selection
	Skipped int
}

func (e *Engine) EnqueueSelection(ctx context.Context, dir string, items []Selection) ([]Task, error) {
	result, err := e.EnqueueBatch(ctx, dir, items)
	return result.Added, err
}

type copyCheck struct {
	stamp fileStamp
	err   error
}

// CompletedChecks belongs to one admission attempt. Task IDs identify immutable
// completed downloads. Only file availability is checked outside the locks.
type CompletedChecks struct {
	byID map[string]copyCheck
}

func (item Selection) acceptsCopy(t Task) bool {
	digest := t.FileDigest()
	return !item.Redownload && item.Resource.SameAsset(t.Resource) &&
		(item.Resource.SHA256 == emptyString || strings.EqualFold(item.Resource.SHA256, digest)) &&
		(item.ExpectedSHA256 == emptyString || strings.EqualFold(item.ExpectedSHA256, digest))
}

// CheckCompleted may read large files. Call before taking the catalog lock.
// A new copy from a concurrent request is handled like an in-flight duplicate.
func (e *Engine) CheckCompleted(ctx context.Context, items []Selection) CompletedChecks {
	if !slices.ContainsFunc(items, func(item Selection) bool { return !item.Redownload }) {
		return CompletedChecks{}
	}
	tasks := slices.DeleteFunc(e.Tasks(), func(t Task) bool { return t.State != StateCompleted })
	// Even identical copies have independent paths. A newer copy may
	// disappear before admission, so retain a stamp for each eligible path.
	checks := CompletedChecks{byID: make(map[string]copyCheck, len(tasks))}
	for _, t := range tasks {
		if ctx.Err() != nil {
			return checks
		}
		// Record even ineligible copies so only a concurrent completion
		// can appear as a new duplicate under the queue lock.
		checks.byID[t.ID] = copyCheck{}
		if !slices.ContainsFunc(items, func(item Selection) bool { return item.acceptsCopy(t) }) {
			continue
		}
		stamp, err := e.Files.check(ctx, t.Path, t.Committed, t.FileDigest())
		checks.byID[t.ID] = copyCheck{stamp: stamp, err: err}
	}
	return checks
}

func (e *Engine) EnqueueBatch(ctx context.Context, dir string, items []Selection) (BatchResult, error) {
	return e.EnqueueCheckedBatch(ctx, dir, items, e.CheckCompleted(ctx, items))
}

// EnqueueCheckedBatch rechecks live task identities and reserves names under
// the queue lock. No content reads take place here.
func (e *Engine) EnqueueCheckedBatch(ctx context.Context, dir string, items []Selection, checks CompletedChecks) (BatchResult, error) {
	if !filepath.IsAbs(dir) {
		return BatchResult{Failed: items}, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, downloadDirMode); err != nil {
		return BatchResult{Failed: items}, err
	}
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	var pending []Selection
	var bytes int64
	tasks := e.Tasks()
	if len(checks.byID) != emptyCount {
		slices.SortStableFunc(tasks, func(a, b Task) int { return b.CompletedAt.Compare(a.CompletedAt) })
	}
	var reused []string
	var rejected []Selection
	var failures []error
next:
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return BatchResult{Failed: items}, err
		}
		if item.ExpectedSHA256 != emptyString {
			sum, err := hex.DecodeString(item.ExpectedSHA256)
			if err != nil || len(sum) != sha256.Size || item.CatalogOrigin == emptyString || item.Resource.SHA256 != emptyString && !strings.EqualFold(item.Resource.SHA256, item.ExpectedSHA256) {
				rejected = append(rejected, item)
				failures = append(failures, errors.New(errMsgInvalidSHA256))
				continue
			}
		}
		var checkErr error
		var duplicate bool
		for _, t := range tasks {
			if t.State == StateCanceled || t.State == StateUnknown || !item.Resource.SameAsset(t.Resource) {
				continue
			}
			if t.State != StateCompleted {
				if !item.acceptsDigests(t.Resource, t.ExpectedSHA256) {
					rejected = append(rejected, item)
					failures = append(failures, ErrAssetChanged)
				}
				continue next
			}
			if !item.acceptsCopy(t) {
				continue
			}
			check, seen := checks.byID[t.ID]
			if !seen {
				// A task finished after the file checks began.
				// Never report an uninspected path as a restored file.
				duplicate = true
				continue
			}
			if check.stamp.info != nil {
				current, err := check.stamp.current(t.Path)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					checkErr = err
				} else if current {
					reused = append(reused, t.ID)
					continue next
				}
			}
			if check.err != nil {
				checkErr = check.err
			}
		}
		if duplicate {
			continue
		}
		if checkErr != nil {
			rejected = append(rejected, item)
			failures = append(failures, checkErr)
			continue
		}
		for _, prev := range pending {
			if prev.Resource.SameAsset(item.Resource) {
				if !item.acceptsDigests(prev.Resource, prev.ExpectedSHA256) ||
					prev.ExpectedSHA256 != emptyString && item.ExpectedSHA256 == emptyString {
					rejected = append(rejected, item)
					failures = append(failures, ErrAssetChanged)
				}
				continue next
			}
		}
		if n := item.Resource.Size; n > firstIndex {
			if n > math.MaxInt64-bytes {
				return BatchResult{Failed: items}, ErrDiskSpace
			}
			bytes += n
		}
		pending = append(pending, item)
	}
	result := BatchResult{Reused: reused, Skipped: len(items) - len(pending) - len(rejected), Failed: rejected}
	if len(pending) == emptyCount {
		return result, errors.Join(failures...)
	}
	if _, err := directoryBudget(dir, bytes); err != nil {
		result.Failed = append(result.Failed, pending...)
		return result, errors.Join(err, errors.Join(failures...))
	}
	reserved := reservedPaths(tasks)

	for i, item := range pending {
		if err := ctx.Err(); err != nil {
			result.Failed = append(result.Failed, pending[i:]...)
			failures = append(failures, err)
			break
		}
		t, err := e.enqueueItem(ctx, item, dir, reserved)
		if err != nil {
			result.Failed = append(result.Failed, item)
			failures = append(failures, fmt.Errorf(destinationErrorFormat, item.Name, err))
			continue
		}
		result.Added = append(result.Added, t)
		reserved[strings.ToLower(t.Path)] = true
	}
	return result, errors.Join(failures...)
}

func reservedPaths(tasks []Task) map[string]bool {
	reserved := make(map[string]bool)
	for _, t := range tasks {
		if t.State != StateCompleted && t.State != StateCanceled && t.State != StateUnknown {
			reserved[strings.ToLower(t.Path)] = true
		}
	}
	return reserved
}

func (e *Engine) enqueueIn(ctx context.Context, r Resource, dir, name string, reserved map[string]bool) (Task, error) {
	return e.enqueueItem(ctx, Selection{Resource: r, Name: name}, dir, reserved)
}
func (e *Engine) enqueueItem(ctx context.Context, item Selection, dir string, reserved map[string]bool) (Task, error) {
	dest, err := destinationPath(ctx, dir, item.Name, reserved)
	if err != nil {
		return Task{}, err
	}
	t, err := prepareTask(item.Resource, dest, true)
	if err != nil {
		return Task{}, err
	}
	t.CatalogOrigin, t.ExpectedSHA256 = item.CatalogOrigin, item.ExpectedSHA256
	return t, e.save(ctx, t)
}

func destinationPath(ctx context.Context, dir, name string, reserved map[string]bool) (string, error) {
	if !filepath.IsAbs(dir) || !filepath.IsLocal(name) || strings.ContainsAny(name, invalidFilenameChars) ||
		strings.IndexFunc(name, unicode.IsControl) >= firstIndex || strings.TrimRight(name, trailingNameChars) != name {
		return emptyString, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, downloadDirMode); err != nil {
		return emptyString, err
	}
	ext := filepath.Ext(name)
	if strings.HasSuffix(strings.ToLower(name), extTarGz) {
		ext = name[len(name)-len(extTarGz):]
	}
	for n := firstIndex; ; n++ {
		if err := ctx.Err(); err != nil {
			return emptyString, err
		}
		file := name
		if n > firstIndex {
			file = fmt.Sprintf(numberedNameFormat, strings.TrimSuffix(name, ext), n, ext)
		}
		dest := filepath.Join(dir, file)
		if reserved[strings.ToLower(dest)] {
			continue
		}
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			return dest, nil
		} else if err != nil {
			return emptyString, err
		}
	}
}

const (
	destinationErrorFormat = "%s: %w"
	downloadDirMode        = 0755
)
