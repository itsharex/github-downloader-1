package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	logTestRepo        = "org/app"
	logTestID          = 42
	logTestParent      = `{"id":42,"full_name":"org/app","private":false,"default_branch":"main"}`
	logTestParentPath  = "/repos/org/app"
	logTestDefaultPath = "/org/app/main/README.md"
	logTestCNPath      = "/org/app/main/README_zh.md"
	logTestCN          = "README_zh.md"
	logTestText        = "Private test text"
	logTestRawStage    = "language_raw"
	logTestAPIStage    = "language_api"
	logTestHTTP        = "http_503"
	logTestChinese     = "zh"
)

type readmeLogHTTP struct{}

func (readmeLogHTTP) Do(req *http.Request) (*http.Response, error) {
	status, data := http.StatusOK, logTestText
	switch req.URL.Path {
	case logTestParentPath:
		data = logTestParent
	case logTestDefaultPath:
	case logTestCNPath:
		return nil, errors.Join(context.DeadlineExceeded, errors.New(urlExampleOrgSecretPrivate))
	default:
		status = http.StatusServiceUnavailable
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data)), Request: req}, nil
}

func TestReadmeFailureLog(t *testing.T) {
	a, err := Open(t.Context(), t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.GitHub.HTTP = readmeLogHTTP{}
	req := readme.Request{Target: readme.Target{ID: logTestID, Repo: logTestRepo}}
	inspect := func(text string) ([]readme.Link, string) { return []readme.Link{{Href: logTestCN}}, text }
	b, err := a.Introductions.Load(t.Context(), req, inspect)
	if err != nil || b.Stale || b.Text != logTestText {
		t.Fatal(err, b)
	}
	req.Path = logTestCN
	if _, err := a.Introductions.Load(t.Context(), req, inspect); err == nil {
		t.Fatal(req)
	}
	data, err := os.ReadFile(filepath.Join(a.LogDirectory(), pathDesktopLog))
	mustCatalog(t, err)
	for _, secret := range []string{logTestRepo, logTestText, logTestCN, urlExampleOrgSecretPrivate} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal(msgStoredProxySecret)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var seen int
	for dec.More() {
		var record struct {
			Msg, Result string
			Readme      readme.LoadReport
		}
		mustCatalog(t, dec.Decode(&record))
		if record.Msg != eventReadme {
			continue
		}
		r := record.Readme
		if r.RepositoryID != logTestID || r.Cached || len(r.Failures) != sampleCount2 ||
			r.Failures[firstIndex].Stage != logTestRawStage || r.Failures[firstIndex].Reason != codeTimeout ||
			r.Failures[secondIndex].Stage != logTestAPIStage || r.Failures[secondIndex].Reason != logTestHTTP ||
			r.Failures[secondIndex].Language != logTestChinese {
			t.Fatal(record)
		}
		if seen == emptyCount {
			if record.Result != codeReadmeRecovered || r.Selected || r.Returned == emptyString {
				t.Fatal(record)
			}
		} else if record.Result != logTestHTTP || !r.Selected || r.Returned != emptyString {
			t.Fatal(record)
		}
		seen++
	}
	if seen != sampleCount2 {
		t.Fatal(seen)
	}
}

func TestRouteLogMarketAndDownload(t *testing.T) {
	const proxyAuthCode = "proxy_auth"
	ctx := t.Context()
	a, err := Open(ctx, t.TempDir(), false)
	mustCatalog(t, err)
	defer a.Close()
	a.catalog.reader = marketReader(t)
	_, err = a.MarketView(ctx, MarketStart)
	mustCatalog(t, err)
	_, err = a.MarketView(ctx, MarketRefresh)
	mustCatalog(t, err)
	a.catalog.reader = nil

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, urlExampleOrgSecretPrivate, http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	ep, err := network.ParseProxy(proxy.URL)
	mustCatalog(t, err)
	a.Network.SetProxy(ep, network.ProxyLogin{Username: testLoginName, Password: testLoginPassword}, false)
	a.Network.SetFallbackEnabled(true)
	if _, err = a.MarketView(ctx, MarketRefresh); !errors.Is(err, network.ErrProxyAuth) {
		t.Fatal(err)
	}
	task, err := a.Downloads.Enqueue(ctx, downloader.Resource{URL: urlGithubComOwnerAppReleasesDownloadV1ReleaseZip, Size: sampleBytes4}, filepath.Join(t.TempDir(), testReleaseZip))
	mustCatalog(t, err)
	if err = a.Downloads.Run(ctx, task.ID, nil); !errors.Is(err, network.ErrProxyAuth) {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(a.LogDirectory(), pathDesktopLog))
	mustCatalog(t, err)
	for _, secret := range []string{testLoginName, testLoginPassword, testReleaseZip, urlExampleOrgSecretPrivate, task.Path, github.ProjectCatalog} {
		if strings.Contains(string(data), secret) {
			t.Fatal(msgStoredProxySecret)
		}
	}
	seen := make(map[network.RouteStage]network.RouteEvent)
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var record struct {
			Msg   string
			Route network.RouteEvent
		}
		mustCatalog(t, dec.Decode(&record))
		if record.Msg != eventRoute {
			continue
		}
		e := record.Route
		if e.Fallback || e.ID == emptyString {
			t.Fatal(e)
		}
		if e.Stage == network.MarketIconCache && seen[network.MarketCache].ID != e.ID {
			continue
		}
		seen[e.Stage] = e
	}
	if cached := seen[network.MarketCache]; cached.ID == emptyString || cached.ID != seen[network.MarketIconCache].ID {
		t.Fatal(seen)
	}
	if _, retried := seen[network.MarketIdentity]; retried {
		t.Fatal(seen)
	}
	for _, stage := range []network.RouteStage{network.MarketRef, network.DownloadRequest} {
		e := seen[stage]
		if e.Failure != proxyAuthCode || !e.Proxy || e.Channel != network.OfficialProxy || e.IP != emptyString || e.ProxyIP != ep.Host {
			t.Fatal(seen)
		}
	}
	if req := seen[network.DownloadRequest]; req.Task != task.ID || req.ID != seen[network.DownloadDone].ID || req.ID == seen[network.MarketRef].ID {
		t.Fatal(seen)
	}
}
