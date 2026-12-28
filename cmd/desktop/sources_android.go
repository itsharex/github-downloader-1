package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
)

type sourceVersion struct {
	id, generation int64
	revision       int32
	enabled        bool
}

func (p *phone) sourcesPage() {
	p.pushSettings(labelCatalogs, func(ctx context.Context, w *mygo.Window) {
		rows := ui.NewSignalFunc([]store.CatalogSource{}, nil)
		input := ui.NewSignal(emptyString)
		preview := ui.NewSignal((*app.CatalogPreview)(nil))
		busy := ui.NewSignal(false)
		run := func(op func(context.Context) error) {
			if busy.Get() {
				return
			}
			busy.Set(true)

			preview.Set(nil)
			go func() {
				req, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				var err error
				if op != nil {
					err = op(req)
				}
				list, readErr := p.app.Store.CatalogSources(ctx)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)

					if readErr == nil {
						rows.Set(list)
					}
					if err == nil && readErr != nil {
						p.actionError(p.tr(labelSourceReadFailed))
					} else if errors.Is(err, github.ErrCatalog) {
						p.actionError(p.tr(labelBadSource))
					} else if errors.Is(err, app.ErrExistingCatalog) {
						p.actionError(p.tr(labelSourceExists))
					} else if err != nil {
						p.actionError(p.failureMessage(err, labelSourceFailed))
					}
				})
			}()
		}
		p.group(labelAddCatalog, func() {
			ui.Text(p.tr(labelSourceHint)).Style(muted, s.PaddingY(gap))
			ui.TextInput(input).Keyboard(ui.KeyboardURL).Capitalize(ui.CapitalizeNone).Autocorrect(false).Label(p.tr(labelAddCatalog)).Placeholder(p.tr(labelAddress)).ReadOnly(busy.Get).Style(s.Width(s.Fill), s.MinHeight(touch))
			ui.Watch(input.Get, func(string, string) { preview.Set(nil) })
			button(p.tr(labelSourcePreview)).Disabled(func() bool { return busy.Get() || strings.TrimSpace(input.Get()) == emptyString }).Style(s.Width(s.Fill)).OnClick(func() {
				raw := strings.TrimSpace(input.Get())
				run(func(req context.Context) error {
					result, err := p.app.PreviewCatalog(req, raw)
					if err != nil {
						return err
					}
					if result.ExistingID != first || strings.EqualFold(result.Repository(), github.ProjectCatalog) {
						return app.ErrExistingCatalog
					}
					mygo.RunOnMain(func() {
						if ctx.Err() == nil && strings.TrimSpace(input.Get()) == raw {
							preview.Set(&result)
						}
					})
					return nil
				})
			})
			ui.Row().Style(s.Height(gap))
		})
		showLoading(busy.Get)
		ui.Show(func() bool { return preview.Get() != nil }, func() {
			result := preview.Get()
			ui.Column().Style(card).Children(func() {
				ui.Text(result.Source.Name).Style(appName)
				ui.Text(result.Repository()).Style(muted)
				if result.Source.Publisher != emptyString {
					ui.Text(result.Source.Publisher).Style(muted)
				}
				ui.Text(fmt.Sprintf(p.tr(labelRevision), result.Revision, len(result.Packages))).Style(muted)
				ui.Text(result.Identity()).Style(muted)
				ui.Text(result.Digest).Style(muted)
				primary(p.tr(labelConfirmSource)).Disabled(busy.Get).OnClick(func() {
					if preview.Get() != result {
						return
					}
					run(func(req context.Context) error {
						err := p.app.ConfirmCatalog(req, *result)
						if err == nil {
							mygo.RunOnMain(func() {
								if ctx.Err() == nil {
									input.Set(emptyString)
								}
							})
						}
						return err
					})
				})
			})
		})
		// Local enable/disable and confirmed removal outlive the settings page.
		change := func(source store.CatalogSource, remove bool) {
			busy.Set(true)
			p.post(func() {
				err := p.app.ChangeCatalog(context.Background(), source, remove)
				mygo.RunOnMain(func() {
					if ctx.Err() == nil {
						busy.Set(false)
						if err == nil {
							run(nil)
						}
					}
					if err != nil {
						p.actionError(p.failureMessage(err, labelSourceFailed))
					}
				})
			})
		}
		ui.For(rows.Get, func(c store.CatalogSource) sourceVersion {
			return sourceVersion{c.ID, c.Generation, c.Revision, c.Enabled}
		}, func(source store.CatalogSource) {
			ui.Column().Style(card).Children(func() {
				ui.Text(source.Name).Style(appName)
				ui.Text(fmt.Sprintf(p.tr(labelSourceVersion), source.Revision)).Style(muted)
				if source.IsMarket() {
					ui.Text(p.tr(labelBuiltInCatalog)).Style(muted)
					return
				}
				if source.Enabled {
					ui.Row().Style(line).Children(func() {
						primary(p.tr(labelSourceBrowse)).Style(flex).Disabled(busy.Get).OnClick(func() { p.sourcePackages(source) })
						button(p.tr(labelRefresh)).Style(flex).Disabled(busy.Get).OnClick(func() { run(func(req context.Context) error { return p.app.RefreshCatalog(req, true, source.ID) }) })
					})
				}
				ask := ui.NewSignal(false)
				ui.Row().Style(line).Children(func() {
					state := labelEnableSource
					if source.Enabled {
						state = labelDisableSource
					}
					button(p.tr(state)).Style(flex).Disabled(busy.Get).OnClick(func() { change(source, false) })
					button(p.tr(labelDropSource)).Style(flex).Disabled(busy.Get).OnClick(func() { ask.Set(true) })
				})
				ui.Show(ask.Get, func() {
					ui.Text(p.tr(labelDropHint)).Style(muted)
					p.confirm(func() { ask.Set(false) }, func() {
						ask.Set(false)
						change(source, true)
					})
				})
			})
		})
		run(nil)
	})
}

