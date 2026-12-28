package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	homeTab = iota
	searchTab
	libraryTab
	downloadsTab
	settingsTab
	tabCount
)

const (
	navSize    = 60
	navInset   = 4
	navSpace   = 10
	navTravel  = 320 * time.Millisecond
	navHalf    = .5
	navEase    = 2
	navPeak    = 4
	navReach   = .24
	navSqueeze = 2
)

// Weights refer to tab slots, not pixels. A surface can change width while
// the highlight is in flight, including when a different stack takes over.
type navPose struct {
	weight  [tabCount]float32
	stretch float32
}

func navRest(tab int) (pose navPose) {
	pose.weight[tab] = one
	return pose
}

func (from navPose) toward(tab int, elapsed time.Duration, reduced bool) navPose {
	if reduced || elapsed >= navTravel {
		return navRest(tab)
	}
	if elapsed <= first || from == navRest(tab) {
		return from
	}
	t := float32(elapsed) / float32(navTravel)
	rev := one - t
	remaining := rev * rev * rev * (one + navEase*t)
	var pose navPose
	var distance float32
	for i, v := range from.weight {
		distance += float32(tab-i) * v
		pose.weight[i] = v * remaining
	}
	progress := one - remaining
	pose.weight[tab] += progress
	// Keep the tail behind the leading edge, then draw it back in. A
	// reversal starts with the existing stretch and never accumulates it.
	carry := from.stretch * remaining
	travel := min(one, max(distance, -distance))
	pose.stretch = carry + (one-carry)*travel*navPeak*progress*remaining
	return pose
}

func (pose navPose) bounds(dock ui.Rect) ui.Rect {
	slot := (dock.W - navSize - navSpace - navInset - navInset) / settingsTab
	round := pose.weight[settingsTab]
	left, width := round*(dock.W-navSize), round*navSize
	for i := homeTab; i < settingsTab; i++ {
		left += pose.weight[i] * (navInset + float32(i)*slot)
		width += pose.weight[i] * slot
	}
	reach := min(slot*navReach*pose.stretch, left, dock.W-left-width)
	inset := navInset*(one-round) + navSqueeze*pose.stretch
	return ui.Rect{X: dock.X + left - reach, Y: dock.Y + inset, W: width + reach + reach, H: dock.H - inset - inset}
}

// Each Android stack has its own frame clock. Hand the last displayed
// pose to the incoming surface, without running clocks on hidden stacks.
type navMotion struct {
	target *ui.Signal[int]
	shown  navPose
}

func newNavMotion() navMotion {
	return navMotion{target: ui.NewSignal(homeTab), shown: navRest(homeTab)}
}

func (motion *navMotion) bind(tab int, onTop func() bool, indicator ui.Element) *ui.Signal[navPose] {
	view := ui.Current()
	pose := ui.NewSignal(navRest(tab))
	var from navPose
	var start time.Time
	show := func(next navPose) {
		if pose.Peek() != next {
			pose.Set(next)
			indicator.Repaint()
		}
	}
	paint := func(next navPose) {
		motion.shown = next
		show(next)
	}
	loop := ui.OnFrame(func(frame ui.Frame) bool {
		if motion.target.Peek() != tab || !onTop() {
			show(navRest(tab))
			return false
		}
		if start.IsZero() {
			start = frame.Now
		}
		next := from.toward(tab, frame.Now.Sub(start), view.Preferences().ReduceMotion)
		paint(next)
		return next != navRest(tab)
	})
	begin := func(target int) {
		loop.Stop()
		if target != tab || !onTop() {
			show(navRest(tab))
			return
		}
		from, start = motion.shown, time.Time{}
		paint(from.toward(tab, first, view.Preferences().ReduceMotion))
		if motion.shown != navRest(tab) {
			loop.Start()
		}
	}
	begin(motion.target.Peek())
	ui.Watch(motion.target.Get, func(target, _ int) { begin(target) })
	return pose
}
