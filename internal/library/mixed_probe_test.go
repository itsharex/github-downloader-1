package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	mixedTestEndpoint   = "https://api.github.com/graphql"
	mixedTestNode       = `{"databaseId":1,"tagName":"v1.0.0","isDraft":false,"isPrerelease":false,"createdAt":"2026-12-14T11:00:00Z","publishedAt":"2026-12-15T11:00:00Z","updatedAt":"2026-12-15T11:00:00Z"}`
	mixedTestOK         = `{"data":{"r0":{"databaseId":42,"nameWithOwner":"o/r","visibility":"PUBLIC","releases":{"nodes":[` + mixedTestNode + `]}}}}`
	mixedTestUnknown    = `{"data":{"r0":null}}`
	mixedTestDateField  = `"assets":[]`
	mixedTestNotes      = "Revised release notes"
	mixedTestNotesField = mixedTestDateField + `,"body":"` + mixedTestNotes + `"`
	mixedTestEditFormat = `"assets":[],"updated_at":"%s"`
	mixedTestLimited    = `{"errors":[{"type":"RATE_LIMITED"}],"data":null}`
	mixedTestDenied     = `{"errors":[{"type":"FORBIDDEN","path":["r0"]}],"data":{"r0":null}}`
	mixedTestPath       = "owner/repo%d"
	mixedTestCount      = 79
	mixedTestBatches    = 4
)

type mixedTestAccount struct {
	checkAccount
	response, rest string
	calls          int
	graphErr       error
}

func (a *mixedTestAccount) Get(ctx context.Context, gen uint64, url string) (*http.Response, error) {
	if url == checkMixedURL && a.rest != emptyString {
		a.releases++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(a.rest))}, nil
	}
	if url != mixedTestEndpoint {
		return a.checkAccount.Get(ctx, gen, url)
	}
	a.calls++
	if a.graphErr != nil {
		return nil, a.graphErr
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(a.response))}, nil
}

