package main

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

// docs/design/android/search/{local-results,github-loading}-light.html
const (
	urlScheme              = "://"
	searchMissingIcon      = "zoom-out"
	searchBackIcon         = "arrow-left"
	searchFieldHeight      = 40
	searchPreviewCount     = 3
	searchPopularCount     = 4
	labelSearchRequired    = "android_search_required"
	labelSearchPopular     = "android_search_popular"
	labelSearchCancel      = "cancel"
	searchElapsedSeconds   = 5
	searchOrbitSize        = 116
	searchOuterRadius      = 52
	searchInnerRadius      = 38
	searchOuterPeriod      = 3600 * time.Millisecond
	searchInnerPeriod      = 2400 * time.Millisecond
	searchCancelFade       = 250 * time.Millisecond
	searchFrame            = time.Second / 30
	searchRingAlpha        = .32
	searchDotRadius        = 3
	searchTurn             = 2 * math.Pi
	labelSearchRecent      = "android_search_recent"
	labelSearchReset       = "android_search_reset"
	labelSearchIntro       = "android_search_intro"
	labelSearchGuide       = "android_search_guide"
	labelSearchWait        = "android_search_wait"
	labelSearchHits        = "android_search_hits"
	labelSearchPriority    = "android_search_priority"
	labelSearchPartial     = "android_search_partial"
	labelSearchRemoteEmpty = "android_search_remote_empty"
	labelSearchEdit        = "android_search_edit"
)

// Local and online search have separate navigation entries so Back restores
// the local query and list position without issuing another request.
func (p *phone) pushSearch(term string, remote bool, content func(context.Context, *ui.Signal[string], func(), ui.Element, ui.Element)) {
	p.pushWindow(emptyString, func(parent context.Context, w *mygo.Window) {
		ctx, cancel := context.WithCancel(parent)
		ui.OnCleanup(cancel)
		back := func() { cancel(); w.Pop() }
		query := ui.NewSignal(term)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			p.searchHeader(query, remote, back)
			scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(first), s.Grow(one))
			// The scroll view extends behind the navigation bar. Center states in its visible area.
			size, safe := scroll.Size(), ui.Current().SafeArea()
			scroll.Children(func() {
				list := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.MinHeight(func() float32 { return size.Get().Height - safe.Get().Bottom }), s.PaddingX(pad), s.PaddingTop(apkGapXS), s.PaddingBottom(navReserve), s.Gap(gap))
				list.Children(func() {
					content(ctx, query, back, scroll, list)
				})
			})
		})
	})
}

func (p *phone) searchHeader(query *ui.Signal[string], remote bool, back func()) {
	ui.Row().Style(line, s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.Gap(apkGapSM), s.PaddingX(pad), s.PaddingY(apkGapSM)).Children(func() {
		if remote {
			backLabel := labelSearchLocal
			iconButton(p.tr(backLabel), toolSize, back).Style(glassCard, s.Width(toolSize), s.Radius(pill)).Children(func() {
				iconGlyph(searchBackIcon, titleSize, ink)
			})
		}
		ui.Row().Style(glassCard, flex, s.Align(s.Center), s.Gap(apkGapSM), s.PaddingX(gap), s.MinHeight(searchFieldHeight), s.Radius(pill), s.FocusWithin(s.BorderColor(blue), s.Background(panel)), iconMotion).Children(func() {
			iconGlyph(searchIcon, pad, settingInk)
			if remote {
				ui.Text(query.Get).Style(settingTitle, flex, s.SingleLine(true))
				iconButton(p.tr(labelSearchLocal), pill, back).Children(func() { iconGlyph(closeIcon, pad, settingInk) })
				return
			}
			view := ui.Current()
			submit := func() {
				view.Blur()
				p.search(query.Get())
			}
			field := ui.TextInput(query).Search().Keyboard(ui.KeyboardSearch).ReturnKey(ui.ReturnSearch).
				Capitalize(ui.CapitalizeNone).Autocorrect(false).Placeholder(p.tr(labelSearchHint)).OnSubmit(submit)
			ui.Watch(query.Get, func(string, string) { view.CloseToast(labelSearchRequired) })
			field.Label(p.tr(labelSearchHint)).FocusRing(false).Style(flex, s.MinHeight(pill), s.Padding(first), s.Background(s.Transparent), s.BorderWidth(first), settingTitle, s.HitSlopY(apkGapSM))
			if query.Peek() == emptyString {
				field.AutoFocus()
			}
			ui.Show(func() bool { return query.Get() != emptyString }, func() {
				iconButton(p.tr(labelSearchClear), toolSize, func() { query.Set(emptyString); field.Focus() }).KeepFocus().Style(s.HitSlopX(apkGapXS)).Children(func() { iconGlyph(closeIcon, pad, settingInk) })
			})
			iconButton(p.tr(labelOnline), toolSize, submit).Style(s.HitSlopX(apkGapXS)).Children(func() { iconGlyph(gitIcon, titleSize, settingInk) })
		})
		if !remote {
			ui.Row().Role(ui.RoleButton).Label(p.tr(labelSearchCancel)).OnClick(back).Style(pillPress, s.MinHeight(touch), s.MinWidth(touch), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(p.tr(labelSearchCancel)).Style(settingTitle, s.TextColor(blue))
			})
		}
	})
}

