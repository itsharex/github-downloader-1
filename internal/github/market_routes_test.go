package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	testMarketPage = `<meta name="octolytics-dimension-repository_id" content="1500376503">
 <meta name="octolytics-dimension-user_id" content="3665700">
 <meta name="octolytics-dimension-repository_nwo" content="lifei6671/github-downloader-registry">
 <meta name="octolytics-dimension-repository_public" content="true">
 <script data-target="react-app.embeddedData">{"payload":{"codeViewTreeRoute":{"refInfo":{"name":"catalog","refType":"branch","currentOid":"` + catSHA + `"}}}}</script>`
	testMarketOwner = "3665700"
	testWrongOwner  = "3665701"
	testTagType     = "tag"
)

func TestMarketWebRequiresOfficialIdentityAndBranch(t *testing.T) {
	s := network.New(nil, true)
	defer s.Close()
	prior := CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: catSHA, Representation: CatalogMedia}
	page := testMarketPage
	var pageErr error
	calls := emptyCount
	c := CatalogReader{Market: s.MarketRoutes(), HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		switch r.URL.String() {
		case marketTreeURL:
			if pageErr != nil {
				return nil, pageErr
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(page))}, nil
		default:
			t.Fatal(r.URL)
			return nil, ErrCatalog
		}
	})}
	f, err := c.Fetch(t.Context(), ProjectCatalog, prior)
	if err != nil || f.CatalogBinding != prior || f.Data != nil || calls != singleItem {
		t.Fatal(f, err, calls)
	}
	page = strings.ReplaceAll(testMarketPage, testMarketOwner, testWrongOwner)
	if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, ErrCatalogIdentity) {
		t.Fatal(err)
	}
	page = strings.ReplaceAll(testMarketPage, marketBranchType, testTagType)
	if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, ErrCatalog) {
		t.Fatal(err)
	}
	for _, cause := range []error{network.ErrBudget, network.ErrProxyConnect, &network.StatusError{Status: http.StatusForbidden}, &network.StatusError{Status: http.StatusServiceUnavailable, RetryAfter: catETag}} {
		pageErr = cause
		calls = emptyCount
		if _, err = c.Fetch(t.Context(), ProjectCatalog, prior); !errors.Is(err, cause) || calls != singleItem {
			t.Fatal(err, calls)
		}
	}
}

const (
	testMarketRepo     = `{"id":1500376503,"owner":{"id":3665700},"full_name":"lifei6671/github-downloader-registry","private":false}`
	testMarketIndex    = `{"version":1,"catalog_id":"` + store.MarketCatalog + `","snapshot_hash":"`
	testMarketIndexEnd = `"}`
	testMarketRetryNow = "0"
	testRawIndex       = "raw-index"
	testRawList        = "raw-list"
	testMarketAPI      = repositoryAPIBase + ProjectCatalog
	testMarketFileAPI  = testMarketAPI + catalogFile + catSHA
	testMarketIndexAPI = testMarketAPI + catalogIconIndex + catSHA
)

type marketFixture struct {
	t                     *testing.T
	digest, page, apiBody string
	indexErr, listErr     error
	calls                 []string
}

func (m *marketFixture) Index(_ context.Context, commit string) ([]byte, error) {
	m.calls = append(m.calls, testRawIndex)
	if commit != catSHA {
		m.t.Fatal(commit)
	}
	return []byte(testMarketIndex + m.digest + testMarketIndexEnd), m.indexErr
}

func (m *marketFixture) Catalog(_ context.Context, commit, digest string) ([]byte, error) {
	m.calls = append(m.calls, testRawList)
	if commit != catSHA || digest != m.digest {
		m.t.Fatal(commit, digest)
	}
	return []byte(catBody), m.listErr
}

func (m *marketFixture) IconPart(context.Context, string, int, string) ([]byte, error) {
	m.t.Fatal(catalogPartPrefix)
	return nil, ErrCatalog
}

func (m *marketFixture) Do(r *http.Request) (*http.Response, error) {
	url := r.URL.String()
	m.calls = append(m.calls, url)
	var body string
	switch url {
	case marketTreeURL:
		body = m.page
	case testMarketAPI:
		body = testMarketRepo
	case testMarketAPI + catalogRefPath:
		body = catRef
	case testMarketFileAPI:
		body = m.apiBody
	case testMarketIndexAPI:
		body = testMarketIndex + m.digest + testMarketIndexEnd
	default:
		m.t.Fatal(url)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestMarketRawAndAPIFallback(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketFixture{t: t, digest: hex.EncodeToString(sum[:]), page: testMarketPage, apiBody: catBody}
	c := CatalogReader{HTTP: m, Market: m}
	check := func(want ...string) {
		t.Helper()
		m.calls = nil
		f, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
		if err != nil || f.Commit != catSHA || string(f.Data) != catBody || !slices.Equal(m.calls, want) {
			t.Fatal(f, err, m.calls)
		}
	}
	check(marketTreeURL, testRawIndex, testRawList, marketTreeURL)
	m.page = emptyString
	check(marketTreeURL, testMarketAPI, testMarketAPI+catalogRefPath, testRawIndex, testRawList, testMarketAPI)
	m.page = testMarketPage
	m.indexErr = network.TLSTimeout
	check(marketTreeURL, testRawIndex, testMarketIndexAPI, testRawList, marketTreeURL)
	m.indexErr = nil
	for _, cause := range []error{network.TLSTimeout, network.ErrMarketFile, &network.StatusError{Status: http.StatusNotFound}, &network.StatusError{Status: http.StatusServiceUnavailable, RetryAfter: testMarketRetryNow}} {
		m.listErr = cause
		check(marketTreeURL, testRawIndex, testRawList, testMarketFileAPI, marketTreeURL)
	}
	m.apiBody = catParent
	if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
	for _, cause := range []error{network.ErrBudget, network.ErrProxyConnect, context.Canceled, &network.StatusError{Status: http.StatusForbidden}, &network.StatusError{Status: http.StatusTooManyRequests}} {
		m.listErr = cause
		m.calls = nil
		if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, cause) || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex, testRawList}) {
			t.Fatal(err, m.calls)
		}
	}
}
