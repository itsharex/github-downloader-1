package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	testTreeView    = `"codeViewTreeRoute":{`
	testBlobView    = `"codeViewBlobLayoutRoute":{"path":"catalog.json",`
	testMarketOwner = "3665700"
	testWrongOwner  = "3665701"
	testTagType     = "tag"
)

func TestMarketWebRequiresOfficialIdentityAndBranch(t *testing.T) {
	prior := CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: catSHA, Representation: CatalogMedia}
	page := testMarketPage
	var pageErr error
	calls := emptyCount
	c := CatalogReader{Market: &marketFixture{t: t}, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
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
)

type marketFixture struct {
	catalogIndex      []byte
	catalogIndexErr   error
	t                 *testing.T
	digest, page      string
	indexErr, listErr error
	calls             []string
}

func (m *marketFixture) CatalogIndex(_ context.Context, commit string) ([]byte, error) {
	if commit != catSHA {
		m.t.Fatal(commit)
	}
	return m.catalogIndex, m.catalogIndexErr
}

func TestMarketListUsesDedicatedTrustAnchor(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketFixture{t: t, digest: hex.EncodeToString(sum[:]), page: testMarketPage, indexErr: network.ErrBudget}
	m.catalogIndex = []byte(testMarketIndex + m.digest + testMarketIndexEnd)
	c := CatalogReader{HTTP: m, Market: m}
	f, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
	if err != nil || string(f.Data) != catBody || f.IconIndex != nil || !slices.Equal(f.CatalogIndex, m.catalogIndex) ||
		!slices.Equal(m.calls, []string{marketTreeURL, testRawList, marketTreeURL}) {
		t.Fatal(err, m.calls)
	}
	m.catalogIndex = []byte(testMarketIndex + catSHA + testMarketIndexEnd)
	if _, err = c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, ErrCatalog) {
		t.Fatal(err)
	}
	m.catalogIndex, m.catalogIndexErr = nil, network.ErrBudget
	if _, err = c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, network.ErrBudget) {
		t.Fatal(err)
	}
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
	return nil, network.TLSTimeout
}

func (m *marketFixture) Do(r *http.Request) (*http.Response, error) {
	url := r.URL.String()
	m.calls = append(m.calls, url)
	var body string
	switch url {
	case marketTreeURL:
		body = m.page
	case marketBlobURL:
		body = strings.Replace(m.page, testTreeView, testBlobView, singleItem)
	case testMarketAPI:
		body = testMarketRepo
	case testMarketAPI + catalogRefPath:
		body = catRef
	default:
		m.t.Fatal(url)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestMarketRawWithoutAPIFallback(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketFixture{t: t, digest: hex.EncodeToString(sum[:]), page: testMarketPage}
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
	m.calls = nil
	if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); err == nil || !slices.Equal(m.calls, []string{marketTreeURL, marketBlobURL}) {
		t.Fatal(err, m.calls)
	}
	m.page = testMarketPage
	m.indexErr = network.TLSTimeout
	m.calls = nil
	if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, network.TLSTimeout) || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex}) {
		t.Fatal(err, m.calls)
	}
	m.indexErr = nil
	for _, cause := range []error{network.TLSTimeout, network.ErrMarketFile, &network.StatusError{Status: http.StatusNotFound}, &network.StatusError{Status: http.StatusServiceUnavailable, RetryAfter: testMarketRetryNow}} {
		m.listErr = cause
		m.calls = nil
		if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, cause) || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex, testRawList}) {
			t.Fatal(err, m.calls)
		}
	}
	for _, cause := range []error{network.ErrBudget, network.ErrProxyConnect, context.Canceled, &network.StatusError{Status: http.StatusForbidden}, &network.StatusError{Status: http.StatusTooManyRequests}} {
		m.listErr = cause
		m.calls = nil
		if _, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{}); !errors.Is(err, cause) || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex, testRawList}) {
			t.Fatal(err, m.calls)
		}
	}
}