func (p *phone) matchingApps(input *ui.Signal[string]) func() []*marketEntry {
	rows := ui.NewMemoFunc(func() []*marketEntry {
		q := strings.TrimSpace(input.Get())
		if q == emptyString || !p.market.Get() {
			return nil
		}
		q = strings.ToLower(q)
		var named, other []*marketEntry
		for _, e := range p.catalog.Get().entries {
			if !e.matches(q, catalog.AnyOS) {
				continue
			}
			if strings.Contains(strings.ToLower(e.project.name), q) {
				named = append(named, e)
			} else {
				other = append(other, e)
			}
		}
		return append(named, other...)
	}, slices.Equal[[]*marketEntry])
	return rows.Get
}

func (p *phone) find() { p.localSearch(emptyString) }
func (p *phone) localSearch(term string) {
	p.pushSearch(term, false, func(_ context.Context, input *ui.Signal[string], back func(), scroll, list ui.Element) {
		view := ui.Current()
		online := func() { view.Blur(); p.search(input.Peek()) }
		rows := p.matchingApps(input)
		visible := localSearchLimit(scroll, list, input, func() int { return len(rows()) })
		ui.Show(func() bool { return strings.TrimSpace(input.Get()) == emptyString }, func() {
			p.searchInitial(input)
		}, func() {
			ui.Show(func() bool { return len(rows()) > first }, func() {
				ui.Row().Style(line).Children(func() {
					ui.Text(func() string { return fmt.Sprintf(p.tr(labelSearchHits), len(rows())) }).Style(settingHint, flex)
					ui.Text(p.tr(labelSearchPriority)).Style(settingHint)
				})
				prompt := func() string { return fmt.Sprintf(p.tr(labelSearchGithub), strings.TrimSpace(input.Get())) }
				ui.Row().Style(glassCard, line, panelPress, s.Padding(gap), s.MinHeight(touch), sectionEntrance(first)).Role(ui.RoleButton).Label(prompt).OnClick(online).Children(func() {
					categoryIcon := ui.Box().Style(s.Width(toolSize), s.Height(toolSize), s.Background(blue), s.Radius(gap), s.Align(s.Center), s.Justify(s.Center))
					categoryIcon.Children(func() { iconGlyph(gitIcon, iconSide, onBlue) })
					ui.Text(prompt).Style(settingTitle, flex, s.MaxLines(twoLines))
					iconGlyph(chevron, iconSide, secondary)
				})
				p.searchLocalRows(func() []*marketEntry { return rows()[:visible()] })
			}, func() {
				showLoading(p.loading.Get)
				ui.Show(func() bool { return !p.loading.Get() }, func() {
					if !p.market.Get() {
						glassEmpty(gitIcon, p.tr(labelSearchIntro), p.tr(labelSearchLink), p.tr(labelOnline), online)
						return
					}
					emptyContent(searchMissingIcon, p.tr(labelSearchMissing), p.tr(labelSearchMissingHint), func() {
						primary(p.tr(labelOnline)).OnClick(online)
						compact(p.tr(labelCategoryBrowse), false, func() {
							back()
							if p.tabs.Selected() != searchTab {
								p.selectTab(searchTab)
							}
						})
					})
				})
			})
		})
	})
}

