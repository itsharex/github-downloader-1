package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/readme"
)

func (p *phone) details(pr project) {
	p.openDetails(pr, pr.releaseID != first || pr.update != nil)
}

func (p *phone) openDetails(pr project, quick bool) {
	if quick && pr.query.AssetURL == emptyString {
		if start := p.quickPick[p.top[p.tabs.Selected()]]; start != nil {
			start(pr, nil)
			return
		}
	}
	p.showDetails(pr, nil)
}

func (p *phone) showDetails(pr project, preview *app.MobilePreview) {
	repositoryID := ui.NewSignal(pr.id)
	url := repoRoot + pr.query.Owner + sep + pr.query.Repo
	body := func(ctx context.Context, w *mygo.Window) {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.Height(s.Fill), s.PaddingX(pad), s.PaddingTop(pad), s.Gap(pad)).Children(func() { p.detailContent(ctx, w, pr, repositoryID, preview) })
	}
	if pr.query.AssetURL != emptyString {
		if !p.inspectPane(space, body) {
			p.pushWindow(space, body)
		}
		return
	}
	p.projectFrame(func(context.Context) {
		p.lightThemeAction()
		p.shareAction(url)
		iconButton(p.tr(labelVisit), searchFieldHeight, func() { p.openExternal(url) }).Style(glassCard, s.Width(searchFieldHeight), s.Radius(pill)).Children(func() { iconGlyph(gitIcon, settingIconSize, ink) })
	}, body)
}

// Both detail screens use the same toolbar on phones and the existing side pane on tablets.
func (p *phone) projectPage(actions func(context.Context), body func(context.Context, *mygo.Window)) {
	p.projectFrame(actions, func(ctx context.Context, w *mygo.Window) { page(func() { body(ctx, w) }) })
}

func (p *phone) projectFrame(actions func(context.Context), body func(context.Context, *mygo.Window)) {
	if p.inspectPane(space, func(ctx context.Context, w *mygo.Window) {
		ui.Row().Style(line, s.PaddingX(pad), s.Justify(s.End)).Children(func() { actions(ctx) })
		ui.Column().Style(fillRemaining).Children(func() { body(ctx, w) })
	}) {
		return
	}
	p.pushWindow(emptyString, func(ctx context.Context, w *mygo.Window) {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(line, s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.Gap(apkGapSM), s.PaddingX(pad), s.PaddingY(apkGapSM)).Children(func() {
				iconButton(p.tr(labelBack), searchFieldHeight, func() { w.Pop() }).Style(glassCard, s.Width(searchFieldHeight), s.Radius(pill)).Children(func() { iconGlyph(searchBackIcon, settingIconSize, ink) })
				ui.Box().Style(flex)
				actions(ctx)
			})
			ui.Column().Style(fillRemaining).Children(func() { body(ctx, w) })
		})
	})
}

func (p *phone) resolveDetail(ctx context.Context, pr project, refresh bool) (app.MobilePreview, error) {
	req, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if pr.stats != nil {
		req = app.WithMarketStats(req, func(id string, stats app.MarketStats) {
			if (pr.choice == nil || id == pr.choice.PackageID) && stats.ID == pr.id {
				mygo.RunOnMain(func() {
					// A successful parent is already durable, even if the
					// caller closed the detail during the release request.
					if p.market.Peek() {
						pr.accept(stats)
					}
				})
			}
		})
	}
	q := pr.query
	var v app.MobilePreview
	var err error
	started := time.Now().UTC()
	if pr.update != nil {
		v, err = p.app.MobileUpdatePreview(req, *pr.update, pr.choice, refresh)
	} else if pr.choice != nil {
		v, err = p.app.MobileMarketPreview(req, *pr.choice, refresh)
	} else {
		v, err = p.app.MobileRepository(req, q, pr.id, refresh)
		if !refresh && err == nil && pr.releaseID != first && v.Release.Cached && v.Release.ID != pr.releaseID {
			v, err = p.app.MobileRepository(req, q, pr.id, true)
		}
	}
	if pr.releaseID != first && v.Release.ID != pr.releaseID {
		if err == nil {
			err = downloader.ErrAssetChanged
		}
		v = app.MobilePreview{}
	}
	// A failed refresh or an offline detail must not expire a valid list.
	// Use the start time so a newer concurrent history read stays fresh.
	if refresh && err == nil && v.Complete && !v.Stale && !v.Release.Cached {
		err = p.app.GitHub.RequestHistoryRefresh(req, q.Owner, q.Repo, started)
	}
	if pr.id != first && errors.Is(err, github.ErrSubscriptionIdentity) {
		p.app.InvalidateProjectSearch(pr.id)
	}

	return v, err
}

