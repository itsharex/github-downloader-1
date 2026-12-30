package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
)

func TestMarketStatsFileRawOnly(t *testing.T) {
	data := []byte(testMarketRepo)
	other := strings.Replace(testMarketRepo, testMarketOwner, testWrongOwner, singleItem)
	hash := sha256.Sum256(data)
	file := StatsFile{Version: marketIndexVersion, SHA256: hex.EncodeToString(hash[:]), Size: len(data)}
	body := func(value string) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(value))}
	}
	var rawErr error
	raw, api := emptyCount, emptyCount
	rawBody := testMarketRepo
	c := CatalogReader{HTTP: doerFunc(func(r *http.Request) (*http.Response, error) {
		api++
		return nil, ErrCatalog
	}), Raw: func(ctx context.Context, name, commit string, kind network.CatalogResource) (*http.Response, error) {
		raw++
		if name != ProjectCatalog || kind != network.CatalogStats || commit != catSHA || !network.IsMarketRequest(ctx) {
			t.Fatal(name, commit, kind)
		}
		if rawErr != nil {
			return nil, rawErr
		}
		return body(rawBody), nil
	}}
	data, err := c.MarketStats(t.Context(), catSHA, file)
	if err != nil || string(data) != testMarketRepo || api != emptyCount || raw != singleItem {
		t.Fatal(err, api, raw)
	}
	rawBody = other
	if _, err = c.MarketStats(t.Context(), catSHA, file); !errors.Is(err, network.ErrMarketFile) {
		t.Fatal(err)
	}
	before := emptyCount
	for _, cause := range []error{network.TLSTimeout, network.ErrBudget, &network.StatusError{Status: http.StatusNotFound}} {
		rawErr = cause
		if _, err = c.MarketStats(t.Context(), catSHA, file); !errors.Is(err, cause) || api != before {
			t.Fatal(err, api)
		}
	}
	sent := raw
	file.Size = catalogMetadataLimit + singleItem
	if _, err = c.MarketStats(t.Context(), catSHA, file); !errors.Is(err, ErrCatalog) || raw != sent || api != before {
		t.Fatal(err, raw, api)
	}
}