func (p *phone) searchInitial(input *ui.Signal[string]) {
	view := ui.Current()
	p.recentChips(func(term string) { view.Blur(); input.Set(term) })
	p.searchGuide()
	ui.Show(p.market.Get, func() {
		ui.Dynamic(func() {
			list := p.catalog.Get()
			var popular []*marketEntry
			for _, entry := range list.entries {
				if entry.apkCount > first && entry.project.starCount() != nil {
					popular = append(popular, entry)
				}
			}
			if len(popular) == first {
				return
			}
			slices.SortStableFunc(popular, func(a, b *marketEntry) int { return cmp.Compare(*b.project.starCount(), *a.project.starCount()) })
			ui.Text(p.tr(labelSearchPopular)).Style(settingHint, s.FontWeight(s.Semibold))
			ui.Row().Style(line, s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
				for _, entry := range popular[:min(searchPopularCount, len(popular))] {
					name := entry.project.name
					compact(name, false, func() { view.Blur(); input.Set(name) }).Style(s.MinHeight(toolSize), s.HitSlopY(smallGap), s.MaxWidth(s.Fill))
				}
			})
		})
	})
}
func (p *phone) recentChips(choose func(string)) {
	ui.Show(func() bool { return len(p.recentSearch.Get()) > first }, func() {
		ui.Row().Style(line).Children(func() {
			ui.Text(p.tr(labelSearchRecent)).Style(settingHint, flex, s.FontWeight(s.Semibold))
			ui.Text(p.tr(labelSearchReset)).Role(ui.RoleButton).Style(pillPress, settingHint, s.MinWidth(touch), s.TextAlign(s.End), s.HitSlopY(pad)).OnClick(func() { p.recentSearch.Set(nil) })
		})
		ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapSM)).Children(func() {
			ui.For(p.recentSearch.Get, func(term string) string { return term }, func(term string) {
				ui.Row().Role(ui.RoleButton).Label(term).Style(glassChip(false), pillPress, s.Radius(pill), s.Gap(smallGap), s.PaddingX(gap), s.MinHeight(marketActionHeight), s.HitSlopY((touch-marketActionHeight)/twoLines), s.MaxWidth(s.Fill), s.Align(s.Center)).OnClick(func() {
					choose(term)
				}).Children(func() {
					iconGlyph(historyIcon, marketActionIcon, settingInk)
					ui.Text(term).Style(settingHint, s.SingleLine(true), s.Shrink(one))
				})
			})
		})
	})
}
func (p *phone) searchGuide() {
	ui.Row().Style(glassCard, s.Width(s.Fill), s.Padding(pad), s.Gap(gap)).Children(func() {
		ui.Box().Style(s.Width(toolSize), s.Height(toolSize), s.Radius(gap), s.Background(blueSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			iconGlyph(gitIcon, titleSize, blue)
		})
		ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
			ui.Text(p.tr(labelSearchIntro)).Style(settingTitle, s.FontWeight(s.Semibold))
			ui.Text(p.tr(labelSearchGuide)).Style(settingHint, s.LineHeight(marketCardLine))
		})
	})
}

func (p *phone) searchLocalRows(rows func() []*marketEntry) {
	ui.For(rows, func(e *marketEntry) *marketEntry { return e }, func(e *marketEntry) { p.searchResult(e.project, e) })
}

func (p *phone) searchResult(pr project, local *marketEntry) {
	ui.Column().Style(glassCard, cardPress, s.Width(s.Fill), s.Padding(marketCardInset), s.Gap(marketCardGap)).Role(ui.RoleButton).Label(pr.name).OnClick(func() { p.details(pr) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
			marketLogo(pr)
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(pr.name).Style(detailSectionTitle, s.SingleLine(true))
				ui.Text(pr.query.Owner+sep+pr.query.Repo).Style(apkMetadata, s.TextColor(settingInk), s.SingleLine(true))
				if pr.description != emptyString {
					ui.Text(pr.description).Style(settingHint, s.MaxLines(twoLines))
				}
			})
			p.bookmarkAction(pr, ui.NewSignal(pr.id))
		})
		if local != nil {
			if local.apkCount > first {
				p.marketFooter(local, true)
			}
			return
		}
		divider()
		ui.Row().Style(line, s.Gap(smallGap)).Children(func() {
			ui.Show(func() bool { return pr.starCount() != nil }, func() {
				iconGlyph(detailStarIcon, pad, transferAmber)
				ui.Text(func() string {
					if stars := pr.starCount(); stars != nil {
						return detailStars(*stars)
					}
					return emptyString
				}).Style(settingHint)
			})
			ui.Box().Style(flex)
			p.marketDownload(pr, labelGet, iconDownloads)
		})
	})
}

