package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	mixedSeparator    = ","
	mixedRepeat       = mixedSeparator + mixedNode
	mixedRowCount     = 3
	mixedPartialIndex = 2
	mixedNode         = `{"databaseId":3,"tagName":"v1","isDraft":false,"isPrerelease":true,"createdAt":"2026-12-13T11:00:00Z","publishedAt":"2026-12-14T11:00:00Z","updatedAt":"2026-12-14T12:00:00Z"}`
	mixedOlder        = `,{"databaseId":2,"tagName":"v2","isDraft":false,"isPrerelease":false,"createdAt":"2026-12-12T11:00:00Z","publishedAt":"2026-12-13T11:00:00Z","updatedAt":"2026-12-13T11:00:00Z"}`
	mixedDraft        = `{"isDraft":true},`
	mixedRepoPrefix   = `{"databaseId":1,"nameWithOwner":"a/b","visibility":"PUBLIC","releases":{"nodes":[`
	mixedRepoSuffix   = `]}}`
	mixedData         = `{"data":{"r0":`
	mixedEnd          = `}}`
	mixedValid        = mixedData + mixedRepoPrefix + mixedNode + mixedRepoSuffix + mixedEnd
	mixedPartial      = `{"errors":[{"type":"FORBIDDEN","path":["r1"]},{"type":"INTERNAL","path":["r2","releases"]}],"data":{"r0":` + mixedRepoPrefix + mixedNode + mixedRepoSuffix + `,"r1":null,"r2":` + mixedRepoPrefix + mixedNode + mixedRepoSuffix + mixedEnd
	mixedLimit        = `{"errors":[{"type":"RATE_LIMITED"}],"data":null}`
	mixedOldID        = `"databaseId":3`
	mixedNewID        = `"databaseId":4`
	mixedBefore       = "2026-12-14T12:00:00Z"
	mixedAfter        = "2026-12-15T12:00:00Z"
	mixedPublished    = "2026-12-13T11:00:00Z"
	mixedNewPublished = "2026-12-15T11:00:00Z"
	mixedPre          = `"isPrerelease":true`
	mixedStable       = `"isPrerelease":false`
	mixedPrivate      = "PRIVATE"
)

func mixedRESTBaseline(t *testing.T, ctx context.Context) Release {
	t.Helper()
	c := Client{HTTP: doerFunc(func(*http.Request) (*http.Response, error) {
		return apiResult(http.StatusOK, openBracket+listTestEarlier+closeBracket), nil
	})}
	r, err := c.Latest(ctx, anchorTag, testB, true)
	if err != nil || r.ID != previewTestReleaseID || !r.Prerelease {
		t.Fatal(r, err)
	}
	r.RepositoryID = previewTestRepositoryID
	r.FetchedAt = r.PublishedAt.Add(time.Hour)
	return r
}

func TestMixedProbeMatchesRESTSelection(t *testing.T) {
	ctx := WithReleaseCheck(t.Context())
	r := mixedRESTBaseline(t, ctx)
	for _, tc := range []struct {
		nodes     string
		unchanged bool
	}{
		{mixedDraft + mixedNode + mixedOlder, true},
		{mixedNode + strings.ReplaceAll(mixedOlder, mixedPublished, mixedNewPublished), false},
		{mixedNode + strings.ReplaceAll(mixedOlder, mixedPublished, mixedBefore), false},
		{strings.ReplaceAll(mixedNode, mixedOldID, mixedNewID), false},
		{strings.ReplaceAll(mixedNode, mixedBefore, mixedAfter), false},
		{strings.ReplaceAll(mixedNode, mixedPre, mixedStable), false},
		{mixedNode + mixedOlder + mixedRepeat, false},
		{emptyString, false},
	} {
		a := &filterAccount{replies: []string{mixedData + mixedRepoPrefix + tc.nodes + mixedRepoSuffix + mixedEnd}}
		c := Client{Account: a}
		results, err := c.ProbeMixed(ctx, a.Snapshot().Generation, []Release{r})
		edited := tc.nodes == strings.ReplaceAll(mixedNode, mixedBefore, mixedAfter) || tc.nodes == strings.ReplaceAll(mixedNode, mixedPre, mixedStable)
		if err != nil || len(results) != singleItem || results[firstIndex].Err != nil ||
			results[firstIndex].Edited != edited || results[firstIndex].Unchanged != tc.unchanged {
			t.Error(tc.nodes, results, err)
		}
	}
}

