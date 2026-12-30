package ui

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	introAsciiName         = "README.asciidoc"
	introAsciiAPI          = "/repos/" + introSampleRepo + "/readme"
	introAsciiReply        = `{"type":"file","path":"` + introAsciiName + `","encoding":"base64","content":"%s"}`
	introPythonLink        = "https://www.python.org/"
	introQtLink            = "https://www.qt.io/"
	introQtNote            = "runtime is optional)"
	introQtBold            = "This is not recommended"
	introAsciiRequirements = `Requirements
------------

* ` + introPythonLink + `[Python] 3.10 or newer
* ` + introQtLink + `[Qt], modules:
  - QtDBus (a DBus connection at
    ` + introQtNote + `
  - QtWebKit - **` + introQtBold + `**
    for new projects. link:doc/help.asciidoc[More
    information].`
	introEscapedPrefix = "&#"
	introAsciiHelp     = "doc/help.asciidoc"
	introAsciiLabel    = "More information"
	introAsciiOther    = "docs/README.ADOC"
	introAsciiImage    = "docs/preview.png"
	introAsciiCode     = "https://example.org/[Example]"
	introAsciiBody     = `= Demo

// ignore this
image::preview.png["Picture",width=300]

More
~~~~

* Parent
** Child

[source,sh]
----
` + introAsciiCode + `
----

image:https://example.org/file.png[External]`
	introAsciiSubhead = "<h3"
	introAsciiPre     = "<pre><code>"
	introAsciiOmit    = "ignore this"
	introTextPath     = "README.txt"
	introTextRow      = "    " + introQtNote
)

func TestReadmeAsciiDocBlocks(t *testing.T) {
	doc := parseIntro(readme.Book{Path: introAsciiOther, Text: introAsciiBody})
	parsed := parser.Parse(doc.render(nil).text)
	body := parsed.HTML()
	if len(doc.pictures) != singleItem || doc.pictures[firstIndex].file != introAsciiImage ||
		len(doc.links) != emptyCount || strings.Contains(body, introAsciiOmit) ||
		!strings.Contains(body, introAsciiSubhead) || !strings.Contains(body, introAsciiPre+introAsciiCode) ||
		strings.Contains(strings.Join(doc.text, introSpace), introAsciiCode) {
		t.Fatal(body, doc.pictures, doc.links, doc.text)
	}
}

const (
	introAsciiBlockTitle   = ".Example"
	introAsciiListingStyle = "[listing]"
	introAsciiLiteralStyle = "[literal]"
	introAsciiImageExample = "image::preview.png[Picture]"
)

func TestReadmeAsciiDocTitledBlocks(t *testing.T) {
	for _, block := range []struct{ prefix, fence string }{
		{introAsciiBlockTitle, asciiListing},
		{introAsciiBlockTitle, asciiLiteral},
		{introAsciiListingStyle, asciiListing},
		{introAsciiLiteralStyle, asciiLiteral},
	} {
		body := strings.Join([]string{block.prefix, block.fence, introAsciiImageExample, introAsciiCode, block.fence}, lineBreak)
		doc := parseIntro(readme.Book{Path: introAsciiName, Text: body})
		html := parser.Parse(doc.render(nil).text).HTML()
		if !strings.Contains(html, introAsciiPre+introAsciiImageExample) || len(doc.pictures) != emptyCount ||
			len(doc.links) != emptyCount || strings.Contains(strings.Join(doc.text, introSpace), introAsciiCode) {
			t.Error(body, html, doc.text)
		}
	}
}

func TestReadmePlainIndent(t *testing.T) {
	doc := parseIntro(readme.Book{Path: introTextPath, Text: introTextRow})
	body := parser.Parse(doc.render(nil).text).HTML()
	if !strings.Contains(body, introQtNote) || strings.Contains(body, introEscapedPrefix) {
		t.Fatal(body)
	}
}

func TestReadmeAsciiDocRequirements(t *testing.T) {
	book := readme.Book{Path: introAsciiName, Text: introAsciiRequirements}
	doc := parseIntro(book)
	out := doc.render(nil).text
	parsed := parser.Parse(out)
	var lists int
	var strong bool
	for i := singleItem; i < parsed.Len(); i++ {
		switch parsed.Block(i).Kind {
		case parser.CodeBlock:
			t.Fatal(out)
		case parser.List:
			lists++
		}
		for _, in := range parsed.Inlines(i) {
			if in.Kind == parser.Strong {
				strong = true
			}
		}
	}
	if !strong || lists != sampleCount2 || len(doc.links) != sampleCount3 || doc.links[firstIndex].Href != introPythonLink ||
		doc.links[singleItem].Href != introQtLink || doc.links[sampleCount2] != (readme.Link{Href: introAsciiHelp, Label: introAsciiLabel}) {
		t.Fatal(lists, strong, doc.links, out)
	}
	if strings.Contains(strings.Join(doc.text, introSpace), introPythonLink) {
		t.Fatal(doc.text)
	}
}

func TestReadmeAsciiDocInspector(t *testing.T) {
	tt, v := introBeforeOpen(t, emptyString, &introMock{})
	response := fmt.Sprintf(introAsciiReply, base64.StdEncoding.EncodeToString([]byte(introAsciiRequirements)))
	v.app.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case introSampleFile:
			return projectResponse(http.StatusNotFound, emptyString), nil
		case introAsciiAPI:
			return projectResponse(http.StatusOK, response), nil
		default:
			return projectResponse(http.StatusOK, introSampleParent), nil
		}
	})
	v.inspecting.Set(appInspection{id: v.cards.Peek()[firstIndex].ID})
	tt.Frame()
	tt.Advance(time.Second)
	for _, theme := range []bool{false, true} {
		if theme {
			v.window.SetTheme(v.dark)
			tt.Frame()
		}
		if !tt.HasText(introQtNote) || !tt.HasText(introQtBold) || tt.HasText(introEscapedPrefix) || tt.HasText(introPythonLink) {
			t.Fatal(tt.Texts())
		}
	}
}
