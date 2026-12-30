package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/my-apps/list-light.html
const (
	libraryPillHeight = 32
	listInset         = 14
	listFilterGap     = apkGapXS
	shelfPinIcon      = "pushpin"
	shelfEmptyIcon    = "apps"
	shelfUpdates      = "android_shelf_updates"
	shelfPinned       = "android_shelf_pinned"
	shelfCheck        = "android_shelf_check"
	shelfAdd          = "android_shelf_add"
	shelfPin          = "android_shelf_pin"
	shelfUnpin        = "android_shelf_unpin"
	shelfManage       = "android_shelf_manage"
	shelfChoose       = "android_shelf_choose"
	shelfEmpty        = "android_shelf_empty"
	shelfIntro        = "android_shelf_intro"
	shelfBrowse       = "android_shelf_browse"
)

// Match the icon, name and divider even when a finished task only has
// two lines of metadata and the library entry also has a version label.
var listIdentity = s.Of(flex, s.Gap(apkGapXS), s.MinHeight(func() float32 {
	return (bodySize*apkLabelLine+captionSize*(apkMonoLine+apkSubtitleLine))*ui.Current().Preferences().TextScale + apkGapSM
}))

// Keep the title baseline, chip rail and first card aligned when switching tabs.
func listHeader(title string, count func() int, actions, filters func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
		ui.Row().Style(line, s.MinHeight(touch), s.Gap(apkGapSM)).Children(func() {
			ui.Row().Style(line, flex, s.Gap(apkGapSM)).Children(func() {
				ui.Text(title).Style(heading, s.TextColor(ink), s.Shrink(one), s.SingleLine(true))
				if count != nil {
					ui.Show(func() bool { return count() > first }, func() {
						ui.Text(func() string { return strconv.Itoa(count()) }).Style(muted, s.Background(glassFill), s.BorderWidth(hairline), s.BorderColor(glassEdge), s.Radius(pill), s.PaddingX(apkGapSM), s.PaddingY(apkGapXS))
					})
				}
			})
			actions()
		})
		filters()
	})
}

func filterChip(title func() string, selected func() bool, click func()) {
	color := func() s.Color {
		if selected() {
			return blue
		}
		return secondary
	}
	ui.Row().Style(s.Dynamic(func() s.Attr { return glassChip(selected()) }), s.MinHeight(libraryPillHeight), s.HitSlopY((touch-libraryPillHeight)/twoLines), s.Shrink(first), s.Radius(apkGapSM)).Role(ui.RoleButton).Label(title).AccessSelected(selected).OnClick(click).Children(func() {
		ui.Text(title).Style(muted, s.TextColor(color), s.FontWeight(s.Semibold), s.SingleLine(true))
	})
}

func libraryPill[V ui.StringValue, C s.ColorValue](title V, bg, fg C, padding float32, click func()) ui.Element {
	return ui.Row().Role(ui.RoleButton).Label(title).Style(s.Background(bg), s.Radius(pill), s.MinHeight(libraryPillHeight), pillPress, s.PaddingX(padding), s.HitSlopY((touch-libraryPillHeight)/twoLines), s.Align(s.Center)).OnClick(click).Children(func() {
		ui.Text(title).ContentTransition(resultChange).Style(scaledFont(captionSize), s.LineHeight(apkSubtitleLine), s.FontWeight(s.Medium), s.TextColor(fg), s.SingleLine(true))
	})
}

func (p *phone) libraryEmpty() {
	ui.Show(p.market.Get, func() {
		p.emptyStore(shelfEmptyIcon, shelfEmpty, shelfIntro, shelfBrowse)
	}, func() {
		glassEmpty(shelfEmptyIcon, p.tr(shelfEmpty), emptyString, p.tr(labelLibraryAdd), p.addRepo)
	})
}

func (p *phone) libraryTaskSummary(e *app.MobileEntry, r transferRow) string {
	var text string
	switch {
	case downloadsFailed.matches(r.stage()):
		return e.Tag
	case r.task.State == downloader.StatePaused && !r.active():
		text = libraryProgress(p.lang.Get(), p.tr(labelPaused), r.task)
	case r.active() && !r.saving() && r.action != mt.NetworkWait:
		text = libraryProgress(p.lang.Get(), p.tr(labelLibraryDownloading), r.task)
	default:
		text = r.label(p.lang.Get())
	}
	if e.Latest != emptyString {
		text += historySpacing + fmt.Sprintf(p.tr(labelLibraryLatest), e.Latest)
	}
	return text
}

func (p *phone) libraryProject(e *app.MobileEntry) project {
	owner, repo, _ := strings.Cut(e.Repo, sep)

	for _, item := range p.catalog.Get().entries {
		if e.RepositoryID != first && item.project.id == e.RepositoryID {
			return item.project
		}
	}
	return project{query: github.Query{Owner: owner, Repo: repo}, id: e.RepositoryID, name: projectLabel(e.Repo, repo), icon: icons.Filled(iconLibrary)}
}

