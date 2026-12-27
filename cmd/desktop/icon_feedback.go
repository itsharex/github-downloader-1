package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type iconPhase uint8

const (
	iconReady iconPhase = iota
	iconWorking
	iconConfirmed
	iconRemoved
	iconFailed
)

const (
	iconFade      = 120 * time.Millisecond
	iconWait      = 320 * time.Millisecond
	iconHold      = 1600 * time.Millisecond
	iconToastTime = 6 * time.Second
)

// Keep the result with the control that initiated it, even when the task
// underneath changes state. Only its owning view may publish a result.
type iconFeedback struct {
	view    *ui.Context
	phase   *ui.Signal[iconPhase]
	stop    func()
	closed  bool
	toast   string
	report  func(string)
	pending string
}

func newIconFeedback() *iconFeedback {
	f := &iconFeedback{view: ui.Current(), phase: ui.NewSignal(iconReady)}
	ui.OnCleanup(func() {
		f.closed = true
		if f.pending != emptyString {
			f.report(f.pending)
		}
		if f.stop != nil {
			f.stop()
		}
	})
	return f
}

func (f *iconFeedback) transient() iconPhase {
	// The system sheet and the updated transfer controls are their own
	// confirmations. Only the bookmark needs a distinct success glyph.
	if f.phase.Get() == iconConfirmed {
		return iconReady
	}
	return f.phase.Get()
}

func (f *iconFeedback) busy() bool { return f.phase.Get() == iconWorking }

// start reports its real result on the UI thread. A quick response must
// still let the press transition finish. Slow work incurs no extra delay.
func (f *iconFeedback) run(start func(finish func(failure string))) {
	if f.closed || f.busy() {
		return
	}
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	if f.toast != emptyString {
		f.view.CloseToast(f.toast)
		f.toast = emptyString
	}
	f.phase.Set(iconWorking)
	earliest := f.view.Now().Add(iconWait)
	start(func(failure string) {
		if f.closed {
			if failure != emptyString && f.report != nil {
				f.report(failure)
			}
			return
		}
		if f.report != nil {
			f.pending = failure
		}
		show := func() {
			if failure != emptyString {
				f.phase.Set(iconFailed)
				if f.report != nil {
					f.pending = emptyString
					f.report(failure)
				} else {
					f.toast = f.view.AddToast(ui.Toast{Title: failure, Type: fieldError, Timeout: iconToastTime})
				}
			} else {
				f.phase.Set(iconConfirmed)
			}
			f.stop = f.view.After(iconHold, func() { f.phase.Set(iconReady); f.stop = nil })
		}
		if left := earliest.Sub(f.view.Now()); left > first && !f.view.Preferences().ReduceMotion {
			f.stop = f.view.After(left, show)
		} else {
			show()
		}
	})
}

const (
	labelBack             = "android_back"
	labelShareFailed      = "android_share_failed"
	bookmarkIcon          = "bookmark"
	labelBookmarkRemoved  = "app_unfavorited"
	labelUnbookmarkFailed = "android_unbookmark_failed"
	labelBookmarkFailed   = "android_bookmark_failed"
	labelBookmarkNetwork  = "android_bookmark_network"
	labelBookmarkLimited  = "android_bookmark_limited"
	labelBookmarkMissing  = "android_bookmark_missing"
	labelBookmarkChanged  = "android_bookmark_changed"
	labelPauseFailed      = "android_pause_failed"
	labelResumeFailed     = "android_resume_failed"
	labelRetryFailed      = "android_retry_failed"
	labelTransferChanged  = "android_transfer_changed"
	labelTransferDisabled = "android_transfer_disabled"
)

func bookmarkFailure(err error) string {
	var status *network.StatusError
	var connection net.Error
	switch {
	case errors.Is(err, network.ErrBudget):
		return labelBookmarkLimited
	case errors.Is(err, github.ErrSubscriptionIdentity), errors.Is(err, catalog.ErrChanged), errors.Is(err, store.ErrCatalogStale):
		return labelBookmarkChanged
	case errors.As(err, &status):
		switch status.Status {
		case http.StatusTooManyRequests:
			return labelBookmarkLimited
		case http.StatusForbidden:
			if status.RetryAfter != emptyString {
				return labelBookmarkLimited
			}
			return labelBookmarkMissing
		case http.StatusNotFound, http.StatusGone, http.StatusUnauthorized:
			return labelBookmarkMissing
		}
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &connection):
		return labelBookmarkNetwork
	}
	return labelBookmarkFailed
}
