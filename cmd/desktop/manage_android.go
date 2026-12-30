package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const manageRemoveIcon = "delete-bin"

func (p *phone) manage(e *app.MobileEntry) {
	path := strings.ToLower(e.Repo)
	db := p.app.Store
	current := func() *app.MobileEntry {
		for _, row := range p.shelf.Get().rows {
			if row.ID == e.ID && row.AddedAt.Equal(e.AddedAt) {
				return row
			}
		}
		return e
	}
	p.projectPage(func(ctx context.Context) {
		p.pinAction(ctx, current)
		p.shareAction(repoRoot + e.Repo)
	}, func(ctx context.Context, w *mygo.Window) {
		busy := ui.NewSignal(false)
		remove := ui.NewSignal(false)
		commit := func(fn func() error, closeAfter bool) {
			if ctx.Err() != nil || busy.Get() || !p.beginLibraryEdit(path) {
				return
			}
			busy.Set(true)
			p.saveLibraryEntry(path, fn, func(problem string) {
				busy.Set(false)
				if problem != emptyString {
					p.actionToast(path, problem)
					return
				}
				if ctx.Err() == nil && closeAfter {
					p.closeDetail(w)
				}
			})
		}
		change := func(fn func() error) { commit(fn, false) }
		ui.Column().Style(s.Width(s.Fill), s.Gap(pad)).Children(func() {
			pr := p.libraryProject(e)
			detailHeader(pr, pr.name, ui.NewSignalFunc(github.Repository{Stars: pr.starCount()}, nil))
			confirmed, done := confirmation(p.checking)
			ui.DynamicOn(current, func(row *app.MobileEntry) {
				p.entryInfo(row, confirmed, done)
				p.managementRows(ctx, row, busy, change)
				if len(row.History) > first {
					p.downloadHistory(ctx, row, busy, change)
				}
			})
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.Show(remove.Get, func() {
					ui.Column().Style(card, s.Gap(gap)).Children(func() {
						ui.Text(p.tr(labelWarnRemove)).Style(detailBody)
						p.confirm(func() { remove.Set(false) }, func() { commit(func() error { return db.RemoveEntry(ctx, e.ID) }, true) })
					})
				}, func() {
					ui.Row().Style(line, rowPress, s.MinHeight(touch), s.Justify(s.Center), s.Gap(apkGapSM)).Role(ui.RoleButton).Label(p.tr(labelRemoveApp)).Disabled(busy.Get).OnClick(func() { remove.Set(true) }).Children(func() {
						iconGlyph(manageRemoveIcon, titleSize, transferRed)
						ui.Text(p.tr(labelRemoveApp)).Style(detailBody, s.TextColor(transferRed), s.FontWeight(s.Medium))
					})
				})
			})
		})
	})
}

func (p *phone) managementRows(ctx context.Context, row *app.MobileEntry, busy *ui.Signal[bool], change func(func() error)) {
	db := p.app.Store
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		divider()
		if row.RepositoryID != first {
			action := labelTrack
			if row.Tracking {
				action = labelStopTrack
			}
			ui.Row().Style(line, rowPress, s.MinHeight(touch)).Role(ui.RoleButton).Label(p.tr(action)).AccessSelected(row.Tracking).Disabled(busy.Get).OnClick(func() {
				change(func() error { return db.SetTracking(ctx, row.ID, !row.Tracking) })
			}).Children(func() {
				iconGlyph(notifyIcon, titleSize, secondary)
				ui.Text(p.tr(labelTracking)).Style(detailBody, flex, s.TextColor(ink))
				settingCheck(ui.NewSignal(row.Tracking))
			})
			divider()
		}
		p.mobileControls(ctx, row, change, busy)
		ui.Row().Style(line, rowPress, s.MinHeight(touch)).Role(ui.RoleButton).Label(p.tr(labelMoveCategory)).Disabled(busy.Get).OnClick(func() {
			p.chooseCategory(labelMoveCategory, false, func(c store.Category) {
				if c.ID != row.CategoryID {
					change(func() error {
						return db.MoveApps(ctx, []store.CategoryMove{{EntryID: row.ID, From: row.CategoryID, To: c.ID}})
					})
				}
			})
		}).Children(func() {
			iconGlyph(folderIcon, titleSize, secondary)
			ui.Text(p.tr(labelMoveCategory)).Style(detailBody, s.TextColor(ink))
			ui.Box().Style(flex)
			category := p.tr(labelNoCategory)
			for _, c := range p.shelf.Get().categories {
				if row.CategoryID == c.ID {
					category = c.Name
					break
				}
			}
			ui.Text(category).Style(muted, s.SingleLine(true), s.Shrink(one)).TruncateMiddle()
			iconGlyph(chevron, titleSize, secondary)
		})
		divider()
	})
}