func TestMarketFilesNeverUseContents(t *testing.T) {
	m := &marketFixture{t: t, indexErr: network.TLSTimeout, catalogIndexErr: network.TLSTimeout}
	api := emptyCount
	c := CatalogReader{Market: m, HTTP: doerFunc(func(*http.Request) (*http.Response, error) { api++; return nil, network.TLSTimeout })}
	ctx := t.Context()
	for _, load := range []func(context.Context, string) ([]byte, error){c.MarketListIndex, c.MarketIconIndex} {
		if _, err := load(ctx, catSHA); !errors.Is(err, network.TLSTimeout) {
			t.Fatal(err)
		}
	}
	if _, err := c.MarketIconPart(ctx, catSHA, emptyCount, m.digest); !errors.Is(err, network.TLSTimeout) {
		t.Fatal(err)
	}
	if api != emptyCount {
		t.Fatal(api)
	}
}

type interruptedPage struct{ err error }

func (p interruptedPage) Read([]byte) (int, error) { return emptyCount, p.err }
func (p interruptedPage) Close() error             { return nil }

func TestMarketInterruptedPageNeverUsesAPI(t *testing.T) {
	const attempts = 2
	prior := CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: catSHA, Representation: CatalogMedia}
	for _, cause := range []error{context.DeadlineExceeded, io.ErrUnexpectedEOF, network.TLSTimeout} {
		for _, recoverPage := range []bool{false, true} {
			m := &marketFixture{t: t, page: testMarketPage}
			requests := emptyCount
			c := CatalogReader{Market: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
				want := marketTreeURL
				if requests == singleItem {
					want = marketBlobURL
				}
				if r.URL.String() != want || !network.IsMarketRequest(r.Context()) {
					t.Fatal(r.URL)
				}
				requests++
				if recoverPage && requests == attempts {
					return m.Do(r)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: interruptedPage{cause}}, nil
			})}
			f, err := c.Fetch(t.Context(), ProjectCatalog, prior)
			if requests != attempts || recoverPage && (err != nil || f.Commit != catSHA) || !recoverPage && !errors.Is(err, cause) {
				t.Fatal(requests, err, f.Commit)
			}
		}
	}
}

func TestMarketLegacyListSurvivesUnavailableArtwork(t *testing.T) {
	m := &marketFixture{t: t, page: testMarketPage, catalogIndexErr: &network.StatusError{Status: http.StatusNotFound}, indexErr: network.TLSTimeout}
	c := CatalogReader{HTTP: m, Market: m, Raw: func(ctx context.Context, repo, commit string, kind network.CatalogResource) (*http.Response, error) {
		if repo != ProjectCatalog || commit != catSHA || kind != network.CatalogList || !network.IsMarketRequest(ctx) {
			t.Fatal(repo, commit, kind)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(testMarketRepo))}, nil
	}}
	f, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
	if err != nil || string(f.Data) != testMarketRepo || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex, marketTreeURL}) {
		t.Fatal(err, m.calls)
	}
}

func TestMarketNoRESTOnWebFailure(t *testing.T) {
	const reset = "connection reset by peer"
	const failureReport = "web=%d api=%d identity=%t err=%v"
	badOwner := strings.ReplaceAll(strings.Split(testMarketPage, marketScriptTag)[firstIndex], testMarketOwner, testWrongOwner)
	for _, tc := range []struct {
		page     string
		bodyErr  error
		status   int
		identity bool
	}{
		{bodyErr: errors.New(reset)}, {status: http.StatusBadGateway}, {status: http.StatusTooManyRequests}, {page: emptyString}, {page: badOwner, identity: true}, {bodyErr: network.TLSAuthority},
	} {
		for _, second := range []bool{false, true} {
			sum := sha256.Sum256([]byte(catBody))
			m := &marketFixture{t: t, page: testMarketPage, digest: hex.EncodeToString(sum[:])}
			m.catalogIndex = []byte(testMarketIndex + m.digest + testMarketIndexEnd)
			web, api := emptyCount, emptyCount
			c := CatalogReader{Market: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != marketTreeURL && r.URL.String() != marketBlobURL {
					api++
					return m.Do(r)
				}
				web++
				if second && web == singleItem {
					return m.Do(r)
				}
				res := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.page))}
				if tc.status != emptyCount {
					res.StatusCode = tc.status
				}
				if tc.bodyErr != nil {
					res.Body = interruptedPage{tc.bodyErr}
				}
				return res, nil
			})}
			f, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
			if err == nil || api != emptyCount || f.Data != nil || tc.identity && !errors.Is(err, ErrCatalogIdentity) {
				t.Errorf(failureReport, web, api, tc.identity, err)
			}
		}
	}
}

