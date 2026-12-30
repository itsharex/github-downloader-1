package ui

import (
	"context"
	"maps"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

// Artwork arrives independently of the catalog clock. A detail or picker
// keeps its original release selection, even if an icon arrives mid-request.
func (d *catalogUI) watchArtwork() {
	d.artwork = ui.NewSignal[*app.CatalogView](nil)
	v := d.v
	ui.Watch(d.view.Get, func(view, _ *app.CatalogView) {
		d.artwork.Set(nil)
		if view == nil || view.ArtworkReady == nil || v.app == nil {
			return
		}
		ctx, cancel := context.WithCancel(v.ctx)
		ui.OnCleanup(cancel)
		v.background(func() {
			next := v.app.AwaitMarketArtwork(ctx, view)
			if next == nil || ctx.Err() != nil {
				return
			}
			snapshots := prepareMarketSnapshots(ctx, next)
			v.post(func() {
				if ctx.Err() != nil || d.view.Peek() != view || !v.prefs.Peek().Recommendations {
					return
				}
				if d.snapshots == nil {
					d.snapshots = snapshots
				} else {
					maps.Copy(d.snapshots, snapshots)
				}
				d.applyArtwork(next)
			})
		})
	})
}
