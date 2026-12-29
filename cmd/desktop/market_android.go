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
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/brand"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	_ "golang.org/x/image/webp"
)

type project struct {
	category          string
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
	listed   int64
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
	categories []marketCategory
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
	list := &marketList{}
	names := make(map[string]string, len(v.Source.Categories))
	for _, category := range v.Source.Categories {
		class, known := v.MarketClass(category)
		list.categories = append(list.categories, marketCategory{Category: category, class: class, known: known})
		names[category.ID] = category.Name
	}
	for _, item := range v.Items {
		if ctx.Err() != nil {
			break
		}
		pkg := item.Package
		repo := pkg.Repository
		id := repo.NumericID()
		c := app.CatalogChoice{SourceID: v.Binding.ID, Snapshot: v.Binding.Hash, Commit: v.Binding.Commit, PackageID: pkg.ID, Hash: pkg.Hash()}
		entry := &marketEntry{listed: v.Listed[pkg.ID], item: item, project: project{query: github.Query{Owner: repo.Owner, Repo: repo.Name}, id: id, name: projectLabel(repo.Owner+sep+repo.Name, pkg.Name), description: pkg.Description, stars: item.Market.Stars, choice: &c, icon: marketIcon(v.Icons[id])}}
		entry.project.category = names[pkg.Category]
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
			p.actionError(p.retryNotice(labelRefreshWait, until))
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

				message := p.failureMessage(err, labelRefreshFail)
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
				p.actionError(message)
				return
			}
			if err != nil && len(p.catalog.Peek().entries) == first && len(list.entries) == first {
				p.actionError(p.failureMessage(err, labelNoCatalog))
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

// docs/design/android/app-store/home-{light,dark}.html
const (
	marketColumns         = 2
	marketBrandSide       = 28
	marketLogoSide        = 44
	marketCardInset       = 14
	marketCardGap         = 10
	marketCardLine        = 1.5
	marketActionHeight    = 32
	marketActionIcon      = 14
	marketCategoriesIcon  = "apps"
	emptyIcon             = "archive"
	marketVariantsIcon    = "stack"
	labelMarketQuery      = "android_market_query"
	labelMarketCount      = "android_market_count"
	labelMarketCategories = "android_market_categories"
	labelMarketEmpty      = "android_market_empty"
	labelMarketReset      = "android_market_reset"
	labelMarketVariants   = "android_market_variants"
)

func (p *phone) marketHeader() {
	ui.Column().Style(s.Position(s.Sticky), s.Top(smallGap), s.Background(canvas), s.MarginX(-pad), s.PaddingX(pad), s.MarginTop(-smallGap), s.PaddingTop(smallGap), s.MarginBottom(-gap), s.PaddingBottom(gap), s.Gap(marketCardGap)).Children(func() {
		ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
			ui.Image(brand.App).Style(s.Width(marketBrandSide), s.Height(marketBrandSide))
			ui.Text(productName).Style(heading, flex, s.TextColor(ink))
			p.lightThemeAction()
		})
	})
}

// Key both cells so changing a category cannot leave the second card stale.
type marketPair struct {
	left, right *marketEntry
}

func (p *phone) home() {
	p.marketHeader()
	ui.Show(func() bool { return !p.market.Get() }, func() { p.openSearchField() })
	ui.Show(p.market.Get, func() {
		p.marketGrid(nil, ui.Element{}, ui.Element{})
	})
}

