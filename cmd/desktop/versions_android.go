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
	historyContentHeight = 344
	historyRowHeight     = 63
	historyActionHeight  = 24
	historyTitleLine     = 22.0 / appNameSize
	historyBadgeLight    = "#F0F2F6"
	historyBadgeDark     = "#1E222B"
)

var historyBadgeFill = s.LightDark(s.Hex(historyBadgeLight), s.Hex(historyBadgeDark))

func historyDetents() []float32 {
	c := ui.Current()
	height := historyContentHeight*c.Preferences().TextScale + c.SafeArea().Get().Bottom
	return []float32{min(pickerMaxHeight, height/c.Size().Get().Height)}
}

func (p *phone) versions(parent context.Context, pr project, name string, show *ui.Signal[bool]) {
	ctx, stop := context.WithCancel(parent)
	ui.OnCleanup(stop)
	p.interruptCheck()
	ui.Column().Style(s.Width(s.Fill), s.PaddingX(pad), s.PaddingTop(gap), s.PaddingBottom(apkGapSM), s.Gap(gap)).Children(func() {
		ui.Box().Style(s.AlignSelf(s.Center), s.Width(apkIndicator), s.Height(apkGapXS), s.Radius(pill), s.Background(rule))
		ui.Row().Style(line).Children(func() {
			ui.Column().Style(flex).Children(func() {
				ui.Text(p.tr(labelVersions)).Style(appName, s.LineHeight(historyTitleLine), s.FontWeight(s.Semibold))
				ui.Text(fmt.Sprintf(p.tr(labelHistorySource), name)).Style(muted, s.LineHeight(apkSubtitleLine))
			})
			p.tool(closeIcon, labelClose, func() { show.Set(false) })
		})
	})
	divider()
	scroll := ui.ScrollView().Style(s.Width(s.Fill), s.Height(first), s.Grow(one))
	sizeHint := scroll.Size()
	scroll.Children(func() {
		list := ui.Column().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return sizeHint.Get().Height }), s.PaddingX(pad), s.PaddingY(apkGapSM))
		view := ui.Current()
		failed, busy, more := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(true)
		staleHead := ui.NewSignal(false)
		rows := ui.NewSignalFunc([]github.Release{}, nil)
		// The list head is display-only. Selecting an older release never changes tracking.
		head := ui.NewMemo(func() int64 { return github.FirstPublished(rows.Get()).ID })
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
			if busy.Get() || !show.Get() || ctx.Err() != nil {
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
					toastError(view, p.retryNotice(labelRefreshWait, until))
					return
				}
				n, count = one, github.ReleasesPageSize
			} else {
				if refreshing.Get() || !more.Get() {
					return
				}
				busy.Set(true)
				failed.Set(false)
			}
			go func() {
				req, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				menu, err := p.app.MobileHistory(req, pr.query, pr.id, pr.choice, n, count, refresh)
				mygo.RunOnMain(func() {
					if ctx.Err() != nil || !show.Get() {
						return
					}
					if refresh {
						defer refreshing.Set(false)
					} else {
						defer busy.Set(false)
					}

					if err != nil {
						failed.Set(len(rows.Get()) == first)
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
						toastError(view, message)
						return
					}
					items := rows.Get()
					if refresh {
						clear(seen)
						items = nil
						failed.Set(false)
						staleHead.Set(false)
					}
					if menu.Stale {
						if n == one {
							staleHead.Set(true)
						}
						toastError(view, fmt.Sprintf(p.tr(labelHistoryCached), menu.FetchedAt.Local().Format(checkFormat)))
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
		list.Children(func() {
			ui.For(rows.Get, func(r github.Release) int64 { return r.ID }, func(r github.Release) {
				latest := !staleHead.Get() && r.ID != first && r.ID == head.Get()
				ui.Row().Style(line, s.MinHeight(historyRowHeight), s.PaddingY(gap)).Children(func() {
					ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
						ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapXS)).Children(func() {
							ui.Text(r.Tag).Style(scaledFont(bodySize), s.LineHeight(apkLabelLine), s.TextColor(ink), s.FontWeight(s.Semibold))
							if latest {
								historyBadge(p.tr(labelHistoryLatest), blueSoft, apkBadgeInk)
							}
							if r.Prerelease {
								historyBadge(p.tr(labelPre), historyBadgeFill, secondary)
							}
							ui.Show(func() bool { return r.ID != first && r.ID == recent.Get() }, func() {
								historyBadge(p.tr(labelRecent), historyBadgeFill, secondary)
							})
						})
						ui.Text(versionMetadata(p.lang.Get(), r)).Style(muted, s.Font(apkMono), s.LineHeight(apkMonoLine))
					})
					compact(p.tr(labelSelectApk), latest, func() {
						show.Set(false)
						selected := versionProject(pr, r.ID, r.Tag)
						selected.id = r.RepositoryID
						p.details(selected)
					}).Style(s.PaddingX(gap), s.MinHeight(historyActionHeight), s.HitSlopY(gap))
				})
				divider()
			})
			pageLoading(busy, more, func() bool { return len(rows.Get()) > first })
			ui.Show(func() bool { return !busy.Get() && !more.Get() && len(rows.Get()) == first }, func() { ui.Text(p.tr(labelNoRelease)).Style(muted) })
			ui.Show(func() bool { return failed.Get() && !refreshing.Get() && !busy.Get() && len(rows.Get()) == first }, func() {
				button(p.tr(labelRetryLoad)).OnClick(read)
			})
		})
		read()
	})
	divider()
}

func historyBadge(title string, bg, fg s.Color) {
	ui.Text(title).Style(muted, s.TextColor(fg), s.FontWeight(s.Medium), s.LineHeight(apkMonoLine), s.Background(bg), s.PaddingX(apkGapXS), s.Radius(apkGapXS))
}
