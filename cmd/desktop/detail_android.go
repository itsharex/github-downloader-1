package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
)

func (p *phone) details(pr project) {
	p.openDetails(pr, pr.releaseID != first || pr.update != nil)
}

func (p *phone) openDetails(pr project, openPicker bool) {
	repositoryID := ui.NewSignal(pr.id)
	url := repoRoot + pr.query.Owner + sep + pr.query.Repo
	body := func(ctx context.Context, w *mygo.Window) {
		ui.Column().Style(s.Width(s.Fill), s.MarginTop(apkGapXS-pad), s.Gap(pill)).Children(func() { p.detailContent(ctx, w, pr, openPicker, repositoryID) })
	}
	if pr.query.AssetURL != emptyString {
		p.inspect(space, body)
		return
	}
	p.projectPage(func(ctx context.Context) { p.detailActions(ctx, pr, url, repositoryID) }, body)
}

// Both detail screens use the same toolbar on phones and the existing side pane on tablets.
func (p *phone) projectPage(actions func(context.Context), body func(context.Context, *mygo.Window)) {
	if p.inspectPane(space, func(ctx context.Context, w *mygo.Window) {
		ui.Row().Style(line, s.Justify(s.End)).Children(func() { actions(ctx) })
		body(ctx, w)
	}) {
		return
	}
	p.pushWindow(emptyString, func(ctx context.Context, w *mygo.Window) {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(canvas)).Children(func() {
			ui.Row().Style(line, s.MaxWidth(pageMax), s.AlignSelf(s.Center), s.Gap(apkGapSM), s.PaddingX(pad), s.PaddingY(apkGapSM)).Children(func() {
				iconButton(p.tr(labelBack), searchFieldHeight, func() { w.Pop() }).Children(func() { iconGlyph(searchBackIcon, settingIconSize, ink) })
				ui.Box().Style(flex)
				actions(ctx)
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(first), s.Grow(one)).Children(func() { page(func() { body(ctx, w) }) })
		})
	})
}

