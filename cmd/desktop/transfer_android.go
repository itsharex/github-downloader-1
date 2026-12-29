package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	labelRecordsClearFailed   = "android_records_clear_failed"
	labelRecordsRefreshFailed = "android_records_refresh_failed"
	labelTransferShareFailed  = "android_transfer_share_failed"
	labelStartFailed          = "android_start_failed"
	labelCancelFailed         = "android_cancel_failed"
	labelCancelCleanup        = "android_cancel_cleanup"
	labelLibraryRefresh       = "android_library_refresh"
	labelLibraryFailed        = "android_library_failed"
	labelBatchFailed          = "android_batch_failed"
	labelTaskChanged          = "android_task_changed"
	labelCheckFailed          = "android_file_check_failed"
	reportInterval            = bytesPerKB * bytesPerKB
	savedFolder               = "Download/GitTrove/"
)

func (r transferRow) label(lang string) string {
	t := r.task
	key := labelResume
	switch {
	case r.saving():
		key = labelSaving
	case r.action == mt.NetworkWait:
		key = labelNetworkWait
		if r.ticket.WiFi {
			key = labelWaitWifi
		}
	case r.active():
		n := r.received()
		if n > first {
			if t.Resource.Size <= first {
				return fmt.Sprintf(locales.T(lang, labelReceived), n/bytesPerKB)
			}
			return fmt.Sprintf(locales.T(lang, labelProgress), n/bytesPerKB, t.Resource.Size/bytesPerKB)
		}
		key = labelWait
	case r.done():
		key = labelSaved
		if t.Verified() {
			key = labelDone
		}
	case t.State == downloader.StateCanceled:
		key = labelStopped
	case t.State == downloader.StateUnknown:
		key = labelUnknown
	case t.Media.Review || t.Media.Intent:
		key = labelCheckAgain
	case t.Error == downloader.ReasonPrivateCopy:
		key = labelDamaged
	case t.Error == downloader.ReasonSpace:
		key = labelSpace
	case t.State == downloader.StateFinalizing:
		key = labelSave
	case t.State == downloader.StateFailed:
		key = labelRetry
	}
	return locales.T(lang, key)
}

func (p *phone) send(event mt.Event) error {
	lang := p.app.Preferences().Language
	args := struct {
		mt.Event
		Channel, Preparing, PauseLabel, CancelLabel string
	}{event, locales.T(lang, labelChannel), locales.T(lang, labelPreparing), locales.T(lang, labelPause), locales.T(lang, labelCancel)}
	return mygo.Native(devicePlugin).Call(context.Background(), string(event.Action), args, nil)
}

func mediaCall(op downloader.MediaAction, target downloader.Publication) (downloader.MediaEntry, error) {
	var result downloader.MediaEntry
	args := struct {
		Action downloader.MediaAction
		Target downloader.Publication
	}{op, target}
	// Never abandon a native call that can return ownership of an open fd.
	err := mygo.Native(devicePlugin).Call(context.Background(), mediaMethod, args, &result)
	return result, err
}

func (p *phone) update(t downloader.Task, ticket mt.Ticket, action mt.Action) {
	r := transferRow{t, ticket, action}
	n := r.received()
	if !r.active() {
		delete(p.reported, t.ID)
	} else if action == mt.NetworkWait || r.saving() || action == mt.Progress && (p.reported[t.ID] == first || n-p.reported[t.ID] >= reportInterval) {
		p.reported[t.ID] = n
		p.failure(p.send(mt.Event{Ticket: ticket, Action: mt.Progress, Locked: r.saving() || t.Media.Intent, Text: r.label(p.app.Preferences().Language)}))
	}
	mygo.RunOnMain(func() {
		if action != mt.Progress {
			defer p.badge()
		}
		if r.done() && p.ready.Get() {
			p.reloadLibrary()
		}
		for _, row := range p.tasks.Get() {
			previous := row.Get()
			if previous.task.ID == t.ID {
				row.Set(r)
				if action == mt.Finish && (previous.active() || previous.saving()) && downloadsFailed.matches(r.stage()) {
					p.actionToast(t.Resource.URL, p.taskProblem(r, false))
				}
				return
			}
		}
		list := append(slices.Clone(p.tasks.Get()), ui.NewSignal(r))
		slices.SortStableFunc(list, func(a, b *ui.Signal[transferRow]) int { return b.Get().task.CreatedAt.Compare(a.Get().task.CreatedAt) })
		p.tasks.Set(list)
	})
}

