package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

func (p *phone) apkFiles(pr project, v app.MobilePreview) ([]github.Asset, int64) {
	r, q := v.Release, pr.query
	recommended := assetmatch.RecommendAndroid(r, v.Complete, p.info.ABIs, p.info.API)
	if v.Complete {
		for _, e := range p.shelf.Get().rows {
			if r.RepositoryID == e.RepositoryID && e.Rule.Learned != emptyString {
				t := p.target()
				t.Mixed = p.app.Preferences().Library.IncludePrereleases
				if learned := v.PreferredAPK(e.Rule, t).ID; learned != first {
					recommended = learned
				}
				break
			}
		}
	}
	if v.Complete && pr.update != nil {
		recommended = pr.update.AssetID
	}
	return apkChoices(r, q, p.info.ABIs, p.info.API, recommended)
}
func (p *phone) hasDeviceAPK(r github.Release, files []github.Asset, complete bool) bool {
	return slices.ContainsFunc(files, func(a github.Asset) bool {
		return !complete || assetmatch.AndroidCandidate(a, r.Repo, r.Tag, p.info.ABIs, p.info.API).Rank >= first || assetmatch.ParseFeatures(a.Name, r.Tag).Arch == emptyString
	})
}

func (p *phone) chooseAPK(ctx context.Context, w *mygo.Window, v app.MobilePreview, files []github.Asset, recommended int64, show *ui.Signal[bool]) {
	if singleAPK(files, recommended) {
		p.startDownload(ctx, w, v, files[first], downloader.Selection{}, ui.NewSignal(false), nil)
		return
	}
	show.Set(true)
}

func (p *phone) apkSheet(ctx context.Context, w *mygo.Window, v app.MobilePreview, files []github.Asset, recommended int64, name string, show *ui.Signal[bool]) {
	if len(files) == first {
		return
	}
	mobile.Sheet(show, mobile.SheetOptions{
		DetentsFunc: func() []float32 { return apkDetents(len(files)) },
		NoGrabber:   true, Background: canvas, Label: p.tr(labelSelectApk),
	}, func() { p.filePicker(ctx, w, v, files, recommended, name, show) })
}

// Mount one picker per source window so dismissing it preserves the current
// search, history filter, scroll position and navigation stack.
func (p *phone) mountQuickPick(w *mygo.Window) {
	if p.quickPick == nil {
		p.quickPick = make(map[*mygo.Window]func(project, *ui.Signal[bool]))
	}
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(func() { cancel(); delete(p.quickPick, w) })
	type request struct {
		preview     app.MobilePreview
		files       []github.Asset
		recommended int64
		name        string
	}
	selection := ui.NewSignal[*request](nil)
	ui.DynamicOn(selection.Get, func(item *request) {
		if item != nil {
			p.apkSheet(ctx, w, item.preview, item.files, item.recommended, item.name, ui.NewSignal(true))
		}
	})
	pending := ui.NewSignal(false)
	inline := ui.NewSignal(false)
	ui.Show(func() bool { return pending.Get() && !inline.Get() }, func() {
		delayedLoading(func() {
			ui.Overlay(func() {
				ui.Row().Style(s.Position(s.Absolute), s.Left(pad), s.Right(pad), s.Bottom(navReserve), s.Justify(s.Center)).Children(func() { loadingIndicator(refreshDiameter) })
			})
		})
	})
	p.quickPick[w] = func(pr project, busy *ui.Signal[bool]) {
		if pending.Get() {
			return
		}
		inline.Set(busy != nil)
		if busy == nil {
			busy = ui.NewSignal(false)
		}
		busy.Set(true)
		p.interruptCheck()
		pending.Set(true)
		go func() {
			v, err := p.resolveDetail(ctx, pr, false)
			mygo.RunOnMain(func() {
				pending.Set(false)
				busy.Set(false)
				if ctx.Err() != nil || p.top[p.tabs.Selected()] != w {
					return
				}
				if err != nil {
					message := p.problem(err)
					if pr.update != nil {
						message = p.loadProblem(err, labelUpdateChanged, labelUpdateFailed)
					}
					p.actionError(message)
					return
				}
				files, recommended := p.apkFiles(pr, v)
				if !p.hasDeviceAPK(v.Release, files, v.Complete) {
					p.showDetails(pr, &v)
					return
				}
				if v.Stale {
					p.actionError(fmt.Sprintf(p.tr(labelDetailCached), v.Release.FetchedAt.Local().Format(checkFormat)))
				}
				if singleAPK(files, recommended) {
					p.startDownload(ctx, w, v, files[first], downloader.Selection{}, busy, nil)
					return
				}
				selection.Set(&request{v, files, recommended, pr.name})
			})
		}()
	}
}
