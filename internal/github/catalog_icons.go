package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

// MarketIcons reads the legacy single-file pack at the verified commit.
func (c CatalogReader) MarketIcons(ctx context.Context, commit string) ([]byte, error) {
	ctx = network.WithRouteStage(ctx, network.MarketIcons)
	if c.Proof.Commit == commit && c.Proof.Icons != nil {
		return c.metadataFile(ctx, commit, network.CatalogLegacyIcons, *c.Proof.Icons)
	}
	return c.marketMetadata(ctx, commit, network.CatalogLegacyIcons)
}

// MarketListings is optional on publications predating the listing index.
// Only a matching catalog descriptor authorizes forwarding it.
func (c CatalogReader) MarketListings(ctx context.Context, commit string) ([]byte, error) {
	ctx = network.WithRouteStage(ctx, network.MarketListings)
	if c.Proof.Commit == commit && c.Proof.Listings != nil {
		return c.metadataFile(ctx, commit, network.CatalogListings, *c.Proof.Listings)
	}
	return c.marketMetadata(ctx, commit, network.CatalogListings)
}

func (c CatalogReader) marketMetadata(ctx context.Context, commit string, kind network.CatalogResource) ([]byte, error) {
	if c.Raw == nil || !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	data, err := c.rawJSON(network.MarketRequest(ctx), ProjectCatalog, commit, kind, catalogMetadataLimit)
	return optionalRaw(ctx, data, err)
}

// Only a missing optional file denotes a legacy publication. A transfer
// failure must not overwrite a verified cache or start an API request.
func optionalRaw(ctx context.Context, data []byte, err error) ([]byte, error) {
	var status *network.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound && network.RawFallback(ctx, err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (c CatalogReader) MarketIconIndex(ctx context.Context, commit string) (result []byte, resultErr error) {
	start := time.Now()
	defer func() { network.RouteStep(ctx, network.MarketIndexDone, start, resultErr) }()
	if !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	if c.Market == nil {
		return nil, nil
	}
	ctx = network.WithRouteStage(network.MarketRequest(ctx), network.MarketIndex)
	if c.Proof.Commit == commit {
		if c.Proof.IconsIndex != nil {
			return c.metadataFile(ctx, commit, network.CatalogIconIndex, *c.Proof.IconsIndex)
		}
		if c.Proof.Icons != nil {
			// A publisher declaring only icons.json has a complete single pack.
			return nil, nil
		}
	}
	data, err := c.Market.Index(ctx, commit)
	if err == nil && !json.Valid(data) {
		return nil, network.ErrMarketFile
	}
	return optionalRaw(ctx, data, err)
}

// A manifest can never supply a URL, pathname or ref. Missing parts are errors.
func (c CatalogReader) MarketIconPart(ctx context.Context, commit string, index int, digest string) ([]byte, error) {
	if !ValidCommit(commit) || index < emptyCount {
		return nil, ErrCatalog
	}
	ctx = network.WithRouteStage(ctx, network.MarketIcons)
	if c.Market == nil {
		return nil, ErrCatalog
	}
	return c.Market.IconPart(ctx, commit, index, digest)
}