func (p *phone) marketGrid(initial *marketCategory, scroll, list ui.Element) {
	category := ui.NewSignal(emptyString)
	if initial != nil {
		category.Set(initial.ID)
	}
	added := ui.NewSignal(false)
	limit := ui.NewSignal(marketPage)
	sorted := ui.NewMemoFunc(func() []*marketEntry {
		var rows []*marketEntry
		filter := category.Get()
		for _, e := range p.catalog.Get().entries {
			if e.apkCount > first && (filter == emptyString || filter == e.item.Package.Category) {
				rows = append(rows, e)
			}
		}
		byListing := added.Get()
		slices.SortStableFunc(rows, func(a, b *marketEntry) int {
			if byListing {
				return cmp.Or(cmp.Compare(b.listed, a.listed),
					strings.Compare(strings.ToLower(a.item.Package.Name), strings.ToLower(b.item.Package.Name)),
					strings.Compare(a.item.Package.ID, b.item.Package.ID))
			}
			return strings.Compare(b.published(), a.published())
		})
		return rows
	}, slices.Equal[[]*marketEntry])
	next := func() {
		if limit.Get() < len(sorted.Get()) {
			limit.Set(limit.Get() + marketPage)
		}
	}
	home := initial == nil
	if home {
		p.nextMarketPage = next
		ui.OnCleanup(func() { p.nextMarketPage = nil })
	} else {
		watchPageEnd(scroll, list, next)
	}
	reset := func() {
		limit.Set(marketPage)
		if home {
			p.scrollTop[homeTab]()
		} else {
			scroll.ScrollTo(first, first, ui.Smooth)
		}
	}
	choose := func(id string) {
		if id != category.Get() {
			category.Set(id)
			reset()
		}
	}
	if home {
		p.marketCategories(category, choose)
	}
	p.marketSort(added, func() int { return len(sorted.Get()) }, reset)
	ui.Show(func() bool { return len(sorted.Get()) > first }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(marketCardInset)).Children(func() {
			ui.For(func() []marketPair {
				rows := sorted.Get()
				var pairs []marketPair
				for part := range slices.Chunk(rows[:min(len(rows), limit.Get())], marketColumns) {
					pair := marketPair{left: part[first]}
					if len(part) > one {
						pair.right = part[one]
					}
					pairs = append(pairs, pair)
				}
				return pairs
			}, func(pair marketPair) marketPair { return pair }, func(pair marketPair) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
					p.marketCard(pair.left)
					if pair.right != nil {
						p.marketCard(pair.right)
					} else {
						ui.Box().Style(flex)
					}
				})
			})
		})
	}, func() {
		showLoading(func() bool { return p.loading.Get() && !p.marketRefreshing.Get() })
		ui.Show(func() bool { return !p.loading.Get() }, func() {
			ui.Show(func() bool { return category.Get() != emptyString }, func() {
				glassEmpty(emptyIcon, p.tr(labelMarketEmpty), emptyString, p.tr(labelMarketReset), func() {
					if home {
						choose(emptyString)
					} else {
						p.top[searchTab].Pop()
					}
				})
			}, func() {
				glassEmpty(emptyIcon, p.tr(labelMarketEmpty), emptyString, p.tr(labelSync), func() { p.loadMarket(app.MarketRefresh) })
				ui.Text(p.tr(labelNetworkSettings)).Role(ui.RoleButton).Style(pillPress, settingHint, s.TextColor(blue), s.AlignSelf(s.Center), s.HitSlopY(gap)).OnClick(p.settings)
			})
		})
	})
}

func (p *phone) marketSort(added *ui.Signal[bool], count func() int, reset func()) {
	ui.Row().Style(line, s.Gap(marketCardGap), s.Wrap(true)).Children(func() {
		ui.Text(func() string { return fmt.Sprintf(p.tr(labelMarketCount), count()) }).ContentTransition(resultChange).Style(settingHint, s.Grow(one))
		for _, key := range []string{labelNewRelease, labelNewListing} {
			byListing := key == labelNewListing
			selected := func() bool { return added.Get() == byListing }
			ui.Text(p.tr(key)).Style(pillPress, settingHint, s.FontWeight(s.Semibold), s.HitSlopY(pad), s.TextColor(func() s.Color {
				if selected() {
					return blue
				}
				return settingInk
			})).Role(ui.RoleButton).AccessSelected(selected).OnClick(func() {
				if !selected() {
					added.Set(byListing)
					reset()
				}
			})
		}
	})
}

