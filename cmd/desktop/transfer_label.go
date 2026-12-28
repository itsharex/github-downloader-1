package main

import (
	"fmt"
	"math"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	taskCertificate = "check_certificate"
	labelNetError   = "android_net_error"
)

// Only map known transport codes. A stored error is not a translation key.
func mobileTLSLabel(reason network.TLSFailure) string {
	switch reason {
	case network.TLSTimeout, network.TLSInterrupted, network.TLSHostname, network.TLSProtocol:
		return string(reason)
	case network.TLSValidity, network.TLSAuthority, network.TLSCertificate:
		return taskCertificate
	case network.TLSHandshake:
		return labelNetError
	}
	return emptyString
}

// The picker, task page and list can all address the same asset before
// it has a task ID. Only the UI thread owns these reservations.
type transferActions map[downloader.Resource]bool

func (a transferActions) busy(resource downloader.Resource) bool {
	for current := range a {
		if current.SameAsset(resource) {
			return true
		}
	}
	return false
}

func (a transferActions) begin(resource downloader.Resource) bool {
	if a.busy(resource) {
		return false
	}
	a[resource] = true
	return true
}

// Pause and Resume occupy the same spot. Measure the quiet interval from
// the last tap, including taps while the previous command is animating.
type transferTaps struct{ last time.Time }

func (t *transferTaps) accept(now time.Time) bool {
	previous := t.last
	t.last = now
	return previous.IsZero() || now.Sub(previous) >= iconWait
}

type transferRow struct {
	task   downloader.Task
	ticket mt.Ticket
	action mt.Action
}

func (r transferRow) active() bool { return r.ticket.Job != first }

func (r transferRow) saving() bool {
	return r.action == mt.Saving || r.task.State == downloader.StateFinalizing && r.active()
}

func (r transferRow) done() bool { return r.task.State == downloader.StateCompleted }

func (r transferRow) matchesConfirmation(shown transferRow) bool {
	return r.task.ID == shown.task.ID && r.task.Generation == shown.task.Generation &&
		r.ticket.Job == shown.ticket.Job && r.ticket.Execution == shown.ticket.Execution && r.task.State == shown.task.State &&
		r.task.Error == shown.task.Error && r.task.Media.Token == shown.task.Media.Token &&
		r.task.Media.Intent == shown.task.Media.Intent && r.task.Media.Review == shown.task.Media.Review && !r.saving()
}

func (r transferRow) cancelable() bool {
	t := r.task
	return !r.done() && !r.saving() && !t.Media.Intent && !t.Media.Review && t.State != downloader.StateUnknown && t.State != downloader.StateCanceled
}

const (
	labelTaskRate            = "android_task_rate"
	labelTaskReceived        = "android_task_received"
	labelTaskTotal           = "android_task_total"
	labelTaskDownloading     = "android_task_downloading"
	labelTaskWaiting         = "android_task_waiting"
	labelTaskWaitWifi        = "android_task_wait_wifi"
	labelTaskVerifying       = "android_task_verifying"
	labelTaskVerifyingHint   = "android_task_verifying_hint"
	labelTaskSaving          = "android_task_saving"
	labelTaskSavingHint      = "android_task_saving_hint"
	labelTaskFailed          = "android_task_failed"
	labelTaskRetryHint       = "android_task_retry_hint"
	labelTaskCheckHint       = "android_task_check_hint"
	labelTaskSaveFailed      = "android_task_save_failed"
	labelTaskReview          = "android_task_review"
	labelTaskUncertain       = "android_task_uncertain"
	labelTaskCancel          = "android_task_cancel"
	labelTaskFolder          = "android_task_folder"
	labelTaskPath            = "android_task_path"
	labelTaskVerifyLater     = "android_task_verify_later"
	labelTaskUnverified      = "android_task_unverified"
	labelTaskCatalogVerified = "android_task_catalog_verified"
	labelTaskHash            = "android_task_hash"
	labelTaskChannel         = "android_task_channel"
	labelTaskRelease         = "android_task_release"
	labelTaskNow             = "android_task_now"
	labelTaskToday           = "android_task_today"
	labelTaskYesterday       = "android_task_yesterday"
	labelTaskInstallSubtitle = "android_task_install_subtitle"
	labelTaskInstallPath     = "android_task_install_path"
	labelTaskEmptyDone       = "android_task_empty_done"
)

