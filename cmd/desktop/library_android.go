package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	bookmarkBadgeSize = 12
	libraryInterval   = 15 * time.Minute
	allCategories     = -1
	sortCheck         = "check"
	checkFormat       = "01-02 15:04"
)

type libraryList struct {
	installed  map[string]devicePackage
	rows       []*app.MobileEntry
	categories []store.Category
}

var versionLabels = map[library.AndroidState]string{
	emptyString: labelCheckPending, library.AndroidAvailable: labelAvailable, library.AndroidMissing: labelNoApk, library.AndroidEmpty: labelNoRelease, library.AndroidReview: labelReviewVersion, library.AndroidUpdate: labelUpdates, library.AndroidChanged: labelVersionChanged, library.AndroidCurrent: labelCurrent,
}
var checkLabels = map[app.MobileProblem]string{app.MobileUnavailable: labelProblem, app.MobileDeferred: labelDeferred, app.MobileManual: labelManual, app.MobileLimited: labelLimited}

func (p *phone) target() library.AndroidTarget {
	return library.AndroidTarget{API: p.info.API, ABIs: p.info.ABIs}
}

func (p *phone) reloadLibrary() {
	p.libraryGeneration++
	generation := p.libraryGeneration
	go func() {
		var list *libraryList
		var history map[string][]downloader.Task
		defer mygo.RunOnMain(func() {
			if generation != p.libraryGeneration {
				return
			}
			if list != nil {
				p.history.Set(history)
				p.shelf.Set(list)
				p.refreshAlerts(list)
			}
			p.libraryReady.Set(true)
			finishedEdit := false
			for path, finish := range p.libraryEdits {
				if finish != nil {
					delete(p.libraryEdits, path)
					finishedEdit = true
					finish(list != nil)
				}
			}
			if list == nil && !finishedEdit {
				p.actionError(p.tr(labelLibraryRefresh))
			}
		})
		ctx := context.Background()
		entries, err := p.app.MobileLibrary(ctx, p.target())
		if err != nil {
			return
		}
		cats, err := p.app.Store.Categories(ctx)
		if err != nil {
			return
		}
		history, err = p.app.Downloads.SavedMedia(ctx)
		if err != nil {
			return
		}
		list = &libraryList{categories: cats, installed: p.installations(ctx, entries)}
		for i := range entries {
			list.rows = append(list.rows, &entries[i])
		}

	}()
}
func (p *phone) interruptCheck() {
	if p.cancelCheck != nil {
		p.cancelCheck()
		p.cancelCheck = nil
		p.checkGeneration++
		p.checking.Set(false)
		p.libraryRefreshing.Set(false)
	}
}

// The job service can start Go before any Activity exists. Either startup
// or the first activation can arrive last. Start the catalog only once.
func (p *phone) foregroundMaintenance() {
	if !p.foreground || !p.ready.Get() {
		return
	}
	if !p.marketStarted {
		p.marketStarted = true
		if p.market.Get() {
			p.loadMarket(app.MarketStart)
			return
		}
	}
	p.maintain()
}

func (p *phone) maintain() {
	if p.maintenance != nil {
		p.maintenance.Stop()
	}
	if !p.foreground || p.cancelMarket != nil {
		return
	}
	// Resuming the activity must not grant another maintenance round.
	now := time.Now()
	if !now.Before(p.nextMaintenance) {
		p.nextMaintenance = now.Add(libraryInterval)
		p.checkLibrary(first, false)
	}
	p.maintenance = time.AfterFunc(time.Until(p.nextMaintenance), func() { mygo.RunOnMain(p.maintain) })
}
func (p *phone) checkLibrary(id int64, manual bool) {
	if !p.ready.Get() || !p.foreground {
		p.libraryRefreshing.Set(false)
		return
	}
	if manual {
		p.interruptCheck()
	} else if p.checking.Get() {
		return
	}
	var view *ui.Context
	if manual {
		view = p.activeView()
	}
	p.checking.Set(true)
	p.libraryRefreshing.Set(manual && id == first)
	p.checkGeneration++
	generation := p.checkGeneration
	ctx, cancel := context.WithCancel(context.Background())
	p.cancelCheck = cancel
	go func() {
		defer cancel()
		err := p.app.CheckMobile(ctx, p.target(), id, manual)
		mygo.RunOnMain(func() {
			if generation != p.checkGeneration {
				return
			}
			p.cancelCheck = nil
			p.checking.Set(false)
			p.libraryRefreshing.Set(false)
			p.reloadLibrary()
			p.runAutomatic()
			if view != nil && view == p.activeView() && err != nil && !errors.Is(err, context.Canceled) {
				toastError(view, p.problem(err))
			}
		})
	}()
}