func (p *phone) detailContent(ctx context.Context, w *mygo.Window, pr project, repositoryID *ui.Signal[int64], preview *app.MobilePreview) {
	q := pr.query
	name := pr.name
	if name == emptyString {
		name = projectLabel(q.Owner+sep+q.Repo, q.Repo)
	}
	url := repoRoot + q.Owner + sep + q.Repo
	meta := ui.NewSignalFunc(github.Repository{Stars: pr.starCount()}, nil)

	list := ui.NewSignal[*app.MobilePreview](nil)
	retry := ui.NewSignal(false)
	busy := ui.NewSignal(false)
	versions := func() { selected := pr; selected.id = repositoryID.Get(); p.versions(selected, name) }
	visit := func() { p.openExternal(url + detailReleases) }
	receive := func(v app.MobilePreview) {
		if v.Stale {
			p.actionToast(url, fmt.Sprintf(p.tr(labelDetailCached), v.Release.FetchedAt.Local().Format(checkFormat)))
		}
		if pr.id == first && v.Release.RepositoryID != first {
			repositoryID.Set(v.Release.RepositoryID)
		}
		if v.Repository.ID != first {
			if v.Repository.Stars == nil && pr.stats == nil {
				v.Repository.Stars = pr.starCount()
			}
			meta.Set(v.Repository)
		}

		list.Set(&v)
	}
	load := func(refresh bool) {
		if busy.Get() {
			return
		}
		p.interruptCheck()
		busy.Set(true)
		p.clearActionError(url)
		retry.Set(false)
		go func() {
			v, err := p.resolveDetail(ctx, pr, refresh)
			direct := q.AssetURL != emptyString && app.DirectAvailable(ctx, err)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil && !direct {
					p.actionToast(url, p.problem(err))
					if list.Peek() != nil {
						return
					}
					if pr.choice == nil || v.Release.ID == first {
						retry.Set(true)
						return
					}

				}
				receive(v)
			})
		}()
	}
	tab := ui.NewSignal(detailIntro)
	// Keep the identity and tabs outside the reading viewport. On compact
	// screens only the oversized card itself can scroll, never the tab strip.
	size := ui.Current().Size()
	ui.ScrollView().Style(glassCard, s.MaxHeight(func() float32 { return size.Get().Height * detailHeaderLimit }), s.Shrink(first), s.Radius(pill), s.Gap(pad), s.Padding(pad)).Children(func() {
		detailHeader(pr, name, meta)
		if pr.customSource != emptyString {
			ui.Text(pr.customSource).Style(muted)
		}
		ui.DynamicOn(list.Get, func(v *app.MobilePreview) {
			if v == nil {
				return
			}
			divider()
			r := v.Release
			if r.ID == first {
				if direct, ok := mt.DirectAsset(q); ok {
					ui.Text(p.tr(labelDirect)).Style(muted)
					ui.Text(direct.Name).Style(scaledFont(bodySize), s.SingleLine(true), s.FontWeight(s.Bold))
					if direct.Resource.Size >= first {
						ui.Text(fmt.Sprintf(p.tr(labelSize), direct.Resource.Size/bytesPerKB)).Style(muted)
					}
					p.pick(ctx, w, *v, github.Asset{Name: direct.Name, URL: q.AssetURL, Size: direct.Resource.Size}, direct, nil)
				} else if len(v.Versions) > first {
					ui.Text(p.tr(labelChoose)).Style(heading)
					for _, version := range v.Versions {
						text := version.Tag
						if version.Prerelease {
							text += space + p.tr(labelPre)
						}
						button(text).OnClick(func() { next := pr; next.query.Tag = version.Tag; p.details(next) })
					}
				} else if v.More || pr.choice != nil {
					ui.Text(p.tr(labelPartial))
				} else {
					ui.Text(p.tr(labelNoRelease))
				}
				return
			}

			files, recommended := p.apkFiles(pr, *v)
			direct := q.AssetURL != emptyString
			saved, ready := p.savedAPK(r)
			show := ui.NewSignal(false)
			p.apkSheet(ctx, w, *v, files, recommended, name, show)
			manual := func() { show.Set(true) }
			choose := func() { p.chooseAPK(ctx, w, *v, files, recommended, show) }
			if !ready && !direct && !p.hasDeviceAPK(r, files, v.Complete) {
				p.noAPK(r, v.Complete, versions, visit, func() { p.bookmarkAction(pr, repositoryID) })
				if len(files) > first {
					p.detailPickerLink(manual)
				}
				return
			}
			ui.Row().Style(line, s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
				p.detailVersion(r, ready, direct, versions)
				if !direct {
					p.bookmarkAction(pr, repositoryID)
				}
				if !ready && len(files) > first {
					if direct {
						choose = manual
					}
					detailDownloadButton(p.tr(labelGet), choose)
				}
			})
			switch {
			case ready:
				p.installButton(ctx, saved, installDetail)
				ui.Text(saved.Media.Name).Style(apkMetadata).TruncateMiddle()
				if len(files) > first {
					p.detailPickerLink(manual)
				}
			case len(files) == first:
				ui.Text(p.tr(labelNoAsset)).Style(muted)
			case r.Provider == app.MarketSnapshotProvider:
				ui.Text(p.tr(labelOffline)).Style(muted)
			case !v.Complete:
				ui.Text(p.tr(labelPartial)).Style(muted)
			case singleAPK(files, recommended):
				p.assetTrust(files[first])
			}
		})
	})
	refresh := func() { load(true) }
	ui.Show(func() bool { return list.Get() == nil }, func() {
		showLoading(busy.Get)
		ui.Show(retry.Get, func() { retryAction(p.tr(labelRetryLoad), refresh) })
	})
	// An official refresh can replace the release without changing the
	// repository. Preserve the open README, language and translation.
	ui.DynamicOn(func() readme.Target {
		if v := list.Get(); v != nil && v.Release.ID != first {
			r := v.Release
			return readme.Target{ID: r.RepositoryID, Repo: r.Owner + sep + r.Repo}
		}
		return readme.Target{}
	}, func(target readme.Target) {
		if target.Repo == emptyString {
			return
		}
		reader := p.newDetailReader(ctx, target)
		p.detailSections(ctx, w, tab, reader, list, busy, refresh)
	})
	ui.Show(func() bool { return list.Get() != nil && list.Get().Release.ID == first }, func() {
		ui.ScrollView().Style(fillRemaining, s.PaddingBottom(navReserve)).Children(func() {
			if q.AssetURL == emptyString {
				p.detailRow(historyIcon, labelVersions, chevron, nil, versions)
			}
			p.releaseRefresh(busy, refresh)
		})
	})
	if preview != nil {
		receive(*preview)
	} else {
		load(false)
	}
}

