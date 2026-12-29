package main

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

func (p *phone) releaseRetryAt() time.Time {
	var id int64
	if account := p.app.Account.Snapshot(); account.Active {
		id = account.ID
	}
	return p.app.Network.CoreAPIRetryAt(id)
}

func versionProject(pr project, id int64, tag string) project {
	pr.query.Tag = tag
	pr.releaseID, pr.update = id, nil
	if pr.choice != nil {
		c := *pr.choice
		c.History, c.HistoryTag = id, tag
		pr.choice = &c
	}
	return pr
}

// docs/design/android/app-detail/version-history-light.html
const (
	labelHistoryNoMatch     = "android_history_no_match"
	labelVersionTitle       = "android_version_title"
	labelVersionCount       = "android_version_count"
	labelVersionAll         = "android_version_all"
	labelVersionStable      = "android_version_stable"
	labelVersionPre         = "android_version_pre"
	labelVersionStableBadge = "android_version_stable_badge"
	labelVersionLatest      = "android_version_latest"
	labelVersionMore        = "android_version_more"
	historyTitleLine        = 22.0 / appNameSize
	historyBadgeLight       = "#F0F2F6"
	historyBadgeDark        = "#1E222B"
)

var historyBadgeFill = s.LightDark(s.Hex(historyBadgeLight), s.Hex(historyBadgeDark))

