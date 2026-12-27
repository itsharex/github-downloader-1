package ui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	defaultTranslator      = network.Microsoft
	translationOrbitPeriod = time.Second
	translationOrbitSteps  = 64
	translationOrbitRadius = dip12
)

// Keep progress local to the cancel icon. The document and toolbar do not
// participate in frame updates, and reduced motion leaves a static arc.
func (v *desktopShell) translationCancel(cancel func(), progress func() string) {
	label := v.tr(keyCancel)
	button := iconButton(iconClose, label, cancel).Style(detailFlat, s.Radius(dip16), s.TextColor(accentText))
	button.Tooltip(func() string {
		if progress != nil && progress() != emptyString {
			return progress() + lineBreak + label()
		}
		return label()
	})
	var elapsed time.Duration
	button.Draw(func(p *ui.Painter, r ui.Rect) {
		center := r.Center()
		ink := p.Theme().Resolve(accentText)
		start := fullCircleFactor * math.Pi * float64(elapsed%translationOrbitPeriod) / float64(translationOrbitPeriod)
		x, y := float32(math.Cos(start))*translationOrbitRadius, float32(math.Sin(start))*translationOrbitRadius
		for n := singleItem; n <= translationOrbitSteps; n++ {
			f := float64(n) / translationOrbitSteps
			angle := start + fullCircleFactor*math.Pi*f
			nextX, nextY := float32(math.Cos(angle))*translationOrbitRadius, float32(math.Sin(angle))*translationOrbitRadius
			p.Line(center.X+x, center.Y+y, center.X+nextX, center.Y+nextY, dip1p5, ink.Alpha(ratio0p18+ratio0p8*float32(f*f)))
			x, y = nextX, nextY
		}
	})
	ui.Watch(func() bool { return v.window.Preferences().ReduceMotion }, func(reduced, _ bool) {
		if !reduced {
			ui.OnFrame(func(frame ui.Frame) bool {
				elapsed += frame.Delta
				button.Repaint()
				return true
			})
		}
	})
}