func (p *phone) assetTrust(a github.Asset) {
	if a.SHA256() == emptyString {
		ui.Text(p.tr(labelTrust)).Style(muted)
	} else {
		ui.Text(p.tr(labelDigest)+space+a.SHA256()).Style(muted, s.SingleLine(true)).TruncateMiddle()
	}
}

func (p *phone) pick(ctx context.Context, w *mygo.Window, v app.MobilePreview, a github.Asset, direct downloader.Selection, show *ui.Signal[bool]) {
	p.assetTrust(a)
	busy := ui.NewSignal(false)
	resource := app.ReleaseResource(v.Release.RepositoryID, v.Release, a)
	if direct.Resource.URL != emptyString {
		resource = direct.Resource
	}
	match := func() *ui.Signal[transferRow] { return p.matchDownload(resource) }
	ui.Show(func() bool { r := match(); return r != nil && r.Get().done() }, func() { p.installButton(ctx, match().Get().task, installFull) })
	title := func() string {
		if row := match(); row != nil {
			r := row.Get()
			switch {
			case r.done():
				return p.tr(labelFile)
			case downloadsFailed.matches(r.stage()):
				return p.tr(labelRetryLoad)
			case r.active() || r.saving() || r.task.Media.Review || r.task.Media.Intent || r.task.State == downloader.StateUnknown:
				return p.tr(labelOpen)
			default:
				return r.label(p.lang.Get())
			}
		}

		if a.Size > first {
			return p.tr(labelDetailStart) + countPrefix + p.attachmentSize(a.Size) + countEnd
		}
		return p.tr(labelDetailStart)
	}
	detailPrimary(iconDownloads, title).Style(s.Radius(pill)).Disabled(busy.Get).OnClick(func() {
		p.startDownload(ctx, w, v, a, direct, busy, show)
	})
}

