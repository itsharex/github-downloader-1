package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

func marketReleaseRevoked(err error) bool {
	return errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || github.ReleaseAccessDenied(err)
}

func (d *catalogUI) marketDetail(i *app.CatalogItem) {
	v, p := d.v, i.Package
	owned := func() *library.Card { return d.owned(i) }
	snapshot := d.marketSnapshot(i)
	unavailable := &marketRelease{tag: emDash}
	current := ui.NewSignal(d.releaseFor(i))
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	selectDevice := func(r *marketRelease) {
		if platform, cpu := r.defaultTarget(); platform != catalog.AnyOS {
			system.Set(marketSystemKey(platform))
			arch.Set(marketArchKey(cpu))
		}
	}
	selectDevice(current.Peek())
	blocked := func() bool { return current.Get() == unavailable }
	history := ui.NewSignal[*catalogHistory](nil)
	verified := ui.NewSignal(i.Verified)
	showRelease := func(r *marketRelease) {
		if r == nil {
			r = unavailable
		}
		verified.Set(r != unavailable && (i.Verified || !r.checkedAt.IsZero()))
		history.Set(nil)
		current.Set(r)
	}
	download := func(files []marketFile) {
		if q := d.startQuick(i, current.Peek(), files); q != nil {
			q.onRefresh = showRelease
		}
	}
	state := func() string {
		r := current.Get()
		if r.plan == nil || r.checkedAt.IsZero() {
			return keyMarketSnapshot
		}
		if r.plan.Choice.History != unsetID {
			return keyMarketPast
		}
		if r.plan.Cached {
			return keyCached
		}
		return keyMarketLive
	}
	fetch := func(id int64, tag string, refresh bool) {
		choice := d.choice(i)
		choice.History, choice.HistoryTag = id, tag
		d.run(func(ctx context.Context) (func(), error) {
			r, err := d.marketRelease(ctx, i, choice, refresh)
			if err != nil {
				return func() {
					if marketReleaseRevoked(err) && (id == unsetID || tag == current.Peek().tag || !errors.Is(err, github.ErrReleaseWithdrawn)) {
						d.rememberRelease(i, nil)
						showRelease(nil)
					}
				}, err
			}

			return func() {
				if id == unsetID {
					d.rememberRelease(i, r)
					// The initial snapshot may omit packages in the full release.
					if !refresh && system.Peek() == keyReleasePlatform && arch.Peek() == keyReleaseArch {
						selectDevice(r)
					}
				}
				d.feedback(r.warning)
				showRelease(r)
			}, nil
		})
	}
	if view := d.view.Peek(); view != nil && view.Binding.IsMarket() {
		// Do not announce an empty file list before the official lookup finishes.
		if v.app != nil && current.Peek() == snapshot && len(snapshot.files) == emptyCount {
			current.Set(unavailable)
		}
		fetch(unsetID, emptyString, false)
	}
	loadingHistory := ui.NewSignal(false)
	page := func(n int) {
		if d.busy.Peek() || v.app == nil {
			return
		}
		loadingHistory.Set(true)
		choice := d.choice(i)
		d.run(func(ctx context.Context) (func(), error) {
			rows, more, err := v.app.CatalogHistory(ctx, choice, n)
			return func() {
				loadingHistory.Set(false)
				if err == nil {
					verified.Set(true)
					history.Set(&catalogHistory{rows, n, more})
				}
			}, err
		})
	}
	repo := marketRepo(p)
	tab := ui.NewSignal(keyAppDetails)
	card := ui.NewMemo(func() *library.Card {
		c := d.marketCardData(i, owned())
		c.DisplayName = p.Name
		return &c
	})
	version := ui.NewMemo(func() detailVersion {
		r := current.Get()
		if r == unavailable || r.tag == emDash {
			return detailVersion{}
		}
		info := detailVersion{tag: r.tag, published: r.publishedAt, count: len(r.files), platforms: strings.Join(marketPlatforms(r.files), spacedSlash)}
		if len(r.files) > emptyCount && r.files[firstIndex].recommended {
			info.installer = r.files[firstIndex].Asset
		}
		return info
	})
	release := func() github.Release {
		r := current.Get()
		var result github.Release
		if r.plan != nil {
			result = r.plan.PreviewRelease()
		}
		// A catalog snapshot can supply display fields missing from the plan.
		result.Owner, result.Repo, result.Tag = p.Repository.Owner, p.Repository.Name, version.Get().tag
		result.Body, result.PublishedAt, result.FetchedAt = r.body, r.publishedAt, r.checkedAt
		return result
	}
	past := func() bool { return state() == keyMarketPast }
	v.applicationDetail(appDetail{
		source: introMarket,
		tab:    tab, id: p.Repository.NumericID(), repo: repo, card: card.Get, version: version.Get,
		release: release,
		refreshNotes: func() {
			v.progressButton(iconRestart, v.tr(keyRefreshPage), d.busy.Get, nil).Style(detailLinkAction).Disabled(d.busy).OnClick(func() {
				if past() {
					r := current.Peek()
					fetch(r.plan.Choice.History, r.tag, true)
					return
				}
				fetch(unsetID, emptyString, true)
			})
		},
		art: func() { ui.DynamicOn(owned, func(c *library.Card) { d.marketArt(i, c, dip56) }) },
		actions: func() {
			if p.Policy.Mode != catalog.Pinned {
				v.inspectorVersion(release, loadingHistory.Get, func() bool { return false }).Label(v.tr(catHistory)).Style(detailHeaderAction, s.Reverse(true)).Disabled(d.busy).OnClick(func() {
					if history.Peek() != nil {
						history.Set(nil)
					} else {
						page(singleItem)
					}
				})
			} else {
				ui.Text(v.tr(keyMarketLocked)).Style(captionStyle)
			}
			v.inspectorLink(release, iconExternalLink)
			v.progressButton(iconRestart, func() string {
				if state() == keyMarketLive {
					return v.tr(keyMarketQuery)()
				}
				return v.tr(catLive)()
			}, func() bool { return d.busy.Get() && !loadingHistory.Get() }, nil).Style(detailHeaderAction).Disabled(d.busy).OnClick(func() { fetch(unsetID, emptyString, true) })
			ui.DynamicOn(owned, func(c *library.Card) {
				d.marketLibraryButton(i, c, detailSoftControl)
			})
			iconButton(iconClose, v.tr(keyMarketBack), func() { d.item.Set(nil) }).Style(detailClose)
		},
		status: func() {
			space()
			ui.Text(func() string { return v.tr(state())() }).Hidden(blocked).Style(detailBadgeStyle(accentText, insetColor), s.When(func() bool { return state() == keyMarketLive }, s.TextColor(s.Palette.Success)))
			ui.DynamicOn(current.Get, func(r *marketRelease) {
				if r == unavailable {
					return
				}
				v.marketCacheStatus(i, r, state() == keyCached)
				if r.plan != nil && r.plan.Choice.History == unsetID && differs(i.Display, *r.plan) {
					ui.Text(v.tr(catDifference)).Style(captionStyle, s.TextColor(accentText))
				}
			})
			ui.Show(past, func() {
				ui.Button(v.tr(keyMarketLatest)).Style(detailHeaderAction, s.TextColor(accentText)).Disabled(d.busy).OnClick(func() {
					if latest := d.live[p.ID]; latest != nil {
						current.Set(latest)
					} else {
						current.Set(snapshot)
					}
				})
			})
			ui.DynamicOn(history.Get, func(h *catalogHistory) {
				if h == nil {
					return
				}
				line(func() {
					ui.Button(v.tr(catPrevious)).Style(detailHeaderAction).Disabled(func() bool { return d.busy.Get() || h.page <= singleItem }).OnClick(func() { page(h.page - singleItem) })
					v.categories.menuButton(v.tr(keyMarketHistory), ui.NewSignal(false), func(m *ui.MenuParts) {
						for _, row := range h.rows {
							selected := func() bool { return row.Tag == release().Tag }
							menuAction(m, row.Tag, iconBox3).AccessSelected(selected).Style(s.When(selected, s.Background(navSelectionColor)), s.Hover(menuHighlight)).OnClick(func() { fetch(row.ID, row.Tag, false) })
						}
					}, detailPopup).Style(flexible, detailSoftControl).Disabled(func() bool { return len(h.rows) == emptyCount || d.busy.Get() })
					ui.Button(v.tr(catNext)).Style(detailHeaderAction).Disabled(func() bool { return d.busy.Get() || !h.more }).OnClick(func() { page(h.page + singleItem) })
				})
				if len(h.rows) == emptyCount {
					ui.Text(v.tr(catHistoryEmpty)).Style(captionStyle)
				}
			})

		},
		download: func(_ github.Asset) {
			v.inlineDownload(func() progressSample { return v.marketTransfer(i, current.Get(), nil) }, inlineCard, nil, func() {
				v.ioAction(keyDownload, v.tr(keyMarketDownload), func() { download(nil) }).Style(detailPrimary).Disabled(func() bool { return d.busy.Get() || blocked() })
			})
		},
		extra: func() {
			ui.Dynamic(func() {
				v.detailValue(keyMarketCategory, d.marketCategory(p))
				if current.Get().plan == nil && !blocked() {
					v.detailValue(keyMarketOrigin, v.tr(keyMarketSource)())
				}
				verification := catDeclared
				if verified.Get() {
					verification = catVerified
				}
				v.detailValue(keyMarketVerified, v.tr(verification)())
				saved := catPendingApps
				if owned() != nil {
					saved = keyMarketSaved
				}
				v.detailValue(keyMarketSavedState, v.tr(saved)())
			})
		},
		files: func() {
			ui.DynamicOn(current.Get, func(r *marketRelease) {
				if r != unavailable {
					d.marketFiles(i, r, download, system, arch, tab)
				}
			})
		},
	})
}

