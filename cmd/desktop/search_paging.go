package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

const (
	recentSearchLimit   = 8
	searchRepoSeparator = "/"
	marketPage          = 24
	// Begin fetching about one result before the bottom of the list.
	pageLoadLead = 96
)

// Keep submitted searches in memory only. Never retain raw shares or URLs.
func recentSearches(previous []string, in app.SearchInput) []string {
	var term string
	switch in.Kind {
	case app.SearchKeyword:
		term = in.Original
	case app.SearchExact:
		term = in.Query.Owner + searchRepoSeparator + in.Query.Repo
	default:
		return previous
	}
	next := []string{term}
	for _, old := range previous {
		if !strings.EqualFold(old, term) {
			next = append(next, old)
		}
		if len(next) == recentSearchLimit {
			break
		}
	}
	return next
}

// Count all local matches, but only mount rows as the user approaches them.
func localSearchLimit(scroll, list ui.Element, input *ui.Signal[string], count func() int) func() int {
	limit := ui.NewSignal(marketPage)
	ui.Watch(input.Get, func(string, string) {
		limit.Set(marketPage)
		scroll.ScrollTo(first, first)
	})
	watchPageEnd(scroll, list, func() {
		if limit.Get() < count() {
			limit.Set(limit.Get() + marketPage)
		}
	})
	return func() int { return min(limit.Get(), count()) }
}

func watchPageEnd(scroll, list ui.Element, next func()) {
	position := ui.NewScrollState()
	requested := false
	scroll.AlwaysBounce().TrackScroll(position).OnPressInside(func() { requested = false })
	// Observe the content, not the scroll container that consumes the pan.
	// A new upward swipe can retry even if the offset is already at its limit.
	list.OnScroll(func(event ui.ScrollEvent) bool {
		remaining := position.MaxY() - position.Y()
		// Android mouse wheels send discrete steps without a press.
		if !event.Precise || event.Phase == ui.ScrollBegan {
			requested = false
		}
		if event.DY > first && remaining <= pageLoadLead+event.DY && !requested {
			requested = true
			next()
		}
		return false
	})
}
