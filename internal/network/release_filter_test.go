package network

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	filterTestPath     = "Owner/app"
	filterInvalidPath  = "owner/name\") { viewer { login } }"
	filterTestAssets   = "releaseAssets(first:1){totalCount}"
	filterTestReleases = "releases(first:%d"
	filterTestCursor   = "cursor"
	filterTestDepth    = 100
)

func TestReleaseFilterHistoryBudget(t *testing.T) {
	target := ReleaseFilterTarget{Path: filterTestPath}
	total := emptyCount
	for step := firstPage; step <= ReleaseFilterLastStep; step++ {
		ctx, _, err := ReleaseFilterRequest(t.Context(), []ReleaseFilterTarget{target}, step)
		if err != nil {
			t.Fatal(err)
		}
		doc := ctx.Value(filterDocument{}).(string)
		size := releaseFilterPageSize
		if step == firstPage {
			size = releaseFilterPreview
		} else if step == firstPage+singleItem {
			size -= releaseFilterPreview
		}
		if !strings.Contains(doc, fmt.Sprintf(filterTestReleases, size)) || strings.Contains(doc, filterTestCursor) != (step > firstPage) {
			t.Fatal(step, doc)
		}
		total += size
		target.After = filterTestCursor
	}
	if total != filterTestDepth {
		t.Fatal(total)
	}
}

func TestReleaseFilterTransport(t *testing.T) {
	s := New(nil, false)
	defer s.Close()
	account := s.NewAccountTransport()
	for _, targets := range [][]ReleaseFilterTarget{nil, {{Path: filterInvalidPath}}, make([]ReleaseFilterTarget, ReleaseFilterBatchSize+singleItem)} {
		if _, _, err := ReleaseFilterRequest(t.Context(), targets, firstPage); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(err)
		}
	}
	ctx, target, err := ReleaseFilterRequest(t.Context(), []ReleaseFilterTarget{{Path: filterTestPath}}, firstPage)
	if err != nil {
		t.Fatal(err)
	}
	calls := emptyCount
	account.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.String() != releaseFilterEndpoint || req.Header.Get(headerAuthorization) != bearerPrefix+testListCredential || req.Header.Get(headerContentType) != string(jsonMediaType) || req.GetBody == nil {
			t.Fatal(ErrAccountEndpoint)
		}
		b, err := io.ReadAll(req.Body)
		if err != nil || !strings.Contains(string(b), filterTestAssets) {
			t.Fatal(err)
		}
		body, err := req.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		defer body.Close()
		rewound, err := io.ReadAll(body)
		if err != nil || string(rewound) != string(b) {
			t.Fatal(ErrAccountEndpoint, err)
		}
		res := budgetResponse(req, http.StatusOK)
		res.Header.Set(headerXRateLimitRemaining, zeroText)
		res.Header.Set(headerXRateLimitResource, string(graphResource))
		return res, nil
	}))
	if _, err := account.API(t.Context(), testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	account.registryOnly = true
	if _, err := account.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrAccountEndpoint) {
		t.Fatal(err)
	}
	account.registryOnly = false
	res, err := account.API(ctx, testListAccountID, target, testListCredential)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if _, err := account.API(ctx, testListAccountID, target, testListCredential); !errors.Is(err, ErrBudget) || calls != singleItem || !s.Quota(testListAccountID).Reset.IsZero() || !s.SearchQuota(testListAccountID).Reset.IsZero() {
		t.Fatal(err, calls)
	}
}

const (
	headTestFields = "databaseId tagName isDraft isPrerelease createdAt publishedAt updatedAt"
	headTestSort   = "orderBy:{field:CREATED_AT,direction:DESC}"
	headTestDepth  = "releases(first:5,"
)

func TestReleaseHeadsFixedDocument(t *testing.T) {
	for _, paths := range [][]string{nil, {filterInvalidPath}, make([]string, ReleaseFilterBatchSize+singleItem)} {
		if _, _, err := ReleaseHeadsRequest(t.Context(), paths); !errors.Is(err, ErrAccountEndpoint) {
			t.Fatal(paths, err)
		}
	}
	paths := make([]string, ReleaseFilterBatchSize)
	for i := range paths {
		paths[i] = filterTestPath
	}
	ctx, endpoint, err := ReleaseHeadsRequest(t.Context(), paths)
	if err != nil || endpoint != releaseFilterEndpoint {
		t.Fatal(endpoint, err)
	}
	doc := ctx.Value(filterDocument{}).(string)
	for _, field := range []string{headTestFields, headTestSort, headTestDepth} {
		if strings.Count(doc, field) != ReleaseFilterBatchSize || strings.Contains(doc, filterTestAssets) {
			t.Fatal(field)
		}
	}
}

const (
	headTestLimitTag  = `{"data":{"r0":{"tagName":"RATE_LIMITED"}}}`
	headTestOtherPath = "Owner/second"
	headTestLimited   = `{"data":null,"errors":[{"type":"RATE_LIMITED"}]}`
)

func TestReleaseHeadsSharedCooldown(t *testing.T) {
	if graphLimitResponse([]byte(headTestLimitTag)) {
		t.Fatal(headTestLimitTag)
	}
	for _, remaining := range []string{text129, zeroText} {
		s := New(nil, false)
		account := s.NewAccountTransport()
		calls := emptyCount
		account.readTransport(testListAccountID, nil).(*http.Transport).RegisterProtocol(httpsScheme, diagnosticTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			res := budgetResponse(req, http.StatusOK)
			res.Body = io.NopCloser(strings.NewReader(headTestLimited))
			res.Header.Set(headerXRateLimitRemaining, remaining)
			res.Header.Set(headerXRateLimitResource, string(graphResource))
			if remaining != zeroText {
				res.Header.Set(headerRetryAfter, test120)
			}
			return res, nil
		}))
		before := time.Now()
		for _, path := range []string{filterTestPath, headTestOtherPath} {
			ctx, target, err := ReleaseHeadsRequest(t.Context(), []string{path})
			if err != nil {
				t.Fatal(err)
			}
			res, err := account.API(ctx, testListAccountID, target, testListCredential)
			if res != nil {
				res.Body.Close()
			}
			if !errors.Is(err, ErrBudget) || calls != singleItem || !RetryAt(err).After(before.Add(time.Minute)) {
				t.Error(path, calls, err, RetryAt(err))
			}
		}
		if err := s.budget.take(t.Context(), apiHost, time.Now()); errors.Is(err, ErrBudget) != (remaining != zeroText) {
			t.Error(remaining, err)
		}
		s.Close()
	}
}