func (p *phone) versions(pr project, name string) {
	p.pushWindow(emptyString, func(ctx context.Context, w *mygo.Window) {
		p.interruptCheck()
		rows := ui.NewSignalFunc([]github.Release{}, nil)
		filter := ui.NewSignal(historyAll)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.PaddingX(pad), s.PaddingY(gap), s.Gap(gap)).Children(func() {
				ui.Row().Style(line).Children(func() {
					iconButton(p.tr(labelBack), searchFieldHeight, func() { w.Pop() }).Style(glassCard, s.Width(searchFieldHeight), s.Radius(pill)).Children(func() { iconGlyph(searchBackIcon, settingIconSize, ink) })
					ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
						ui.Text(p.tr(labelVersionTitle)).Style(heading, s.TextColor(ink))
						ui.Text(func() string {
							if len(rows.Get()) == first {
								return name
							}
							return fmt.Sprintf(p.tr(labelVersionCount), name, len(rows.Get()))
						}).Style(muted, s.SingleLine(true)).TruncateMiddle()
					})
				})
				rail(apkGapSM, func() {
					for i, key := range []string{labelVersionAll, labelVersionStable, labelVersionPre} {
						kind := historyFilter(i)
						current := func() bool { return filter.Get() == kind }
						ui.Row().Role(ui.RoleButton).Label(p.tr(key)).AccessSelected(current).OnClick(func() { filter.Set(kind) }).Style(s.Dynamic(func() s.Attr { return glassChip(current()) })).Children(func() {
							ui.Text(p.tr(key)).Style(scaledFont(bodySize), s.FontWeight(s.Medium), s.TextColor(func() s.Color {
								if current() {
									return blue
								}
								return secondary
							}))
						})
					}
				})
			})
			scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(first), s.Grow(one))
			sizeHint := scroll.Size()
			scroll.Children(func() {
				list := ui.Column().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return sizeHint.Get().Height }), s.PaddingX(pad), s.PaddingTop(apkGapSM), s.PaddingBottom(navReserve), s.Gap(gap), s.MaxWidth(pageMax), s.AlignSelf(s.Center))
				failure, busy, more := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(true)
				staleHead := ui.NewSignal(false)

				// The list head is display-only. Selecting an older release never changes tracking.
				head := ui.NewMemo(func() int64 {
					if !staleHead.Get() {
						for _, r := range rows.Get() {
							if !r.Prerelease && !r.PublishedAt.IsZero() && !r.Draft {
								return r.ID
							}
						}
					}
					return first
				})
				recent := ui.NewMemo(func() int64 {
					id := pr.id
					if id == first && len(rows.Get()) > first {
						id = rows.Get()[first].RepositoryID
					}
					return recentRelease(p.shelf.Get().rows, id)
				})
				page, size := one, github.ReleasesPageSize
				seen := make(map[int64]bool)
				refreshing := ui.NewSignal(false)
				load := func(refresh bool) {
					if busy.Get() || ctx.Err() != nil {
						if refresh {
							refreshing.Set(false)
						}
						return
					}
					n, count := page, size
					if refresh {
						// Normal opens and pagination still consult the local cache while limited.
						if until := p.releaseRetryAt(); until.After(time.Now()) && len(rows.Get()) > first {
							refreshing.Set(false)
							p.actionError(p.retryNotice(labelRefreshWait, until))
							return
						}
						n, count = one, github.ReleasesPageSize
					} else {
						if refreshing.Get() || !more.Get() {
							return
						}
						busy.Set(true)
						failure.Set(false)
					}
					go func() {
						req, cancel := context.WithTimeout(ctx, timeout)
						defer cancel()
						menu, err := p.app.MobileHistory(req, pr.query, pr.id, pr.choice, n, count, refresh)
						mygo.RunOnMain(func() {
							if ctx.Err() != nil {
								return
							}
							if refresh {
								refreshing.Set(false)
							} else {
								busy.Set(false)
							}

							if err != nil {
								message := p.problem(err)
								if refresh {
									message = p.loadProblem(err, labelChanged, labelRefreshFail)
								} else if len(rows.Get()) > first {
									message = p.loadProblem(err, labelChanged, labelPageFail)
								}
								if until := network.RetryAt(err); until.After(time.Now()) {
									key := labelHistoryWait
									if len(rows.Get()) == first {
										key = labelHistoryRetry
									} else if refresh {
										key = labelRefreshWait
									}
									message = p.retryNotice(key, until)
								} else if github.ReleaseAccessDenied(err) {
									message = p.tr(labelHistoryDenied)
								}
								if len(rows.Get()) == first {
									failure.Set(true)
								}
								p.actionError(message)
								return
							}
							items := rows.Get()
							if refresh {
								clear(seen)
								items = nil
								failure.Set(false)
								staleHead.Set(false)
							}
							if menu.Stale {
								if n == one {
									staleHead.Set(true)
								}
								p.actionError(fmt.Sprintf(p.tr(labelHistoryCached), menu.FetchedAt.Local().Format(checkFormat)))
							}
							for _, release := range menu.Items {
								if !seen[release.ID] {
									seen[release.ID] = true
									items = append(items, release)
								}
							}
							rows.Set(items)
							page, size = menu.Number+one, menu.Size
							more.Set(menu.More)
						})
					}()
				}
				read := func() { load(false) }
				scroll.PullToRefresh(refreshing, func() { load(true) })
				watchPageEnd(scroll, list, read)
				ui.Watch(filter.Get, func(historyFilter, historyFilter) { scroll.ScrollTo(first, first) })
				visible := func() []github.Release {
					return filter.Get().selectRows(rows.Get())
				}
				list.Children(func() {
					ui.For(visible, func(r github.Release) int64 { return r.ID }, func(r github.Release) {
						choose := func() {
							selected := versionProject(pr, r.ID, r.Tag)
							selected.id = r.RepositoryID
							p.details(selected)
						}
						ui.Column().Style(glassCard, s.Width(s.Fill), s.Padding(pad), s.Gap(gap)).Children(func() {
							ui.Row().Style(line, s.Wrap(true)).Children(func() {
								ui.Column().Style(flex, s.Gap(apkGapSM)).Children(func() {
									ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapXS)).Children(func() {
										ui.Text(r.Tag).Style(appName, s.Shrink(one)).TruncateMiddle()
										if r.Prerelease {
											historyBadge(p.tr(labelPre), historyBadgeFill, secondary)
										} else {
											ui.Show(func() bool { return r.ID != first && r.ID == head.Get() }, func() {
												historyBadge(p.tr(labelVersionLatest), blueSoft, blue)
											}, func() { historyBadge(p.tr(labelVersionStableBadge), historyBadgeFill, secondary) })
										}
										ui.Show(func() bool { return r.ID != first && r.ID == recent.Get() }, func() { historyBadge(p.tr(labelRecent), historyBadgeFill, secondary) })
									})
									ui.Text(versionMetadata(p.lang.Get(), r)).Style(muted, s.LineHeight(apkSubtitleLine))
								})
								ui.Row().Role(ui.RoleButton).Label(p.tr(labelSelectApk)).OnClick(choose).Style(pillPress, s.MinHeight(toolSize), s.PaddingX(gap), s.HitSlopY(smallGap), s.Radius(pill), s.Gap(apkGapXS), s.Align(s.Center), s.Background(blueSoft)).Children(func() {
									iconGlyph(iconDownloads, pad, blue)
									ui.Text(p.tr(labelSelectApk)).Style(scaledFont(captionSize), s.TextColor(blue), s.FontWeight(s.Semibold))
								})
							})
							if notes := detailNotes(r.ListedNotes); len(notes) > first {
								ui.Column().Style(s.Width(s.Fill), s.Background(panel), s.Padding(gap), s.Radius(apkGapSM)).Children(func() { ui.Text(notes[first]).Style(detailBody, s.MaxLines(twoLines)) })
							}
						})
					})
					pageLoading(busy, more, func() bool { return len(rows.Get()) > first })
					ui.Show(func() bool {
						return !busy.Get() && !refreshing.Get() && !failure.Get() && len(visible()) == first
					}, func() {
						ui.Show(more.Get, func() {
							glassEmpty(historyIcon, p.tr(labelHistoryNoMatch), emptyString, p.tr(labelVersionMore), read)
						}, func() {
							if len(rows.Get()) == first {
								glassEmpty(historyIcon, p.tr(labelNoRelease), emptyString, emptyString, nil)
								return
							}
							glassEmpty(historyIcon, p.tr(labelHistoryNoMatch), emptyString, p.tr(labelVersionAll), func() { filter.Set(historyAll) })
						})
					})
					ui.Show(func() bool {
						return failure.Get() && !refreshing.Get() && !busy.Get() && len(rows.Get()) == first
					}, func() {
						retryAction(p.tr(labelRetryLoad), read)
					})
				})
				read()
			})
		})
	})
}

func historyBadge(title string, bg, fg s.Color) {
	ui.Text(title).Style(muted, s.TextColor(fg), s.FontWeight(s.Medium), s.LineHeight(apkMonoLine), s.Background(bg), s.PaddingX(apkGapXS), s.Radius(apkGapXS))
}