func (p *phone) search(text string) {
	p.interruptCheck()
	in := app.ClassifySearch(text)
	if in.Kind == app.SearchEmpty {
		p.actionToast(labelSearchRequired, p.tr(labelSearchRequired))
		return
	}
	p.recentSearch.Set(recentSearches(p.recentSearch.Get(), in))
	if strings.Contains(text, urlScheme) {
		p.share(text)
		return
	}
	if in.Kind == app.SearchExact {
		p.details(project{query: in.Query})
		return
	}
	if in.Kind != app.SearchKeyword {
		p.actionToast(labelSearchRequired, p.tr(labelInvalid))
		return
	}

	p.pushSearch(in.Original, true, func(ctx context.Context, input *ui.Signal[string], back func(), scroll, list ui.Element) {
		local := p.matchingApps(input)
		rows := ui.NewSignalFunc([]github.SearchResult{}, nil)
		busy, failed := ui.NewSignal(false), ui.NewSignal(false)
		more := ui.NewSignal(false)
		page := one
		seen := make(map[int64]bool)
		refreshing := ui.NewSignal(false)
		loading := func() bool { return busy.Get() || refreshing.Get() }
		load := func(refresh bool) {
			n := page
			p.clearActionError(labelSearchResults)
			if refresh {
				n = one
			} else {
				busy.Set(true)
				failed.Set(false)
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
							p.actionToast(labelSearchResults, p.failureMessage(err, labelSearchRefreshFail))
							return
						}
						clear(seen)
						failed.Set(false)
					} else {
						busy.Set(false)
					}
					if n > one && (err != nil || res.Partial) {
						p.actionToast(labelSearchResults, p.loadProblem(err, labelChanged, labelPageFail))
						return
					}
					if err != nil {
						failed.Set(true)
						p.actionToast(labelSearchResults, p.problem(err))
						return
					}
					var results []github.SearchResult
					if !refresh {
						results = rows.Get()
					}
					localSignals := make(map[int64]marketSignals, len(p.catalog.Peek().entries))
					for _, entry := range p.catalog.Peek().entries {
						localSignals[entry.project.id] = entry.project.marketSignals
					}
					for _, entry := range res.Items {
						if !res.FetchedAt.IsZero() {
							observation := app.MarketStats{ID: entry.ID, FullName: entry.Owner + sep + entry.Repo, Language: entry.Language, LanguageAt: res.FetchedAt}
							if entry.Stars != github.SearchStarsUnknown {
								observation.Stars, observation.StarsAt = new(int64(entry.Stars)), res.FetchedAt
							}
							localSignals[entry.ID].accept(observation)
						}
						if !seen[entry.ID] {
							seen[entry.ID] = true
							results = append(results, entry)
						}
					}
					rows.Set(results)
					more.Set(res.More && n < network.SearchPageLimit)
					page = n + one
					if !res.StaleAt.IsZero() {
						p.actionToast(labelSearchResults, fmt.Sprintf(p.tr(labelSearchCached), res.StaleAt.Local().Format(checkFormat)))
					} else if res.Partial {
						p.actionToast(labelSearchResults, p.tr(labelSearchIncomplete))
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
		waiting := func() bool { return busy.Get() && len(rows.Get()) == first }
		ui.Show(waiting, func() {
			started := time.Now()
			p.searchWaiting(started, back)
		})
		ui.Show(failed.Get, func() { retryAction(p.tr(labelRetryLoad), fetch) })
		ui.Show(func() bool { return len(local()) > first }, func() {
			ui.Row().Style(line).Children(func() {
				ui.Text(func() string {
					if waiting() {
						return fmt.Sprintf(p.tr(labelSearchPartial), len(local()))
					}
					return countText(p.tr(labelResults), len(local()))
				}).Style(settingHint, flex, s.FontWeight(s.Semibold))
				ui.Text(p.tr(labelSearchLocal)).Style(pillPress, settingHint, s.TextColor(blue), s.HitSlopY(pad)).Role(ui.RoleButton).OnClick(back)
			})
			// Keep the local preview bounded so online matches are reachable.
			// Back restores the full paged local list and its scroll position.
			p.searchLocalRows(func() []*marketEntry {
				items := local()
				return items[:min(len(items), searchPreviewCount)]
			})
		})
		ui.Show(func() bool { return !waiting() && !failed.Get() }, func() {
			ui.Show(func() bool { return len(rows.Get()) > first }, func() {
				ui.Text(p.tr(labelSearchResults)).Style(settingHint, s.FontWeight(s.Semibold))
				ui.For(rows.Get, func(e github.SearchResult) int64 { return e.ID }, func(e github.SearchResult) {
					var stars *int64
					if e.Stars != github.SearchStarsUnknown {
						count := int64(e.Stars)
						stars = &count
					}
					pr := project{stars: stars, query: github.Query{Owner: e.Owner, Repo: e.Repo}, id: e.ID, name: projectLabel(e.Owner+sep+e.Repo, e.Repo), description: e.Description}
					for _, item := range p.catalog.Get().entries {
						if item.project.id == pr.id && strings.EqualFold(item.project.stats.Peek().FullName, e.Owner+sep+e.Repo) {
							pr.marketSignals = item.project.marketSignals
							pr.category = item.project.category
							break
						}
					}
					p.searchResult(pr, nil)
				})
				pageLoading(busy, more, func() bool { return len(rows.Get()) > first })
			}, func() {
				glassEmpty(searchMissingIcon, p.tr(labelSearchRemoteEmpty), emptyString, p.tr(labelSearchEdit), back)
			})
		})
		fetch()
	})
}

func (p *phone) searchWaiting(started time.Time, back func()) {
	elapsed := ui.NewSignal(first)
	view := ui.Current()
	var cancel func()
	var tick func()
	tick = func() {
		elapsed.Set(int(time.Since(started) / time.Second))
		cancel = view.After(time.Second-time.Since(started)%time.Second, tick)
	}
	tick()
	ui.OnCleanup(func() { cancel() })
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap), s.PaddingY(pill), sectionEntrance(first)).Children(func() {
		ui.Box().Style(s.Width(searchOrbitSize), s.Height(searchOrbitSize), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Spinner().Style(s.Position(s.Absolute), s.Width(searchOrbitSize), s.Height(searchOrbitSize)).Draw(drawSearchOrbit)
			iconGlyph(gitIcon, toolSize, blue)
		})
		ui.Text(p.tr(labelSearchOnline)).Style(detailSectionTitle)
		ui.Text(func() string {
			if elapsed.Get() < searchElapsedSeconds {
				return p.tr(labelSearchProgress)
			}
			return fmt.Sprintf(p.tr(labelSearchWait), elapsed.Get())
		}).Style(settingHint, s.TextAlign(s.Center))
		compact(p.tr(labelStopSearch), false, back).Style(s.MinHeight(toolSize), s.Enter(s.Opacity(first), s.Translate(first, smallGap)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: searchCancelFade, Ease: ui.EaseOut}}))
	})
}

func drawSearchOrbit(p *ui.Painter, r ui.Rect) {
	center := r.Center()
	color := p.Theme().Resolve(blue)
	angle := func(period time.Duration) float64 {
		if p.ReduceMotion() {
			return first
		}
		return float64(p.Now().UnixNano()%int64(period)) / float64(period) * searchTurn
	}
	if !p.ReduceMotion() {
		p.RepaintAfter(searchFrame)
	}
	draw := func(radius float32, phase float64) {
		var ring ui.Path
		ring.Circle(center.X, center.Y, radius)
		p.StrokePath(&ring, hairline, color.Alpha(searchRingAlpha))
		sin, cos := math.Sincos(phase)
		p.Fill(ui.Rect{X: center.X + radius*float32(cos) - searchDotRadius, Y: center.Y + radius*float32(sin) - searchDotRadius, W: searchDotRadius * twoLines, H: searchDotRadius * twoLines}, color, searchDotRadius)
	}
	draw(searchOuterRadius, angle(searchOuterPeriod))
	draw(searchInnerRadius, math.Pi-angle(searchInnerPeriod))
}