func (p *phone) libraryCard(e *app.MobileEntry, selecting *ui.Signal[bool], selected *ui.Signal[map[int64]bool], choose func()) {
	resolve := ui.NewMemo(func() project { return p.libraryProject(e) })
	show := func() {
		switch {
		case selecting.Get():
			choose()
		case e.RepositoryID == first:
			p.manage(e)
		default:
			p.details(resolve.Get())
		}
	}
	// Rebuild the action only when its task changes. Progress is bound to that task.
	ui.DynamicOn(func() *ui.Signal[transferRow] {
		for _, row := range p.tasks.Get() {
			if libraryTaskMatches(e, row.Get().task) {
				return row
			}
		}
		return nil
	}, func(task *ui.Signal[transferRow]) {
		var saved downloader.Task
		var packageTag, installed string
		if h, ok := e.InstallHistory(); ok {
			for _, t := range p.history.Get()[h.OriginalURL] {
				if t.ID == h.TaskID {
					saved = t
					packageTag = h.Tag
					installed = p.shelf.Get().installed[h.TaskID].Version
					break
				}
			}
		} else if len(e.History) > first {
			installed = p.shelf.Get().installed[e.History[first].TaskID].Version
		}
		summary, update := libraryVersions(p.lang.Get(), e, installed, packageTag)
		ui.Column().Style(glassCard, s.Padding(listInset), s.Gap(gap)).Children(func() {
			ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
				ui.Row().Style(line, flex, rowPress).Role(ui.RoleButton).Label(e.Repo).OnClick(show).OnLongPress(choose).Children(func() {
					ui.Image(func() ui.ImageSource { return resolve.Get().image() }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
					ui.Column().Style(listIdentity).Children(func() {
						ui.Row().Style(line, s.Gap(apkGapXS)).Children(func() {
							ui.Text(func() string { return resolve.Get().name }).Style(appName, s.Shrink(one)).TruncateMiddle()
							if e.Pinned {
								historyBadge(p.tr(shelfPin), transferAmber.Alpha(pressTint), transferAmber)
							}
						})
						ui.Text(e.Repo).Style(apkMetadata, s.SingleLine(true)).TruncateMiddle()
						if task != nil {
							ui.Text(func() string { return p.libraryTaskSummary(e, task.Get()) }).Style(transferText, s.TextColor(blue))
						} else {
							ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapSM)).Children(func() {
								ui.Text(summary).Style(transferText, s.Shrink(one))
								switch {
								case update != emptyString:
									ui.Text(update).Style(transferText, s.FontWeight(s.Semibold), s.TextColor(blue), s.Background(blueSoft), s.Radius(apkGapXS), s.PaddingX(apkGapXS), s.Shrink(one))
								case e.State == library.AndroidCurrent && e.Problem == emptyString && len(e.History) > first && e.History[first].Tag == e.Latest:
									historyBadge(p.tr(labelLatestDownloaded), successTint, successInk)
								}
							})
						}
					})
				})
				ui.Show(selecting.Get, func() {
					checked := func() bool { return selected.Get()[e.ID] }
					iconButton(e.Repo, pill, choose).Selected(checked).Style(s.BorderWidth(hairline), s.BorderColor(blue), s.Checked(s.Background(blue))).Children(func() {
						ui.Show(checked, func() { iconGlyph(sortCheck, pad, onBlue) })
					})
				}, func() {
					p.pinAction(context.Background(), func() *app.MobileEntry { return e })
				})
			})
			ui.Show(func() bool { return !selecting.Get() }, func() {
				divider()
				ui.Row().Style(line, s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
					ui.Row().Style(line, flex, s.Gap(apkGapXS), s.MinHeight(libraryPillHeight), s.HitSlopY((touch-libraryPillHeight)/twoLines), rowPress).Role(ui.RoleButton).Label(p.tr(shelfManage)).OnClick(func() { p.manage(e) }).Children(func() {
						iconGlyph(gearIcon, pad, secondary)
						ui.Text(p.tr(shelfManage)).Style(muted, s.Shrink(one), s.SingleLine(true))
					})
					if e.RepositoryID != first {
						libraryPill(p.tr(labelVersions), panel, secondary, gap, func() { pr := resolve.Get(); p.versions(pr, pr.name) })
					}
					switch {
					case task != nil:
						libraryPill(p.tr(labelSeeTask), blueSoft, blue, gap, func() { p.taskPage(task, false) })
					case saved.ID != emptyString:
						p.installButton(context.Background(), saved, installLibrary)
					case e.AssetID != first && e.State == library.AndroidUpdate:
						libraryPill(p.tr(labelGetNew), blue, onBlue, gap, func() { p.libraryUpdate(e, resolve.Get()) })
					case e.RepositoryID != first:
						libraryPill(p.tr(shelfChoose), blueSoft, blue, gap, func() { p.openDetails(resolve.Get(), true) })
					default:
						libraryPill(p.tr(labelSeeVersions), panel, ink, gap, show)
					}
				})
			})
		})
	})
}

func (p *phone) libraryUpdate(e *app.MobileEntry, pr project) {
	if p.top[libraryTab] != p.panes[libraryTab].window {
		return
	}
	p.clearActionError(p.tr(labelUpdateChanged))
	p.clearActionError(p.tr(labelUpdateFailed))
	if pr.choice == nil && slices.ContainsFunc(e.History, func(h store.History) bool { return h.CatalogOrigin != emptyString }) {
		p.actionError(p.tr(labelChanged))
		return
	}
	pr.update = e
	p.details(pr)
}