func (p *phone) detailContent(ctx context.Context, w *mygo.Window, pr project, openPicker bool, repositoryID *ui.Signal[int64]) {
	q := pr.query
	name := pr.name
	if name == emptyString {
		name = projectLabel(q.Owner+sep+q.Repo, q.Repo)
	}
	url := repoRoot + q.Owner + sep + q.Repo
	meta := ui.NewSignal(github.Repository{Stars: pr.stars})
	detailHeader(pr, name, meta)
	if pr.customSource != emptyString {
		ui.Text(pr.customSource).Style(muted)
	}
	list := ui.NewSignalFunc([]*app.MobilePreview{}, nil)
	other := ui.NewSignal(false)
	otherCount := ui.NewSignal(first)
	noMatch := ui.NewSignal(false)
	busy := ui.NewSignal(false)
	view := ui.Current()
	showLoading(busy.Get)
	history := ui.NewSignal(false)
	if q.AssetURL == emptyString {
		mobile.Sheet(history, mobile.SheetOptions{
			DetentsFunc: historyDetents, NoGrabber: true,
			Background: canvas, Label: p.tr(labelVersions),
		}, func() { selected := pr; selected.id = repositoryID.Get(); p.versions(ctx, selected, name, history) })
	}
	load := func(refresh bool) {
		if busy.Get() {
			return
		}
		p.interruptCheck()
		busy.Set(true)
		otherCount.Set(first)
		noMatch.Set(false)
		list.Set(nil)
		go func() {
			req, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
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
			direct := q.AssetURL != emptyString && app.DirectAvailable(ctx, err)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil && !direct {
					if pr.update != nil {
						// Never leave a failed update on an empty detail screen or
						// let its late response pop another page.
						message := p.loadProblem(err, labelUpdateChanged, labelUpdateFailed)
						if p.top[libraryTab] == w {
							p.closeDetail(w)
							if parent := p.views[p.panes[libraryTab].window]; parent != nil && p.foreground && p.tabs.Selected() == libraryTab {
								toastError(parent, message)
								return
							}
						}
						p.actionError(message)
						return
					}
					toastError(view, p.problem(err))
					if pr.choice == nil || v.Release.ID == first {
						return
					}
				}
				if v.Stale {
					view.Toast(fmt.Sprintf(p.tr(labelDetailCached), v.Release.FetchedAt.Local().Format(checkFormat)))
				}
				if pr.id == first && v.Release.RepositoryID != first {
					repositoryID.Set(v.Release.RepositoryID)
				}
				if v.Repository.ID != first {
					if v.Repository.Stars == nil {
						v.Repository.Stars = pr.stars
					}
					meta.Set(v.Repository)
				}
				list.Set([]*app.MobilePreview{&v})
			})
		}()
	}

	versions := func() { history.Set(true) }
	visit := func() { go func() { p.failure(mygo.Shell.OpenExternal(url)) }() }
	// Open a requested picker once, after resolving the release and available files.
	ui.For(list.Get, func(v *app.MobilePreview) *app.MobilePreview { return v }, func(v *app.MobilePreview) {
		r := v.Release
		if r.ID == first {
			if direct, ok := mt.DirectAsset(q); ok {
				ui.Text(p.tr(labelDirect)).Style(muted)
				ui.Text(direct.Name).Style(scaledFont(bodySize), s.SingleLine(true), s.FontWeight(s.Bold))
				if direct.Resource.Size >= first {
					ui.Text(fmt.Sprintf(p.tr(labelSize), direct.Resource.Size/bytesPerKB)).Style(muted)
				}
				p.pick(ctx, w, *v, github.Asset{Name: direct.Name, URL: q.AssetURL, Size: direct.Resource.Size}, direct)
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

		recommended := assetmatch.RecommendAndroid(r, v.Complete, p.info.ABIs, p.info.API)
		if v.Complete {
			for _, e := range p.shelf.Get().rows {
				if r.RepositoryID == e.RepositoryID && e.Rule.Learned != emptyString {
					t := p.target()
					t.Mixed = p.app.Preferences().Library.IncludePrereleases
					recommended = v.PreferredAPK(e.Rule, t).ID
					break
				}
			}
		}
		if v.Complete && pr.update != nil {
			recommended = pr.update.AssetID
		}
		var files, others []github.Asset
		for _, a := range r.Assets {
			switch {
			case q.AssetURL != emptyString:
				if a.URL == q.AssetURL {
					files = append(files, a)
				}
			case assetmatch.AndroidCandidate(a, r.Repo, r.Tag, p.info.ABIs, p.info.API).APK:
				files = append(files, a)
			default:
				others = append(others, a)
			}
		}
		rank := func(a github.Asset) int {
			n := assetmatch.AndroidCandidate(a, r.Repo, r.Tag, p.info.ABIs, p.info.API).Rank
			if n < first {
				return len(p.info.ABIs) + one
			}
			return n
		}
		slices.SortStableFunc(files, func(a, b github.Asset) int { return cmp.Compare(rank(a), rank(b)) })
		show := ui.NewSignal(openPicker && len(files) > first)
		openPicker = false
		otherCount.Set(len(others))
		if len(others) > first {
			mobile.Sheet(other, mobile.SheetOptions{DetentsFunc: pickerDetents, Background: canvas, Label: p.tr(labelOther)}, func() { p.filePicker(ctx, w, *v, others, first, labelOther, name, other) })
		}
		if len(files) > first {
			mobile.Sheet(show, mobile.SheetOptions{
				DetentsFunc: func() []float32 { return apkDetents(len(files)) },
				NoGrabber:   true, Background: canvas, Label: p.tr(labelSelectApk),
			}, func() { p.filePicker(ctx, w, *v, files, recommended, labelSelectApk, name, show) })
		}
		choose := func() { show.Set(true) }
		saved, ready := p.savedAPK(r)
		direct := q.AssetURL != emptyString
		// An unknown ABI is still a manual choice, not evidence of incompatibility.
		unavailable := !direct && !ready && (len(files) == first || v.Complete && !slices.ContainsFunc(files, func(a github.Asset) bool {
			return rank(a) <= len(p.info.ABIs) || assetmatch.ParseFeatures(a.Name, r.Tag).Arch == emptyString
		}))
		noMatch.Set(unavailable)
		releaseCard := ui.Column().Style(card, s.Radius(pad), s.Gap(gap))
		var arch, size string
		releaseCard.Children(func() {
			if unavailable {
				p.noAPK(r, v.Complete, versions, visit)
				if len(files) > first {
					p.detailPickerLink(choose)
				}
				return
			}
			var hint string
			switch {
			case r.Provider == app.MarketSnapshotProvider:
				hint = p.tr(labelOffline)
			case !v.Complete:
				hint = p.tr(labelPartial)
			}
			if ready {
				if saved.Resource.Size > first {
					size = p.attachmentSize(saved.Resource.Size)
				}
			} else if len(files) > first {
				top := files[first]
				if !direct {
					f := assetmatch.ParseFeatures(top.Name, r.Tag)
					if f.Arch != emptyString {
						arch = apkArchitecture(p.lang.Get(), f.Arch)
					}
				}
				if len(files) == one || rank(top) < rank(files[one]) {
					if top.Size > first {
						size = p.attachmentSize(top.Size)
					}
				} else if arch != emptyString && rank(top) <= len(p.info.ABIs) {
					if v.Complete {
						hint = fmt.Sprintf(p.tr(labelVariants), arch)
					} else if r.Provider == app.MarketSnapshotProvider {
						hint = fmt.Sprintf(p.tr(labelSnapshotVariants), arch)
					}
				} else {
					arch = emptyString
				}
			}
			p.detailVersion(r, ready, arch, size, len(files) > first, choose)
			switch {
			case ready:
				p.installButton(ctx, saved, installDetail)
				ui.Text(saved.Media.Name).Style(apkMetadata).TruncateMiddle()
			case len(files) > first:
				detailPrimary(detailStackIcon, p.tr(labelSelectApk)).OnClick(choose)
			default:
				ui.Text(p.tr(labelNoAsset)).Style(muted)
			}
			if !ready && hint == emptyString && len(files) == one && !direct {
				ui.Text(files[first].Name).Style(apkMetadata).TruncateMiddle()
			} else if hint != emptyString && !ready {
				ui.Text(hint).Style(muted, s.Font(apkMono), s.LineHeight(apkSubtitleLine))
			}
		})
		if !ready && !unavailable && !direct && len(files) > first && !slices.ContainsFunc(p.panes[:], func(pane detailPane) bool { return w == pane.window }) {
			p.detailDock(releaseCard, name, strings.TrimSpace(r.Tag+space+space+arch+space+space+size), show, other, history)
		}
		description := pr.description
		if description == emptyString {
			description = v.Repository.Description
		}
		p.detailSections(description, r)
	})
	ui.Column().Style(s.Width(s.Fill), s.PaddingBottom(detailDockSpace)).Children(func() {
		divider()
		if q.AssetURL == emptyString {
			ui.Show(func() bool { return !noMatch.Get() }, func() {
				p.detailRow(historyIcon, labelVersions, chevron, nil, versions)
				p.detailRow(codeIcon, labelVisit, detailExternalIcon, nil, visit)
			})
		}
		ui.Show(func() bool { return otherCount.Get() > first }, func() {
			p.detailRow(attachmentIcon, labelOther, chevron, otherCount, func() { other.Set(true) })
		})
		p.detailRow(detailRefreshIcon, labelRefresh, emptyString, nil, func() { load(true) }).Disabled(busy.Get)
	})
	load(false)
}

func (p *phone) pick(ctx context.Context, w *mygo.Window, v app.MobilePreview, a github.Asset, direct downloader.Selection) {
	if a.SHA256() == emptyString {
		ui.Text(p.tr(labelTrust)).Style(muted)
	} else {
		ui.Text(p.tr(labelDigest)+space+a.SHA256()).Style(muted, s.SingleLine(true)).TruncateMiddle()
	}
	busy := ui.NewSignal(false)

	resource := app.ReleaseResource(v.Release.RepositoryID, v.Release, a)
	if direct.Resource.URL != emptyString {
		resource = direct.Resource
	}
	match := func() *ui.Signal[transferRow] {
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
	ui.Show(func() bool { r := match(); return r != nil && r.Get().done() }, func() { p.installButton(ctx, match().Get().task, installFull) })
	primary(func() string {
		if row := match(); row != nil {
			r := row.Get()
			switch {
			case r.done():
				return p.tr(labelFile)
			case r.active() || r.saving() || r.task.Media.Review || r.task.Media.Intent || r.task.State == downloader.StateUnknown:
				return p.tr(labelOpen)
			default:
				return r.label(p.lang.Get())
			}
		}
		return p.tr(labelStart)
	}).Style(s.Width(s.Fill)).Disabled(busy.Get).OnClick(func() {
		if ctx.Err() != nil || busy.Get() {
			return
		}
		if row := match(); row != nil {
			r := row.Get()
			if r.done() || r.active() || r.saving() || r.task.Media.Review || r.task.Media.Intent || r.task.State == downloader.StateUnknown {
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
						p.tabs.Select(downloadsTab)
					}
				})
			})
		}()
	})
}

