package ui

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	marketWindowsRoot  = "SystemRoot"
	marketWindowsShell = "explorer.exe"
	marketIconBranch   = "main"
	marketSVGFixture   = `<svg width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32"/></svg>`
)

func TestMarketArtPreventsPackageExtraction(t *testing.T) {
	file := filepath.Join(os.Getenv(marketWindowsRoot), marketWindowsShell)
	thumb, err := library.Thumbnail(brandPNG)
	if err != nil {
		t.Fatal(err)
	}
	for _, icon := range []catalog.ProjectIcon{
		{Data: base64.StdEncoding.EncodeToString(thumb)},
		{Data: base64.StdEncoding.EncodeToString([]byte(marketSVGFixture)), SVG: true},
	} {
		tt, v, db, run := categoryDBFixture(t)
		transport := &marketIconFixture{}
		icons := library.NewIcons(db, transport, t.TempDir())
		v.app.Library.Icons = icons
		cards := sampleCards(singleItem)
		card := &cards[firstIndex]
		card.RepositoryID = sampleID123
		card.Metadata.DefaultBranch = marketIconBranch
		card.History = []store.History{{Path: file, TaskID: oneText}}
		v.market.view.Set(&app.CatalogView{Icons: map[int64]catalog.ProjectIcon{card.RepositoryID: icon}})
		v.cards.Set(cards)
		tt.Frame()
		run()
		data, err := icons.Load(t.Context(), card.ID, card.Repo)
		if err != nil || len(data) != emptyCount || len(transport.paths) != emptyCount || v.artUsers[card.ID].image.Peek() == nil {
			t.Fatal(icon.SVG, err, len(data), transport.paths)
		}
		// Simulate a cache written by an older client, before the catalog was loaded.
		card.Metadata.DefaultBranch = emptyString
		cached, err := icons.RefreshVisible(t.Context(), *card, nil)
		if err != nil || len(cached) == emptyCount {
			t.Fatal(err, len(cached))
		}
		if data, err := icons.LoadProject(t.Context(), card.ID, card.Repo); err != nil || len(data) != emptyCount {
			t.Fatal(err, len(data))
		}
		manual, err := icons.SetLocal(t.Context(), card.ID, card.Repo, brandPNG)
		if err != nil {
			t.Fatal(err)
		}
		if data, err := icons.LoadProject(t.Context(), card.ID, card.Repo); err != nil || !bytes.Equal(data, manual) {
			t.Fatal(err, len(data))
		}
		if _, err := icons.SetLocal(t.Context(), card.ID, card.Repo, nil); err != nil {
			t.Fatal(err)
		}
		v.page.Set(pageDownloads)
		tt.Frame()
		v.page.Set(pageLibrary)
		tt.Frame()
		run()
		shown := v.artUsers[card.ID].image.Peek()
		if shown == nil {
			t.Fatal(card.Repo)
		}
		width, _ := shown.Size()
		if icon.SVG && width != iconRasterSize {
			t.Fatal(width)
		}
		if !icon.SVG {
			expected, err := ui.DecodeBitmap(thumb)
			if err != nil {
				t.Fatal(err)
			}
			want, _ := expected.Size()
			if width != want {
				t.Fatal(width, want)
			}
		}
	}
}
