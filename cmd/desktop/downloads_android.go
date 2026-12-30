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

// docs/design/android/downloads/{manager,empty}-light.html
const (
	pauseIcon          = "pause"
	playIcon           = "play"
	retryIcon          = "refresh"
	downloadLogo       = 44
	downloadBar        = 6
	progressStep       = 200 * time.Millisecond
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

const (
	downloadTitle   = "android_download_manager"
	downloadCount   = "android_download_active"
	downloadFailure = "android_download_failed"
	downloadEmpty   = "android_download_empty"
	downloadIntro   = "android_download_intro"
	downloadBrowse  = "android_download_browse"
	downloadIdle    = "android_download_idle"
	downloadClean   = "android_download_clean"
)

func (p *phone) downloads() {
	selected := ui.NewSignal(downloadsAll)
	rows := func(filter downloadFilter) []*ui.Signal[transferRow] {
		var out []*ui.Signal[transferRow]
		for _, row := range p.tasks.Get() {
			if filter.matches(row.Get().stage()) {
				out = append(out, row)
			}
		}
		return out
	}
	empty := ui.NewMemo(func() bool {
		for _, row := range p.tasks.Get() {
			if downloadsAll.matches(row.Get().stage()) {
				return false
			}
		}
		return true
	})
	// The empty manager has only Active and Completed. The first task
	// should be visible even if it immediately fails or needs review.
	ui.Watch(empty.Get, func(bool, bool) { selected.Set(downloadsAll) })
	current := func() downloadFilter { return selected.Get().displayed(empty.Get()) }
	visible := ui.NewMemoFunc(func() []*ui.Signal[transferRow] { return rows(current()) }, slices.Equal[[]*ui.Signal[transferRow]])
	transferring := ui.NewMemo(func() int {
		count := first
		for _, row := range p.tasks.Get() {
			if row.Get().stage() == transferRunning {
				count++
			}
		}
		return count
	})
	listHeader(p.tr(downloadTitle), nil, func() {
		ui.Text(func() string { return fmt.Sprintf(p.tr(downloadCount), transferring.Get()) }).ContentTransition(resultChange).Style(muted, s.TextColor(blue), s.Shrink(one))
	}, func() {
		rail(listFilterGap, func() {
			for _, option := range []struct {
				filter downloadFilter
				label  string
			}{{downloadsAll, labelAllApps}, {downloadsActive, labelActiveGroup}, {downloadsDone, labelCompleted}, {downloadsFailed, downloadFailure}} {
				ui.Show(func() bool { return option.filter.available(empty.Get()) }, func() {
					filterChip(func() string {
						title := p.tr(option.label)
						if option.filter == downloadsAll {
							return title
						}
						return countText(title, len(rows(option.filter)))
					}, func() bool { return current() == option.filter }, func() { selected.Set(option.filter) })
				})
			}
		})
	})
	ui.Show(func() bool { return len(visible.Get()) == first }, func() {
		ui.DynamicOn(empty.Get, func(noTasks bool) {
			ui.DynamicOn(current, func(filter downloadFilter) {
				if filter == downloadsDone && noTasks {
					glassEmpty(iconDownloads, p.tr(labelTaskEmptyDone), emptyString, p.tr(labelActiveGroup), func() { selected.Set(downloadsActive) })
					return
				}
				if filter != downloadsAll && !noTasks {
					empty := map[downloadFilter]string{downloadsActive: downloadIdle, downloadsDone: labelTaskEmptyDone, downloadsFailed: downloadClean}
					glassEmpty(iconDownloads, p.tr(empty[filter]), emptyString, p.tr(labelAllApps), func() { selected.Set(downloadsAll) })
					return
				}
				ui.Show(p.market.Get, func() {
					p.emptyStore(iconDownloads, downloadEmpty, downloadIntro, downloadBrowse)
				}, func() {
					glassEmpty(iconDownloads, p.tr(downloadEmpty), emptyString, p.tr(labelLibrary), func() { p.selectTab(libraryTab) })
				})
			})
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(gap)).Children(func() {
		ui.For(visible.Get, func(row *ui.Signal[transferRow]) *ui.Signal[transferRow] { return row }, p.downloadRow)
		ui.Show(func() bool { return selected.Get() == downloadsDone && len(visible.Get()) > first }, func() {
			clear, clearing := ui.NewSignal(false), ui.NewSignal(false)
			ui.Show(clear.Get, func() {
				ui.Column().Style(glassCard, s.Padding(pad), s.Gap(gap)).Children(func() {
					ui.Text(p.tr(labelWarnClear)).Style(detailBody)
					p.confirm(func() { clear.Set(false) }, func() {
						clearing.Set(true)
						clear.Set(false)
						p.post(func() {
							p.prune(p.app.Downloads.ClearCompleted(context.Background()), func(bool) { clearing.Set(false) })
						})
					})
				})
			}, func() {
				ui.Row().Style(line, rowPress, s.Justify(s.Center), s.MinHeight(touch)).Role(ui.RoleButton).Label(p.tr(labelClear)).Disabled(clearing.Get).OnClick(func() { clear.Set(true) }).Children(func() {
					ui.Show(clearing.Get, func() { loadingIndicator(pad) }, func() { ui.Text(p.tr(labelClear)).Style(transferText) })
				})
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
	return project{query: github.Query{Owner: t.Resource.Owner, Repo: t.Resource.Repo}, id: t.Resource.RepositoryID, name: projectLabel(t.Resource.Owner+sep+t.Resource.Repo, t.Resource.Repo), icon: icons.Must(iconDownloads)}
}

func (p *phone) taskBadge(row *ui.Signal[transferRow]) {
	ui.DynamicOn(func() transferStage { return row.Get().stage() }, func(stage transferStage) {
		fg := stage.color()
		bg := fg.Alpha(pressTint)
		if stage == transferCompleted {
			bg = successTint
		}
		ui.Box().Style(sectionEntrance(first)).Children(func() { historyBadge(p.tr(transferTitles[stage]), bg, fg) })
	})
}

func (p *phone) downloadRow(row *ui.Signal[transferRow]) {
	open := func() { p.taskPage(row, false) }
	t := row.Get().task
	project := ui.NewMemo(func() project { return p.taskProject(t) })
	ui.Column().Style(glassCard, s.Padding(listInset), s.Gap(gap)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(gap), rowPress).Role(ui.RoleButton).Label(func() string { return fileName(row.Get().task) }).OnClick(open).Children(func() {
			ui.Row().Style(line).Children(func() {
				ui.Image(func() ui.ImageSource { return project.Get().image() }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
				ui.Column().Style(listIdentity).Children(func() {
					ui.Text(func() string { return project.Get().name }).Style(appName).TruncateMiddle()
					ui.Text(func() string {
						return strings.TrimSpace(row.Get().task.Resource.Tag + historySpacing + fileName(row.Get().task))
					}).Style(apkMetadata, s.SingleLine(true)).TruncateMiddle()
				})
				p.taskBadge(row)
			})
			ui.Show(func() bool { return downloadsActive.matches(row.Get().stage()) }, func() {
				taskProgress(row, downloadBar)
				p.taskStats(row)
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
		ui.DynamicOn(func() transferStage { return row.Get().stage() }, func(stage transferStage) {
			if stage == transferSaving || stage == transferVerifying || stage == transferCanceled {
				return
			}
			divider()
			ui.Row().Style(line, s.Gap(apkGapSM), sectionEntrance(first)).Children(func() {
				ui.Column().Style(flex).Children(func() {
					switch stage {
					case transferCompleted:
						p.completedSummary(row.Get().task)
					case transferFailed, transferSaveFailed, transferReview, transferUnknown:
						ui.Text(func() string { return p.taskProblem(row.Get(), true) }).Style(transferText, s.TextColor(stage.color()))
					default:
						ui.Show(func() bool { return row.Get().cancelable() }, func() {
							libraryPill(p.tr(labelTaskCancel), panel, secondary, gap, func() { p.taskPage(row, true) }).Style(s.AlignSelf(s.End)).Disabled(feedback.busy)
						})
					}
				})
				// Keep the button in layout during the request. Replacing it with
				// a narrow spinner would reflow the error text and move nearby rows.
				action := func(key string, bg, fg s.Color, pause bool) {
					ui.Box().Style(s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						libraryPill(p.tr(key), bg, fg, gap, func() { control(pause) }).Disabled(feedback.busy).Style(s.Disabled(s.Opacity(first)))
						ui.Show(feedback.busy, func() {
							ui.Box().Style(s.Position(s.Absolute)).Children(func() { loadingIndicator(titleSize) })
						})
					})
				}
				t := row.Get().task
				switch stage {
				case transferCompleted:
					if assetmatch.StandaloneAPK(github.Asset{Name: t.Media.OriginalName}, t.Resource.Repo, t.Resource.Tag) {
						p.installButton(context.Background(), t, installCompact)
					} else {
						libraryPill(p.tr(labelFile), panel, ink, gap, open)
					}
				case transferWaiting, transferReview, transferUnknown:
					libraryPill(p.tr(labelOpen), panel, ink, gap, open)
				case transferFailed, transferSaveFailed, transferPaused:
					switch {
					case t.Error == downloader.ReasonPrivateCopy || t.Error == network.ErrNoRange.Error():
						libraryPill(p.tr(labelOpen), panel, ink, gap, open)
					case stage == transferPaused:
						action(labelResume, blueSoft, blue, false)
					default:
						action(labelRetryLoad, blue, onBlue, false)
					}
				default:
					if row.Get().active() {
						action(labelPause, blueSoft, blue, true)
					} else {
						libraryPill(p.tr(labelOpen), panel, ink, gap, open)
					}
				}
			})
		})
	})
}

func (p *phone) taskStats(row *ui.Signal[transferRow]) {
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		ui.Text(func() string { return row.Get().percent() }).Style(transferText, s.FontWeight(s.Semibold), s.TextColor(func() s.Color { return row.Get().stage().color() }))
		ui.Text(func() string { return p.taskAmount(row.Get()) }).Style(transferText, flex)
		ui.Show(func() bool { return row.Get().stage() == transferRunning && row.Get().task.BytesPerSecond > first }, func() {
			ui.Text(func() string { return p.taskRate(row.Get()) }).Style(transferText, s.TextColor(blue), s.FontWeight(s.Semibold))
		})
	})
}

func taskProgress(row *ui.Signal[transferRow], height float32) {
	ui.Show(func() bool { return row.Get().task.Resource.Size > first }, func() {
		view := ui.Current()
		value := func() float32 { return float32(row.Get().fraction()) }
		progress := ui.NewAnimated(value(), ui.Animation{Duration: progressStep, Ease: ui.Linear})
		ui.Watch(value, func(next, previous float32) {
			if view.Preferences().ReduceMotion || next < previous || row.Peek().stage() != transferRunning {
				progress.Jump(next)
			} else {
				progress.Set(next)
			}
		})
		ui.ProgressBar(func() float64 { return float64(progress.Get()) }).Style(s.Width(s.Fill), s.Height(height), s.Radius(pill), s.Background(transferTrack), s.TextColor(func() s.Color {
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