func TestMixedRESTAssetEdit(t *testing.T) {
	before := mixedRESTBaseline(t, t.Context())
	before.Assets = []Asset{{ID: sampleCount1}, {ID: sampleCount2}}
	after := before
	count := int64(sampleCount1)
	after.Assets = []Asset{{ID: sampleCount2, DownloadCount: &count}, {ID: sampleCount1}}
	if after.EditedSince(before) {
		t.Fatal(after)
	}
	after.Assets[firstIndex].Size++
	if !after.EditedSince(before) {
		t.Fatal(after)
	}
}

func TestMixedProbePartialEdit(t *testing.T) {
	ctx := WithReleaseCheck(t.Context())
	r := mixedRESTBaseline(t, ctx)
	old := r
	old.UpdatedAt = r.PublishedAt.Add(-time.Hour)
	a := &filterAccount{replies: []string{mixedPartial}}
	c := Client{Account: a}
	rows, err := c.ProbeMixed(ctx, a.Snapshot().Generation, []Release{r, r, old})
	if err != nil || len(rows) != mixedRowCount || rows[mixedPartialIndex] != (MixedProbe{Edited: true}) {
		t.Fatal(rows, err)
	}
}

func TestMixedProbeIsolatesPartialErrorsAndAccount(t *testing.T) {
	ctx := WithReleaseCheck(t.Context())
	r := mixedRESTBaseline(t, ctx)
	a := &filterAccount{replies: []string{mixedPartial, strings.ReplaceAll(mixedValid, publicGraphVisibility, mixedPrivate), mixedLimit, mixedValid}}
	c := Client{Account: a}
	g := a.Snapshot().Generation
	rows, err := c.ProbeMixed(ctx, g, []Release{r, r, r})
	if err != nil || len(rows) != mixedRowCount || !rows[firstIndex].Unchanged || !ReleaseAccessDenied(rows[pageStep].Err) || rows[mixedPartialIndex] != (MixedProbe{}) {
		t.Fatal(rows, err)
	}
	rows, err = c.ProbeMixed(ctx, g, []Release{r})
	if err != nil || !errors.Is(rows[firstIndex].Err, ErrSubscriptionIdentity) {
		t.Fatal(rows, err)
	}
	if _, err = c.ProbeMixed(ctx, g, []Release{r}); !errors.Is(err, network.ErrBudget) {
		t.Fatal(err)
	}
	if err = c.ConfirmMixedProbe(ctx, g, r); err != nil {
		t.Fatal(err)
	}
	head := func(ctx context.Context) Release {
		v, e := c.ProbeSubscriptionHead(ctx, r.Owner, r.Repo, r.RepositoryID, true)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if head(ctx).ID != r.ID || head(t.Context()).ID != unsetID {
		t.Fatal(head(ctx))
	}
	a.changed = true
	if _, err = c.ProbeMixed(ctx, g, []Release{r}); !errors.Is(err, auth.ErrChanged) {
		t.Fatal(err)
	}
	if head(ctx).ID != unsetID || !errors.Is(c.ConfirmMixedProbe(ctx, g, r), auth.ErrChanged) {
		t.Fatal(head(ctx))
	}
}

func TestMixedProbeEditDespiteOrderConflict(t *testing.T) {
	ctx := WithReleaseCheck(t.Context())
	r := mixedRESTBaseline(t, ctx)
	edited := strings.ReplaceAll(mixedNode, mixedBefore, mixedAfter)
	tied := strings.ReplaceAll(mixedOlder, mixedPublished, r.PublishedAt.Format(time.RFC3339))
	for _, nodes := range []string{edited + tied, strings.TrimPrefix(tied, mixedSeparator) + mixedSeparator + edited} {
		a := &filterAccount{replies: []string{mixedData + mixedRepoPrefix + nodes + mixedRepoSuffix + mixedEnd}}
		c := Client{Account: a}
		got, err := c.ProbeMixed(ctx, a.Snapshot().Generation, []Release{r})
		if err != nil || len(got) != singleItem || got[firstIndex].Err != nil || got[firstIndex].Unchanged || !got[firstIndex].Edited {
			t.Error(nodes, got, err)
		}
	}
}