func newMixedLibrary(t *testing.T) (*Library, *github.Client, *mixedTestAccount, Schedule, Card) {
	t.Helper()
	l, _ := testLib(t)
	a := &mixedTestAccount{response: mixedTestOK}
	client := &github.Client{Account: a, Store: l.db}
	l.client = client
	p := schedule
	p.IncludePrereleases = true
	ctx := t.Context()
	if err := l.Check(ctx, p, true, sampleID1, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(ctx, p)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Latest.Tag != testV100 || a.repos != singleItem || a.releases != singleItem || a.calls != emptyCount {
		t.Fatal(err, cards, a)
	}
	return l, client, a, p, cards[firstIndex]
}

func TestMixedNotesRefreshReadsBody(t *testing.T) {
	l, _, a, p, card := newMixedLibrary(t)
	a.rest = strings.ReplaceAll(checkMixedBody, mixedTestDateField, mixedTestNotesField)
	ctx := t.Context()
	if err := l.CheckWithSubscriptions(ctx, p, CheckRequest{Manual: true, ID: card.ID, RefreshNotes: true}, nil, nil); err != nil {
		t.Fatal(err)
	}
	cards, err := l.Cards(ctx, p)
	if err != nil || len(cards) != singleItem || cards[firstIndex].Latest.Body != mixedTestNotes || a.calls != emptyCount || a.releases != wantCount2 {
		t.Fatal(err, cards, a)
	}
}

func TestMixedRESTFallbackEdit(t *testing.T) {
	l, _, a, p, card := newMixedLibrary(t)
	a.response = mixedTestUnknown
	a.rest = strings.ReplaceAll(checkMixedBody, mixedTestDateField, fmt.Sprintf(mixedTestEditFormat, card.Latest.FetchedAt.Add(time.Hour).Format(time.RFC3339)))
	before := time.Now()
	if err := l.Check(t.Context(), p, true, card.ID, nil); err != nil || a.releases != wantCount2 {
		t.Fatal(err, a)
	}
	edit, err := l.db.Refresh(t.Context(), card.ID, store.MixedEditRefresh)
	if err != nil || edit.LastSuccessAt.Before(before) {
		t.Fatal(err, edit)
	}
}

func TestMixedProbeSingleAndSubscription(t *testing.T) {
	l, client, a, p, card := newMixedLibrary(t)
	ctx := t.Context()
	before := time.Now()
	err := l.CheckWithSubscriptions(ctx, p, CheckRequest{Manual: true, ID: card.ID}, nil, func(pass context.Context) error {
		head, e := client.ProbeSubscriptionHead(pass, card.Latest.Owner, card.Latest.Repo, card.RepositoryID, true)
		if e != nil || head.ID != card.Latest.ID || head.Tag != card.Latest.Tag || head.Assets != nil || head.Body != emptyString {
			t.Fatal(head, e)
		}
		return nil
	})
	if err != nil || a.calls != singleItem || a.repos != singleItem || a.releases != singleItem || !client.PreviewFresh(ctx, card.Latest.Owner, card.Latest.Repo, before) {
		t.Fatal(a, err)
	}
	cards, err := l.Cards(ctx, p)
	if err != nil || cards[firstIndex].Checked.Before(before) || !cards[firstIndex].Latest.FetchedAt.Equal(card.Latest.FetchedAt) {
		t.Fatal(err, cards)
	}
	if err := l.Check(ctx, p, false, unsetID, nil); err != nil || a.calls != singleItem || a.releases != singleItem {
		t.Fatal(err, a)
	}
	a.response = strings.ReplaceAll(mixedTestOK, testV100, testV200)
	if err := l.Check(ctx, p, true, unsetID, nil); err != nil || a.calls != wantCount2 || a.releases != wantCount2 || a.repos != wantCount2 {
		t.Fatal(err, a)
	}
	edit, e := l.db.Refresh(ctx, card.ID, store.MixedEditRefresh)
	if e != nil || edit.LastSuccessAt.Before(before) {
		t.Fatal(e, edit)
	}
	cards, err = l.Cards(ctx, p)
	if err != nil || cards[firstIndex].Latest.Tag != testV100 || client.PreviewFresh(ctx, card.Latest.Owner, card.Latest.Repo, before) {
		t.Fatal(err, cards)
	}
}

func TestMixedProbeLimitsAndFailures(t *testing.T) {
	for _, body := range []string{mixedTestLimited, mixedTestDenied} {
		l, _, a, p, card := newMixedLibrary(t)
		a.response = body
		for range sampleCount2 {
			var result Progress
			err := l.Check(t.Context(), p, true, card.ID, func(progress Progress) { result = progress })
			if err != nil || result.Issue == nil || !result.Issue.RetryAt.After(time.Now()) || a.calls != singleItem || a.repos != singleItem || a.releases != singleItem ||
				(body == mixedTestLimited) != (result.Waiting == singleItem) {
				t.Fatal(err, result, a)
			}
		}
		cards, err := l.Cards(t.Context(), p)
		if err != nil || !cards[firstIndex].Checked.Equal(card.Checked) || cards[firstIndex].Latest.Tag != card.Latest.Tag {
			t.Fatal(err, cards)
		}
	}
	l, _, a, p, card := newMixedLibrary(t)
	a.graphErr = network.ErrNotSent
	if err := l.Check(t.Context(), p, true, card.ID, nil); err != nil || !l.AuthPaused() || a.releases != singleItem {
		t.Fatal(err, a)
	}
	states, err := l.db.RefreshStates(t.Context())
	if err != nil || states[card.ID][store.MixedProbeRefresh].LastError != emptyString {
		t.Fatal(err, states)
	}
}

type mixedBatchTestClient struct {
	*testCatalog
	sizes   []int
	limited bool
}

func (f *mixedBatchTestClient) ProbeMixed(_ context.Context, _ uint64, rows []github.Release) ([]github.MixedProbe, error) {
	f.sizes = append(f.sizes, len(rows))
	if f.limited {
		return nil, network.ErrBudget
	}
	results := make([]github.MixedProbe, len(rows))
	for i := range results {
		results[i].Unchanged = true
	}
	return results, nil
}
func (f *mixedBatchTestClient) ConfirmMixedProbe(context.Context, uint64, github.Release) error {
	return nil
}

func TestMixedProbeBatchBoundaries(t *testing.T) {
	now := time.Now()
	p := schedule
	p.IncludePrereleases = true
	rows := make([]Card, mixedTestCount)
	for i := range rows {
		c := &rows[i]
		c.ID = int64(i + singleItem)
		c.Repo = fmt.Sprintf(mixedTestPath, i)
		c.RepositoryID = c.ID
		c.Metadata.FetchedAt = now
		c.Checked = now.Add(-testHours13 * time.Hour)
		c.Latest = github.Release{RepositoryID: c.ID, ID: sampleID1, PublishedAt: c.Checked, Tag: testV100, FetchedAt: c.Checked}
		c.Latest.Owner, c.Latest.Repo, _ = strings.Cut(c.Repo, slash)
	}
	for _, limited := range []bool{false, true} {
		f := &mixedBatchTestClient{testCatalog: &testCatalog{authenticated: true}, limited: limited}
		l := &Library{client: f}
		batch := l.mixedChecks(p)
		for i, c := range rows {
			batch.prepare(t.Context(), rows[i:], nil, p, false, nil, f.generation)
			if r := batch.results[c.ID]; r.Unchanged == limited || errors.Is(r.Err, network.ErrBudget) != limited {
				t.Fatal(r)
			}
		}
		if limited && len(f.sizes) != singleItem || !limited && len(f.sizes) != mixedTestBatches {
			t.Fatal(f.sizes)
		}
		for i, size := range f.sizes {
			if size != min(network.ReleaseFilterBatchSize, len(rows)-i*network.ReleaseFilterBatchSize) {
				t.Fatal(f.sizes)
			}
		}
	}
	c := rows[firstIndex]
	c.Latest.FetchedAt = now.Add(-fullReviewPeriod)
	if canProbeMixed(c, nil, now, p, true) {
		t.Fatal(c)
	}
}

type mixedQuotaHTTP struct {
	*mixedTestAccount
	retry   time.Time
	account auth.Snapshot
}

func (q *mixedQuotaHTTP) Snapshot() auth.Snapshot { return q.account }

func (q *mixedQuotaHTTP) BackgroundGraphRetryAt(id int64) time.Time {
	if id == sampleID1 {
		return q.retry
	}
	return time.Time{}
}

func TestMixedProbePrincipalCooldown(t *testing.T) {
	l, client, a, p, card := newMixedLibrary(t)
	q := &mixedQuotaHTTP{a, time.Now().Add(time.Hour), a.Snapshot()}
	client.Account = q
	client.HTTP = q
	ctx := t.Context()
	a.response = mixedTestLimited
	if err := l.Check(ctx, p, true, card.ID, nil); err != nil {
		t.Fatal(err)
	}
	a.response = mixedTestOK
	if err := l.Check(ctx, p, true, card.ID, nil); err != nil || a.calls != singleItem {
		t.Fatal(err, a)
	}
	q.account.ID = sampleID2
	q.account.Generation++
	if err := l.Check(ctx, p, false, unsetID, nil); err != nil || a.calls != wantCount2 || a.releases != singleItem {
		t.Fatal(err, a)
	}
}

func TestMixedProbeAutoRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Graph edits are compared to the fetch clock when REST omits updated_at.
		const publishedAt = "2026-12-15T11:00:00Z"
		published, err := time.Parse(time.RFC3339, publishedAt)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Until(published.Add(time.Hour)))
		l, _, a, p, card := newMixedLibrary(t)
		a.response = mixedTestDenied
		ctx := t.Context()
		if err := l.Check(ctx, p, true, card.ID, nil); err != nil {
			t.Fatal(err)
		}
		state, err := l.db.Refresh(ctx, card.ID, store.MixedProbeRefresh)
		if err != nil || !state.NextDueAt.After(time.Now()) {
			t.Fatal(err, state)
		}
		a.response = mixedTestOK
		time.Sleep(time.Until(state.NextDueAt) - time.Second)
		if err = l.Check(ctx, p, false, unsetID, nil); err != nil || a.calls != singleItem {
			t.Fatal(err, a)
		}
		time.Sleep(time.Second)
		for range sampleCount2 {
			if err = l.Check(ctx, p, false, unsetID, nil); err != nil || a.calls != wantCount2 || a.releases != singleItem {
				t.Fatal(err, a)
			}
		}
	})
}
