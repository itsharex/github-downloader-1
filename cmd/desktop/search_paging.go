package main

import "github.com/egoist/mygo/ui"

const (
	marketPage = 24
	// Begin fetching about one result before the bottom of the list.
	pageLoadLead = 96
)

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