// Reserve a repository across screens until the next authoritative shelf
// includes the write, even if a second refresh supersedes the first.
func (p *phone) beginLibraryEdit(path string) bool {
	if _, busy := p.libraryEdits[path]; busy {
		return false
	}
	p.clearActionError(path)
	p.libraryEdits[path] = nil
	p.interruptCheck()
	return true
}

func (p *phone) detailActions(ctx context.Context, pr project, url string, repositoryID *ui.Signal[int64]) {
	path := strings.ToLower(pr.query.Owner + sep + pr.query.Repo)
	mark := p.actionFeedback(path)
	entryID := func() int64 { return bookmarkEntryID(p.shelf.Get().rows, repositoryID.Get(), path) }
	added := func() bool { return entryID() != first }
	label := func() string {
		if added() {
			return p.tr(labelUnpin)
		}
		return p.tr(labelAddLibrary)
	}
	var removing bool
	toggle := func(done func(string)) {
		id := entryID()
		removing = id != first
		expectedID := repositoryID.Get()
		go func() {
			req, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			var err error
			switch {
			case id != first:
				err = p.app.Store.RemoveEntry(req, id)
			case pr.customSource != emptyString:
				err = p.app.AddCatalogApp(req, *pr.choice, first)
			default:
				_, err = p.app.Library.AddVerified(req, pr.query, first, expectedID)
			}
			mygo.RunOnMain(func() {
				success := err == nil || id == first && errors.Is(err, library.ErrAlreadyAdded)
				if success {
					p.libraryEdits[path] = func(loaded bool) {
						if !loaded || added() == removing {
							done(p.tr(labelLibraryRefresh))
							return
						}
						done(emptyString)
					}
					p.reloadLibrary()
					return
				}
				delete(p.libraryEdits, path)
				key := labelUnbookmarkFailed
				if id == first {
					key = bookmarkFailure(err)
				}
				done(p.tr(key))
			})
		}()
	}
	result := func() iconPhase {
		if mark.phase.Get() == iconConfirmed && removing {
			return iconRemoved
		}
		return mark.phase.Get()
	}
	ui.Watch(result, func(phase, _ iconPhase) {
		switch phase {
		case iconConfirmed:
			mark.view.Announce(p.tr(labelInLibrary))
		case iconRemoved:
			mark.view.Announce(p.tr(labelBookmarkRemoved))
		}
	})
	iconButton(label, searchFieldHeight, func() {
		if ctx.Err() == nil && !mark.busy() && !mark.closed && p.beginLibraryEdit(path) {
			mark.run(toggle)
		}
	}).Disabled(mark.busy).AccessSelected(added).Children(func() {
		ui.DynamicOn(result, func(phase iconPhase) {
			feedbackGlyph(settingIconSize, phase, func() {
				badge := icons.Must(plusIcon)
				check := icons.Must(sortCheck)
				color := func() s.Color {
					if added() {
						return blue
					}
					return ink
				}
				ui.Icon(icons.Must(bookmarkIcon)).Style(settingGlyph, s.TextColor(color))
				ui.Icon(func() *ui.SVG {
					if added() {
						return check
					}
					return badge
				}).Style(
					s.Position(s.Absolute), s.Right(first), s.Top(first), s.Width(bookmarkBadgeSize), s.Height(bookmarkBadgeSize), s.Background(canvas), s.Radius(pill), s.TextColor(color))
			})
		})
	})
	p.shareAction(url)
}

func (p *phone) shareAction(url string) {
	share := newIconFeedback()
	iconButton(p.tr(labelShareRepo), searchFieldHeight, func() {
		share.run(func(done func(string)) {
			if err := mygo.Share(mygo.ShareOptions{URL: url}); err != nil {
				done(p.tr(labelShareFailed))
				return
			}
			done(emptyString)
		})
	}).Disabled(share.busy).Children(func() {
		ui.DynamicOn(share.transient, func(phase iconPhase) {
			feedbackGlyph(settingIconSize, phase, func() { iconGlyph(shareSymbol, settingIconSize, ink) })
		})
	})
}

