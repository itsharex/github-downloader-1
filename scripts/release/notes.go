package main

import (
	"fmt"
	"os"
	"strings"
)

const (
	notesFlag      = "notes"
	notesHelp      = "print the current version's full GitHub release notes without building"
	summaryFile    = "UPDATE_NOTES.md"
	changelogFile  = "CHANGELOG.md"
	sectionPrefix  = "## "
	errSummaryPath = "set updates.changelog in mygo.json to %s"
	errSection     = "expected one non-empty ## %s section in %s"
)

// Both files use exact level-two version headings. Keep the original Markdown
// under each heading, including any level-three feature groups.
func versionNotes(file, version string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return emptyString, err
	}
	text := strings.ReplaceAll(string(data), carriageReturn+newline, newline)
	var body string
	for _, section := range strings.Split(newline+text, newline+sectionPrefix)[singleItem:] {
		title, content, _ := strings.Cut(section, newline)
		if strings.TrimSpace(title) != version {
			continue
		}
		if body != emptyString || strings.TrimSpace(content) == emptyString {
			return emptyString, fmt.Errorf(errSection, version, file)
		}
		body = strings.TrimSpace(content)
	}
	if body == emptyString {
		return emptyString, fmt.Errorf(errSection, version, file)
	}
	return body, nil
}