func (p *phone) matchDownload(resource downloader.Resource) *ui.Signal[transferRow] {
	var found *ui.Signal[transferRow]
	for _, row := range p.tasks.Get() {
		t := row.Get().task
		if t.State == downloader.StateCanceled || !resource.SameAsset(t.Resource) {
			continue
		}
		if t.State != downloader.StateCompleted && t.State != downloader.StateUnknown {
			return row
		}
		if found == nil || found.Get().task.State == downloader.StateUnknown {
			found = row
		}
	}
	if found == nil {
		for _, t := range p.history.Get()[resource.URL] {
			if resource.SameAsset(t.Resource) {
				return ui.NewSignal(transferRow{task: t, action: mt.Finish})
			}
		}
	}
	return found
}

func (p *phone) startDownload(ctx context.Context, w *mygo.Window, v app.MobilePreview, a github.Asset, direct downloader.Selection, busy, show *ui.Signal[bool]) {
	resource := app.ReleaseResource(v.Release.RepositoryID, v.Release, a)
	if direct.Resource.URL != emptyString {
		resource = direct.Resource
	}

	closePicker := func() {
		if show != nil {
			show.Set(false)
		}
	}
	if ctx.Err() != nil || busy.Get() {
		return
	}
	if row := p.matchDownload(resource); row != nil {
		r := row.Get()
		if r.done() || r.active() || r.saving() || r.task.Media.Review || r.task.Media.Intent || r.task.State == downloader.StateUnknown {
			closePicker()
			p.taskPage(row, false)
			return
		}
	}
	if !p.beginTransfer(resource) {
		return
	}
	busy.Set(true)
	go func() {
		req, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		verified, verifyErr := p.app.ConfirmMobileSource(req, v)
		if verifyErr != nil {
			mygo.RunOnMain(func() {
				delete(p.transfers, resource)
				if ctx.Err() == nil {
					busy.Set(false)
					p.actionToast(resource.URL, p.loadProblem(verifyErr, labelTransferChanged, labelStartFailed))
				}
			})
			return
		}
		p.post(func() {
			bg := context.Background()
			start := func(s downloader.Selection) error {
				if direct.Resource.URL == emptyString {
					s.Mobile = p.app.MobileSingle(v, a, p.target())
				}
				return p.controller.Start(bg, s, p.savedMobile.WiFi)
			}
			var err error
			if direct.Resource.URL != emptyString {
				err = start(direct)
			} else {
				err = p.app.AdmitMobile(bg, verified, a.ID, start)
			}
			mygo.RunOnMain(func() {
				delete(p.transfers, resource)
				busy.Set(false)
				if err != nil {
					p.actionToast(resource.URL, p.loadProblem(err, labelTransferChanged, labelStartFailed))
					return
				}
				if ctx.Err() == nil && p.top[p.tabs.Selected()] == w {
					closePicker()
					if row := p.matchDownload(resource); row != nil {
						p.taskPage(row, false)
					}
				}
			})
		})
	}()
}

