package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/downloads/{active,completed}-light.html
const (
	pauseIcon          = "pause"
	playIcon           = "play"
	retryIcon          = "refresh"
	downloadLogo       = 44
	downloadBar        = 6
	downloadTrackLight = "#E8EBF2"
	downloadTrackDark  = "#262B36"
	downloadOutline    = "#6B7280"
	downloadWarning    = "#8C5000"
	downloadError      = "#BA1A1A"
	downloadErrorDark  = "#FFB4AB"
	downloadRatio      = " / "
)

var (
	transferTrack = s.LightDark(s.Hex(downloadTrackLight), s.Hex(downloadTrackDark))
	transferAmber = s.LightDark(s.Hex(downloadWarning), s.Hex(detailWarningBg))
	transferRed   = s.LightDark(s.Hex(downloadError), s.Hex(downloadErrorDark))
	transferText  = s.Of(muted, s.LineHeight(apkSubtitleLine))
)

func (stage transferStage) color() s.Color {
	switch stage {
	case transferFailed, transferSaveFailed:
		return transferRed
	case transferWaiting, transferReview, transferUnknown:
		return transferAmber
	case transferSaving, transferCompleted:
		return successInk
	case transferRunning, transferVerifying:
		return blue
	default:
		return secondary
	}
}

var transferTitles = map[transferStage]string{
	transferQueued: labelWait, transferRunning: labelTaskDownloading, transferPaused: labelPaused,
	transferWaiting: labelTaskWaiting, transferVerifying: labelTaskVerifying, transferSaving: labelTaskSaving,
	transferFailed: labelTaskFailed, transferSaveFailed: labelTaskSaveFailed, transferReview: labelTaskReview,
	transferUnknown: labelTaskUncertain, transferCompleted: labelCompleted, transferCanceled: labelStopped,
}

func (p *phone) downloads() {
	done := ui.NewSignal(false)
	rows := func(completed bool) []*ui.Signal[transferRow] {
		var out []*ui.Signal[transferRow]
		for _, row := range p.tasks.Get() {
			r := row.Get()
			if r.task.State != downloader.StateCanceled && r.task.State != downloader.StateUnknown && r.done() == completed {
				out = append(out, row)
			}
		}
		return out
	}
	visible := ui.NewMemoFunc(func() []*ui.Signal[transferRow] { return rows(done.Get()) }, slices.Equal[[]*ui.Signal[transferRow]])
	ui.Column().Style(s.Width(s.Fill), s.Position(s.Sticky), s.Top(first), s.Background(canvas), s.MarginTop(-smallGap), s.MarginBottom(apkGapXS-gap)).Children(func() {
		ui.Row().Style(line, s.MinHeight(libraryBarHeight), s.PaddingTop(apkGapXS)).Children(func() {
			ui.Text(p.tr(labelTransfers)).Style(flex, scaledFont(titleSize), s.LineHeight(apkTitleLine), s.FontWeight(s.Semibold), s.TextColor(ink))
			p.tool(gearIcon, labelTransferOptions, p.settings)
		})
		ui.Row().Style(s.Width(s.Fill)).Role(ui.RoleTabList).Label(p.tr(labelTransfers)).Children(func() {
			for _, group := range []string{labelActiveGroup, labelCompleted} {
				finished := group == labelCompleted
				selected := func() bool { return done.Get() == finished }
				color := func() s.Color {
					if selected() {
						return blue
					}
					return secondary
				}
				ui.Column().Style(flex, s.Align(s.Center), s.Background(canvas), rowPress).Role(ui.RoleTab).Label(p.tr(group)).AccessSelected(selected).OnClick(func() { done.Set(finished) }).Children(func() {
					ui.Text(func() string { return countText(p.tr(group), len(rows(finished))) }).Style(scaledFont(bodySize), s.FontWeight(s.Medium), s.LineHeight(apkLabelLine), s.TextColor(color), s.PaddingY(gap))
					ui.Row().Style(s.Width(s.Fill), s.Height(twoLines), s.Background(func() s.Color {
						if selected() {
							return blue
						}
						return canvas
					}))
				})
			}
		})
		ui.Row().Style(s.MarginX(-pad), s.Height(hairline), s.Background(rule))
	})
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool {
			return len(visible.Get()) == first && (done.Get() || !slices.ContainsFunc(p.tasks.Get(), func(r *ui.Signal[transferRow]) bool { return r.Get().stage() == transferUnknown }))
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.PaddingY(pill), s.Gap(apkGapSM)).Children(func() {
				ui.Icon(icons.Must(iconDownloads)).Style(s.Width(stateIconSize), s.Height(stateIconSize), s.TextColor(secondary))
				ui.Text(func() string {
					if done.Get() {
						return p.tr(labelTaskEmptyDone)
					}
					return p.tr(labelNoTasks)
				}).Style(detailBody, s.FontWeight(s.Semibold), s.TextColor(ink))
			})
		})
		ui.For(visible.Get, func(row *ui.Signal[transferRow]) *ui.Signal[transferRow] { return row }, func(row *ui.Signal[transferRow]) {
			ui.Show(func() bool { list := visible.Get(); return len(list) > first && list[first] != row }, divider)
			p.downloadRow(row)
		})
		ui.Show(done.Get, func() {
			ui.Show(func() bool { return len(visible.Get()) > first }, func() {
				clear := ui.NewSignal(false)
				ui.Show(clear.Get, func() {
					ui.Column().Style(card, s.Gap(gap)).Children(func() {
						ui.Text(p.tr(labelWarnClear)).Style(detailBody)
						p.confirm(func() { clear.Set(false) }, func() {
							clear.Set(false)
							p.post(func() { p.prune(p.app.Downloads.ClearCompleted(context.Background())) })
						})
					})
				}, func() {
					ui.Row().Style(line, s.Justify(s.Center), s.MinHeight(touch)).Role(ui.RoleButton).Label(p.tr(labelClear)).OnClick(func() { clear.Set(true) }).Children(func() {
						ui.Text(p.tr(labelClear)).Style(transferText)
					})
				})
			})
		}, func() {
			// A publication with no known result is neither active nor completed.
			ui.For(func() []*ui.Signal[transferRow] {
				return slices.DeleteFunc(slices.Clone(p.tasks.Get()), func(r *ui.Signal[transferRow]) bool { return r.Get().stage() != transferUnknown })
			}, func(r *ui.Signal[transferRow]) *ui.Signal[transferRow] { return r }, func(row *ui.Signal[transferRow]) {
				divider()
				p.downloadRow(row)
			})
		})
	})
}

