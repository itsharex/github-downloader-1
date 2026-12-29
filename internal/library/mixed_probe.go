package library

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type mixedClient interface {
	ProbeMixed(context.Context, uint64, []github.Release) ([]github.MixedProbe, error)
	ConfirmMixedProbe(context.Context, uint64, github.Release) error
}

type mixedChecks struct {
	client  mixedClient
	results map[int64]github.MixedProbe
	blocked error
}

func (l *Library) mixedChecks(policy Schedule) *mixedChecks {
	if !policy.IncludePrereleases || !l.client.Authenticated() {
		return nil
	}
	client, ok := l.client.(mixedClient)
	if !ok {
		return nil
	}
	return &mixedChecks{client: client, results: make(map[int64]github.MixedProbe)}
}

// A failed manual probe can become due before the regular interval.
func mixedRetryDue(c Card, states map[string]store.RefreshState, now time.Time) bool {
	probe := states[store.MixedProbeRefresh]
	return probe.LastError != emptyString && !probe.LastAttemptAt.Before(c.Checked) &&
		!probe.LastAttemptAt.Before(states[releaseListKind].LastAttemptAt) && !now.Before(probe.NextDueAt)
}

func canProbeMixed(c Card, states map[string]store.RefreshState, now time.Time, policy Schedule, manual bool) bool {
	r := c.Latest
	if c.RepositoryID <= unsetID || r.RepositoryID != c.RepositoryID || !strings.EqualFold(c.Repo, r.Owner+slash+r.Repo) ||
		c.SharedPath || c.Problem == keyIdentityChanged || r.LegacyOrder || r.Draft || r.ID <= unsetID || r.Tag == emptyString || r.PublishedAt.IsZero() ||
		r.FetchedAt.After(now) || !now.Before(r.FetchedAt.Add(fullReviewPeriod)) {
		return false
	}
	meta := states[repositoryKind]
	if due(now, meta, c.Metadata.FetchedAt, time.Duration(policy.MetadataDays)*hoursPerDay*time.Hour, false) || now.Before(meta.CooldownUntil) || now.Before(states[store.MixedProbeRefresh].CooldownUntil) {
		return false
	}
	state := states[releaseListKind]
	// A failed full lookup still needs REST even after a new graph result.
	if state.LastError != emptyString && state.LastAttemptAt.After(r.FetchedAt) {
		return false
	}
	return due(now, state, c.Checked, time.Duration(policy.CheckHours)*time.Hour, manual || mixedRetryDue(c, states, now))
}

// Gather only due entries, in scheduler order. Start each batch lazily so
// cancellation and interactive work can stop the rest of a large library.
func (m *mixedChecks) prepare(ctx context.Context, cards []Card, states map[int64]map[string]store.RefreshState, policy Schedule, manual bool, retries map[int64]CheckRequest, generation uint64) {
	first := cards[firstIndex]
	if _, ok := m.results[first.ID]; ok {
		return
	}
	now := time.Now()
	eligible := func(c Card) bool {
		request, retry := retries[c.ID]
		return !request.RefreshNotes && canProbeMixed(c, states[c.ID], now, policy, manual || retry)
	}
	if !eligible(first) {
		return
	}
	if m.blocked != nil {
		m.results[first.ID] = github.MixedProbe{Err: m.blocked}
		return
	}
	targets := make([]github.Release, emptyCount, network.ReleaseFilterBatchSize)
	ids := make([]int64, emptyCount, network.ReleaseFilterBatchSize)
	for _, c := range cards {
		if _, ok := m.results[c.ID]; ok || !eligible(c) {
			continue
		}
		targets = append(targets, c.Latest)
		ids = append(ids, c.ID)
		if len(ids) == network.ReleaseFilterBatchSize {
			break
		}
	}
	results, err := m.client.ProbeMixed(ctx, generation, targets)
	if errors.Is(err, network.ErrBudget) || github.ReleaseAccessDenied(err) {
		m.blocked = err
	}
	for i, id := range ids {
		if err != nil {
			m.results[id] = github.MixedProbe{Err: err}
		} else {
			m.results[id] = results[i]
		}
	}
}
