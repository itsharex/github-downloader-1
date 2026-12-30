package ui

import (
	"net/http"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	marketStatsFixture  = `{"id":123456,"private":false,"full_name":"example-owner/example-app","language":"Rust","stargazers_count":0,"topics":["annotation"]}`
	marketStatsLanguage = "Rust"
	marketStatsTopic    = "annotation"
)

func TestMarketStatsWhileDetailOpen(t *testing.T) {
	for _, missing := range []bool{false, true} {
		a, view := libraryMarketFixture(t)
		item := &view.Items[firstIndex]
		a.GitHub.HTTP = releaseHTTPFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case fixtureRoot:
				return projectResponse(http.StatusOK, marketStatsFixture), nil
			case fixtureLatest:
				if missing {
					return projectResponse(http.StatusNotFound, emptyString), nil
				}
				return projectResponse(http.StatusOK, fixtureLiveRelease), nil
			case fixtureLiveAssets:
				return projectResponse(http.StatusOK, fixtureLiveFiles), nil
			default:
				return nil, network.ErrBudget
			}
		})
		tt, v := shellWithTheme(t, false)
		tt.SetReduceMotion(true)
		v.app, v.ctx = a, t.Context()
		v.background = func(fn func()) { fn() }
		v.post = v.background
		d := v.market
		d.view.Set(view)
		v.page.Set(pageMarket)
		tt.Frame()
		click(t, tt, item.Package.Name)
		tt.Frame()
		click(t, tt, v.tr(catLive)())
		tt.Frame()
		check := func() {
			t.Helper()
			m := d.marketCardData(item, nil).Metadata
			if m.Stars == nil || *m.Stars != emptyCount || m.Language != marketStatsLanguage || len(m.Topics) != singleItem || m.Topics[firstIndex] != marketStatsTopic ||
				!tt.HasText(marketStatsLanguage) || !tt.HasText(marketStatsTopic) {
				t.Error(missing, m, tt.Texts())
			}
		}
		check()
		if !missing {
			// Reopen before the next clock tick. The cached release carries no repository stats.
			click(t, tt, v.tr(keyMarketBack)())
			tt.Frame()
			click(t, tt, item.Package.Name)
			tt.Frame()
			check()
		}
	}
}