func (p *phone) taskProject(t downloader.Task) project {
	for _, item := range p.catalog.Get().entries {
		if t.Resource.RepositoryID != first && item.project.id == t.Resource.RepositoryID {
			return item.project
		}
	}
	return project{name: projectLabel(t.Resource.Owner+sep+t.Resource.Repo, t.Resource.Repo), icon: icons.Must(iconDownloads)}
}

func (p *phone) downloadRow(row *ui.Signal[transferRow]) {
	open := func() { p.taskPage(row, false) }
	t := row.Get().task
	project := ui.NewMemo(func() project { return p.taskProject(t) })
	ui.Row().Style(line, s.PaddingY(gap)).Children(func() {
		ui.Row().Style(line, flex, rowPress).Role(ui.RoleButton).Label(func() string { return fileName(row.Get().task) }).OnClick(open).Children(func() {
			ui.Image(func() ui.ImageSource { return project.Get().icon }).Style(s.Width(downloadLogo), s.Height(downloadLogo), s.Radius(gap))
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Row().Style(line, s.Gap(apkGapXS)).Children(func() {
					ui.Text(func() string { return project.Get().name }).Style(detailSectionTitle, s.Shrink(one))
					ui.Show(func() bool { return row.Get().done() }, func() { historyBadge(p.tr(labelCompleted), successTint, successInk) }, func() {
						ui.Row().Style(flex)
						ui.Text(func() string {
							r := row.Get()
							if r.stage() == transferRunning && r.task.BytesPerSecond > first {
								return p.taskRate(r)
							}
							return p.tr(transferTitles[r.stage()])
						}).Style(apkMetadata, s.TextColor(func() s.Color { return row.Get().stage().color() }))
					})
				})
				ui.Text(func() string { return fileName(row.Get().task) }).Style(apkMetadata)
				ui.DynamicOn(func() transferStage { return row.Get().stage() }, func(stage transferStage) {
					switch stage {
					case transferCompleted:
						p.completedSummary(row.Get().task)
					case transferFailed, transferSaveFailed, transferReview, transferUnknown:
						ui.Text(func() string { return p.taskProblem(row.Get(), true) }).Style(transferText, s.TextColor(stage.color()))
					default:
						taskProgress(row, downloadBar)
						ui.Row().Style(line, s.Gap(apkGapXS)).Children(func() {
							color := secondary
							if stage == transferRunning {
								color = blue
							}
							ui.Text(func() string { return p.taskAmount(row.Get()) }).Style(apkMetadata, flex, s.TextColor(color))
							if stage != transferVerifying && stage != transferSaving {
								ui.Text(func() string { return row.Get().percent() }).Style(apkMetadata)
							}
						})
					}
				})
			})
		})
		feedback := p.actionFeedback(t.Resource.URL)
		var taps transferTaps
		control := func(pause bool) {
			r := row.Get()
			if !taps.accept(time.Now()) || p.transfers.busy(r.task.Resource) || pause != r.active() || !r.cancelable() {
				return
			}
			feedback.run(func(done func(string)) {
				if pause {
					p.pauseTask(r, done)
				} else {
					p.resumeTask(r, false, done)
				}
			})
		}
		ui.DynamicOn(feedback.transient, func(phase iconPhase) {
			if phase != iconReady {
				const slop = (touch - toolSize) / twoLines
				ui.Box().Style(s.Width(toolSize), s.Height(toolSize), s.Radius(pill), s.Background(panel), s.Align(s.Center), s.Justify(s.Center), s.HitSlopX(slop), s.HitSlopY(slop)).OnPress(func(down bool) {
					if down {
						taps.accept(time.Now())
					}
				}).Children(func() {
					feedbackGlyph(titleSize, phase, nil)
				})
				return
			}
			ui.DynamicOn(func() transferStage { return row.Get().stage() }, func(stage transferStage) {
				t := row.Get().task
				switch stage {
				case transferCompleted:
					if assetmatch.StandaloneAPK(github.Asset{Name: t.Media.OriginalName}, t.Resource.Repo, t.Resource.Tag) {
						p.installButton(context.Background(), t, installCompact)
					} else {
						libraryPill(p.tr(labelFile), panel, ink, gap, open)
					}
				case transferSaving, transferVerifying, transferCanceled:
				case transferReview, transferUnknown:
					p.transferTool(chevron, labelOpen, panel, secondary, open)
				case transferWaiting:
					p.transferTool(playIcon, labelOpen, panel, ink, open)
				case transferFailed, transferSaveFailed, transferPaused:
					if t.Error == downloader.ReasonPrivateCopy || t.Error == network.ErrNoRange.Error() {
						p.transferTool(chevron, labelOpen, panel, secondary, open)
						return
					}
					resume := func() { control(false) }
					if stage == transferPaused {
						p.transferTool(playIcon, labelResume, blueSoft, apkBadgeInk, resume)
					} else {
						p.transferTool(retryIcon, labelRetryLoad, s.LightDark(s.Hex(errorDay), s.Hex(errorNight)), s.LightDark(s.Hex(errorInkDay), s.Hex(errorInkNight)), resume)
					}
				default:
					if row.Get().active() {
						p.transferTool(pauseIcon, labelPause, panel, ink, func() { control(true) })
					} else {
						p.transferTool(playIcon, labelOpen, blueSoft, apkBadgeInk, open)
					}
				}
			})
		})
	})
}