func (p *phone) badge() {
	count := first
	for _, row := range p.tasks.Get() {
		if row.Get().active() {
			count++
		}
	}
	text := emptyString
	if count > first {
		text = strconv.Itoa(count)
	}
	p.activeCount.Set(text)
}

func (p *phone) notification(e mt.Event) {
	for _, row := range p.tasks.Get() {
		t := row.Get().ticket
		if t.Job != first && t.Job == e.Job && t.Execution == e.Execution && t.ID == e.ID && t.Generation == e.Generation {
			p.taskPage(row, e.Action == confirmCancel)
			return
		}
	}
}

// A clear can partially succeed. Reconcile tasks even on a write error, but
// never discard the last known saved packages if reading their history fails.
func (p *phone) prune(clearErr error, done func(bool)) {
	tasks := p.app.Downloads.Tasks()
	history, readErr := p.app.Downloads.SavedMedia(context.Background())
	mygo.RunOnMain(func() {
		if readErr == nil {
			p.history.Set(history)
		}
		p.tasks.Set(slices.DeleteFunc(slices.Clone(p.tasks.Get()), func(r *ui.Signal[transferRow]) bool {
			return !slices.ContainsFunc(tasks, func(t downloader.Task) bool { return t.ID == r.Get().task.ID })
		}))
		done(clearErr == nil)
		switch {
		case errors.Is(clearErr, downloader.ErrPublishing):
			p.actionError(p.tr(labelTaskChanged))
		case clearErr != nil:
			p.actionError(p.tr(labelRecordsClearFailed))
		case readErr != nil:
			p.actionError(p.tr(labelRecordsRefreshFailed))
		}
	})
}

func fileName(t downloader.Task) string {
	if t.State == downloader.StateCompleted && t.Media.Name != emptyString {
		return t.Media.Name
	}
	return mt.Selection(t).Name
}

func (p *phone) confirm(keep, yes func()) {
	ui.Shortcut(first, ui.KeyBack, keep)
	ui.Row().Style(line, sectionEntrance(first)).Children(func() {
		primary(p.tr(labelKeep)).OnClick(keep)
		button(p.tr(labelConfirm)).OnClick(yes)
	})
}

func (p *phone) beginTransfer(resource downloader.Resource) bool {
	if !p.transfers.begin(resource) {
		return false
	}
	p.clearActionError(resource.URL)
	return true
}

// Keep the last published snapshot until the controller commits the action.
func (p *phone) taskAction(r transferRow, done func(string), run func(context.Context) string) {
	if !p.beginTransfer(r.task.Resource) {
		done(p.tr(labelTaskChanged))
		return
	}
	p.post(func() {
		key := run(context.Background())
		mygo.RunOnMain(func() {
			delete(p.transfers, r.task.Resource)
			text := emptyString
			if key != emptyString {
				text = p.tr(key)
			}
			done(text)
		})
	})
}

func (p *phone) resumeTask(r transferRow, restart bool, done func(string)) {
	p.taskAction(r, done, func(bg context.Context) string {
		if err := p.app.CheckMobileTransfer(bg, r.task); err != nil {
			if errors.Is(err, app.ErrMarketDisabled) {
				return labelTransferDisabled
			}
			return labelTransferChanged
		}
		if err := p.controller.Resume(bg, r.task, p.savedMobile.WiFi, restart); err != nil {
			if restart || r.stage() != transferPaused {
				return labelRetryFailed
			}
			return labelResumeFailed
		}
		return emptyString
	})
}

func (p *phone) pauseTask(r transferRow, done func(string)) {
	if !r.active() || !r.cancelable() {
		done(p.tr(labelPauseFailed))
		return
	}
	p.taskAction(r, done, func(context.Context) string {
		if err := p.controller.Handle(mt.Event{Ticket: r.ticket, Action: mt.Pause}); err != nil {
			return labelPauseFailed
		}
		return emptyString
	})
}

