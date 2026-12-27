package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	notesTestLink = "https://github.com/owner0/Motrix"
	notesTestBody = "## Changes\n\nDownload the latest version.\n\n[the guide](" + notesTestLink + ")\n\n~~~sh\necho example\n~~~"
	notesTestCode = "echo example"
)

func TestDetailNotesProse(t *testing.T) {
	doc := notesProse(notesTestBody)
	for _, text := range doc.text {
		if strings.Contains(text, notesTestLink) || strings.Contains(text, notesTestCode) {
			t.Fatal(text)
		}
	}
	out := renderIntroPieces(doc.pieces, readme.Translation{introSampleGuide: introSamplePayload})
	if !strings.Contains(out, notesTestLink) || !strings.Contains(out, notesTestCode) || strings.Contains(out, introSamplePayload) || strings.Contains(out, introSampleGuide) {
		t.Fatal(out)
	}
}

func TestDetailNotesTranslation(t *testing.T) {
	mock := &introMock{}
	tt, v := introFixture(t, introSampleMain, mock)
	cards := sampleCards(singleItem)
	c := &cards[firstIndex]
	c.RepositoryID = sampleID42
	c.Repo = introSampleRepo
	owner, name, _ := strings.Cut(c.Repo, pathSlash)
	c.Latest = github.Release{Owner: owner, Repo: name, Tag: testV1, Body: notesTestBody, Provider: sourceOfficialAPI, PublishedAt: v.clock.Peek(), FetchedAt: v.clock.Peek(), Cached: true}
	v.cards.Set(cards)
	tt.Frame()
	click(t, tt, v.tr(keyReleaseNotes)())
	tt.Advance(time.Second)
	if mock.calls != emptyCount || !tt.HasExactText(v.tr(keyIntroMicrosoft)()) || !tt.HasExactText(v.tr(keyNotesLink)()) || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
	menuPreview(t, tt, keyReleaseNotes+hyphen+pageLibrary)
	click(t, tt, v.tr(keyIntroTranslate)())
	tt.Frame()
	if mock.calls != singleItem || !tt.HasText(introTranslated) || !tt.HasText(notesTestCode) {
		t.Fatal(mock.calls, tt.Texts())
	}
	menuPreview(t, tt, keyReleaseNotes+hyphen+keyIntroTranslation)
	click(t, tt, v.tr(keyReleaseAssets)())
	click(t, tt, v.tr(keyReleaseNotes)())
	if !tt.HasText(introTranslated) || mock.calls != singleItem {
		t.Fatal(mock.calls, tt.Texts())
	}
	click(t, tt, v.tr(keyIntroOriginal)())
	if !tt.HasText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	click(t, tt, v.tr(keyIntroTranslation)())
	if mock.calls != singleItem || !tt.HasText(introTranslated) {
		t.Fatal(mock.calls, tt.Texts())
	}
	next := sampleCards(singleItem)
	next[firstIndex] = *c
	next[firstIndex].Latest.Tag = testV2
	v.cards.Set(next)
	tt.Frame()
	if tt.HasText(introTranslated) || !tt.HasText(introSampleEnglish) {
		t.Fatal(tt.Texts())
	}
	var pending func()
	v.background = func(run func()) { pending = run }
	click(t, tt, v.tr(keyIntroTranslate)())
	if pending == nil {
		t.Fatal(tt.Texts())
	}
	v.cards.Set(cards)
	tt.Frame()
	pending()
	tt.Frame()
	if mock.calls != singleItem || tt.HasText(introTranslated) || !tt.HasText(introSampleEnglish) {
		t.Fatal(mock.calls, tt.Texts())
	}
}