func (p *phone) transferTool(icon, key string, bg, fg s.Color, action func()) {
	iconButton(p.tr(key), toolSize, action).Style(s.Background(bg)).Children(func() { iconGlyph(icon, titleSize, fg) })
}

func taskProgress(row *ui.Signal[transferRow], height float32) {
	ui.Show(func() bool { return row.Get().task.Resource.Size > first }, func() {
		ui.ProgressBar(func() float64 { return row.Get().fraction() }).Style(s.Width(s.Fill), s.Height(height), s.Radius(pill), s.Background(transferTrack), s.TextColor(func() s.Color {
			stage := row.Get().stage()
			if stage == transferPaused {
				return s.Hex(downloadOutline)
			}
			return stage.color()
		}))
	})
}

func (p *phone) taskRate(r transferRow) string {
	if r.task.BytesPerSecond <= first {
		return emptyString
	}
	return fmt.Sprintf(p.tr(labelTaskRate), p.attachmentSize(r.task.BytesPerSecond))
}

func (p *phone) taskAmount(r transferRow) string {
	amount := p.attachmentSize(r.received())
	if r.stage() == transferVerifying {
		return amount + historySpacing + p.tr(labelTaskVerifyingHint)
	}
	if r.stage() == transferSaving {
		return amount + historySpacing + p.tr(labelTaskSavingHint)
	}
	if r.task.Resource.Size > first {
		amount += downloadRatio + p.attachmentSize(r.task.Resource.Size)
	}
	switch r.stage() {
	case transferRunning:
		return p.tr(labelLibraryDownloading) + historySpacing + amount
	case transferWaiting:
		if r.ticket.WiFi {
			return p.tr(labelTaskWaitWifi) + historySpacing + amount
		}
	}
	return amount
}

func (p *phone) completedSummary(t downloader.Task) {
	now := ui.NewSignal(time.Now())
	if d := time.Until(t.CompletedAt.Add(time.Minute)); d > first {
		ui.OnCleanup(ui.Current().After(d, func() { now.Set(time.Now()) }))
	}
	ui.Text(func() string {
		fields := []string{p.attachmentSize(t.Committed)}
		if date := completedTime(p.lang.Get(), t.CompletedAt, now.Get()); date != emptyString {
			fields = append(fields, date)
		}
		if installed := p.shelf.Get().installed[t.ID].Version; installed != emptyString {
			fields = append(fields, fmt.Sprintf(p.tr(labelLibraryInstalled), installed))
		}
		return strings.Join(fields, historySpacing)
	}).Style(transferText)
}