func (p *phone) checkTask(r transferRow, end bool, done func(string)) {
	p.taskAction(r, done, func(bg context.Context) string {
		if err := p.controller.Check(bg, r.task, end); err != nil {
			return labelCheckFailed
		}
		return emptyString
	})
}

func (p *phone) downloadAgain(t downloader.Task, done func(string)) {
	p.taskAction(transferRow{task: t}, done, func(bg context.Context) string {
		if err := p.app.CheckMobileTransfer(bg, t); err != nil {
			return labelTransferChanged
		}
		if err := p.controller.Start(bg, mt.Selection(t), p.savedMobile.WiFi); err != nil {
			return labelStartFailed
		}
		return emptyString
	})
}

func (p *phone) taskPage(row *ui.Signal[transferRow], cancel bool) {
	p.inspect(p.tr(labelTaskDetails), func(ctx context.Context, w *mygo.Window) {
		shown := row.Get()
		feedback := p.actionFeedback(shown.task.Resource.URL)
		forgetting := ui.NewSignal(false)
		busy := func() bool { return feedback.busy() || forgetting.Get() }
		ask := ui.NewSignal(emptyString)
		request := func(key string) {
			if busy() || p.transfers.busy(row.Get().task.Resource) {
				return
			}
			shown = row.Get()
			ask.Set(key)
		}
		if cancel && shown.cancelable() {
			request(labelWarnCancel)
		}
		bg := context.Background()
		valid := func() bool {
			r := row.Get()
			return ask.Get() != emptyString && r.matchesConfirmation(shown) && (!r.task.Media.Intent || ask.Get() == labelWarnEnd)
		}
		ui.Watch(valid, func(ok, _ bool) {
			if !ok && ask.Get() != emptyString {
				ask.Set(emptyString)
				p.actionError(p.tr(labelTaskChanged))
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(pad)).Children(func() {
			ui.Column().Style(glassCard, s.Padding(pad), s.Gap(pad), s.Radius(pill)).Children(func() {
				p.taskHeader(row)
				ui.Show(valid, func() {
					ui.Text(func() string {
						switch ask.Get() {
						case labelWarnEnd:
							return fmt.Sprintf(p.tr(labelWarnEnd), fileName(shown.task), shown.task.Committed/bytesPerKB)
						case labelWarnCancel:
							return fmt.Sprintf(p.tr(labelWarnCancel), fileName(shown.task))
						default:
							return p.tr(ask.Get())
						}
					})
					p.confirm(func() { ask.Set(emptyString) }, func() {
						if !valid() {
							return
						}
						r, key := shown, ask.Get()
						ask.Set(emptyString)
						feedback.run(func(done func(string)) {
							switch key {
							case labelWarnEnd:
								p.checkTask(r, true, done)
							case labelWarnCancel:
								p.taskAction(r, done, func(ctx context.Context) string {
									if err := p.controller.Cancel(ctx, r.task, r.ticket); err != nil {
										if errors.Is(err, downloader.ErrCancelCleanup) {
											return labelCancelCleanup
										}
										return labelCancelFailed
									}
									return emptyString
								})
							case labelWarnRestart:
								p.resumeTask(r, true, done)
							case labelWarnAgain:
								p.downloadAgain(r.task, done)
							}
						})
					})
				}, func() {
					ui.Show(func() bool { return row.Get().done() }, func() {
						p.saved(ctx, row.Get().task, feedback)
					})
					ui.Show(func() bool {
						r := row.Get()
						return !r.done() && !r.saving() && r.task.State != downloader.StateCanceled
					}, func() {
						p.taskControls(row, request, feedback, busy)
					})
					ui.Show(func() bool { t := row.Get().task; return t.State == downloader.StateUnknown && !t.Media.Cleanup }, func() {
						button(p.tr(labelForget)).Disabled(busy).OnClick(func() {
							if busy() {
								return
							}
							t := row.Get().task
							forgetting.Set(true)
							p.post(func() {
								p.prune(p.controller.Forget(bg, t), func(cleared bool) {
									if ctx.Err() != nil {
										return
									}
									forgetting.Set(false)
									if cleared {
										p.closeDetail(w)
									}
								})
							})
						})
					})
				})
			})
			p.taskInformation(row)
		})
	})
}

func (p *phone) taskControls(row *ui.Signal[transferRow], request func(string), feedback *iconFeedback, busy func() bool) {
	var taps transferTaps
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		ui.Show(func() bool { return row.Get().task.Error != downloader.ReasonPrivateCopy }, func() {
			taskButton(func() string {
				r := row.Get()
				if r.active() {
					return p.tr(labelPause)
				}
				if downloadsFailed.matches(r.stage()) {
					return p.tr(labelRetryLoad)
				}
				return r.label(p.lang.Get())
			}, func() *ui.SVG {
				r := row.Get()
				if r.active() {
					return icons.Must(pauseIcon)
				}
				if r.stage() == transferPaused {
					return icons.Must(playIcon)
				}
				return icons.Must(retryIcon)
			}, blue, onBlue).Disabled(busy).OnClick(func() {
				r := row.Get()
				if !taps.accept(time.Now()) || p.transfers.busy(r.task.Resource) {
					return
				}

				if r.task.State == downloader.StateUnknown {
					request(labelWarnAgain)
					return
				}
				feedback.run(func(done func(string)) {
					switch {
					case r.active():
						p.pauseTask(r, done)
					case r.task.Media.Review || r.task.Media.Intent:
						p.checkTask(r, false, done)
					default:
						p.resumeTask(r, false, done)
					}
				})
			})
		})
		ui.Show(func() bool { r := row.Get(); return r.cancelable() || r.task.Media.Review && !r.saving() }, func() {
			taskButton(func() string {
				if row.Get().task.Media.Review {
					return p.tr(labelEnd)
				}
				return p.tr(labelTaskCancel)
			}, icons.Must(closeIcon), taskNeutral, ink).Disabled(busy).OnClick(func() {
				if row.Get().task.Media.Review {
					request(labelWarnEnd)
				} else {
					request(labelWarnCancel)
				}
			})
		})
	})
	ui.Show(func() bool {
		r := row.Get()
		return r.cancelable() && !r.active() && r.task.Committed > first && r.task.Error == network.ErrNoRange.Error()
	}, func() { button(p.tr(labelRestart)).Disabled(busy).OnClick(func() { request(labelWarnRestart) }) })
}