type transferStage uint8

const (
	transferQueued transferStage = iota
	transferRunning
	transferPaused
	transferWaiting
	transferVerifying
	transferSaving
	transferFailed
	transferSaveFailed
	transferReview
	transferUnknown
	transferCompleted
	transferCanceled
)

type downloadFilter uint8

const (
	downloadsAll downloadFilter = iota
	downloadsActive
	downloadsDone
	downloadsFailed
)

func (filter downloadFilter) available(empty bool) bool {
	return !empty || filter == downloadsActive || filter == downloadsDone
}

func (filter downloadFilter) displayed(empty bool) downloadFilter {
	if !filter.available(empty) {
		return downloadsActive
	}
	return filter
}

func (filter downloadFilter) matches(stage transferStage) bool {
	switch stage {
	case transferCanceled:
		return false
	case transferCompleted:
		return filter == downloadsAll || filter == downloadsDone
	case transferFailed, transferSaveFailed:
		return filter == downloadsAll || filter == downloadsFailed
	case transferReview, transferUnknown:
		// A publication with no known result isn't a failed transfer.
		return filter == downloadsAll
	default:
		return filter == downloadsAll || filter == downloadsActive
	}
}

func (r transferRow) stage() transferStage {
	t := r.task
	switch {
	case r.done():
		return transferCompleted
	case t.State == downloader.StateCanceled:
		return transferCanceled
	case t.State == downloader.StateUnknown:
		return transferUnknown
	case r.saving():
		return transferSaving
	case r.action == mt.NetworkWait:
		return transferWaiting
	case t.State == downloader.StateVerifying:
		return transferVerifying
	case t.Media.Review || t.Media.Intent:
		return transferReview
	case t.State == downloader.StateFinalizing:
		return transferSaveFailed
	case r.active():
		if t.State == downloader.StateDownloading {
			return transferRunning
		}
		return transferQueued
	case t.State == downloader.StateFailed:
		return transferFailed
	case t.State == downloader.StatePaused || t.State == downloader.StateQueued:
		return transferPaused
	default:
		return transferQueued
	}
}

const (
	transferClock         = "15:04"
	transferPercentFormat = "%d%%"
)

func completedTime(lang string, completed, now time.Time) string {
	if completed.IsZero() {
		return emptyString
	}
	local := completed.In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), first, first, first, first, now.Location())
	switch {
	case !now.Before(local) && now.Sub(local) < time.Minute:
		return locales.T(lang, labelTaskNow)
	case !local.Before(today) && local.Before(today.AddDate(first, first, one)):
		return fmt.Sprintf(locales.T(lang, labelTaskToday), local.Format(transferClock))
	case local.Before(today) && !local.Before(today.AddDate(first, first, -one)):
		return fmt.Sprintf(locales.T(lang, labelTaskYesterday), local.Format(transferClock))
	default:
		return local.Format(time.DateOnly)
	}
}

func (r transferRow) received() int64 { return max(r.task.Transferred, r.task.Committed) }
func (r transferRow) fraction() float64 {
	if r.task.Resource.Size <= first {
		return first
	}
	return min(float64(one), float64(r.received())/float64(r.task.Resource.Size))
}
func (r transferRow) percent() string {
	if r.task.Resource.Size <= first {
		return emptyString
	}
	percent := int(math.Round(r.fraction() * percentScale))
	if r.received() < r.task.Resource.Size {
		percent = min(percent, percentScale-one)
	}
	return fmt.Sprintf(transferPercentFormat, percent)
}