func (p *phone) entryInfo(e *app.MobileEntry, confirmed func() bool, done func()) {
	if e.RepositoryID == first || !e.Tracking {
		return
	}
	ui.Column().Style(glassCard, s.Padding(pad), s.Gap(gap)).Children(func() {
		tag, base, latest := managementVersions(e)
		ui.Row().Style(line, s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
			if tag != emptyString {
				ui.Text(tag).Style(detailSectionTitle, s.Shrink(one)).TruncateMiddle()
			}
			status := p.tr(versionLabels[e.State])
			switch {
			case e.State == library.AndroidCurrent:
				if tag != emptyString && tag == e.Base && tag == e.Latest {
					status = p.tr(labelLatestDownloaded)
				}
				historyBadge(status, successTint, successInk)
			case e.State == library.AndroidUpdate:
				historyBadge(p.tr(labelNewBadge), blueSoft, apkBadgeInk)
			default:
				ui.Text(status).Style(detailBody)
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
			info := func(key, value string) {
				ui.Row().Style(line).Children(func() {
					ui.Text(p.tr(key)).Style(muted)
					ui.Text(value).Style(muted, flex, s.TextAlign(s.End))
				})
			}
			if base != emptyString {
				info(labelBase, base)
			}
			if latest != emptyString {
				info(labelLatest, latest)
			}
			installed := p.tr(labelUndetermined)
			for _, h := range e.History {
				if pkg, ok := p.shelf.Get().installed[h.TaskID]; ok && (e.Rule.Learned == emptyString || h.TargetVariant == e.Rule.Variant) {
					installed = fmt.Sprintf(packageFormat, pkg.Package, pkg.Version, pkg.Code)
					break
				}
			}
			info(labelInstalled, installed)
			if !e.Success.IsZero() {
				info(labelLastCheck, e.Success.Local().Format(checkFormat))
			}
			if e.Problem != emptyString && !e.Due.IsZero() {
				info(labelRetryTime, e.Due.Local().Format(checkFormat))
			}
		})
		detailPrimary(detailRefreshIcon, func() string {
			if p.checking.Get() {
				return p.tr(labelChecking)
			}
			if confirmed() {
				return p.tr(labelCheckSuccess)
			}
			return p.tr(labelCheckVersion)
		}).Disabled(p.checking.Get).OnClick(func() {
			if !p.checking.Get() {
				p.checkLibrary(e.ID, true, done)
			}
		})
	})
}

func (p *phone) downloadHistory(ctx context.Context, e *app.MobileEntry, busy *ui.Signal[bool], change func(func() error)) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Text(p.tr(labelDownloadHistory)).Style(detailSectionTitle, s.MarginBottom(apkGapXS))
		for _, h := range e.History {
			name := h.DisplayName
			if name == emptyString {
				name = h.OriginalName
			}
			row := ui.Row().Style(line, s.PaddingY(gap))
			canOpen := false
			for _, t := range p.history.Get()[h.OriginalURL] {
				if t.ID == h.TaskID {
					canOpen = true
					row.Style(rowPress).Role(ui.RoleButton).Label(p.tr(labelFile) + space + name).OnClick(func() {
						p.taskPage(ui.NewSignal(transferRow{task: t, action: mt.Finish}), false)
					})
					break
				}
			}
			row.Children(func() {
				ui.Row().Style(s.Width(toolSize), s.Height(toolSize), s.Radius(gap), s.Background(blueSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					iconGlyph(attachmentIcon, iconSide, blue)
				})
				ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
					ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
						ui.Text(h.Tag).Style(detailBody, s.TextColor(ink), s.FontWeight(s.Semibold), s.SingleLine(true), s.Shrink(one)).TruncateMiddle()
						if h.Size > first {
							ui.Text(p.attachmentSize(h.Size)).Style(apkMetadata)
						}
						ui.Box().Style(flex)
						ui.Text(h.CompletedAt.Local().Format(checkFormat)).Style(muted)
					})
					ui.Text(name).Style(apkMetadata, s.SingleLine(true)).TruncateMiddle()
				})
				if canOpen {
					iconGlyph(chevron, titleSize, secondary)
				}
			})
			if h.AssetID == first {
				ui.Text(p.tr(labelPendingProof) + space + h.OriginalURL).Style(muted)
				p.detailRow(shieldIcon, labelProof, emptyString, nil, func() {
					change(func() error { return p.app.ProveMobile(ctx, e.Entry, h) })
				}).Disabled(busy.Get)
			} else {
				divider()
			}
		}
	})
}

// Publish the new controls only after the shelf reflects the write.
func (p *phone) saveLibraryEntry(path string, fn func() error, done func(string)) {
	go func() {
		err := fn()
		mygo.RunOnMain(func() {
			if err != nil {
				delete(p.libraryEdits, path)
				done(p.tr(labelLibraryFailed))
				return
			}
			p.libraryEdits[path] = func(loaded bool) {
				if !loaded {
					done(p.tr(labelLibraryRefresh))
					return
				}
				done(emptyString)
			}
			p.reloadLibrary()
		})
	}()
}

func (p *phone) pinAction(ctx context.Context, current func() *app.MobileEntry) {
	path := strings.ToLower(current().Repo)
	mark := p.actionFeedback(path)
	pinned := func() bool { return current().Pinned }
	label := func() string {
		if pinned() {
			return p.tr(shelfUnpin)
		}
		return p.tr(shelfPin)
	}
	iconButton(label, toolSize, func() {
		if ctx.Err() != nil || mark.busy() || mark.closed || !p.beginLibraryEdit(path) {
			return
		}
		id, next := current().ID, !pinned()
		mark.run(func(done func(string)) {
			p.saveLibraryEntry(path, func() error { return p.app.Store.SetPinned(ctx, id, next) }, done)
		})
	}).Disabled(mark.busy).AccessSelected(pinned).Children(func() {
		ui.DynamicOn(mark.transient, func(phase iconPhase) {
			feedbackGlyph(iconSide, phase, func() {
				ui.Show(pinned, func() {
					ui.Icon(icons.Filled(shelfPinIcon)).Style(s.Width(iconSide), s.Height(iconSide), s.TextColor(transferAmber))
				}, func() { iconGlyph(shelfPinIcon, iconSide, secondary) })
			})
		})
	})
}
