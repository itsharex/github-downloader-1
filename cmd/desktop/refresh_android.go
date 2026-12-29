package main

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	refreshSpokes    = 8
	refreshStep      = 100 * time.Millisecond
	refreshInner     = 5
	refreshOuter     = 10
	refreshStroke    = 2.65
	refreshDiameter  = 2*refreshOuter + refreshStroke
	refreshAngle     = 2 * math.Pi / refreshSpokes
	refreshTrail     = 0.8
	loadingRowHeight = 63
	loadingDelay     = 150 * time.Millisecond
	refreshFade      = 150 * time.Millisecond
)

// A short pull unwinds the same spokes as the gesture retreats. The list
// supplies its own frame clock while the indicator is held open.
func drawRefresh(p *ui.Painter, space ui.Rect, progress float32, spinning bool) {
	center := space.Center()
	scale := min(float32(one), space.H/refreshDiameter)
	ink := p.Theme().Resolve(secondary)
	lead := first
	if spinning && !p.ReduceMotion() {
		lead = int(p.Now().UnixNano() / int64(refreshStep) % refreshSpokes)
	}
	for i := range refreshSpokes {
		alpha := min(float32(one), progress*refreshSpokes-float32(i))
		if spinning {
			age := (lead - i + refreshSpokes) % refreshSpokes
			alpha = one - float32(age)*refreshTrail/refreshSpokes
		}
		if alpha <= first {
			break
		}
		sin, cos := math.Sincos(float64(i) * refreshAngle)
		x, y := float32(sin)*scale, -float32(cos)*scale
		var spoke ui.Path
		spoke.MoveTo(center.X+x*refreshInner, center.Y+y*refreshInner).LineTo(center.X+x*refreshOuter, center.Y+y*refreshOuter)
		p.StrokePath(&spoke, refreshStroke*scale, ink.Alpha(progress*alpha))
	}
}

// Fast cache reads should finish without flashing a spinner. The timer
// belongs to the busy branch, so a new request always gets its own delay.
func delayedLoading(body func()) {
	waiting := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(loadingDelay, func() { waiting.Set(true) }))
	ui.Show(waiting.Get, body)
}

func showLoading(busy func() bool) {
	ui.Show(busy, func() { delayedLoading(loadingRow) })
}

// A fast fling can reach the end before the delay expires. Reserve
// the footer while another page exists so it appears inside the viewport.
func pageLoading(busy, more *ui.Signal[bool], hasRows func() bool) {
	ui.Show(func() bool { return more.Get() && hasRows() }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(touch), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Show(busy.Get, func() { delayedLoading(func() { loadingIndicator(refreshDiameter) }) })
		})
	}, func() { showLoading(busy.Get) })
}

func loadingRow() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.MinHeight(loadingRowHeight), s.Grow(one)).Children(func() { loadingIndicator(refreshDiameter) })
}

func loadingIndicator(size float32) {
	ui.Spinner().Style(s.Width(size), s.Height(size),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: refreshFade, Ease: ui.EaseOut}}),
		s.Enter(s.Opacity(first)), s.Exit(s.Opacity(first))).Draw(func(p *ui.Painter, r ui.Rect) {
		drawRefresh(p, r, one, true)
		if !p.ReduceMotion() {
			p.RepaintAfter(refreshStep - time.Duration(p.Now().UnixNano())%refreshStep)
		}
	})
}
