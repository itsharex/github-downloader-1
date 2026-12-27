package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/brand"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	_ "golang.org/x/image/webp"
)

const (
	marketPage  = 24
	offlineIcon = "cloud-off"
)

type project struct {
	customSource      string
	releaseID         int64
	update            *app.MobileEntry
	query             github.Query
	id                int64
	name, description string
	stars             *int64
	choice            *app.CatalogChoice
	icon              ui.ImageSource
}

type marketEntry struct {
	listed   int32
	item     app.CatalogItem
	project  project
	apkCount int
}

func (e *marketEntry) matches(query string, platform catalog.Platform) bool {
	// Include both names in the search copy without changing the source snapshot.
	item := e.item
	if item.Package.Name != e.project.name {
		item.Package.Name += space + e.project.name
	}
	return item.Matches(query, emptyString, platform)
}

func (e *marketEntry) published() string {
	if r := e.item.Market.Release; r != nil {
		return r.Published
	}
	return e.item.Display.Release.Published
}

type marketList struct {
	categories []catalog.Category
	entries    []*marketEntry
}

func marketIcon(icon catalog.ProjectIcon) ui.ImageSource {
	data, err := base64.StdEncoding.DecodeString(icon.Data)
	if err == nil && len(data) > first {
		if icon.SVG {
			if svg, err := ui.ParseSVG(data); err == nil {
				return svg
			}
		} else if src, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			return ui.NewBitmap(src)
		}
	}
	return icons.Must(iconMarket)
}

func mobileList(ctx context.Context, v app.CatalogView) *marketList {
	list := &marketList{categories: v.Source.Categories}
	for _, item := range v.Items {
		if ctx.Err() != nil {
			break
		}
		pkg := item.Package
		repo := pkg.Repository
		id := repo.NumericID()
		c := app.CatalogChoice{SourceID: v.Binding.ID, Snapshot: v.Binding.Hash, Commit: v.Binding.Commit, PackageID: pkg.ID, Hash: pkg.Hash()}
		entry := &marketEntry{listed: v.Listed[pkg.ID], item: item, project: project{query: github.Query{Owner: repo.Owner, Repo: repo.Name}, id: id, name: projectLabel(repo.Owner+sep+repo.Name, pkg.Name), description: pkg.Description, stars: item.Market.Stars, choice: &c, icon: marketIcon(v.Icons[id])}}
		entry.apkCount = item.AndroidAPKCount()
		list.entries = append(list.entries, entry)
	}
	return list
}

func (p *phone) retryNotice(key string, until time.Time) string {
	minutes := max((time.Until(until)+time.Minute-time.Nanosecond)/time.Minute, one)
	return fmt.Sprintf(p.tr(key), int64(minutes))
}

