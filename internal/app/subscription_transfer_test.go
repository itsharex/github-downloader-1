package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	transferRepository = "successor/renamed"
	transferParent     = "/repos/" + transferRepository
	transferLookup     = "/repositories/42"
)

func TestHistoryTransferRequiresNewApproval(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount2})
	f.update(t, b, HistoryApprove)
	entry := store.Entry{ID: f.s.EntryID, RepositoryID: f.s.RepositoryID, Repo: sampleExampleClient}
	if err := f.a.Store.MoveRepository(f.ctx, entry, transferRepository, nil); err != nil {
		t.Fatal(err)
	}
	before := f.calls
	b = f.runBatch(t)
	if b.Status != HistoryFinished || b.Reason != SubscriptionInaccessible || len(f.a.Downloads.Tasks()) != emptyCount || f.calls != before {
		t.Fatal(b.Status, b.Reason, f.calls, before)
	}
	for _, item := range b.Items {
		if item.State != HistoryItemInaccessible {
			t.Fatal(item)
		}
	}
}

func TestSubscriptionFollowsVerifiedLibraryTransfer(t *testing.T) {
	checkSubscriptionTransfer(t, false)
}
func TestInterruptedSubscriptionTransfer(t *testing.T) {
	checkSubscriptionTransfer(t, true)
}
func checkSubscriptionTransfer(t *testing.T, interrupted bool) {
	t.Helper()
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	if interrupted {
		f.s.Layout = LayoutRepositoryRelease
		var err error
		f.s, err = f.a.saveSubscription(f.ctx, f.s, f.s.Rules(), nil, f.now)
		if err != nil {
			t.Fatal(err)
		}
		f.failAssets(f.version, http.StatusServiceUnavailable)
		if r := f.check(t, true, f.now); r.Reason != SubscriptionUnavailable || len(r.Tasks) != emptyCount {
			t.Fatal(r)
		}
	}
	before, err := f.a.Subscription(f.ctx, f.s.EntryID, f.s.RepositoryID)
	if err != nil {
		t.Fatal(err)
	}
	f.a.GitHub.HTTP = fakeAPI(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == pathReposExampleClient {
			return &http.Response{Request: req, StatusCode: http.StatusMovedPermanently, Body: http.NoBody}, nil
		}
		// Serve the existing fixture under a new path. Reject requests for
		// the old repository after the move, including its attachment pages.
		mapped := req.Clone(req.Context())
		switch {
		case req.URL.Path == transferLookup:
			mapped.URL.Path = pathReposExampleClient
		case strings.HasPrefix(req.URL.Path, transferParent):
			mapped.URL.Path = pathReposExampleClient + strings.TrimPrefix(req.URL.Path, transferParent)
		default:
			t.Error(req.URL)
			return nil, context.Canceled
		}
		res, err := f.Do(mapped)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		res.Request = req
		res.Body = io.NopCloser(bytes.NewReader(bytes.ReplaceAll(raw, []byte(sampleExampleClient), []byte(transferRepository))))
		return res, nil
	})
	policy := f.a.Preferences().Library
	policy.IncludePrereleases = false
	var result SubscriptionResult
	err = f.a.Library.CheckWithSubscriptions(f.ctx, policy, library.CheckRequest{Manual: true, ID: f.s.EntryID}, nil, func(ctx context.Context) error {
		return f.a.CheckSubscriptions(ctx, f.s.EntryID, true, SubscriptionRunner{Notify: func(r SubscriptionResult) { result = r }}, f.now.Add(time.Hour*testHours5))
	})
	if err != nil || len(result.Tasks) != sampleCount3 {
		t.Fatal(err, result)
	}
	after, err := f.a.Subscription(f.ctx, f.s.EntryID, f.s.RepositoryID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(err, before, after)
	}
	for _, task := range f.a.Downloads.Tasks() {
		if interrupted && !strings.Contains(filepath.ToSlash(task.Path), transferRepository) {
			t.Fatal(task.Path)
		}
		if task.Resource.Owner+slash+task.Resource.Repo != transferRepository || task.Resource.RepositoryID != f.s.RepositoryID || !strings.Contains(task.Resource.URL, transferRepository) {
			t.Fatal(task.Resource)
		}
	}
}

func TestApprovedHistoryAfterRemoval(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount2})
	b = f.update(t, b, HistoryApprove)
	if err := f.a.Store.RemoveEntry(f.ctx, f.s.EntryID); err != nil {
		t.Fatal(err)
	}
	got := f.runBatch(t)
	if got.Reason == SubscriptionInaccessible || len(f.a.Downloads.Tasks()) == emptyCount {
		t.Fatal(b.Status, got.Status, got.Reason, got.Items)
	}
}

func TestHistoryTransferWhilePaused(t *testing.T) {
	f := subscriptionSetup(t, ModeLatest, StartFuture)
	f.entries = []string{fileAppArm64Dmg}
	b := f.history(t, HistoryScope{Kind: HistoryRecent, Count: sampleCount2})
	b = f.update(t, f.update(t, b, HistoryApprove), HistoryPause)
	entry := store.Entry{ID: f.s.EntryID, RepositoryID: f.s.RepositoryID, Repo: sampleExampleClient}
	if err := f.a.Store.MoveRepository(f.ctx, entry, transferRepository, nil); err != nil {
		t.Fatal(err)
	}
	b = f.update(t, b, HistoryResume)
	saved, err := f.a.History(f.ctx, f.s.RepositoryID)
	if err != nil || b.Status != HistoryFinished || saved.Status != b.Status || saved.Reason != SubscriptionInaccessible || len(f.a.Downloads.Tasks()) != emptyCount {
		t.Fatal(err, b.Status, saved.Status, saved.Reason)
	}
	for _, item := range saved.Items {
		if item.State != HistoryItemInaccessible {
			t.Fatal(item)
		}
	}
}