func (p *phone) addRepo() {
	p.push(p.tr(labelAddRepo), func(ctx context.Context, w *mygo.Window) {
		text, view := ui.NewSignal(emptyString), ui.Current()
		ui.TextInput(text).Label(p.tr(labelAddress)).Placeholder(p.tr(labelAddress)).Style(s.MinHeight(touch), s.Width(s.Fill))

		busy := ui.NewSignal(false)
		primary(func() string {
			if busy.Get() {
				return p.tr(labelChecking)
			}
			return p.tr(labelAddLibrary)
		}).Disabled(busy.Get).OnClick(func() {
			q, err := github.Parse(text.Get())
			if err != nil || q.AssetURL != emptyString {
				toastError(view, p.tr(labelInvalid))
				return
			}
			path := strings.ToLower(q.Owner + sep + q.Repo)
			if busy.Get() || !p.beginLibraryEdit(path) {
				return
			}
			busy.Set(true)
			go func() {
				req, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				_, err := p.app.Library.AddVerified(req, q, first, first)
				mygo.RunOnMain(func() {
					p.libraryEdits[path] = func(loaded bool) {
						busy.Set(false)
						if !loaded {
							p.actionError(p.tr(labelLibraryRefresh))
						}
					}
					p.reloadLibrary()
					if ctx.Err() != nil {
						return
					}
					if errors.Is(err, library.ErrAlreadyAdded) {
						view.Toast(p.tr(labelInLibrary))
					} else if err != nil {
						p.actionToast(path, p.tr(bookmarkFailure(err)))
					} else {
						w.Pop()
					}
				})
			}()
		})
	})
}

func (p *phone) chooseCategory(label string, all bool, set func(store.Category)) {
	p.push(p.tr(label), func(_ context.Context, w *mygo.Window) {
		cats := []store.Category{{Name: p.tr(labelNoCategory)}}
		if all {
			cats = append(cats, store.Category{ID: allCategories, Name: p.tr(labelCategory)})
		}
		for _, c := range append(cats, p.shelf.Get().categories...) {
			button(c.Name).OnClick(func() { w.Pop(); set(c) })
		}
	})
}

type mobileSort uint8

const (
	byUpdate mobileSort = iota
	byName
	byAdded
	byDownload
)

