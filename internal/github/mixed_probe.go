package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	graphForbidden    = "FORBIDDEN"
	graphUnauthorized = "UNAUTHORIZED"
	graphNotFound     = "NOT_FOUND"
)

// A zero result requests normal REST verification. The graph cannot publish
// a release, replace a cached selection or approve an attachment.
type MixedProbe struct {
	Moved     bool
	Unchanged bool
	Edited    bool
	Err       error
}

type mixedProbeKey struct {
	client            *Client
	path              string
	repoID, accountID int64
	generation        uint64
}

type graphRelease struct {
	DatabaseID                        int64
	TagName                           string
	IsDraft, IsPrerelease             *bool
	CreatedAt, PublishedAt, UpdatedAt time.Time
}

type graphRepository struct {
	DatabaseID                int64
	NameWithOwner, Visibility string
	Releases                  struct{ Nodes []*graphRelease }
}

// REST's first published row is authoritative. Never pick a different winner
// by sorting local timestamps. Ties and late publication of an older draft
// can disagree with creation order and require the full list.
func (r graphRepository) compare(previous Release) MixedProbe {
	if r.DatabaseID <= unsetID || r.NameWithOwner == emptyString || r.Visibility == emptyString {
		return MixedProbe{}
	}
	if r.Visibility != publicGraphVisibility || r.DatabaseID != previous.RepositoryID {
		return MixedProbe{Err: ErrSubscriptionIdentity}
	}
	if !strings.EqualFold(r.NameWithOwner, previous.Owner+slash+previous.Repo) {
		return MixedProbe{Moved: true}
	}
	if len(r.Releases.Nodes) > network.ReleaseHeadDepth {
		return MixedProbe{}
	}
	var head *graphRelease
	ordered := true
	// Ordering decides whether REST can be skipped. An edit to the known
	// release must survive a tie, even if it appears after another node.
	for _, node := range r.Releases.Nodes {
		if node == nil || node.IsDraft == nil {
			ordered = false
			continue
		}
		if *node.IsDraft {
			continue
		}
		if node.DatabaseID <= unsetID || node.TagName == emptyString || node.IsPrerelease == nil || node.CreatedAt.IsZero() || node.PublishedAt.IsZero() || node.UpdatedAt.IsZero() {
			ordered = false
			continue
		}
		if node.DatabaseID == previous.ID && node.changedSince(previous) {
			return MixedProbe{Edited: true}
		}
		if head == nil {
			head = node
			continue
		}
		if node.DatabaseID == head.DatabaseID || !node.CreatedAt.Before(head.CreatedAt) || !node.PublishedAt.Before(head.PublishedAt) {
			ordered = false
		}
	}
	return MixedProbe{Unchanged: ordered && head != nil && head.DatabaseID == previous.ID}
}

func (head graphRelease) changedSince(previous Release) bool {
	return previous.changedMetadata(head.TagName, *head.IsPrerelease, head.PublishedAt, head.UpdatedAt)
}

func (previous Release) changedMetadata(tag string, preview bool, published, updated time.Time) bool {
	if tag != previous.Tag || preview != previous.Prerelease || !published.Equal(previous.PublishedAt) {
		return true
	}
	// Some REST responses omit updated_at. Compare to the last full fetch.
	if previous.UpdatedAt.IsZero() {
		return updated.After(previous.FetchedAt)
	}
	return !updated.Equal(previous.UpdatedAt)
}

// EditedSince compares REST snapshots when the mixed probe was inconclusive
// or skipped. A different release ID already forces subscription discovery.
func (r Release) EditedSince(previous Release) bool {
	if r.ID <= unsetID || r.ID != previous.ID {
		return false
	}
	if previous.changedMetadata(r.Tag, r.Prerelease, r.PublishedAt, r.UpdatedAt) || len(r.Assets) != len(previous.Assets) {
		return true
	}
	byID := make(map[int64]Asset, len(previous.Assets))
	for _, a := range previous.Assets {
		byID[a.ID] = a
	}
	for _, a := range r.Assets {
		old, ok := byID[a.ID]
		if !ok || a.Name != old.Name || a.UpdatedAt != old.UpdatedAt || a.Size != old.Size || a.Digest != old.Digest || a.State != old.State {
			return true
		}
	}
	return false
}

