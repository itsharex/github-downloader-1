package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketStatsPrefix       = "market/stats/"
	marketPublishedStatsKey = "market/published-stats"
	marketLegacyStatsKey    = store.MarketLegacyStatsKey
)

// MarketStats is an immutable projection of repository fields. A missing star
// count or topic list is unknown. A confirmed empty language or list clears
// the field. Each field keeps its own observation time across partial replies.
type MarketStats struct {
	ID         int64     `json:"id"`
	FullName   string    `json:"full_name"`
	Stars      *int64    `json:"stargazers_count,omitempty"`
	Language   string    `json:"language"`
	Topics     []string  `json:"topics,omitzero"`
	StarsAt    time.Time `json:"stars_at,omitzero"`
	LanguageAt time.Time `json:"fetched_at,omitzero"`
	TopicsAt   time.Time `json:"topics_at,omitzero"`
}

func (s MarketStats) matches(repo catalog.Repository) bool {
	return s.ID == repo.NumericID() && strings.EqualFold(s.FullName, repo.Owner+slash+repo.Name)
}

// The library stores a single timestamp. Bound it by the oldest observation
// so a partial update cannot make a retained field appear newer than it is.
func (s MarketStats) oldestObservation() time.Time {
	var oldest time.Time
	for _, at := range []time.Time{s.StarsAt, s.LanguageAt, s.TopicsAt} {
		if !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	return oldest
}

func (s MarketStats) sameFields(meta github.Repository) bool {
	starsEqual := s.Stars == meta.Stars || s.Stars != nil && meta.Stars != nil && *s.Stars == *meta.Stars
	return starsEqual && s.Language == meta.Language &&
		(s.Topics == nil) == (meta.Topics == nil) && slices.Equal(s.Topics, meta.Topics)
}

func (s MarketStats) sameObservation(other MarketStats) bool {
	return s.ID == other.ID && s.FullName == other.FullName &&
		s.StarsAt.Equal(other.StarsAt) && s.LanguageAt.Equal(other.LanguageAt) && s.TopicsAt.Equal(other.TopicsAt)
}

// Merge only replaces fields with a later observation for the same repository.
// A package ID can be reused. Never carry a field to a different repository.
func (s MarketStats) Merge(next MarketStats) MarketStats {
	if next.ID == unsetID {
		return s
	}
	if s.ID != next.ID || !strings.EqualFold(s.FullName, next.FullName) {
		return next
	}
	if next.Stars != nil && (s.Stars == nil || next.StarsAt.After(s.StarsAt)) {
		s.Stars, s.StarsAt = next.Stars, next.StarsAt
	}
	if next.LanguageAt.After(s.LanguageAt) {
		s.Language, s.LanguageAt = next.Language, next.LanguageAt
	}
	if next.Topics != nil && (s.Topics == nil || next.TopicsAt.After(s.TopicsAt)) {
		s.Topics, s.TopicsAt = next.Topics, next.TopicsAt
	}
	return s
}

func (i *CatalogItem) useDisplayStats() {
	if stats := i.Display.Stats; stats != nil {
		i.Market.Stars, i.Market.Language = stats.Stars, stats.Language
		i.cachedStatsAt, _ = time.Parse(time.RFC3339, stats.Checked)
	}
}

func legacyStats(info catalog.MarketApp) MarketStats {
	at, _ := time.Parse(time.RFC3339, info.Checked)
	s := MarketStats{ID: info.Repository.NumericID(), FullName: info.Repository.Owner + slash + info.Repository.Name, Stars: info.Stars, Language: info.Language}
	if info.Language != emptyString {
		s.LanguageAt = at
	}
	if info.Stars != nil {
		s.StarsAt = at
	}
	return s
}

func (i *CatalogItem) Stats() MarketStats {
	if i.stats.ID != unsetID {
		return i.stats
	}
	repo := i.Package.Repository
	at := i.MarketStatsChecked()
	s := MarketStats{ID: repo.NumericID(), FullName: repo.Owner + slash + repo.Name, Stars: i.Market.Stars, Language: i.Market.Language}
	if s.Stars != nil {
		s.StarsAt = at
	}
	if s.Language != emptyString || i.Display.Stats != nil {
		s.LanguageAt = at
	}
	if i.Display.Stats != nil {
		s.Topics, s.TopicsAt = i.Display.Stats.Topics, at
	}
	return s
}

type marketStatsObserver struct{}

// WithMarketStats reports a verified parent as soon as it is durable. The
// release request may still be in flight, fail, or select a historical tag.
func WithMarketStats(ctx context.Context, report func(string, MarketStats)) context.Context {
	return context.WithValue(ctx, marketStatsObserver{}, report)
}

// Existing entries stored a single fetched_at for all three fields.
func (s *MarketStats) restoreTimes() {
	if s.Stars != nil && s.StarsAt.IsZero() {
		s.StarsAt = s.LanguageAt
	}
	if s.Topics != nil && s.TopicsAt.IsZero() {
		s.TopicsAt = s.LanguageAt
	}
}

// The catalog lock serializes successful checks that finish out of order.
func (a *App) saveMarketStats(ctx context.Context, id string, meta github.Repository) (MarketStats, error) {
	key := marketStatsPrefix + id
	var old MarketStats
	if err := a.Store.Get(ctx, key, &old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return MarketStats{}, err
	}
	old.restoreTimes()
	next := MarketStats{ID: meta.ID, FullName: meta.FullName, Stars: meta.Stars, Language: meta.Language, Topics: meta.Topics, LanguageAt: meta.FetchedAt}
	next.restoreTimes()
	stats := old.Merge(next)
	if old.sameObservation(stats) {
		return old, nil
	}
	if err := a.Store.Put(ctx, key, stats); err != nil {
		return MarketStats{}, err
	}
	a.catalog.changes.Add(singleItem)
	return stats, nil
}

// Persist only repository fields. Searching the catalog never has to decode
// artwork or wait for the next icon download.
func (a *App) saveLegacyMarketStats(ctx context.Context, pack catalog.IconPack) error {
	updates := make(map[string]MarketStats, len(pack.Apps))
	for _, info := range pack.Apps {
		if info.Stars == nil && info.Language == emptyString {
			continue
		}
		info.Release, info.Assets = nil, nil
		if !info.Matches(catalog.Package{ID: info.ID, Repository: info.Repository}, catalog.Display{}) {
			continue
		}
		updates[info.ID] = legacyStats(info)
	}
	// Artwork may later be rejected when its root descriptor arrives.
	// Keep its observations out of the independent publication history.
	return a.saveStatsProjection(ctx, marketLegacyStatsKey, updates)
}

func (a *App) savePublishedMarketStats(ctx context.Context, p CatalogPreview) error {
	repos := make(map[string]catalog.Repository, len(p.Packages))
	for _, pkg := range p.Packages {
		repos[pkg.ID] = pkg.Repository
	}
	updates := make(map[string]MarketStats, len(p.displays))
	for _, display := range p.displays {
		if display.Stats != nil {
			item := CatalogItem{Package: catalog.Package{Repository: repos[display.ID]}, Display: display}
			item.useDisplayStats()
			updates[display.ID] = item.Stats()
		}
	}
	return a.savePublishedStats(ctx, updates)
}

// An updated catalog may contain an older observation for one application
// or omit a previously known field. Retain the latest observations by field.
func (a *App) savePublishedStats(ctx context.Context, updates map[string]MarketStats) error {
	return a.saveStatsProjection(ctx, marketPublishedStatsKey, updates)
}

func (a *App) saveStatsProjection(ctx context.Context, key string, updates map[string]MarketStats) error {
	if len(updates) == emptyCount {
		return nil
	}
	values := make(map[string]MarketStats, len(updates))
	if err := a.Store.Get(ctx, key, &values); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	changed := false
	for id, stats := range updates {
		before := values[id]
		next := before.Merge(stats)
		if !before.sameObservation(next) {
			values[id] = next
			changed = true
		}
	}
	if !changed {
		return nil
	}
	// A partial update can omit packages. Prune retired entries only when the
	// cache grows past one catalog, without dropping other current packages.
	if len(values) > catalog.MaxPackages {
		id, err := a.marketSource(ctx)
		if err != nil {
			return err
		}
		rows, err := a.Store.CatalogPage(ctx, id, emptyString, catalog.MaxPackages)
		if err != nil {
			return err
		}
		active := make(map[string]bool, len(rows))
		for _, row := range rows {
			active[row.ID] = true
		}
		maps.DeleteFunc(values, func(id string, _ MarketStats) bool { return !active[id] })
	}
	return a.Store.Put(ctx, key, values)
}

func (a *App) loadMarketStats(ctx context.Context, items []CatalogItem) error {
	return a.loadStats(ctx, items, true)
}

func (a *App) loadStats(ctx context.Context, items []CatalogItem, includeArtwork bool) error {
	keys := make([]string, len(items))
	for j := range items {
		keys[j] = marketStatsPrefix + items[j].Package.ID
	}
	keys = append(keys, marketPublishedStatsKey)
	if includeArtwork {
		keys = append(keys, marketLegacyStatsKey, marketStatsIndexKey)
	}
	values := make(store.Settings, len(keys))
	if err := a.Store.ReadSettings(ctx, keys, values); err != nil {
		return err
	}
	var previous, legacy map[string]MarketStats
	if values[marketPublishedStatsKey] != nil {
		if err := values.Get(marketPublishedStatsKey, &previous); err != nil {
			return err
		}
	}
	if values[marketLegacyStatsKey] != nil {
		var binding marketStatsBinding
		if err := values.Get(marketStatsIndexKey, &binding); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !binding.Independent {
			if err := values.Get(marketLegacyStatsKey, &legacy); err != nil {
				return err
			}
		}
	}
	for j := range items {
		item := &items[j]
		stats := item.Stats()
		if older, ok := previous[item.Package.ID]; ok && older.matches(item.Package.Repository) {
			stats = stats.Merge(older)
		}
		if older, ok := legacy[item.Package.ID]; ok && older.matches(item.Package.Repository) {
			stats = stats.Merge(older)
		}
		if key := keys[j]; values[key] != nil {
			var saved MarketStats
			if err := values.Get(key, &saved); err != nil {
				return err
			}
			if saved.matches(item.Package.Repository) {
				saved.restoreTimes()
				stats = stats.Merge(saved)
			}
		}
		item.stats = stats
		item.Market.Stars, item.Market.Language = stats.Stars, stats.Language
		for _, at := range []time.Time{stats.StarsAt, stats.LanguageAt, stats.TopicsAt} {
			if at.After(item.cachedStatsAt) {
				item.cachedStatsAt = at
			}
		}
	}
	return nil
}
