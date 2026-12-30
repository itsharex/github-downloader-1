package ui

import (
	"errors"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

// Only show library metadata for a unique verified repository.
func releaseCard(r github.Release, cards []library.Card) *library.Card {
	path := r.Owner + pathSlash + r.Repo
	var match *library.Card
	for i := range cards {
		c := &cards[i]
		if !subscriptionReady(c) || !matchesReleasePath(c, path, r.RepositoryID) || r.RepositoryID != unsetID && c.RepositoryID != r.RepositoryID {
			continue
		}
		if match != nil && match.RepositoryID != c.RepositoryID {
			return nil
		}
		match = c
	}
	return match
}

// A release lookup already resolved the requested tag. It may have no
// numeric repository ID, so render one normal row without a pager key.
func (p *projectSearch) exactProject() app.Project {
	v := p.v
	r := v.release.Get()
	row := app.Project{SearchResult: github.SearchResult{ID: r.RepositoryID, Owner: r.Owner, Repo: r.Repo, Stars: github.SearchStarsUnknown}}
	if card := releaseCard(r, v.cards.Get()); card != nil {
		row.EntryID, row.ID, row.Owned = card.ID, card.RepositoryID, true
		if card.Metadata.ID == card.RepositoryID {
			row.Description, row.Archived = card.Metadata.Description, card.Metadata.Archived
		}
	}
	return row
}

func (p *projectSearch) exactRow() {
	v := p.v
	current := ui.NewMemoFunc(p.exactProject, nil).Get
	metadata := func() {
		ui.Text(func() string {
			r := v.release.Get()
			parts := []string{r.Tag}
			if r.Provider == sourceOfficialAPI && !r.Draft {
				parts = append(parts, v.releaseKind(r))
			}
			if !r.PublishedAt.IsZero() {
				parts = append(parts, v.tr(keyReleaseDate)()+singleSpace+r.PublishedAt.Local().Format(dateLayout))
			}
			parts = append(parts, v.releaseAssetCount(r), v.releaseSource(r))
			return strings.Join(parts, fourSpaces)
		}).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
	}
	busy := ui.NewMemo(func() bool { return v.querying.Get() || p.checkingExact.Get() })
	p.exactButtons = v.projectRow(current, metadata, busy.Get, func(action projectAction) {
		if !p.hasExactResult() || busy.Get() {
			return
		}
		p.action = action
		if action == projectDownload && app.ClassifySearch(v.resultInput.Peek()).Query.Tag == emptyString {
			r := v.release.Peek()
			if asset, ok := nativeProjectAsset(r, runtime.GOOS, runtime.GOARCH, v.language.Peek()); ok && r.ID > unsetID && v.app != nil {
				p.verifyExactDownload(current(), r, asset)
				return
			}
		}
		p.exactOpen.Set(true)
	}, nil)
	p.exactButtons.Disabled(busy.Get)
}

var projectActionStyle = s.Of(controlStyle, releaseAction, s.Padding(dip0, dip10))

func (p *projectSearch) saveButton(release func() github.Release, busy func() bool) {
	v := p.v
	// The library observer publishes its next snapshot asynchronously.
	added := ui.NewSignal(false)
	saved := ui.NewMemo(func() bool {
		return added.Get() || releaseCard(release(), v.cards.Get()) != nil
	})
	ui.DynamicOn(saved.Get, func(inLibrary bool) {
		icon, key := iconAdd, keyMarketSave
		if inLibrary {
			icon, key = iconCheck, catLibraryApps
		}
		v.ioAction(icon, v.tr(key), func() {
			r := release()
			q := github.Query{Owner: r.Owner, Repo: r.Repo}
			v.work(func() {
				check := github.NewReleaseCheck()
				id, err := v.app.Library.AddVerified(check.Context(v.ctx), q, uncategorizedID, r.RepositoryID)
				cached := err == nil && v.app.Library.FreshAddedRelease(v.ctx, id, v.app.Preferences().Library)
				v.post(func() {
					if err != nil && !errors.Is(err, library.ErrAlreadyAdded) {
						v.alert(p.failure(err, false))
						return
					}
					added.Set(true)
					if err == nil && !cached {
						v.batch(id, check)
					}
				})
			})
		}).Style(projectActionStyle, s.MinWidth(dip150)).Disabled(func() bool { return inLibrary || busy() || v.app == nil || v.app.Library == nil })
	})
}

// Keyword selections keep their verified search session. Exact lookups reuse
// the accepted release and the normal release menu.
func (p *projectSearch) inspector(choice *app.SearchSelection, panel ui.Element) {
	v := p.v
	var row app.Project
	var release func() github.Release
	var busy, latest func() bool
	var refresh, dismiss func()
	var choose func(github.Release)
	var failed func(error)
	if choice == nil {
		row = p.exactProject()
		release = v.release.Get
		dismiss = func() { p.exactOpen.Set(false) }
		v.appDialog(panel, func() ui.Element { return p.exactButtons.action(p.action) }, dismiss)
		busy = v.querying.Get
		latest = func() bool { return app.ClassifySearch(v.resultInput.Get()).Query.Tag == emptyString }
		choose = func(item github.Release) { v.query(releaseURL(item)) }
		refresh = v.requery
		failed = v.report
	} else {
		target := p.target
		row.Owner, row.Repo = choice.Owner, choice.Repo
		for _, match := range p.matches.Peek().Items {
			if match.ID == choice.ID {
				row.Name, row.Description, row.EntryID, row.Owned = match.Name, match.Description, match.EntryID, match.Owned
				break
			}
		}
		release = p.release.Get
		dismiss = func() { p.detail.Set(nil) }
		v.appDialog(panel, func() ui.Element { return p.list.buttons[target].action(p.action) }, dismiss)
		busy = func() bool { return p.choosing.Get() != unsetID }
		latest = func() bool { return p.tag == emptyString }
		choose = func(item github.Release) { p.lookup(choice, app.Project{}, item.Tag, false) }
		refresh = func() { p.lookup(choice, app.Project{}, p.tag, true) }
		failed = p.choiceFailed
	}
	panel.Style(v.wideInspector())
	name := row.Name
	if name == emptyString {
		name = row.Repo
	}
	var image *ui.Bitmap
	if art := v.artUsers[row.EntryID]; row.Owned && art != nil {
		image = art.image.Peek()
	}
	repo := row.Owner + pathSlash + row.Repo
	id := releaseRepositoryID(release(), v.cards.Peek())
	if choice != nil {
		id = choice.ID
	}
	hasRelease := func() bool { return release().Tag != emptyString }
	awaitingRelease := !hasRelease()
	initial := keyReleaseAssets
	if awaitingRelease || choice == nil && p.action == projectAbout {
		initial = keyIntro
	}
	tab := ui.NewSignal(initial)
	// Only an introduction opened before looking up a release needs to
	// switch tabs when the user subsequently requests its attachments.
	if awaitingRelease {
		ui.Watch(hasRelease, func(ready, _ bool) {
			if ready {
				tab.Set(keyReleaseAssets)
			}
		})
	}
	refreshing := ui.NewSignal(false)
	compact := func() bool { return v.language.Get() == languageEnglish && readingWidth(v.viewport.Get()) < dip800 }
	ui.Row().Style(rowStyle, s.Gap(dip4), s.MinHeight(dip50), s.Shrink(dip0), s.When(compact, s.Align(s.Start))).Children(func() {
		inspectorArt(name, func() *ui.Bitmap { return image })
		ui.Show(hasRelease, func() {
			group := ui.Row().Style(flexible, s.Align(s.Center), s.Gap(dip4), s.When(compact, s.Direction(s.Vertical), s.Align(s.Start)))
			space := group.Size()
			group.Children(func() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if compact() {
						return s.Width(s.Fill)
					}
					return flexible
				})).Children(func() {
					v.inspectorHeading(name, repo, false, release, func() string {
						return v.releaseKind(release())
					})
				})
				trigger := v.inspectorVersion(release, func() bool { return busy() && !refreshing.Get() }, latest).
					Style(s.Dynamic(func() s.Attr {
						// Reserve space for the repository link and release badge.
						const headingWidth = dip192
						width := space.Get().Width - headingWidth
						if compact() || width >= dip185 {
							return s.Of()
						}
						return s.Of(s.MaxWidth(max(dip72, width)), s.Padding(dip0, dip4), s.Gap(dip2))
					})).
					TooltipTruncated()
				v.releaseMenu(trigger, release, choice, busy, func(item github.Release) {
					refreshing.Set(false)
					choose(item)
				}, failed, nil, func() bool { return true })
			})
			v.inspectorLink(release, iconGitHub)
		}, func() {
			selectableTitle(func() string { return repo }, nil).Style(flexible, dialogTitleStyle, s.SingleLine(true)).TooltipTruncated()
			v.progressButton(iconArrowRightS, v.tr(keyProjectView), busy, nil).Style(projectActionStyle, s.Reverse(true)).
				Disabled(busy).OnClick(func() { p.lookup(choice, app.Project{}, emptyString, false) })
		})
		p.saveButton(release, busy)
		ui.Show(hasRelease, func() {
			v.progressButton(keyRefresh, v.tr(catLive), func() bool { return busy() && refreshing.Get() }, nil).
				Style(projectActionStyle).Disabled(busy).OnClick(func() {
				refreshing.Set(true)
				refresh()
			})
		})
		iconButton(iconClose, v.tr(keyDismiss), dismiss)
	})
	if row.Description != emptyString {
		ui.Text(renderEmoji(row.Description)).Style(captionStyle, s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
	}
	ui.Show(hasRelease, func() {
		body := ui.NewMemo(func() string { return release().Body }).Get
		line(func() {
			ui.DynamicOn(func() bool { return strings.TrimSpace(body()) != emptyString }, func(notes bool) {
				keys := []string{keyIntro}
				if notes {
					keys = append(keys, keyReleaseNotes)
				} else if tab.Peek() == keyReleaseNotes {
					tab.Set(keyReleaseAssets)
				}
				v.inspectorTabs(append(keys, keyReleaseAssets), tab)
			})
			space()
			ui.Text(func() string { return v.releaseSource(release()) }).Style(captionStyle, s.SingleLine(true)).TooltipTruncated()
		})
		v.searchNotes(tab, id, repo, release)
		ui.Column().Hidden(func() bool { return tab.Get() != keyReleaseAssets }).Style(pageFill, s.Gap(dip8)).Children(func() {
			v.releaseAssets(release, tab, v.prepareInspectorAssets(release, nil), false, nil)
		})
	})
	v.introduction(tab, id, repo, introSearch, nil)
}