func (p *phone) saved(ctx context.Context, t downloader.Task, feedback *iconFeedback) {
	view := ui.Current()
	busy, missing := ui.NewSignal(false), ui.NewSignal(false)
	check := func(share bool) {
		if busy.Get() {
			return
		}
		busy.Set(true)

		go func() {
			err := p.app.Downloads.CheckSaved(ctx, t, share)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				switch {
				case errors.Is(err, downloader.ErrMediaMissing):
					missing.Set(true)
					p.actionError(p.tr(labelMissing))
				case share && err != nil && !errors.Is(err, downloader.ErrMediaUnclear):
					p.actionError(p.tr(labelTransferShareFailed))
				case err != nil:
					p.actionError(p.tr(labelUnclear))
				case !share:
					view.Toast(savedFolder + t.Media.Name)
				}
			})
		}()
	}
	ui.Show(missing.Get, func() {
		feedback.confirm = true
		title := func() string {
			switch feedback.transient() {
			case iconWorking:
				return p.tr(labelChecking)
			case iconConfirmed:
				return p.tr(labelQueued)
			default:
				return p.tr(labelAgain)
			}
		}
		detailPrimary(iconDownloads, title).Style(sectionEntrance(first)).Disabled(feedback.busy).OnClick(func() {
			p.clearActionError(installEvent)
			p.clearActionError(p.tr(labelMissing))
			feedback.run(func(done func(string)) { p.downloadAgain(t, done) })
		})
	}, func() {
		p.installAction(ctx, t, installDetail, missing)
		ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
			taskButton(p.tr(labelLocation), icons.Must(folderIcon), taskNeutral, ink).Disabled(busy.Get).OnClick(func() { check(false) })
			taskButton(p.tr(labelShare), icons.Must(shareSymbol), taskNeutral, ink).Disabled(busy.Get).OnClick(func() { check(true) })
		})
	})
}
