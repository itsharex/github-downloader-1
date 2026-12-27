package main

import "github.com/egoist/mygo/ui"

// Begin fetching about one result before the bottom of the list.
const pageLoadLead = 96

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