// The catalog owns profile matching and download confirmation. Only the
// presentation and user selection are shared with the library inspector.
type marketAssetActions struct {
	files     map[github.Asset]marketFile
	action    func(marketFile, s.Attr)
	selection func(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], clear func())
}

func (d *catalogUI) marketFiles(i *app.CatalogItem, r *marketRelease, download func([]marketFile), system, arch, tab *ui.Signal[string]) {
	v := d.v
	release := github.Release{Owner: i.Package.Repository.Owner, Repo: i.Package.Repository.Name, Tag: r.tag}
	index := &releaseRanking{targets: make(platformTargets)}
	actions := &marketAssetActions{files: make(map[github.Asset]marketFile, len(r.files))}
	expected := make(map[github.Asset]string)
	if r.plan != nil {
		for _, f := range r.plan.Files {
			if f.Expected != emptyString {
				expected[f.Asset] = f.Expected
			}
		}
	}
	for _, file := range r.files {
		asset := file.Asset
		if digest := expected[asset]; digest != emptyString {
			asset.CatalogSHA256 = digest
		}
		actions.files[asset] = file
		release.Assets = append(release.Assets, asset)
		index.rows = append(index.rows, assetmatch.Match{Asset: asset, Recommended: file.recommended})
		index.names = append(index.names, strings.ToLower(file.Name))
		if file.auxiliary {
			continue
		}
		index.fileCount++
		if file.macUniversal() {
			index.targets.add(keyReleaseDarwin, keyReleaseAmd64)
			index.targets.add(keyReleaseDarwin, keyReleaseArm64)
		} else {
			index.targets.add(marketSystemKey(file.platform), marketArchKey(file.arch))
		}
	}
	actions.action = func(a marketFile, button s.Attr) {
		v.inlineDownload(func() progressSample { return v.marketTransfer(i, r, []marketFile{a}) }, inlineAsset, nil, func() {
			v.ioAction(keyDownload, v.tr(keyDownload), func() { download([]marketFile{a}) }).Style(button, s.Height(dip32)).Disabled(d.busy)
		})
	}
	actions.selection = func(visible, selected func() []github.Asset, checks func() map[github.Asset]*ui.Signal[bool], clear func()) {
		picked := func() []marketFile {
			var out []marketFile
			for _, a := range selected() {
				out = append(out, actions.files[a])
			}
			return out
		}
		ui.Row().Style(rowStyle).Children(func() {
			ui.Button(v.tr(keySelectVisible)).Style(detailHeaderAction).OnClick(func() {
				for _, a := range visible() {
					checks()[a].Set(true)
				}
			})
			ui.Text(func() string {
				var total int64
				files := picked()
				for _, f := range files {
					total += f.Size
				}
				return fmt.Sprintf(v.tr(keyMarketSelected)(), len(files), size(total))
			}).Style(captionStyle, flexible, s.SingleLine(true)).TooltipTruncated()
			ui.Button(v.tr(catPickNone)).Style(detailHeaderAction).OnClick(clear)
			v.inlineDownload(func() progressSample {
				files := picked()
				if len(files) == emptyCount {
					return progressSample{}
				}
				return v.marketTransfer(i, r, files)
			}, inlineCard, nil, func() {
				ui.Button(func() string { return fmt.Sprintf(v.tr(keyMarketBulk)(), len(selected())) }).Style(detailPrimaryButton).Disabled(func() bool { return d.busy.Get() || len(selected()) == emptyCount }).OnClick(func() { download(picked()) })
			})
		})
	}
	list := inspectorAssets{system: system, arch: arch, ranking: ui.NewSignal(index), files: func() []github.Asset { return release.Assets }, status: func(github.Asset) assetStatus { return assetStatus{} }}
	v.releaseAssets(func() github.Release { return release }, tab, list, true, actions)
}

func (d *catalogUI) rememberRelease(i *app.CatalogItem, r *marketRelease) {
	if r == nil || r.plan != nil && r.plan.MarketSnapshot() {
		if d.live[i.Package.ID] != nil {
			delete(d.live, i.Package.ID)
			d.refreshed.Set(d.refreshed.Peek() + singleItem)
		}
		return
	}
	d.live[i.Package.ID] = r
	d.refreshed.Set(d.refreshed.Peek() + singleItem)
}

func (v *desktopShell) marketCacheStatus(i *app.CatalogItem, r *marketRelease, hasBadge bool) {
	if r.plan == nil || !r.plan.Cached {
		return
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(dip6)).Children(func() {
		at := r.checkedAt
		if at.IsZero() {
			at = i.MarketChecked()
		} else if !hasBadge {
			ui.Text(v.tr(keyCached)).Style(captionStyle)
		}
		ui.Text(func() string { return v.tr(keyLastChecked)() + tripleSpace + date(at) }).Style(captionStyle)
	})
}
