package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sampleWrongNotes = "full-notes-in-update"
	sampleFullNotes  = "Release overview\n\n### Downloads\n\n- Open files"
	sampleConfig     = `{"version":"1.2.3","updates":{"changelog":"UPDATE_NOTES.md"}}`
	sampleSection    = sectionPrefix + sample123 + newline
	sampleHistory    = newline + sectionPrefix + sample122 + newline + sampleOther
)

func TestCurrentReleaseNotes(t *testing.T) {
	if _, err := releaseConfig(repoRoot, emptyString); err != nil {
		t.Fatal(err)
	}
}

func TestSeparateReleaseNotes(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), privateFileMode); err != nil {
			t.Fatal(err)
		}
	}
	write(configFile, sampleConfig)
	write(summaryFile, sampleSection+sampleReleaseNotes+sampleHistory)
	write(changelogFile, strings.ReplaceAll(sampleSection+sampleFullNotes+sampleHistory, newline, carriageReturn+newline))
	c, err := releaseConfig(root, versionPrefix+sample123)
	if err != nil || c.summary != sampleReleaseNotes || c.fullNotes != sampleFullNotes {
		t.Fatal(c.summary, c.fullNotes, err)
	}
	write(configFile, strings.ReplaceAll(sampleConfig, summaryFile, changelogFile))
	if _, err := releaseConfig(root, emptyString); err == nil {
		t.Fatal(changelogFile)
	}
}

func TestRejectIncompleteNotes(t *testing.T) {
	file := filepath.Join(t.TempDir(), changelogFile)
	for _, text := range []string{
		sampleHistory,
		sampleSection + newline + sampleHistory,
		sampleSection + sampleFullNotes + newline + sampleSection + sampleOther,
	} {
		if err := os.WriteFile(file, []byte(text), privateFileMode); err != nil {
			t.Fatal(err)
		}
		if _, err := versionNotes(file, sample123); err == nil {
			t.Fatal(text)
		}
	}
}