func (p *phone) library() {
	text, filter := ui.NewSignal(emptyString), ui.NewSignal(labelAllApps)
	category := ui.NewSignal(store.Category{ID: allCategories, Name: p.tr(labelCategory)})
	order := ui.NewSignal(byUpdate)
	search := ui.NewSignal(false)
	matches := func(key string) []*app.MobileEntry {
		var rows []*app.MobileEntry
		query := strings.ToLower(strings.TrimSpace(text.Get()))
		for _, e := range p.shelf.Get().rows {
			if !strings.Contains(strings.ToLower(e.Repo), query) && !strings.Contains(strings.ToLower(projectLabel(e.Repo, emptyString)), query) {
				continue
			}
			if category.Get().ID != allCategories && category.Get().ID != e.CategoryID || key == labelPinned && !e.Pinned || key == labelUpdates && e.State != library.AndroidUpdate {
				continue
			}
			rows = append(rows, e)
		}
		return rows
	}
	// Keep the title and filters in view while the app list scrolls.
	ui.Column().Style(s.Position(s.Sticky), s.Top(first), s.Background(canvas), s.Width(s.Fill), s.MarginTop(-smallGap), s.PaddingTop(apkGapXS), s.MarginBottom(-gap), s.PaddingBottom(gap), s.Gap(gap)).Children(func() {
		ui.Row().Style(line, s.MinHeight(libraryBarHeight), s.Gap(apkGapXS)).Children(func() {
			ui.Text(p.tr(labelLibrary)).Style(flex, scaledFont(titleSize), s.TextColor(ink), s.FontWeight(s.Semibold), s.LineHeight(apkTitleLine))
			ui.Show(search.Get, func() {
				p.tool(closeIcon, labelClose, func() { search.Set(false); text.Set(emptyString) })
			}, func() { p.tool(searchIcon, labelLibrarySearch, func() { search.Set(true) }) })
			p.tool(plusIcon, labelAddRepo, p.addRepo)
			p.tool(gearIcon, labelSettings, p.settings)
		})
		ui.Show(search.Get, func() {
			ui.TextInput(text).Placeholder(p.tr(labelLibrarySearch)).Label(p.tr(labelLibrarySearch)).Style(s.Width(s.Fill), s.MinHeight(toolSize), s.BorderWidth(first), s.Background(panel), s.Radius(pill), s.PaddingX(pad)).AutoFocus()
		})
		ui.ScrollView().Scrollbars(false).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Gap(apkGapXS), s.PaddingY(gap), s.MarginY(-gap)).Children(func() {
			for _, k := range []string{labelAllApps, labelUpdates, labelPinned} {
				active := func() bool { return filter.Get() == k }
				fill := func() s.Color {
					if active() {
						return blue
					}
					return panel
				}
				color := func() s.Color {
					if active() {
						return onBlue
					}
					return secondary
				}
				libraryPill(func() string { return countText(p.tr(k), len(matches(k))) }, fill, color, gap, func() { filter.Set(k) }).Selected(active)
			}
		})
	})
	visible := ui.NewMemoFunc(func() []*app.MobileEntry {
		rows := matches(filter.Get())
		slices.SortStableFunc(rows, func(a, b *app.MobileEntry) int {
			switch order.Get() {
			case byAdded:
				if !a.AddedAt.Equal(b.AddedAt) {
					return b.AddedAt.Compare(a.AddedAt)
				}
			case byDownload:
				latest := func(e *app.MobileEntry) time.Time {
					if len(e.History) == first {
						return time.Time{}
					}
					return e.History[first].CompletedAt
				}
				if diff := latest(b).Compare(latest(a)); diff != first {
					return diff
				}
			}
			if order.Get() == byUpdate && (a.State == library.AndroidUpdate) != (b.State == library.AndroidUpdate) {
				if a.State == library.AndroidUpdate {
					return -one
				}
				return one
			}
			return cmp.Compare(strings.ToLower(a.Repo), strings.ToLower(b.Repo))
		})
		return rows
	}, slices.Equal[[]*app.MobileEntry])
	selecting := ui.NewSignal(false)
	selected := ui.NewSignalFunc(map[int64]bool{}, nil)
	toggleID := func(id int64) { m := selected.Get(); m[id] = !m[id]; selected.Set(m) }
	frozen := func() []*app.MobileEntry {
		var out []*app.MobileEntry
		for _, r := range visible.Get() {
			if !selecting.Get() || selected.Get()[r.ID] {
				out = append(out, r)
			}
		}
		return out
	}
	ui.Show(func() bool { return search.Get() || selecting.Get() }, func() {
		ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapSM)).Children(func() {
			ui.Show(search.Get, func() {
				libraryPill(p.tr(labelFilter), panel, ink, gap, func() {
					p.push(p.tr(labelFilter), func(_ context.Context, w *mygo.Window) {
						button(func() string { return category.Get().Name }).OnClick(func() { p.chooseCategory(labelCategory, true, func(c store.Category) { category.Set(c) }) })
						for _, option := range []struct {
							mode mobileSort
							key  string
						}{{byUpdate, labelSortUpdate}, {byName, labelSortName}, {byAdded, labelByAdded}, {byDownload, labelByDownload}} {
							ui.Row().Style(line, s.MinHeight(touch)).Role(ui.RoleButton).OnClick(func() { order.Set(option.mode); w.Pop() }).Children(func() {
								ui.Text(p.tr(option.key)).Style(flex)
								if order.Get() == option.mode {
									ui.Icon(icons.Must(sortCheck)).Style(s.Width(iconSide), s.Height(iconSide), s.TextColor(blue))
								}
							})
						}
					})
				})
				libraryPill(p.tr(labelCheckDue), panel, ink, gap, func() { p.checkLibrary(first, true) }).Disabled(p.checking.Get)
			})
			libraryPill(func() string {
				if selecting.Get() {
					return p.tr(labelCancelSelection)
				}
				return p.tr(labelChooseApps)
			}, panel, ink, gap, func() { selecting.Set(!selecting.Get()); selected.Set(map[int64]bool{}) })
			libraryPill(p.tr(labelBatch), blue, onBlue, gap, func() { p.batch(frozen()) }).Disabled(func() bool { return len(frozen()) == first })
		})
	})
	showLoading(func() bool { return !p.libraryReady.Get() && !p.libraryRefreshing.Get() })
	ui.Show(func() bool { return p.libraryReady.Get() && len(visible.Get()) == first }, p.libraryEmpty)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.For(visible.Get, func(e *app.MobileEntry) *app.MobileEntry { return e }, func(e *app.MobileEntry) {
			ui.Show(func() bool { rows := visible.Get(); return len(rows) > first && rows[first] != e }, divider)
			choose := func() { selecting.Set(true); toggleID(e.ID) }
			p.libraryCard(e, selecting, selected, choose)
		})
	})
}
