package main

import (
	"context"
	"fmt"
	"slices"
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
	libraryBarHeight    = 44
	libraryPillHeight   = 24
	libraryEmptyPadding = 24
)

func libraryPill[V ui.StringValue, C s.ColorValue](title V, bg, fg C, padding float32, click func()) ui.Element {
	return ui.Row().Role(ui.RoleButton).Label(title).Style(s.Background(bg), s.Radius(pill), s.MinHeight(libraryPillHeight), pillPress, s.PaddingX(padding), s.HitSlopY(gap), s.Align(s.Center)).OnClick(click).Children(func() {
		ui.Text(title).Style(scaledFont(captionSize), s.LineHeight(apkSubtitleLine), s.FontWeight(s.Medium), s.TextColor(fg), s.SingleLine(true))
	})
}

func (p *phone) libraryEmpty() {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingY(libraryEmptyPadding), s.Gap(apkGapSM)).Children(func() {
		ui.Icon(icons.Filled(iconLibrary)).Style(s.Width(stateIconSize), s.Height(stateIconSize), s.TextColor(secondary))
		ui.Text(p.tr(labelLibraryNoMatch)).Style(scaledFont(bodySize), s.LineHeight(apkLabelLine), s.TextColor(ink), s.FontWeight(s.Semibold))
		ui.Show(p.market.Get, func() {
			ui.Text(p.tr(labelLibraryHint)).Style(muted, s.LineHeight(apkSubtitleLine), s.TextAlign(s.Center))
			libraryPill(p.tr(labelLibraryBrowse), blueSoft, apkBadgeInk, pad, func() { p.tabs.Select(homeTab) }).Style(s.MarginTop(apkGapXS))
		}, func() {
			libraryPill(p.tr(labelLibraryAdd), blueSoft, apkBadgeInk, pad, p.addRepo)
		})
	})
}

func (p *phone) libraryTaskSummary(e *app.MobileEntry, r transferRow) string {
	var text string
	switch {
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
		if selecting.Get() {
			choose()
			return
		}
		p.manage(e)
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
		ui.Row().Style(flatRow).Children(func() {
			ui.Row().Style(line, flex, rowPress).Role(ui.RoleButton).Label(e.Repo).OnClick(show).OnLongPress(choose).Children(func() {
				ui.Image(func() ui.ImageSource { return resolve.Get().icon }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
				ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
					ui.Row().Style(line, s.Gap(apkGapXS)).Children(func() {
						ui.Text(func() string { return resolve.Get().name }).Style(appName, s.FontWeight(s.Semibold), s.LineHeight(historyTitleLine), s.Shrink(one))
						if update != emptyString && task == nil {
							historyBadge(p.tr(labelNewBadge), blueSoft, apkBadgeInk)
						}
					})
					if task != nil {
						ui.Text(func() string {
							return p.libraryTaskSummary(e, task.Get())
						}).Style(apkMetadata)
					} else {
						ui.Column().Style(s.Width(s.Fill)).Children(func() {
							ui.Text(summary).Style(apkMetadata, s.SingleLine(false))
							if update != emptyString {
								ui.Text(update).Style(apkMetadata, s.SingleLine(false), s.TextColor(blue))
							}
						})
					}
				})
			})
			ui.Show(selecting.Get, func() {
				checked := func() bool { return selected.Get()[e.ID] }
				iconButton(e.Repo, pill, choose).Selected(checked).Style(s.BorderWidth(one), s.BorderColor(blue), s.Checked(s.Background(blue))).Children(func() {
					ui.Show(checked, func() {
						ui.Icon(icons.Must(sortCheck)).Style(s.Width(pad), s.Height(pad), s.TextColor(onBlue), s.Enter(s.Scale(iconPressedScale), s.Opacity(first)), s.Exit(s.Scale(iconPressedScale), s.Opacity(first)), iconMotion)
					})
				})
			}, func() {
				switch {
				case task != nil:
					libraryPill(p.tr(labelSeeTask), panel, ink, gap, func() { p.taskPage(task, false) })
				case saved.ID != emptyString:
					p.installButton(context.Background(), saved, installLibrary)
				case e.AssetID != first && e.State == library.AndroidUpdate:
					libraryPill(p.tr(labelGetNew), blue, onBlue, gap, func() {
						p.libraryUpdate(e, resolve.Get())
					})
				default:
					libraryPill(p.tr(labelSeeVersions), panel, ink, gap, func() {
						if e.RepositoryID == first {
							show()
							return
						}
						p.details(resolve.Get())
					})
				}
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
		p.toastError(p.tr(labelChanged))
		return
	}
	pr.update = e
	p.details(pr)
}
