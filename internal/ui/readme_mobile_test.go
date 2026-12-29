package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

func mobileReaderFixture(t *testing.T, body string) (*ui.Tester, *MobileReader, *introMock, *ReaderTools, *ui.Signal[bool]) {
	t.Helper()
	mock := &introMock{}
	_, v := introBeforeOpen(t, body, mock)
	target := readme.Target{ID: sampleID42, Repo: introSampleRepo}
	reader := NewMobileReader(t.Context(), v.app.Introductions, target, ReaderOptions{Text: func(key string) string { return key }})
	run := func(fn func()) { fn() }
	reader.page.host.background, reader.page.host.post = run, run
	notes := ui.NewSignal(false)
	tools := &ReaderTools{}
	capture := func(current ReaderTools) { *tools = current }
	tt := ui.NewTester(func() {
		ui.Column().Style(pageFill).Children(func() {
			ui.Show(notes.Get, func() {
				reader.ReleaseNotes(github.Release{Tag: testV1, Body: notesTestBody, FetchedAt: time.Now()}, v.app.GitHub.AccountGeneration, capture)
			}, func() { reader.Introduction(capture) })
		})
	}, testDIP340, testDIP720)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt, reader, mock, tools, notes
}

func TestMobileReaderLanguages(t *testing.T) {
	tt, _, mock, tools, _ := mobileReaderFixture(t, introSampleMain)
	if !tt.HasText(introSampleTitle) || len(tools.Languages) != sampleCount2 || len(tools.Engines) != emptyCount {
		t.Fatal(tt.Texts(), tools.Languages)
	}
	for _, lang := range tools.Languages {
		if lang.Label == keyIntroEN {
			lang.Click()
			break
		}
	}
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || mock.calls != emptyCount {
		t.Fatal(tt.Texts(), mock.calls)
	}
}

func TestMobileReaderTranslation(t *testing.T) {
	tt, reader, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
	if len(tools.Engines) != sampleCount2 || tools.Action.Label != keyIntroTranslate || mock.calls != emptyCount {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Engines[singleItem].Click()
	tt.Frame()
	if reader.page.engine.Peek() != network.Google || mock.calls != emptyCount {
		t.Fatal(mock.calls)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introTranslated) || tools.Action.Label != keyIntroOriginal {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || mock.calls != singleItem {
		t.Fatal(tt.Texts(), mock.calls)
	}
	notes.Set(true)
	tt.Frame()
	if tools.Action.Label != keyIntroTranslate || !tt.HasText(notesTestCode) {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	tools.Action.Click()
	tt.Frame()
	if !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) || mock.calls != sampleCount2 {
		t.Fatal(tt.Texts(), mock.calls)
	}
	notes.Set(false)
	tt.Frame()
	if !tt.HasText(introSampleEnglish) || tools.Action.Label != keyIntroTranslation {
		t.Fatal(tt.Texts(), tools.Action.Label)
	}
	notes.Set(true)
	tt.Frame()
	if !tt.HasText(introTranslated) || mock.calls != sampleCount2 {
		t.Fatal(tt.Texts(), mock.calls)
	}
}

func TestMobileReaderManualFailureAndCancel(t *testing.T) {
	tt, reader, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
	var failures []string
	reader.page.host.failure = func(_ error, key string) { failures = append(failures, key) }
	mock.err = readme.ErrTranslation
	tools.Action.Click()
	tt.Frame()
	if len(failures) != singleItem || failures[firstIndex] != keyIntroFailed || tools.Notice != emptyString || !tt.HasText(introSampleEnglish) {
		t.Fatal(failures, tools.Notice, tt.Texts())
	}
	notes.Set(true)
	tt.Frame()
	var work func()
	reader.page.host.background = func(fn func()) { work = fn }
	tools.Action.Click()
	tt.Frame()
	if work == nil || tools.Action.Label != keyCancel {
		t.Fatal(tools.Action.Label)
	}
	tools.Action.Click()
	work()
	tt.Frame()
	if len(failures) != singleItem || tools.Action.Label != keyIntroTranslate {
		t.Fatal(failures, tools.Action.Label)
	}
}

func TestMobileReaderChangeProviderRetranslatesOnlyAfterFirstTranslation(t *testing.T) {
	for _, release := range []bool{false, true} {
		tt, _, mock, tools, notes := mobileReaderFixture(t, introSampleEnglish)
		notes.Set(release)
		tt.Frame()
		tools.Engines[singleItem].Click()
		tt.Frame()
		if mock.calls != emptyCount || tools.HasTranslation {
			t.Fatal(release, mock.calls)
		}
		tools.Action.Click()
		tt.Frame()
		if !tools.HasTranslation || !tools.ShowingTranslation {
			t.Fatal(release, tools.Action.Label)
		}
		tools.Engines[firstIndex].Click()
		tt.Frame()
		if !tools.ShowingTranslation || !tools.Engines[firstIndex].Selected || mock.calls != sampleCount2 {
			t.Fatal(release, mock.calls, tools.Action.Label)
		}
	}
}
