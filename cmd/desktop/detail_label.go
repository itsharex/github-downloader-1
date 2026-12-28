package main

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

const (
	productName = "GitTrove"
	projectPath = "lifei6671/github-downloader"

	detailStarGroup      = 3
	detailDecimal        = 10
	detailStarSeparator  = ","
	detailMaxNotes       = 6
	detailUnknownLicense = "NOASSERTION"
)

// Older catalogs still carry the former name. Keep repository paths and package hashes intact.
func projectLabel(path, fallback string) string {
	if strings.EqualFold(path, projectPath) {
		return productName
	}
	return fallback
}

func detailStars(count int64) string {
	text := strconv.FormatInt(count, detailDecimal)
	for i := len(text) - detailStarGroup; i > first; i -= detailStarGroup {
		text = text[:i] + detailStarSeparator + text[i:]
	}
	return text
}

// The overview shows a short text preview. Opening it preserves the full release body.
func detailNotes(body string) []string {
	doc := parser.Parse(body)
	var notes []string
	for i := first; i < doc.Len() && len(notes) < detailMaxNotes; i++ {
		if doc.Block(i).Kind != parser.Paragraph {
			continue
		}
		if text := strings.TrimSpace(parser.PlainText(doc.Inlines(i))); text != emptyString {
			notes = append(notes, text)
		}
	}
	if len(notes) == first && strings.TrimSpace(body) != emptyString {
		return []string{strings.TrimSpace(body)}
	}
	return notes
}