const (
	testItemSeparator = ","
	testDirectoryItem = `{"name":"%s","path":"%s","contentType":"file"}`
	testDirectory     = `"tree":{"items":[%s]},`
	testLayout        = `"codeViewFileTreeLayoutRoute":{"fileTree":{"":{"items":[%s]}}},`
	testRootError     = "root mismatch"
)

type marketDigestFixture struct {
	*marketFixture
	metadataCalls int
}

func (m *marketDigestFixture) Metadata(ctx context.Context, commit string, kind network.CatalogResource, digest string) ([]byte, error) {
	sum := sha256.Sum256(m.catalogIndex)
	if !network.IsMarketRequest(ctx) || commit != catSHA || kind != network.CatalogRootIndex || digest != hex.EncodeToString(sum[:]) {
		m.t.Fatal(testRootError, kind, digest)
	}
	m.metadataCalls++
	return m.catalogIndex, m.catalogIndexErr
}

func TestMarketOfficialIndexDigestAndAlternateView(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketDigestFixture{marketFixture: &marketFixture{t: t, digest: hex.EncodeToString(sum[:])}}
	m.catalogIndex = []byte(testMarketIndex + m.digest + testMarketIndexEnd)
	root := sha256.Sum256(m.catalogIndex)
	name := marketMarker + hex.EncodeToString(root[:])
	item := fmt.Sprintf(testDirectoryItem, name, name)
	for _, alternate := range []bool{false, true} {
		m.metadataCalls = emptyCount
		web := emptyCount
		c := CatalogReader{Market: m, HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
			web++
			switch r.URL.String() {
			case marketTreeURL:
				if alternate {
					return nil, io.ErrClosedPipe
				}
				m.page = strings.Replace(testMarketPage, testTreeView, testTreeView+fmt.Sprintf(testDirectory, item), singleItem)
			case marketBlobURL:
				if !alternate {
					t.Fatal(r.URL)
				}
				page := strings.Replace(testMarketPage, testTreeView, testBlobView, singleItem)
				body := strings.Replace(page, testBlobView, fmt.Sprintf(testLayout, item)+testBlobView, singleItem)
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			default:
				t.Fatal(r.URL)
			}
			return m.Do(r)
		})}
		f, err := c.Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
		if err != nil || string(f.Data) != catBody || m.metadataCalls != singleItem || web == emptyCount {
			t.Fatal(err, m.metadataCalls, web)
		}
	}
	for _, invalid := range []string{item + testItemSeparator + item, fmt.Sprintf(testDirectoryItem, marketMarker, marketMarker)} {
		m.page = strings.Replace(testMarketPage, testTreeView, testTreeView+fmt.Sprintf(testDirectory, invalid), singleItem)
		_, err := (CatalogReader{Market: m, HTTP: m}).Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
		if !errors.Is(err, ErrCatalog) {
			t.Fatal(err)
		}
	}
}

func TestMarketRootMismatchStopsLegacyFallback(t *testing.T) {
	m := &marketDigestFixture{marketFixture: &marketFixture{t: t, catalogIndexErr: network.ErrMarketFile}}
	root := sha256.Sum256(m.catalogIndex)
	name := marketMarker + hex.EncodeToString(root[:])
	item := fmt.Sprintf(testDirectoryItem, name, name)
	m.page = strings.Replace(testMarketPage, testTreeView, testTreeView+fmt.Sprintf(testDirectory, item), singleItem)
	f, err := (CatalogReader{Market: m, HTTP: m}).Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
	if !errors.Is(err, network.ErrMarketFile) || f.Data != nil || m.metadataCalls != singleItem || !slices.Equal(m.calls, []string{marketTreeURL}) {
		t.Fatal(err, m.metadataCalls, m.calls)
	}
}

func TestMarketRootUnavailableUsesLegacyDigest(t *testing.T) {
	sum := sha256.Sum256([]byte(catBody))
	m := &marketFixture{t: t, digest: hex.EncodeToString(sum[:]), page: testMarketPage, catalogIndexErr: &network.StatusError{Status: http.StatusServiceUnavailable}}
	f, err := (CatalogReader{Market: m, HTTP: m}).Fetch(t.Context(), ProjectCatalog, CatalogBinding{})
	if err != nil || string(f.Data) != catBody || f.CatalogIndex != nil || f.IconIndex == nil || !slices.Equal(m.calls, []string{marketTreeURL, testRawIndex, testRawList, marketTreeURL}) {
		t.Fatal(err, m.calls)
	}
}
