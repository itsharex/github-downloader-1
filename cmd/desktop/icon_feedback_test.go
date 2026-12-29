package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	feedbackWidth  = 390
	feedbackHeight = 800
	feedbackTap    = "bookmark"
	feedbackClose  = "leave"
)

func TestIconFeedbackWaitsForResultAndRejectsRepeat(t *testing.T) {
	var f *iconFeedback
	var finish func(string)
	calls := first
	view := ui.NewTester(func() {
		f = newIconFeedback()
		ui.Button(feedbackTap).OnClick(func() { f.run(func(done func(string)) { calls++; finish = done }) })
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	for range twoTaps {
		if err := view.Click(feedbackTap); err != nil {
			t.Fatal(err)
		}
	}
	view.Advance(iconWait)
	if calls != one || !f.busy() {
		t.Fatal(calls, f.phase.Get())
	}
	finish(emptyString)
	view.Frame()
	if f.phase.Get() != iconReady || f.transient() != iconReady {
		t.Fatal(f.phase.Get())
	}
	if err := view.Click(feedbackTap); err != nil || calls != twoTaps {
		t.Fatal(err, calls)
	}
}

const twoTaps = 2

func TestIconFeedbackToastAndRetry(t *testing.T) {
	var f *iconFeedback
	message := locales.T(languageChinese, labelBookmarkMissing)
	result := message
	view := ui.NewTester(func() {
		f = newIconFeedback()
		ui.Button(feedbackTap).OnClick(func() { f.run(func(done func(string)) { done(result) }) })
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	if err := view.Click(feedbackTap); err != nil {
		t.Fatal(err)
	}
	if !f.busy() || view.HasText(message) {
		t.Fatal(f.phase.Get(), view.Texts())
	}
	view.Advance(iconWait)
	if f.phase.Get() != iconReady || !view.HasText(message) {
		t.Fatal(f.phase.Get(), view.Texts())
	}
	result = emptyString
	view.SetReduceMotion(true)
	if err := view.Click(feedbackTap); err != nil {
		t.Fatal(err)
	}
	view.Advance(iconFade)
	if f.phase.Get() != iconReady || view.HasText(message) {
		t.Fatal(f.phase.Get(), view.Texts())
	}
}

func TestIconFeedbackIgnoresLateFailure(t *testing.T) {
	var finish func(string)
	message := locales.T(languageChinese, labelBookmarkNetwork)
	view := ui.NewTester(func() {
		visible := ui.NewSignal(true)
		ui.Column().Children(func() {
			ui.Button(feedbackClose).OnClick(func() { visible.Set(false) })
			ui.Show(visible.Get, func() {
				f := newIconFeedback()
				ui.Button(feedbackTap).OnClick(func() { f.run(func(done func(string)) { finish = done }) })
			})
		})
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	if err := view.Click(feedbackTap); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(feedbackClose); err != nil {
		t.Fatal(err)
	}
	finish(message)
	view.Advance(iconWait)
	if view.HasText(message) {
		t.Fatal(view.Texts())
	}
}

func TestBookmarkResources(t *testing.T) {
	if icons.Must(bookmarkIcon) == nil || locales.T(languageChinese, labelBookmarkRemoved) == labelBookmarkRemoved {
		t.Fatal(bookmarkIcon, labelBookmarkRemoved)
	}
}

func TestBookmarkFailure(t *testing.T) {
	for _, tc := range []struct {
		err error
		key string
	}{
		{context.DeadlineExceeded, labelBookmarkNetwork},
		{network.ErrBudget, labelBookmarkLimited},
		{&network.StatusError{Status: http.StatusNotFound}, labelBookmarkMissing},
		{&network.StatusError{Status: http.StatusTooManyRequests}, labelBookmarkLimited},
		{github.ErrSubscriptionIdentity, labelBookmarkChanged},
	} {
		if got := bookmarkFailure(tc.err); got != tc.key {
			t.Error(tc.err, got)
		}
	}
}

func TestActionFailureSurvivesClosingViewOnce(t *testing.T) {
	var f *iconFeedback
	var finish func(string)
	var messages []string
	message := locales.T(languageChinese, labelPauseFailed)
	view := ui.NewTester(func() {
		f = newIconFeedback()
		f.report = func(text string) { messages = append(messages, text) }
		ui.Button(feedbackTap).OnClick(func() { f.run(func(done func(string)) { finish = done }) })
	}, feedbackWidth, feedbackHeight)
	if err := view.Click(feedbackTap); err != nil {
		t.Fatal(err)
	}
	finish(message)
	if len(messages) != first {
		t.Fatal(messages)
	}
	view.Close()
	if len(messages) != one || messages[first] != message {
		t.Fatal(messages)
	}
}

func TestCopyFeedbackConfirmsOnlySuccessAndAllowsImmediateRetry(t *testing.T) {
	var feedback *iconFeedback
	var finish func(string)
	view := ui.NewTester(func() {
		feedback = newIconFeedback()
		feedback.confirm = true
		ui.Button(feedbackTap).OnClick(func() { feedback.run(func(done func(string)) { finish = done }) })
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	click := func() {
		t.Helper()
		if err := view.Click(feedbackTap); err != nil {
			t.Fatal(err)
		}
	}
	click()
	finish(emptyString)
	view.Advance(iconWait)
	if feedback.busy() || feedback.transient() != iconConfirmed {
		t.Fatal(feedback.transient())
	}
	click()
	view.Advance(iconResultHold)
	if !feedback.busy() {
		t.Fatal(feedback.transient())
	}
	finish(feedbackClose)
	view.Frame()
	if feedback.transient() != iconReady || !view.HasText(feedbackClose) {
		t.Fatal(feedback.transient(), view.Texts())
	}
	click()
	finish(emptyString)
	view.Advance(iconWait)
	view.Advance(iconResultHold)
	if feedback.transient() != iconReady || view.HasText(feedbackClose) {
		t.Fatal(feedback.transient(), view.Texts())
	}
}