const (
	repoRoot            = "https://github.com/"
	shareSymbol         = "share"
	historyIcon         = "history"
	attachmentIcon      = "file-text"
	closeIcon           = "close"
	detailLogo          = 64
	pickerHeight        = 0.56
	pickerMaxHeight     = 0.94
	pickerContentHeight = 380
	pickerRow           = 60
)

func pickerHeightRatio() float32 {
	c := ui.Current()
	height := c.Size().Get().Height
	needed := pickerContentHeight * c.Preferences().TextScale
	return needed / height
}

func pickerDetents() []float32 {
	return []float32{min(pickerMaxHeight, max(pickerHeight, pickerHeightRatio()))}
}

func (p *phone) sheetHeader(title string, show *ui.Signal[bool]) {
	ui.Row().Style(line).Children(func() {
		ui.Text(title).Style(heading, flex)
		p.tool(closeIcon, labelClose, func() { show.Set(false) })
	})
}
func (p *phone) savedAPK(r github.Release) (downloader.Task, bool) {
	for _, a := range r.Assets {
		if !assetmatch.StandaloneAPK(a, r.Repo, r.Tag) {
			continue
		}
		for _, t := range p.history.Get()[a.URL] {
			if t.Resource.SameAsset(app.ReleaseResource(r.RepositoryID, r, a)) {
				return t, true
			}
		}
	}
	return downloader.Task{}, false
}
func (p *phone) attachmentSize(size int64) string {
	switch {
	case size >= bytesPerKB*bytesPerKB:
		return fmt.Sprintf(p.tr(labelApkSize), float64(size)/(bytesPerKB*bytesPerKB))
	case size >= bytesPerKB:
		return fmt.Sprintf(p.tr(labelSize), size/bytesPerKB)
	default:
		return fmt.Sprintf(p.tr(labelBytes), size)
	}
}

func (p *phone) filePicker(ctx context.Context, w *mygo.Window, v app.MobilePreview, files []github.Asset, recommended int64, name string, show *ui.Signal[bool]) {
	overflow := func() s.OverflowMode {
		if pickerHeightRatio() > pickerMaxHeight {
			return s.Scroll
		}
		return s.Visible
	}
	sheet := ui.Column().Style(s.Height(s.Fill), s.Width(s.Fill), s.Overflow(overflow))
	sheet.Children(func() {
		p.apkHeader(name, v.Release.Tag, show)
		chosen := ui.NewSignal(recommended)
		// Scroll the entire sheet at large text scales and short window heights.
		list := ui.Column().Style(s.Width(s.Fill), s.PaddingX(pad), s.Gap(apkGapSM), s.PaddingY(apkGapSM), s.Dynamic(func() s.Attr {
			if overflow() == s.Scroll {
				return s.NoShrink(true)
			}
			return s.Of(s.Height(first), s.MinHeight(pickerRow), s.Grow(one), s.Overflow(s.Scroll))
		}))
		list.Children(func() {
			for _, a := range files {
				selected := func() bool { return chosen.Get() == a.ID }
				ui.Row().Role(ui.RoleButton).Label(a.Name).AccessSelected(selected).OnClick(func() { chosen.Set(a.ID) }).Style(line, glassCard, rowPress, s.MinHeight(pickerRow), s.PaddingX(gap), s.PaddingY(apkGapSM), s.Dynamic(func() s.Attr {
					if selected() {
						return s.Of(s.BorderColor(blue), s.Background(blueSoft))
					}
					return s.Of(s.BorderColor(glassEdge), s.Background(glassFill))
				})).Children(func() {
					ui.Radio(chosen, a.ID, emptyString).Style(pillPress).Label(a.Name)
					p.apkOption(v.Release, a, recommended)
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(smallGap), s.PaddingX(pad), s.PaddingY(gap)).Children(func() {
			ui.DynamicOn(chosen.Get, func(id int64) {
				for _, a := range files {
					if a.ID == id {
						p.pick(ctx, w, v, a, downloader.Selection{}, show)
						return
					}
				}
				detailPrimary(iconDownloads, p.tr(labelDetailStart)).Style(s.Radius(pill), s.Disabled(s.Opacity(apkDisabled))).Disabled(true)
			})
		})
	})
}
