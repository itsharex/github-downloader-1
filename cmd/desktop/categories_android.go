package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	shared "github.com/lifei6671/github-downloader/internal/ui"
)

const (
	labelSearchTab      = "android_search_tab"
	labelCategoryBrowse = "android_category_browse"
	labelCategoryCount  = "android_category_count"
	labelSearchGithub   = "android_search_github"
	sheetColumns        = 4
	categoryTileHeight  = 78
	categoryMinWidth    = 76
)

type marketCategory struct {
	catalog.Category
	class app.MarketClass
	known bool
}

func (p *phone) categories() []marketCategory {
	list := p.catalog.Get()
	available := make(map[string]bool)
	for _, e := range list.entries {
		if e.apkCount > first {
			available[e.item.Package.Category] = true
		}
	}
	out := []marketCategory{{Category: catalog.Category{Name: p.tr(labelAllApps)}}}
	for _, c := range list.categories {
		if available[c.ID] {
			if c.known {
				c.Name = p.tr(app.MarketClassPrefix + c.ID)
			}
			out = append(out, c)
		}
	}
	return out
}

func categoryMark(c marketCategory) {
	icon, color := marketCategoriesIcon, blue
	if c.known {
		icon, color = c.class.Icon, shared.MarketClassInk(c.class)
	}
	ui.Box().Style(s.Width(settingTile), s.Height(settingTile), s.Radius(apkGapSM), s.Background(color.Alpha(pressTint)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { iconGlyph(icon, settingIconSize, color) })
}

func (p *phone) categoryTiles(selected *ui.Signal[string], choose func(marketCategory)) {
	size := ui.Current().Size()
	ui.DynamicOn(func() int {
		columns := marketColumns
		if selected != nil {
			columns = sheetColumns
		}
		width := size.Get().Width - pad*twoLines
		minimum := float32(categoryMinWidth) * ui.Current().Preferences().TextScale
		return max(one, min(columns, int(width/minimum)))
	}, func(columns int) {
		ui.DynamicOnFunc(p.categories, func(items []marketCategory) {
			for row := range slices.Chunk(items, columns) {
				ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
					for _, c := range row {
						active := func() bool { return selected != nil && selected.Get() == c.ID }
						tile := ui.Row().Role(ui.RoleButton).Label(c.Name).AccessSelected(active).OnClick(func() { choose(c) }).Style(glassCard, flex, panelPress, s.Gap(smallGap), s.Align(s.Center), s.PaddingX(apkGapSM), s.PaddingY(smallGap), s.MinHeight(touch), s.Dynamic(func() s.Attr {
							if active() {
								return s.Of(s.Background(blueSoft), s.BorderColor(blue))
							}
							return s.Of(s.Background(glassFill), s.BorderColor(glassEdge))
						}))
						if selected != nil {
							tile.Style(s.Direction(s.Vertical), s.Justify(s.Center), s.MinHeight(categoryTileHeight))
						}
						tile.Children(func() {
							categoryMark(c)
							title := ui.Text(c.Name).Style(settingHint, s.TextColor(ink), s.FontWeight(s.Semibold), s.MaxLines(twoLines), s.Shrink(one))
							if selected != nil {
								title.Style(s.TextAlign(s.Center))
							} else {
								title.Style(flex)
							}
						})
					}
					for range columns - len(row) {
						ui.Box().Style(flex)
					}
				})
			}
		}, slices.Equal[[]marketCategory])
	})
}

