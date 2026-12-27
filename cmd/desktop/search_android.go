package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/search/{local-results,github-loading}-light.html
const (
	urlScheme         = "://"
	searchMissingIcon = "zoom-out"
	searchEarthIcon   = "earth"
	searchBackIcon    = "arrow-left"
	searchForwardIcon = "arrow-right"
	searchFieldHeight = 40
	searchWaitGap     = 20
	searchWaitInset   = 64
)

// Local and online search have separate navigation entries so Back restores
// the local query and list position without issuing another request.
func (p *phone) pushSearch(term string, content func(context.Context, *ui.Signal[string], func(), ui.Element, ui.Element)) {
	p.pushWindow(emptyString, func(parent context.Context, w *mygo.Window) {
		ctx, cancel := context.WithCancel(parent)
		ui.OnCleanup(cancel)
		back := func() { cancel(); w.Pop() }
		query := ui.NewSignal(term)
		remote := term != emptyString
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas)).Children(func() {
			p.searchHeader(query, remote, back)
			scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(first), s.Grow(one))
			// The scroll view extends behind the navigation bar. Center states in its visible area.
			size, safe := scroll.Size(), ui.Current().SafeArea()
			scroll.Children(func() {
				list := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.MinHeight(func() float32 { return size.Get().Height - safe.Get().Bottom }), s.Padding(pad), s.Gap(gap))
				list.Children(func() {
					content(ctx, query, back, scroll, list)
				})
			})
		})
	})
}

func (p *phone) searchHeader(query *ui.Signal[string], remote bool, back func()) {
	ui.Row().Style(line, s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.Gap(apkGapSM), s.PaddingX(pad), s.PaddingY(apkGapSM)).Children(func() {
		backLabel := labelSearchBack
		if remote {
			backLabel = labelSearchLocal
		}
		iconButton(p.tr(backLabel), searchFieldHeight, back).Children(func() {
			ui.Icon(icons.Must(searchBackIcon)).Style(settingGlyph, s.TextColor(ink))
		})
		ui.Row().Style(flex, s.Align(s.Center), s.Gap(apkGapSM), s.PaddingX(gap), s.PaddingY(apkGapSM), s.Radius(pill), s.Background(panel)).Children(func() {
			closeLabel, clear := labelStopSearch, back
			if remote {
				ui.Text(query.Get).Style(settingTitle, flex, s.SingleLine(true))
			} else {
				field := ui.TextInput(query).Search().Placeholder(p.tr(labelSearchHint)).OnSubmit(ui.Current().Blur)
				field.Label(p.tr(labelSearchHint)).FocusRing(false).Style(flex, s.MinHeight(pill), s.HitSlopY(apkGapSM), s.Padding(first), s.Background(s.Transparent), s.BorderWidth(first), settingTitle)
				closeLabel = labelSearchClear
				clear = func() { query.Set(emptyString); field.Focus() }
			}
			ui.Show(func() bool { return query.Get() != emptyString }, func() {
				iconButton(p.tr(closeLabel), pill, clear).Children(func() {
					ui.Icon(icons.Must(closeIcon)).Style(s.Width(pad), s.Height(pad), s.TextColor(settingInk))
				})
			})
		})
	})
	divider()
}