func (p *phone) sourcePackages(source store.CatalogSource) {
	p.pushList(source.Name, func(ctx context.Context, scroll, content ui.Element) {
		query := ui.NewSignal(emptyString)
		busy, loaded := ui.NewSignal(true), ui.NewSignal(false)
		items := ui.NewSignalFunc([]*marketEntry{}, nil)
		limit := ui.NewSignal(marketPage)
		ui.TextInput(query).Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder(p.tr(labelFind)).Label(p.tr(labelFind)).Style(s.Width(s.Fill), s.MinHeight(toolSize), s.Radius(pill), s.Background(panel))
		ui.Watch(query.Get, func(string, string) { limit.Set(marketPage) })
		showLoading(busy.Get)
		matches := func() []*marketEntry {
			var out []*marketEntry
			for _, e := range items.Get() {
				if e.matches(query.Get(), catalog.Android) {
					out = append(out, e)
				}
			}
			return out
		}
		ui.For(func() []*marketEntry { list := matches(); return list[:min(limit.Get(), len(list))] }, func(e *marketEntry) *marketEntry { return e }, func(e *marketEntry) { p.marketRow(e.project, true) })
		watchPageEnd(scroll, content, func() {
			if loaded.Get() && limit.Get() < len(matches()) {
				limit.Set(limit.Get() + marketPage)
			}
		})
		ui.Show(func() bool { return loaded.Get() && len(matches()) == first }, func() { ui.Text(p.tr(labelEmpty)).Style(muted) })
		go func() {
			view, err := p.app.CatalogView(ctx, source.ID)
			if err == nil && (!view.Binding.Enabled || view.Binding.IsMarket() || view.Binding.UUID != source.UUID) {
				err = store.ErrCatalogStale
			}
			var list []*marketEntry
			if err == nil {
				list = mobileList(ctx, view).entries
				for _, entry := range list {
					entry.project.customSource = source.Name
				}
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					p.actionError(p.failureMessage(err, labelSourceReadFailed))
					return
				}
				items.Set(list)
				loaded.Set(true)
			})
		}()
	})
}
