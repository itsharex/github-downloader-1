package ui

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	appGridBatchSize    = 30
	compactInset        = dip4
	compactCellWidth    = 183
	compactCellHeight   = dip208 + compactInset + compactInset
	appGridPreloadRows  = 2
	iconGridCompact     = "grid"
	iconGridStandard    = "apps"
	keyGridShowCompact  = "grid_show_compact"
	keyGridShowStandard = "grid_show_standard"
)

const cardExitDuration = motionMillis180 * time.Millisecond

var cardExitMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: cardExitDuration, Ease: ui.EaseOut}, Opacity: true, Pose: true,
})

// Keep only visible, actually removed cells until their fade finishes. Selection,
// search and category counts continue to use the committed library snapshot.
func (v *desktopShell) libraryExitRows(filtered func() []library.Card) (func() []library.Card, *ui.Set[int64]) {
	rows := ui.NewSignalFunc([]library.Card(nil), nil)
	leaving := ui.NewSet[int64]()
	ui.WatchFunc(filtered, func(next, _ []library.Card) {
		old := rows.Peek()
		if len(next) >= len(old) || v.page.Peek() != pageLibrary || v.window.Preferences().ReduceMotion {
			leaving.Clear()
			rows.Set(next)
			return
		}
		active := make(map[int64]bool, len(v.cards.Peek()))
		for _, c := range v.cards.Peek() {
			active[c.ID] = true
		}
		var removed []int64
		var held []library.Card
		for i, c := range old {
			if active[c.ID] {
				leaving.Delete(c.ID)
				continue
			}
			if v.categories.cardAnchors[c.ID].Shown().Empty() {
				continue
			}
			if held == nil {
				held = slices.Clone(next)
			}
			held = slices.Insert(held, min(i, len(held)), c)
			if !leaving.PeekHas(c.ID) {
				leaving.Add(c.ID)
				removed = append(removed, c.ID)
			}
		}
		if held == nil {
			rows.Set(next)
			return
		}
		rows.Set(held)
		if len(removed) > emptyCount {
			v.window.After(cardExitDuration, func() {
				rows.Set(slices.DeleteFunc(slices.Clone(rows.Peek()), func(c library.Card) bool {
					return leaving.PeekHas(c.ID) && slices.Contains(removed, c.ID)
				}))
				for _, id := range removed {
					leaving.Delete(id)
				}
			})
		}
	}, nil)
	return rows.Get, leaving
}

func (v *desktopShell) appGridWidth() float32 {
	w := v.layout.Get().width
	if !v.categories.narrow() {
		w -= categoryRailWidth + categoryRailGap
	}
	return w
}

type gridCell struct{ width, height float32 }

func (cell gridCell) pitch() float32 { return cell.height + appCellGap }

func (v *desktopShell) compactLibrary() bool { return v.prefs.Get().CompactLibrary }
func (v *desktopShell) compactMarket() bool  { return v.prefs.Get().CompactMarket }

func appGridCell(compact bool) gridCell {
	if compact {
		return gridCell{compactCellWidth, compactCellHeight}
	}
	return gridCell{appCellWidth, appCellHeight}
}

func (v *desktopShell) densityButton(page string) {
	compact := v.compactLibrary
	if page == pageMarket {
		compact = v.compactMarket
	}
	label := func() string {
		if compact() {
			return v.tr(keyGridShowStandard)()
		}
		return v.tr(keyGridShowCompact)()
	}
	iconControl(label, func() {
		p := v.prefs.Peek()
		if page == pageMarket {
			p.CompactMarket = !p.CompactMarket
		} else {
			p.CompactLibrary = !p.CompactLibrary
		}
		v.savePreferences(p)
	}).Disabled(v.saving).AccessSelected(compact).Style(controlStyle, s.Width(dip36), s.Height(dip36), s.Padding(dip0), s.Radius(dip10), s.When(compact, s.TextColor(accentText), s.Background(navSelectionColor))).Children(func() {
		tiles, cards := icons.Filled(iconGridCompact), icons.Must(iconGridStandard)
		ui.Icon(func() *ui.SVG {
			if compact() {
				return cards
			}
			return tiles
		}).Style(s.Width(dip16), s.Height(dip16))
	})
}

func (v *desktopShell) appGridColumns(compact bool) int {
	return max(singleColumn, int((v.appGridWidth()+appCellGap)/(appGridCell(compact).width+appCellGap)))
}

func (v *desktopShell) appGridArea(compact func() bool) s.Attr {
	return s.Of(pageFill, s.Gap(appCellGap), s.Dynamic(func() s.Attr {
		area := v.layout.Get().edgeScroll(v.appGridWidth(), dip0, dip0)
		// Header heights vary by page and platform. Keep the fourth row
		// out of the initial viewport, then use all available extra height.
		if !compact() && v.viewport.Get().Height <= defaultWindowHeight && v.appGridColumns(false) == defaultAppColumns {
			return s.Of(area, s.MaxHeight(defaultGridHeight))
		}
		return area
	}))
}

// Only bound the slice passed to GridView. Search, sorting and bulk actions
// always work on the complete snapshot.
type appGridPages struct {
	scroll *ui.ScrollState
	limit  *ui.Signal[int]
	fit    int
}

func newAppGridPages() *appGridPages {
	return &appGridPages{scroll: ui.NewScrollState(), limit: ui.NewSignal(appGridBatchSize)}
}

func (p *appGridPages) include(index int) {
	if index >= p.limit.Peek() {
		p.limit.Set((index/appGridBatchSize + indexStep) * appGridBatchSize)
	}
}

func (p *appGridPages) restore(limit int) {
	p.limit.Set(max(appGridBatchSize, limit))
	p.include(p.fit)
}

func trackGrid[T any, K comparable](grid *ui.GridElement[T, K], p *appGridPages, v *desktopShell, compact func() bool) {
	// Keep the mounted grid's selection. MyGo retains a pixel offset when
	// the column count is unchanged, which can skip an entire shorter row.
	// A new watcher receives false as its previous value even when a
	// compact grid is remounted with an already restored compact offset.
	mounted := false
	ui.Watch(compact, func(now, before bool) {
		cell := appGridCell(now)
		grid.CellSize(cell.width, cell.height)
		if !mounted {
			mounted = true
			return
		}
		if y := p.scroll.Y(); now != before && y > dip0 {
			row := y / appGridCell(before).pitch()
			index := int(row) * v.appGridColumns(before)
			offset := row - float32(int(row))
			p.scroll.ScrollTo(dip0, (float32(index/v.appGridColumns(now))+offset)*cell.pitch())
		}
	})
	verticalScroll(grid.TrackScroll(p.scroll))
	size := grid.Size()
	type viewport struct{ fit, end int }
	ui.Watch(func() viewport {
		height := size.Get().Height
		if height <= dip0 {
			return viewport{}
		}
		cols := v.appGridColumns(compact())
		pitch := appGridCell(compact()).pitch()
		// A large window may fit the whole batch without a scrollbar.
		fit := int((height+appCellGap)/pitch) * cols
		// Y still describes the old density until the next layout.
		_, y, pending := p.scroll.Target()
		if !pending {
			y = p.scroll.Y()
		}
		if y <= dip0 {
			return viewport{fit, fit}
		}
		rows := int((y + height + appCellGap) / pitch)
		return viewport{fit, (rows + appGridPreloadRows) * cols}
	}, func(now, _ viewport) {
		p.fit = now.fit
		p.include(now.end)
	})
}