func (c *Client) ProbeMixed(ctx context.Context, generation uint64, previous []Release) ([]MixedProbe, error) {
	a := c.account()
	if !a.Active || a.Generation != generation {
		return nil, auth.ErrChanged
	}
	paths := make([]string, len(previous))
	for i, r := range previous {
		paths[i] = r.Owner + slash + r.Repo
	}
	ctx, endpoint, err := network.ReleaseHeadsRequest(network.Background(ctx), paths)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	res, err := c.Account.Get(ctx, generation, endpoint)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data   map[string]json.RawMessage
		Errors []struct {
			Type string
			Path []json.RawMessage
		}
	}
	if err = errors.Join(decodeAPI(res, &response), res.Body.Close()); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if c.account().Generation != generation {
		return nil, auth.ErrChanged
	}
	for _, issue := range response.Errors {
		if issue.Type == network.GraphRateLimited {
			return nil, network.GraphRateLimit(res.Header)
		}
	}
	failed := make(map[string]error)
	for _, issue := range response.Errors {
		var alias string
		if len(issue.Path) > emptyCount {
			_ = json.Unmarshal(issue.Path[firstIndex], &alias)
		}
		var cause error
		switch issue.Type {
		case graphForbidden, graphUnauthorized:
			cause = &network.StatusError{Status: http.StatusForbidden}
		case graphNotFound:
			cause = &network.StatusError{Status: http.StatusNotFound}
		}
		if alias == emptyString {
			if cause != nil {
				return nil, cause
			}
			return nil, ErrReleaseFilterIncomplete
		}
		if failed[alias] == nil {
			failed[alias] = cause
		}
	}
	if res.StatusCode != http.StatusOK || response.Data == nil {
		return nil, ErrReleaseFilterIncomplete
	}
	results := make([]MixedProbe, len(previous))
	for i, prev := range previous {
		alias := fmt.Sprintf(network.ReleaseFilterAlias, i)
		var repo graphRepository
		if json.Unmarshal(response.Data[alias], &repo) == nil {
			results[i] = repo.compare(prev)
		}
		if cause, ok := failed[alias]; ok {
			// Partial data may prompt a recheck but cannot confirm a head.
			results[i] = MixedProbe{Err: cause, Edited: cause == nil && results[i].Edited}
		}
	}
	return results, nil
}

// ConfirmMixedProbe checks for withdrawals during the batch and shares only
// a comparison baseline with settled latest subscriptions in this pass.
func (c *Client) ConfirmMixedProbe(ctx context.Context, generation uint64, r Release) error {
	a := c.account()
	if !a.Active || a.Generation != generation {
		return auth.ErrChanged
	}
	if err := c.CheckRepositoryRelease(ctx, r, emptyString, true); err != nil {
		return err
	}
	head := Release{ID: r.ID, Tag: r.Tag, PublishedAt: r.PublishedAt, Prerelease: r.Prerelease}
	c.saveMixedObservation(ctx, r, a.ID, generation, head)
	return nil
}

func (c *Client) saveMixedObservation(ctx context.Context, r Release, accountID int64, generation uint64, value Release) {
	if probes, _ := ctx.Value(releaseProbesKey{}).(*releaseProbes); probes != nil {
		key := mixedProbeKey{c, previewPath(r.Owner, r.Repo), r.RepositoryID, accountID, generation}
		probes.mu.Lock()
		probes.mixed[key] = value
		probes.mu.Unlock()
	}
}

func (c *Client) mixedObservation(ctx context.Context, owner, repo string, id int64) Release {
	a := c.account()
	if probes, _ := ctx.Value(releaseProbesKey{}).(*releaseProbes); probes != nil && a.Active {
		probes.mu.Lock()
		defer probes.mu.Unlock()
		return probes.mixed[mixedProbeKey{c, previewPath(owner, repo), id, a.ID, a.Generation}]
	}
	return Release{}
}