func (p *phone) find() {
	p.pushSearch(emptyString, func(_ context.Context, input *ui.Signal[string], _ func(), scroll, list ui.Element) {
		ui.Show(p.market.Get, func() {
			rows := ui.NewMemoFunc(func() []*marketEntry {
				var out []*marketEntry
				q := strings.TrimSpace(input.Get())
				if q != emptyString {
					for _, e := range p.catalog.Get().entries {
						if e.matches(q, catalog.AnyOS) {
							out = append(out, e)
						}
					}
				}
				return out
			}, slices.Equal[[]*marketEntry])
			visible := localSearchLimit(scroll, list, input, func() int { return len(rows.Get()) })
			ui.Row().Style(line).Children(func() {
				ui.Text(p.tr(labelResults)).Style(detailBody, flex, s.TextColor(settingInk), s.FontWeight(s.Semibold))
				ui.Text(func() string { return fmt.Sprintf(p.tr(labelSearchCount), len(rows.Get())) }).Style(settingHint, s.LineHeight(apkMonoLine), s.FontWeight(s.Medium))
			})
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.Show(func() bool {
					return len(rows.Get()) == first && strings.TrimSpace(input.Get()) != emptyString && !p.loading.Get()
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.PaddingY(pill), s.Align(s.Center), s.Gap(apkGapSM)).Children(func() {
						ui.Icon(icons.Must(searchMissingIcon)).Style(s.Width(stateIconSize), s.Height(stateIconSize), s.TextColor(settingInk))
						ui.Text(p.tr(labelSearchMissing)).Style(detailSectionTitle)
						ui.Text(p.tr(labelSearchMissingHint)).Style(settingHint, s.TextAlign(s.Center))
					})
				})
				ui.For(func() []*marketEntry { return rows.Get()[:visible()] }, func(e *marketEntry) *marketEntry { return e }, func(e *marketEntry) {
					ui.Show(func() bool { items := rows.Get(); return len(items) > first && items[first] != e }, divider)
					p.searchResult(e.project, false)
				})
			})
		})
		ui.Row().Style(line, settingPanel, panelPress, s.PaddingY(pad), s.MarginTop(apkGapSM)).Role(ui.RoleButton).Label(p.tr(labelOnline)).OnClick(func() {
			p.search(input.Get())
		}).Children(func() {
			ui.Box().Style(s.Width(settingIconSize), s.Height(settingIconSize)).Children(func() {
				ui.Icon(icons.Must(searchEarthIcon)).Style(settingGlyph, s.TextColor(blue))
				ui.Icon(icons.Must(searchIcon)).Style(s.Position(s.Absolute), s.Right(first), s.Bottom(first), s.Width(gap), s.Height(gap), s.Radius(pill), s.Background(panel), s.TextColor(blue))
			})
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(p.tr(labelOnline)).Style(settingTitle, s.FontWeight(s.Semibold))
				ui.Text(p.tr(labelSearchLink)).Style(settingHint, s.SingleLine(true))
			})
			ui.Icon(icons.Must(searchForwardIcon)).Style(s.Width(marketIconSide), s.Height(marketIconSide), s.TextColor(settingInk))
		})
	})
}

func (p *phone) searchResult(pr project, remote bool) {
	open := func() { p.details(pr) }
	row := ui.Row().Style(flatRow).Role(ui.RoleButton).Label(pr.name).OnClick(open)
	bg, fg, pathInk, separator := blueSoft, apkBadgeInk, blue, sep
	if remote {
		row.Style(settingPanel, panelPress, s.PaddingY(pad))
		bg, fg, pathInk, separator = blue, onBlue, settingInk, space+sep+space
	} else {
		row.Style(rowPress)
	}
	row.Children(func() {
		if pr.icon != nil {
			logo(pr.icon)
		} else {
			ui.Box().Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap), s.Align(s.Center), s.Justify(s.Center), s.Background(blueSoft)).Children(func() {
				ui.Icon(icons.Must(gitIcon)).Style(s.Width(stateIconSize), s.Height(stateIconSize), s.TextColor(apkBadgeInk))
			})
		}
		ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
			ui.Text(pr.name).Style(detailSectionTitle)
			ui.Text(pr.query.Owner+separator+pr.query.Repo).Style(apkMetadata, s.TextColor(pathInk))
			if !remote && pr.description != emptyString {
				ui.Text(pr.description).Style(settingHint, s.SingleLine(true))
			}
		})
		libraryPill(p.tr(labelSee), bg, fg, pad, open)
	})
}