const (
	repoRoot            = "https://github.com/"
	shareSymbol         = "share"
	historyIcon         = "history"
	attachmentIcon      = "file-text"
	codeIcon            = "code-s-slash"
	closeIcon           = "close"
	notesLines          = 3
	detailLogo          = 72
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

func (p *phone) filePicker(ctx context.Context, w *mygo.Window, v app.MobilePreview, files []github.Asset, recommended int64, title, name string, show *ui.Signal[bool]) {
	apk := title == labelSelectApk
	overflow := func() s.OverflowMode {
		if pickerHeightRatio() > pickerMaxHeight {
			return s.Scroll
		}
		return s.Visible
	}
	sheet := ui.Column().Style(s.Height(s.Fill), s.Width(s.Fill), s.Overflow(overflow))
	if !apk {
		sheet.Style(s.Padding(pad), s.Gap(smallGap))
	}
	sheet.Children(func() {
		if apk {
			p.apkHeader(name, v.Release.Tag, show)
		} else {
			p.sheetHeader(p.tr(title), show)
			ui.Text(projectLabel(v.Release.Owner+sep+v.Release.Repo, v.Release.Repo) + space + v.Release.Tag).Style(muted)
		}
		divider()
		chosen := ui.NewSignal(recommended)
		// When the header and confirmation no longer fit, scroll the whole
		// sheet as one list. Keep selection and the active request on resize.
		list := ui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
			if overflow() == s.Scroll {
				return s.NoShrink(true)
			}
			return s.Of(s.Height(first), s.MinHeight(pickerRow), s.Grow(one), s.Overflow(s.Scroll))
		}))
		if apk {
			list.Style(s.PaddingX(pad), s.PaddingY(apkGapSM))
		}
		list.Children(func() {
			for index, a := range files {
				ui.Row().Role(ui.RoleButton).OnClick(func() { chosen.Set(a.ID) }).Style(line, s.MinHeight(pickerRow)).Children(func() {
					ui.Radio(chosen, a.ID, emptyString).Label(a.Name)
					if apk {
						p.apkOption(v.Release, a, recommended)
						return
					}
					ui.Column().Style(flex, s.Gap(smallGap)).Children(func() {
						ui.Text(a.Name).Style(appName, scaledFont(bodySize)).TruncateMiddle()
						ui.Row().Style(line, s.Wrap(true)).Children(func() {
							if f := assetmatch.ParseFeatures(a.Name, v.Release.Tag); f.Arch != emptyString {
								ui.Text(strings.ToUpper(f.Arch)).Style(muted)
							}
							if a.Size >= first {
								ui.Text(p.attachmentSize(a.Size)).Style(muted)
							}
						})
					})
				})
				if !apk || index+one < len(files) {
					divider()
				}
			}
		})
		divider()
		footer := ui.Column().Style(s.Width(s.Fill), s.Gap(smallGap))
		if apk {
			footer.Style(s.PaddingX(pad), s.PaddingY(gap))
		}
		footer.Children(func() {
			ui.For(func() []int64 { return []int64{chosen.Get()} }, func(id int64) int64 { return id }, func(id int64) {
				for _, a := range files {
					if id == a.ID {
						if !apk || len(files) > one {
							ui.Row().Style(line).Children(func() {
								ui.Text(a.Name).Style(appName, scaledFont(bodySize), flex).TruncateMiddle()
								if a.Size >= first {
									ui.Text(p.attachmentSize(a.Size)).Style(muted)
								}
							})
						}
						p.pick(ctx, w, v, a, downloader.Selection{})
						return
					}
				}
				confirm := primary(p.tr(labelStart)).Style(s.Width(s.Fill)).Disabled(true)
				if apk {
					confirm.Style(s.FontWeight(s.Medium), s.Disabled(s.Opacity(apkDisabled)))
				}
			})
		})
	})
}