func marketLogo(pr project) {
	src := pr.icon
	if src == nil {
		src = icons.Must(gitIcon)
	}
	ui.Image(func() ui.ImageSource { return src }).Style(s.Width(marketLogoSide), s.Height(marketLogoSide), s.Shrink(first), s.Radius(gap))
}

func (p *phone) marketCard(e *marketEntry) {
	pr := e.project
	ui.Column().Style(glassCard, flex, cardPress, s.Padding(marketCardInset), s.Gap(marketCardGap)).Role(ui.RoleButton).Label(pr.name).OnClick(func() { p.details(pr) }).Children(func() {
		ui.Row().Style(line, s.Gap(apkGapXS), s.Justify(s.SpaceBetween)).Children(func() {
			marketLogo(pr)
			p.bookmarkAction(pr, ui.NewSignal(pr.id))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
			ui.Text(pr.name).Style(detailSectionTitle, s.SingleLine(true))
			ui.Text(pr.description).Style(settingHint, s.MaxLines(twoLines), s.LineHeight(marketCardLine), s.MinHeight(func() float32 { return captionSize * marketCardLine * twoLines * ui.Current().Preferences().TextScale }))
		})
		p.marketFooter(e, false)
	})
}

func (p *phone) marketFooter(e *marketEntry, detailed bool) {
	tag := e.item.Display.Release.Tag
	if r := e.item.Market.Release; r != nil {
		tag = r.Tag
	}
	action, icon := labelGet, iconDownloads
	if detailed && e.apkCount > one {
		action, icon = labelSelectApk, marketVariantsIcon
		tag = strings.TrimSpace(tag + space + space + fmt.Sprintf(p.tr(labelMarketVariants), e.apkCount))
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
		divider()
		ui.Row().Style(line, s.Gap(smallGap)).Children(func() {
			ui.Text(tag).Style(apkMetadata, flex, s.TextColor(settingInk), s.SingleLine(true)).TruncateMiddle()
			p.marketDownload(e.project, action, icon)
		})
	})
}

func (p *phone) marketDownload(pr project, action, icon string) {
	busy := ui.NewSignal(false)
	ui.Row().Group().Role(ui.RoleButton).Label(p.tr(action)).OnClick(func() {
		if start := p.quickPick[p.top[p.tabs.Selected()]]; start != nil {
			start(pr, busy)
		} else {
			p.details(pr)
		}
	}).Disabled(busy.Get).Style(s.Align(s.Center), s.Gap(apkGapXS), s.Background(blueSoft), s.Radius(apkGapSM), s.MinHeight(marketActionHeight), s.HitSlopY((touch-marketActionHeight)/twoLines), s.PaddingX(apkGapSM), s.Pressed(s.Scale(pillPressedScale), s.Background(blue)), iconMotion).Children(func() {
		ui.Show(busy.Get, func() { loadingIndicator(marketActionIcon) }, func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(marketActionIcon), s.Height(marketActionIcon), s.TextColor(apkBadgeInk), s.GroupPressed(s.TextColor(onBlue)), iconMotion)
		})
		ui.Text(p.tr(action)).Style(muted, s.TextColor(apkBadgeInk), s.FontWeight(s.Semibold), s.GroupPressed(s.TextColor(onBlue)), iconMotion)
	})
}

func (p *phone) marketRow(pr project, _ bool) {
	p.searchResult(pr, nil)
}

func (p *phone) share(text string) {
	qs := mt.SharedQueries(text)
	if len(qs) == one {
		p.details(project{query: qs[first]})
		return
	}
	if len(qs) == first {
		p.actionError(p.tr(labelInvalid))
		return
	}
	p.push(p.tr(labelShared), func(context.Context, *mygo.Window) {
		for _, q := range qs {
			name := q.AssetURL
			if name == emptyString {
				name = q.Owner + sep + q.Repo + space + q.Tag
			}
			ui.Column().Style(card, panelPress).Role(ui.RoleButton).OnClick(func() { p.details(project{query: q}) }).Children(func() { ui.Text(name) })
		}
	})
}