func (p *phone) loadMarket(mode app.MarketLoad) {
	// The built-in catalog always uses the anonymous public API, even when
	// release requests are signed in. Keep the current list and scroll position.
	if mode == app.MarketRefresh && len(p.catalog.Get().entries) > first {
		if until := p.app.Network.CoreAPIRetryAt(first); until.After(time.Now()) {
			p.marketRefreshing.Set(false)
			p.toastError(p.retryNotice(labelRefreshWait, until))
			return
		}
	}
	if p.cancelMarket != nil {
		p.cancelMarket()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelMarket = cancel
	p.loading.Set(true)
	p.marketRefreshing.Set(mode == app.MarketRefresh)
	go func() {
		if _, err := fs.Stat(androidMarket, app.MarketSeedFile); errors.Is(err, fs.ErrNotExist) && mode == app.MarketStart {
			mode = app.MarketCached
		}
		v, err := p.app.MarketView(ctx, mode)
		list := mobileList(ctx, v)
		mygo.RunOnMain(func() {
			if ctx.Err() != nil {
				return
			}
			p.loading.Set(false)
			p.marketRefreshing.Set(false)
			if err != nil && mode == app.MarketRefresh {
				// A failed sync may still return a partial or older snapshot.
				// Keep the displayed list and its expanded batches intact.
				if p.tabs.Selected() == homeTab && p.top[homeTab] == p.root {
					message := p.tr(labelRefreshFail)
					if len(list.entries) > first && !v.Binding.Success.IsZero() && v.Binding.Enabled {
						if len(p.catalog.Get().entries) == first {
							p.catalog.Set(list)
						}
						message = fmt.Sprintf(p.tr(labelMarketCached), v.Binding.Success.Local().Format(checkFormat))
					}
					until := network.RetryAt(err)
					if errors.Is(err, app.ErrCatalogWait) {
						until = v.Binding.Retry
					}
					if until.After(time.Now()) {
						message = p.retryNotice(labelRefreshWait, until)
					}
					p.toastError(message)
				}
				return
			}
			if len(list.entries) > first || err == nil {
				p.catalog.Set(list)
			}
		})
		changed := false
		if err == nil && mode == app.MarketStart && v.Binding.ID != first {
			changed, _ = p.app.RefreshMobileMarket(ctx, v.Binding)
		}
		mygo.RunOnMain(func() {
			if ctx.Err() != nil {
				return
			}
			p.cancelMarket = nil
			cancel()
			if changed {
				p.loadMarket(app.MarketCached)
				return
			}
			// A new catalog revision invalidates in-flight library checks.
			// Start maintenance only once the final snapshot is in place.
			p.maintain()
		})
	}()
}

func (p *phone) problem(err error) string {
	return p.loadProblem(err, labelChanged, labelFailed)
}

func (p *phone) loadProblem(err error, changed, failed string) string {
	var status *network.StatusError
	if errors.Is(err, network.ErrBudget) || errors.As(err, &status) && (status.Status == http.StatusTooManyRequests || status.Status == http.StatusForbidden) {
		if status != nil && status.RetryAfter != emptyString {
			return p.tr(labelRate) + space + status.RetryAfter
		}
		return p.tr(labelRate)
	}
	if errors.Is(err, downloader.ErrAssetChanged) || errors.Is(err, github.ErrSubscriptionIdentity) || errors.Is(err, github.ErrReleaseWithdrawn) || errors.Is(err, catalog.ErrChanged) {
		return p.tr(changed)
	}
	return p.tr(failed)
}

// docs/design/android/app-store/home-{light,dark}.html
const (
	marketBrandSide     = 28
	marketIconSide      = 20
	marketHeaderHeight  = 44
	marketSummaryHeight = 40
	marketLabelHeight   = 54
	marketSortGap       = 11
	marketViewDay       = "#EDF1F7"
	marketViewNight     = "#1E2532"
	marketViewTextDay   = "#1E293B"
	marketViewTextNight = "#E2E8F0"
)

var (
	marketHeading  = s.Of(scaledFont(titleSize), s.LineHeight(apkTitleLine), s.TextColor(ink), s.FontWeight(s.Semibold))
	marketViewFill = s.LightDark(s.Hex(marketViewDay), s.Hex(marketViewNight))
	marketViewInk  = s.LightDark(s.Hex(marketViewTextDay), s.Hex(marketViewTextNight))
)

func (p *phone) marketHeader() {
	ui.Column().Style(s.Position(s.Sticky), s.Top(smallGap), s.Background(canvas), s.MarginX(-pad), s.PaddingX(pad), s.MarginTop(-smallGap), s.PaddingTop(apkGapXS), s.MarginBottom(-gap), s.PaddingBottom(gap), s.Gap(gap)).Children(func() {
		ui.Row().Style(line, s.Gap(apkGapSM), s.MinHeight(marketHeaderHeight)).Children(func() {
			ui.Image(brand.App).Style(s.Width(marketBrandSide), s.Height(marketBrandSide), s.Shrink(first))
			ui.Text(productName).Style(marketHeading, flex)
			p.tool(gearIcon, labelSettings, p.settings)
		})
		ui.Row().Role(ui.RoleButton).Label(p.tr(labelFind)).OnClick(p.find).Style(line, panelPress, s.Gap(apkGapSM), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.Background(panel), s.Radius(pill), s.PaddingX(pad), s.PaddingY(apkGapSM)).Children(func() {
			ui.Icon(icons.Must(searchIcon)).Style(s.Width(marketIconSide), s.Height(marketIconSide), s.TextColor(settingInk))
			ui.Text(p.tr(labelFind)).Style(detailBody, s.TextColor(settingInk), flex)
		})
	})
}

func (p *phone) home() {
	p.marketHeader()
	ui.Show(p.market.Get, func() {
		category := ui.NewSignal(emptyString)
		added := ui.NewSignal(false)
		limit := ui.NewSignal(marketPage)
		// Both sections share Android eligibility. Sorting only affects the full list.
		matches := ui.NewMemoFunc(func() []*marketEntry {
			var out []*marketEntry
			filter := category.Get()
			for _, e := range p.catalog.Get().entries {
				if e.apkCount > first && (filter == emptyString || filter == e.item.Package.Category) {
					out = append(out, e)
				}
			}
			return out
		}, slices.Equal[[]*marketEntry])
		sorted := ui.NewMemoFunc(func() []*marketEntry {
			rows := slices.Clone(matches.Get())
			byListing := added.Get()
			slices.SortStableFunc(rows, func(a, b *marketEntry) int {
				if byListing {
					return cmp.Compare(b.listed, a.listed)
				}
				return strings.Compare(b.published(), a.published())
			})
			return rows
		}, slices.Equal[[]*marketEntry])
		p.nextMarketPage = func() {
			if limit.Get() < len(sorted.Get()) {
				limit.Set(limit.Get() + marketPage)
			}
		}
		ui.OnCleanup(func() { p.nextMarketPage = nil })
		choose := func(id string) { category.Set(id); limit.Set(marketPage) }
		rail(apkGapXS, func() {
			option := func(id, name string) {
				selected := func() bool { return category.Get() == id }
				libraryPill(name, func() s.Color {
					if selected() {
						return blue
					}
					return panel
				}, func() s.Color {
					if selected() {
						return onBlue
					}
					return settingInk
				}, gap, func() { choose(id) }).AccessSelected(selected)
			}
			option(emptyString, p.tr(labelAllApps))
			ui.For(func() []catalog.Category {
				list := p.catalog.Get()
				var cats []catalog.Category
				for _, c := range list.categories {
					if slices.ContainsFunc(list.entries, func(e *marketEntry) bool { return e.apkCount > first && e.item.Package.Category == c.ID }) {
						cats = append(cats, c)
					}
				}
				return cats
			}, func(c catalog.Category) string { return c.ID }, func(c catalog.Category) { option(c.ID, c.Name) })
		})
		ui.Show(func() bool { return len(matches.Get()) > first }, func() {
			ui.Column().Style(s.Width(s.Fill), s.MarginTop(gap), s.Gap(gap)).Children(func() {
				ui.Text(p.tr(labelFeatured)).Style(marketHeading)
				rail(gap, func() {
					ui.For(func() []*marketEntry { rows := matches.Get(); return rows[:min(len(rows), heroCount)] }, func(e *marketEntry) *marketEntry { return e }, p.featuredCard)
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.MarginTop(gap), s.Gap(apkGapSM)).Children(func() {
				p.marketSort(added)
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.For(func() []*marketEntry { rows := sorted.Get(); return rows[:min(len(rows), limit.Get())] }, func(e *marketEntry) *marketEntry { return e }, func(e *marketEntry) { p.marketRow(e.project, false) })
				})
			})
		}, func() {
			showLoading(func() bool { return p.loading.Get() && !p.marketRefreshing.Get() })
			ui.Show(func() bool { return !p.loading.Get() }, func() {
				ui.Show(func() bool { return len(p.catalog.Get().entries) > first }, func() { p.listState(false, func() { choose(emptyString) }) }, func() { p.listState(true, func() { p.loadMarket(app.MarketRefresh) }) })
			})
		})
	}, func() { primary(p.tr(labelGitHub)).OnClick(p.find) })
}

func (p *phone) featuredCard(e *marketEntry) {
	pr := e.project
	open := func() { p.details(pr) }
	subtitle := pr.query.Owner
	for _, c := range p.catalog.Get().categories {
		if c.ID == e.item.Package.Category {
			subtitle = c.Name
			break
		}
	}
	subtitle += historySpacing + e.item.Display.Release.Tag
	ui.Column().Style(card, panelPress, s.Width(heroWidth), s.Radius(pad), s.Gap(gap), s.Shrink(first)).Role(ui.RoleButton).Label(pr.name).OnClick(open).Children(func() {
		ui.Row().Style(line, s.Wrap(true)).Children(func() {
			logo(pr.icon)
			ui.Column().Style(flex, s.MinWidth(heroNameMin), s.MinHeight(marketLabelHeight), s.Justify(s.Center)).Children(func() {
				ui.Text(pr.name).Style(detailSectionTitle)
				ui.Text(subtitle).Style(settingHint, s.MaxLines(twoLines))
			})
			if e.apkCount > one {
				libraryPill(p.tr(labelSelectApk), blue, onBlue, gap, func() { p.openDetails(pr, true) })
			} else {
				libraryPill(p.tr(labelSee), marketViewFill, marketViewInk, gap, open)
			}
		})
		ui.Text(pr.description).Style(detailBody, s.TextColor(settingInk), s.MinHeight(marketSummaryHeight), s.MaxLines(twoLines))
	})
}

func (p *phone) marketSort(added *ui.Signal[bool]) {
	ui.Row().Style(line, s.Wrap(true)).Children(func() {
		ui.Text(p.tr(labelEveryApp)).Style(marketHeading, s.Grow(one))
		ui.Row().Style(s.Align(s.Center), s.Gap(marketSortGap)).Children(func() {
			for _, key := range []string{labelNewRelease, labelNewListing} {
				byListing := key == labelNewListing
				if byListing {
					ui.Row().Style(s.Width(detailSeparatorSize), s.Height(detailSeparatorSize), s.Radius(pill), s.Background(rule))
				}
				selected := func() bool { return added.Get() == byListing }
				ui.Text(p.tr(key)).Style(settingHint, s.FontWeight(s.Medium), s.PaddingX(apkGapSM), s.PaddingY(apkGapXS), s.HitSlopY(gap), s.TextColor(func() s.Color {
					if selected() {
						return blue
					}
					return settingInk
				})).Role(ui.RoleButton).AccessSelected(selected).OnClick(func() { added.Set(byListing) })
			}
		})
	})
}

func (p *phone) marketRow(pr project, search bool) {
	open := func() { p.details(pr) }
	ui.Row().Style(flatRow, rowPress).Role(ui.RoleButton).Label(pr.name).OnClick(open).Children(func() {
		logo(pr.icon)
		if !search {
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(pr.name).Style(detailSectionTitle)
				if pr.description != emptyString {
					ui.Text(pr.description).Style(settingHint, s.SingleLine(true))
				}
			})
			libraryPill(p.tr(labelGet), blueSoft, apkBadgeInk, pad, open)
			return
		}
		ui.Column().Style(flex, s.Gap(smallGap)).Children(func() {
			ui.Text(pr.name).Style(appName)
			ui.Text(pr.query.Owner+sep+pr.query.Repo).Style(muted, s.TextColor(blue), s.SingleLine(true))
			if pr.description != emptyString {
				ui.Text(pr.description).Style(muted, s.SingleLine(true))
			}
		})
		compact(p.tr(labelSee), false, open)
	})
	divider()
}
func (p *phone) share(text string) {
	qs := mt.SharedQueries(text)
	if len(qs) == one {
		p.details(project{query: qs[first]})
		return
	}
	p.push(p.tr(labelShared), func(context.Context, *mygo.Window) {
		if len(qs) == first {
			ui.Text(p.tr(labelInvalid))
		}
		for _, q := range qs {
			name := q.AssetURL
			if name == emptyString {
				name = q.Owner + sep + q.Repo + space + q.Tag
			}
			ui.Column().Style(card, panelPress).Role(ui.RoleButton).OnClick(func() { p.details(project{query: q}) }).Children(func() { ui.Text(name) })
		}
	})
}

