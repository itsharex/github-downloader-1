package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

// FinishDownload may fail to index a published file. Leave Completed intact
// and retry through reconciliation on the next startup/library visit.
func (a *App) FinishDownload(ctx context.Context, id string) error {
	for _, task := range a.Downloads.Tasks() {
		if task.ID != id || task.State != downloader.StateCompleted {
			continue
		}
		if err := a.Library.Record(ctx, task); err != nil {
			return err
		}
		a.Library.Notify()
		a.Wake()
		break
	}
	return nil
}
func (a *App) ClearCompleted(ctx context.Context) error {
	if err := a.Library.Reconcile(ctx, a.Downloads.Tasks()); err != nil {
		return err
	}
	return a.Downloads.ClearCompleted(ctx)
}

func (a *App) ClearDownloadRecords(ctx context.Context, records []downloader.Task) (int, error) {
	if slices.ContainsFunc(records, func(t downloader.Task) bool { return t.State == downloader.StateCompleted }) {
		if err := a.Library.Reconcile(ctx, records); err != nil {
			return emptyCount, err
		}
	}
	return a.Downloads.ClearRecords(ctx, records)
}

const executeBits = 0o111

const changedDownloadMessage = "downloaded file has changed"

var ErrDownloadChanged = errors.New(changedDownloadMessage)

// OpenDownload is only called on an explicit open action. Windows ShellExecute
// handles both executables (including installers) and associated documents.
func OpenDownload(ctx context.Context, task downloader.Task, launch, open func(string) error) error {
	if task.State != downloader.StateCompleted || !filepath.IsAbs(task.Path) {
		return os.ErrInvalid
	}
	info, err := os.Lstat(task.Path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrDownloadChanged
	}
	size := task.Committed
	if size == emptyCount && task.Resource.Size > emptyCount {
		size = task.Resource.Size
	}
	digest := task.FileDigest()
	if size > emptyCount || digest != emptyString {
		// Opening may launch an executable. Verify the bytes again even if a
		// view has recently inspected the same path.
		var fresh downloader.LocalFiles
		ok, err := fresh.Matches(ctx, task.Path, size, digest)
		if err != nil {
			return err
		}
		if !ok {
			return ErrDownloadChanged
		}
	}
	if runtime.GOOS != systemWindows && info.Mode()&executeBits != emptyCount {
		if err := launch(task.Path); err == nil {
			return nil
		}
	}
	return open(task.Path)
}

func (a *App) Recent(ctx context.Context) ([]string, error) {
	var list []string
	err := a.Store.Get(ctx, recentQueriesKey, &list)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return list, err
}

// NewerMenuRelease only triggers verification. The official stable
// endpoint (or the mixed channel's first page) determines the actual head.
func NewerMenuRelease(candidate, head github.Release) bool {
	if candidate.ID == unsetID || candidate.PublishedAt.IsZero() {
		return false
	}
	if candidate.Tag == head.Tag {
		return head.ID != unsetID && candidate.ID != head.ID && !head.PublishedAt.IsZero() && candidate.PublishedAt.After(head.PublishedAt)
	}
	// A maintainer can promote a newer maintenance release on an older
	// version line, including a tag differing only in build metadata.
	if !head.PublishedAt.IsZero() && !candidate.PublishedAt.Equal(head.PublishedAt) {
		return candidate.PublishedAt.After(head.PublishedAt)
	}
	next, previous := github.ComparableTag(candidate.Tag), github.ComparableTag(head.Tag)
	if semver.IsValid(next) && semver.IsValid(previous) {
		return semver.Compare(next, previous) > equalOrder
	}
	return head.Tag == emptyString || candidate.PublishedAt.After(head.PublishedAt)
}

// MenuReleases uses the same notification as download completion. Reading
// the updated card does not schedule another release request.
func (a *App) MenuReleases(ctx context.Context, owner, repo string, id int64, page, size int) (github.ReleaseListPage, error) {
	list, err := a.GitHub.RepositoryMenuReleases(ctx, owner, repo, id, page, size)
	if list.TrackingUpdated && a.Preferences().Library.IncludePrereleases {
		a.Library.Notify()
	}
	return list, err
}

// LookupRelease shares the query cache without recording a search or refreshing
// the library when a user browses a specific tag in the app dialog.
func (a *App) LookupRelease(ctx context.Context, q github.Query, refresh bool) (github.Release, error) {
	if !refresh {
		cached, ok := a.GitHub.CachedRelease(ctx, q)
		if ok && cached.ID > unsetID && a.GitHub.PreviewFresh(ctx, q.Owner, q.Repo, cached.FetchedAt) {
			return cached, nil
		}
	} else if err := a.GitHub.InvalidateReleasePreview(ctx, q.Owner, q.Repo); err != nil {
		return github.Release{}, err
	}
	return a.GitHub.Fetch(ctx, q)
}

// LookupRepositoryRelease keeps tag switches bound to the app's repository.
func (a *App) LookupRepositoryRelease(ctx context.Context, q github.Query, id int64, refresh bool) (github.Release, error) {
	if id <= unsetID {
		return a.LookupRelease(ctx, q, refresh)
	}
	return a.GitHub.LookupRepositoryRelease(ctx, q, id, refresh)
}

func (a *App) Query(ctx context.Context, q github.Query, refresh bool) (github.Release, error) {
	r, err := a.LookupRelease(ctx, q, refresh)
	if err != nil {
		return github.Release{}, err
	}
	defer a.Library.Notify()
	return r, a.recordRecent(ctx, q.Owner+slash+q.Repo)
}

func (a *App) recordRecent(ctx context.Context, path string) error {
	a.recentMu.Lock()
	defer a.recentMu.Unlock()
	list, err := a.Recent(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(v string) bool { return strings.EqualFold(v, path) })
	list = append([]string{path}, list...)
	return a.Store.Put(ctx, recentQueriesKey, list[:min(len(list), recentQueryLimit)])
}

const (
	recentQueryLimit = 6
)
