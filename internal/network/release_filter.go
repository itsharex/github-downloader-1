package network

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	releaseFilterEndpoint  = discoveryHost + discoveryGraph
	ReleaseFilterBatchSize = 20
	ReleaseFilterAlias     = "r%d"
	ReleaseHeadDepth       = 5
	releaseHeadNode        = ReleaseFilterAlias + ":repository(owner:%q,name:%q){databaseId nameWithOwner visibility releases(first:%d,orderBy:{field:CREATED_AT,direction:DESC}){nodes{databaseId tagName isDraft isPrerelease createdAt publishedAt updatedAt}}} "
	releaseFilterNode      = ReleaseFilterAlias + ":repository(owner:%q,name:%q){databaseId nameWithOwner visibility releases(first:%d%s){nodes{isDraft releaseAssets(first:1){totalCount}} pageInfo{hasNextPage endCursor}}} "
	filterAfter            = ",after:"
	maxFilterCursor        = 512
	releaseFilterPreview   = 3
	releaseFilterPageSize  = 20
	ReleaseFilterPages     = 5
	ReleaseFilterLastStep  = ReleaseFilterPages + singleItem
)

// ReleaseFilterTarget only selects a repository and a position in its release list.
type ReleaseFilterTarget struct {
	Path, After string
}

type filterDocument struct{}
type graphRequest struct{}

// ReleaseFilterRequest authorizes a single fixed read. Neither the account
// caller nor an opaque pagination cursor can supply GraphQL syntax.
func ReleaseFilterRequest(ctx context.Context, targets []ReleaseFilterTarget, step int) (context.Context, string, error) {
	if step < firstPage || step > ReleaseFilterLastStep || len(targets) == emptyCount || len(targets) > ReleaseFilterBatchSize {
		return ctx, emptyString, ErrAccountEndpoint
	}
	// Split the first page without changing the total history budget.
	size := releaseFilterPageSize
	switch step {
	case firstPage:
		size = releaseFilterPreview
	case firstPage + singleItem:
		size -= releaseFilterPreview
	}
	var doc strings.Builder
	doc.WriteString(discoveryQuery)
	for i, t := range targets {
		owner, repo, _ := strings.Cut(t.Path, slash)
		if !discoveryRepoRE.MatchString(t.Path) || repo == dot || repo == parentDir || len(t.After) > maxFilterCursor {
			return ctx, emptyString, ErrAccountEndpoint
		}
		var after string
		if t.After != emptyString {
			cursor, err := json.Marshal(t.After)
			if err != nil {
				return ctx, emptyString, err
			}
			after = filterAfter + string(cursor)
		}
		fmt.Fprintf(&doc, releaseFilterNode, i, owner, repo, size, after)
	}
	return releaseDocument(ctx, doc.String())
}

// ReleaseHeadsRequest only permits the fixed public release comparison.
// Its nodes contain neither download coordinates nor release bodies.
func ReleaseHeadsRequest(ctx context.Context, paths []string) (context.Context, string, error) {
	if len(paths) == emptyCount || len(paths) > ReleaseFilterBatchSize {
		return ctx, emptyString, ErrAccountEndpoint
	}
	var doc strings.Builder
	doc.WriteString(discoveryQuery)
	for i, path := range paths {
		owner, repo, _ := strings.Cut(path, slash)
		if !discoveryRepoRE.MatchString(path) || repo == dot || repo == parentDir {
			return ctx, emptyString, ErrAccountEndpoint
		}
		fmt.Fprintf(&doc, releaseHeadNode, i, owner, repo, ReleaseHeadDepth)
	}
	return releaseDocument(ctx, doc.String())
}

func releaseDocument(ctx context.Context, doc string) (context.Context, string, error) {
	data, err := json.Marshal(struct {
		Query string `json:"query"`
	}{doc + discoveryEnd})
	if err != nil {
		return ctx, emptyString, err
	}
	return context.WithValue(ctx, filterDocument{}, string(data)), releaseFilterEndpoint, nil
}