const (
	stateDiameter = 64
	stateIconSize = 32
	errorDay      = "#FFDAD6"
	errorNight    = "#93000A"
	errorInkDay   = "#410002"
	errorInkNight = "#FFDAD6"
	emptyIcon     = "archive"
)

func (p *phone) listState(failed bool, action func()) {
	icon, header, body, key := emptyIcon, labelLibraryEmpty, labelEmptyHint, labelBrowse
	fill, color := panel, secondary
	if failed {
		icon, header, body, key = offlineIcon, labelLinkFailed, labelNoCatalog, labelSync
		fill = s.LightDark(s.Hex(errorDay), s.Hex(errorNight))
		color = s.LightDark(s.Hex(errorInkDay), s.Hex(errorInkNight))
	}
	ui.Column().Style(s.Align(s.Center), s.Width(s.Fill), s.PaddingY(stateDiameter), s.Gap(pad)).Children(func() {
		ui.Row().Style(s.Width(stateDiameter), s.Height(stateDiameter), s.Radius(stateIconSize), s.Background(fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(stateIconSize), s.Height(stateIconSize), s.TextColor(color))
		})
		ui.Text(p.tr(header)).Style(heading)
		ui.Text(p.tr(body)).Style(muted, s.TextAlign(s.Center))
		ui.Row().Style(line, s.Justify(s.Center)).Children(func() {
			if failed {
				primary(p.tr(key)).Style(s.MinHeight(toolSize)).OnClick(action)
				button(p.tr(labelNetworkSettings)).Style(s.MinHeight(toolSize), s.Background(panel)).OnClick(p.settings)
			} else {
				button(p.tr(key)).Style(s.MinHeight(toolSize), s.Background(blueSoft), s.TextColor(blue)).OnClick(action)
			}
		})
	})
}