func (p *phone) search(text string) {
	p.interruptCheck()
	in := app.ClassifySearch(text)
	if strings.Contains(text, urlScheme) {
		p.share(text)
		return
	}
	if in.Kind == app.SearchExact {
		p.details(project{query: in.Query})
		return
	}
	if in.Kind != app.SearchKeyword {
		p.toastError(p.tr(labelInvalid))
		return
	}

	p.pushSearch(in.Original, func(ctx context.Context, _ *ui.Signal[string], back func(), scroll, list ui.Element) {
		rows := ui.NewSignalFunc([]github.SearchResult{}, nil)
		view := ui.Current()
		feedback := ui.NewSignal(emptyString)
		busy, failed := ui.NewSignal(false), ui.NewSignal(false)
		more := ui.NewSignal(false)
		page := one
		seen := make(map[int64]bool)
		refreshing := ui.NewSignal(false)
		loading := func() bool { return busy.Get() || refreshing.Get() }
		load := func(refresh bool) {
			n := page
			if refresh {
				n = one
			} else {
				busy.Set(true)
				failed.Set(false)
				feedback.Set(emptyString)
			}
			go func() {
				var res github.SearchPage
				var err error
				if refresh {
					res, err = p.app.RefreshProjectSearch(ctx, in.Term)
				} else {
					res, err = p.app.SearchProjectPage(ctx, in.Term, n)
				}
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if refresh {
						refreshing.Set(false)
						if err != nil {
							toastError(view, p.tr(labelSearchRefreshFail))
							return
						}
						clear(seen)
						failed.Set(false)
					} else {
						busy.Set(false)
					}
					if n > one && (err != nil || res.Partial) {
						toastError(view, p.loadProblem(err, labelChanged, labelPageFail))
						return
					}
					if err != nil {
						feedback.Set(p.problem(err))
						failed.Set(true)
						return
					}
					var results []github.SearchResult
					if !refresh {
						results = rows.Get()
					}
					for _, entry := range res.Items {
						if !seen[entry.ID] {
							seen[entry.ID] = true
							results = append(results, entry)
						}
					}
					rows.Set(results)
					more.Set(res.More && n < network.SearchPageLimit)
					page = n + one
					if !res.StaleAt.IsZero() {
						view.Toast(fmt.Sprintf(p.tr(labelSearchCached), res.StaleAt.Local().Format(checkFormat)))
					} else if res.Partial {
						view.Toast(p.tr(labelPartial))
					}
				})
			}()
		}
		fetch := func() {
			if !loading() {
				load(false)
			}
		}
		watchPageEnd(scroll, list, func() {
			if more.Get() && ctx.Err() == nil {
				fetch()
			}
		})
		// MyGo sets refreshing before invoking the callback and suppresses repeated pulls.
		scroll.PullToRefresh(refreshing, func() {
			if busy.Get() {
				refreshing.Set(false)
				return
			}
			load(true)
		})
		ui.Show(func() bool { return busy.Get() && len(rows.Get()) == first }, func() { delayedLoading(func() { p.searchWaiting(back) }) }, func() {
			ui.Show(func() bool { return failed.Get() && len(rows.Get()) == first }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Grow(one), s.Align(s.Center), s.Justify(s.Center), s.Gap(pad), s.PaddingBottom(searchWaitInset)).Children(func() {
					ui.Icon(icons.Must(offlineIcon)).Style(s.Width(toolSize), s.Height(toolSize), s.TextColor(transferRed))
					title := labelSearchFailure
					if feedback.Get() != p.tr(labelFailed) {
						title = labelSearchResults
					}
					ui.Text(p.tr(title)).Style(detailSectionTitle)
					ui.Text(feedback.Get).Style(settingHint, s.TextAlign(s.Center))
					primary(p.tr(labelRetryLoad)).OnClick(fetch)
				})
			}, func() {
				ui.Row().Style(line).Children(func() {
					ui.Text(p.tr(labelSearchResults)).Style(detailBody, flex, s.TextColor(settingInk), s.FontWeight(s.Semibold))
					ui.Text(p.tr(labelSearchLocal)).Style(settingHint, s.HitSlopY(pad)).Role(ui.RoleButton).OnClick(back)
				})
				ui.For(rows.Get, func(e github.SearchResult) int64 { return e.ID }, func(e github.SearchResult) {
					var stars *int64
					if e.Stars != github.SearchStarsUnknown {
						count := int64(e.Stars)
						stars = &count
					}
					pr := project{stars: stars, query: github.Query{Owner: e.Owner, Repo: e.Repo}, id: e.ID, name: projectLabel(e.Owner+sep+e.Repo, e.Repo), description: e.Description}
					for _, item := range p.catalog.Get().entries {
						if item.project.id == pr.id {
							pr.icon = item.project.icon
							break
						}
					}
					p.searchResult(pr, true)
				})
				ui.Show(func() bool { return !busy.Get() && len(rows.Get()) == first }, func() { ui.Text(p.tr(labelEmpty)).Style(settingHint) })
				pageLoading(busy, more, func() bool { return len(rows.Get()) > first })
			})
		})
		fetch()
	})
}

func (p *phone) searchWaiting(back func()) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(one), s.Align(s.Center), s.Justify(s.Center), s.Gap(searchWaitGap), s.PaddingBottom(searchWaitInset)).Children(func() {
		loadingIndicator(refreshDiameter)
		ui.Column().Style(s.Align(s.Center), s.Gap(apkGapXS)).Children(func() {
			ui.Text(p.tr(labelSearchOnline)).Style(detailSectionTitle)
			ui.Text(p.tr(labelSearchProgress)).Style(settingHint, s.TextAlign(s.Center))
		})
		libraryPill(p.tr(labelStopSearch), panel, settingInk, pad, back)
	})
}
