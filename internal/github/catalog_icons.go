package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	catalogIconsFile  = "/contents/icons.json?ref="
	catalogIconIndex  = "/contents/icons-index.json?ref="
	catalogListings   = "/contents/listings.json?ref="
	catalogPartPrefix = "/contents/icons-"
	catalogPartSuffix = ".part?ref="
)

// Request raw bytes while retaining the smaller metadata limit in CatalogReader.read.
type iconContents struct{ HTTPDoer }

func (c iconContents) Do(req *http.Request) (*http.Response, error) {
	req.Header.Set(headerAccept, CatalogMedia)
	return c.HTTPDoer.Do(req)
}

// MarketIcons reads the legacy single-file pack at the verified commit.
func (c CatalogReader) MarketIcons(ctx context.Context, commit string) ([]byte, error) {
	ctx = network.WithRouteStage(ctx, network.MarketIcons)
	return c.marketMetadata(ctx, commit, network.CatalogLegacyIcons, catalogIconsFile)
}

// MarketListings is optional on publications predating the listing index.
// Always read the official file at the already verified catalog commit.
func (c CatalogReader) MarketListings(ctx context.Context, commit string) ([]byte, error) {
	return c.marketMetadata(network.MarketRequest(ctx), commit, network.CatalogListings, catalogListings)
}

func (c CatalogReader) marketMetadata(ctx context.Context, commit string, kind network.CatalogResource, file string) ([]byte, error) {
	if c.Raw != nil && ValidCommit(commit) {
		data, err := c.rawJSON(ctx, ProjectCatalog, commit, kind, catalogMetadataLimit)
		if !marketFileCanRetry(ctx, err) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	return c.optionalMarketFile(ctx, file, commit)
}

func marketFileCanRetry(ctx context.Context, err error) bool {
	return network.RawFallback(ctx, err) && !errors.Is(err, ErrCatalogIdentity) && !errors.Is(err, ErrCatalog)
}

func (c CatalogReader) MarketIconIndex(ctx context.Context, commit string) (result []byte, resultErr error) {
	start := time.Now()
	defer func() { network.RouteStep(ctx, network.MarketIndexDone, start, resultErr) }()
	ctx = network.WithRouteStage(ctx, network.MarketIndex)
	if c.Market != nil && ValidCommit(commit) {
		data, err := c.Market.Index(ctx, commit)
		if err == nil && !json.Valid(data) {
			err = network.ErrMarketFile
		}
		if !marketFileCanRetry(ctx, err) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	return c.optionalMarketFile(ctx, catalogIconIndex, commit)
}

// A manifest can never supply a URL, pathname or ref. Missing parts are errors.
func (c CatalogReader) MarketIconPart(ctx context.Context, commit string, index int, digest string) ([]byte, error) {
	if !ValidCommit(commit) || index < emptyCount {
		return nil, ErrCatalog
	}
	ctx = network.WithRouteStage(ctx, network.MarketIcons)
	if c.Market != nil {
		data, err := c.Market.IconPart(ctx, commit, index, digest)
		if !marketFileCanRetry(ctx, err) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	c.HTTP = iconContents{c.HTTP}
	data, _, err := c.read(ctx, ProjectCatalog, catalogPartPrefix+strconv.Itoa(index)+catalogPartSuffix+commit, CatalogBinding{})
	return data, err
}

func (c CatalogReader) optionalMarketFile(ctx context.Context, file, commit string) ([]byte, error) {
	if !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	c.HTTP = iconContents{c.HTTP}
	b, _, err := c.read(ctx, ProjectCatalog, file+commit, CatalogBinding{})
	var status *network.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return nil, nil
	}
	return b, err
}