func (p *phone) marketCategories(selected *ui.Signal[string], choose func(string)) {
	show := ui.NewSignal(false)
	ui.Row().Style(line, s.Gap(smallGap)).Children(func() {
		ui.ScrollView().Scrollbars(false).Style(flex, s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Gap(smallGap)).Children(func() {
			ui.For(p.categories, func(c marketCategory) marketCategory { return c }, func(c marketCategory) {
				active := func() bool { return selected.Get() == c.ID }
				chip := ui.Row().Role(ui.RoleButton).Label(c.Name).AccessSelected(active).OnClick(func() { choose(c.ID) }).Style(s.Dynamic(func() s.Attr {
					if active() {
						return s.Of(s.Background(blueSoft), s.BorderColor(blue.Mix(blueSoft, navSelectionMix)))
					}
					return s.Of(s.Background(s.Transparent), s.BorderColor(s.Transparent))
				}), s.BorderWidth(hairline), s.PaddingX(gap), s.Shrink(first), s.MinHeight(libraryPillHeight), s.HitSlopY((touch-libraryPillHeight)/twoLines), s.AlignSelf(s.Center), s.Radius(apkGapSM), s.Align(s.Center), pillPress)
				chip.Children(func() {
					ui.Text(c.Name).Style(settingHint, s.SingleLine(true), s.FontWeight(s.Medium), iconMotion, s.TextColor(func() s.Color {
						if active() {
							return blue
						}
						return settingInk
					}))
				})
				ui.Watch(active, func(yes, _ bool) {
					if yes {
						chip.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, NearestContainer: true, Animation: &ui.Smooth})
					}
				})
			})
		})
		iconButton(p.tr(labelMarketCategories), toolSize, func() { show.Set(true) }).Children(func() { iconGlyph(marketCategoriesIcon, titleSize, settingInk) })
	})
	mobile.Sheet(show, mobile.SheetOptions{Background: canvas, Label: p.tr(labelMarketCategories), DetentsFunc: pickerDetents}, func() {
		ui.Column().Style(fillRemaining, s.PaddingX(pad), s.Gap(gap)).Children(func() {
			p.sheetHeader(countText(p.tr(labelMarketCategories), len(p.categories())), show)
			ui.ScrollView().Style(fillRemaining, s.Gap(apkGapSM), s.PaddingBottom(pad)).Children(func() {
				p.categoryTiles(selected, func(c marketCategory) { choose(c.ID); show.Set(false) })
			})
		})
	})
}

func (p *phone) openSearchField() {
	ui.Row().Role(ui.RoleButton).Label(p.tr(labelMarketQuery)).OnClick(p.find).Style(line, glassCard, panelPress, s.Gap(apkGapSM), s.MinHeight(touch), s.Radius(pill), s.PaddingX(marketCardInset)).Children(func() {
		iconGlyph(searchIcon, pad, settingInk)
		ui.Text(p.tr(labelMarketQuery)).Style(settingHint, flex, s.SingleLine(true))
		iconGlyph(gitIcon, pad, settingInk)
	})
}

func (p *phone) searchHome() {
	glassHeader(p.tr(labelSearchTab), p.lightThemeAction)
	p.openSearchField()
	p.recentChips(func(term string) { p.localSearch(term) })
	ui.Show(p.market.Get, func() {
		ui.Row().Style(line).Children(func() {
			ui.Text(p.tr(labelCategoryBrowse)).Style(settingTitle, flex, s.FontWeight(s.Semibold))
			ui.Text(func() string { return fmt.Sprintf(p.tr(labelCategoryCount), len(p.categories())) }).Style(settingHint)
		})
		p.categoryTiles(nil, func(c marketCategory) {
			p.pushWindow(emptyString, func(_ context.Context, w *mygo.Window) {
				pageLayout(func(scroll, list ui.Element) {
					ui.Row().Style(line).Children(func() {
						iconButton(p.tr(labelBack), toolSize, func() { w.Pop() }).Children(func() { iconGlyph(searchBackIcon, titleSize, ink) })
						categoryMark(c)
						ui.Text(c.Name).Style(heading, flex, s.SingleLine(true))
						p.tool(searchIcon, labelSearchTab, p.find)
					})
					ui.Show(p.market.Get, func() { p.marketGrid(&c, scroll, list) }, func() { p.openSearchField() })
				})
			})
		})
	})
}
