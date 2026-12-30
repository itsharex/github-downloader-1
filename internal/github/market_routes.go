package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/net/html"
)

const (
	marketWebBudget    = 15 * time.Second
	marketTreeBudget   = 8 * time.Second
	marketBlobURL      = catalogHost + ProjectCatalog + catalogPage
	marketMarker       = "catalog-index.sha256-"
	marketTreeFile     = "file"
	marketBranch       = "catalog"
	marketTreeURL      = catalogHost + ProjectCatalog + "/tree/" + marketBranch
	marketBranchType   = "branch"
	marketMetaTag      = "meta"
	marketScriptTag    = "script"
	marketDataTarget   = "data-target"
	marketData         = "react-app.embeddedData"
	metaName           = "name"
	metaContent        = "content"
	metaRepoID         = "octolytics-dimension-repository_id"
	metaOwnerID        = "octolytics-dimension-user_id"
	metaFullName       = "octolytics-dimension-repository_nwo"
	metaPublic         = "octolytics-dimension-repository_public"
	marketIndexVersion = 1
	marketPageMissing  = "market branch information unavailable"
)

func marketIdentity(b CatalogBinding) bool {
	return b.RepoID == store.MarketRepository && b.OwnerID == store.MarketOwner && strings.EqualFold(b.Name, ProjectCatalog)
}

type marketRef struct{ Name, RefType, CurrentOid string }
type marketDirectory struct {
	Items []struct{ Name, Path, ContentType string }
}

var errMarketPageMissing = errors.New(marketPageMissing)

// Both official views bind the directory to a public repository and branch.
// Reserve time for the file view even if the directory view stalls.
func (c CatalogReader) webMarket(ctx context.Context) (binding CatalogBinding, resultErr error) {
	start := time.Now()
	defer func() { network.RouteStep(ctx, network.MarketWebDone, start, resultErr) }()
	ctx = network.WithRouteStage(ctx, network.MarketWeb)
	ctx, cancel := context.WithTimeout(network.FirstHop(ctx), marketWebBudget)
	defer cancel()
	first, stop := context.WithTimeout(ctx, marketTreeBudget)
	binding, err := c.marketPage(first, marketTreeURL)
	stop()
	if err == nil || !network.RawFallback(ctx, err) || errors.Is(err, ErrCatalogIdentity) || errors.Is(err, ErrCatalog) {
		return binding, err
	}
	if reason := network.TLSReason(err); reason != emptyString && reason != network.TLSTimeout && reason != network.TLSInterrupted {
		return CatalogBinding{}, err
	}
	network.RouteFallback(ctx, err)
	return c.marketPage(ctx, marketBlobURL)
}

func (c CatalogReader) marketPage(ctx context.Context, endpoint string) (CatalogBinding, error) {
	client := Client{HTTP: c.HTTP}
	doc, err := client.readHTML(ctx, endpoint)
	if err != nil {
		return CatalogBinding{}, err
	}
	var digest string
	var commit string
	var wrongRef bool
	meta := make(map[string]string)
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case marketMetaTag:
			meta[attr(n, metaName)] = attr(n, metaContent)
		case marketScriptTag:
			if attr(n, marketDataTarget) != marketData {
				return
			}
			var data struct {
				Payload struct {
					CodeViewTreeRoute struct {
						RefInfo marketRef
						Tree    marketDirectory
					}
					CodeViewBlobLayoutRoute struct {
						RefInfo marketRef
						Path    string
					}
					CodeViewFileTreeLayoutRoute struct{ FileTree map[string]marketDirectory }
				}
			}
			if json.Unmarshal([]byte(nodeText(n)), &data) != nil {
				return
			}
			tree := data.Payload.CodeViewTreeRoute
			ref, directory := tree.RefInfo, tree.Tree
			if endpoint == marketBlobURL {
				blob := data.Payload.CodeViewBlobLayoutRoute
				if blob.Path != string(network.CatalogList) {
					return
				}
				ref, directory = blob.RefInfo, data.Payload.CodeViewFileTreeLayoutRoute.FileTree[emptyString]
			}
			if ref.Name == marketBranch && ref.RefType == marketBranchType {
				if commit != emptyString && commit != ref.CurrentOid {
					wrongRef = true
				}
				for _, item := range directory.Items {
					sum, ok := strings.CutPrefix(item.Name, marketMarker)
					if !ok {
						continue
					}
					decoded, err := hex.DecodeString(sum)
					if err != nil || len(decoded) != sha256.Size || item.Name != item.Path || item.ContentType != marketTreeFile || digest != emptyString {
						wrongRef = true
					}
					digest = sum
				}
				commit = ref.CurrentOid
			} else if ref.Name != emptyString || ref.RefType != emptyString {
				wrongRef = true
			}
		}
	})
	if wrongRef {
		return CatalogBinding{}, ErrCatalog
	}
	// A partial page cannot override a conflicting identity already present.
	expected := map[string]string{metaRepoID: strconv.Itoa(store.MarketRepository), metaOwnerID: strconv.Itoa(store.MarketOwner), metaFullName: ProjectCatalog, metaPublic: strconv.FormatBool(true)}
	missing := !ValidCommit(commit)
	for key, want := range expected {
		if meta[key] == emptyString {
			missing = true
			continue
		}
		if meta[key] != want {
			return CatalogBinding{}, ErrCatalogIdentity
		}
	}
	if missing {
		return CatalogBinding{}, errMarketPageMissing
	}
	return CatalogBinding{RepoID: store.MarketRepository, OwnerID: store.MarketOwner, Name: ProjectCatalog, Commit: commit, IndexSHA: digest, Representation: CatalogMedia}, nil
}

// MarketListIndex can also rediscover optional extensions after a client
// upgrade on an unchanged commit. An absent index denotes a legacy source.
func (c CatalogReader) MarketListIndex(ctx context.Context, commit string) ([]byte, error) {
	if c.Market == nil || !ValidCommit(commit) {
		return nil, ErrCatalog
	}
	ctx = network.WithRouteStage(network.MarketRequest(ctx), network.MarketIndex)
	if c.Proof.Commit == commit && c.Proof.IndexSHA != emptyString {
		return c.verifiedMetadata(ctx, commit, network.CatalogRootIndex, c.Proof.IndexSHA)
	}
	data, err := c.Market.CatalogIndex(ctx, commit)
	return optionalRaw(ctx, data, err)
}

func (c CatalogReader) catalogData(ctx context.Context, b *CatalogFile, snapshot string) (result []byte, resultErr error) {
	start := time.Now()
	defer func() { network.RouteStep(ctx, network.MarketListDone, start, resultErr) }()
	ctx = network.WithRouteStage(ctx, network.MarketList)
	if c.Market != nil || network.IsMarketRequest(ctx) {
		var raw []byte
		var err error
		if c.Market != nil {
			c.Proof = MarketProof{Commit: b.Commit, IndexSHA: b.IndexSHA}
			raw, err = c.MarketListIndex(ctx, b.Commit)
			if err != nil {
				if b.SignedHead != emptyString || !network.RawFallback(ctx, err) || errors.Is(err, network.ErrMarketFile) {
					return nil, err
				}
				network.RouteFallback(ctx, err)
			}
		}
		if raw == nil {
			// Older publications may only have a digest in the artwork
			// manifest. If unavailable, only official Raw can serve the list.
			raw, err = c.MarketIconIndex(ctx, b.Commit)
			if err != nil {
				if c.Raw == nil || !network.MarketFallback(err) {
					return nil, err
				}
				network.RouteFallback(ctx, err)
			}
			b.IconIndex = raw
		} else {
			b.CatalogIndex = raw
		}
		if raw != nil {
			var index struct {
				Version  int
				ID       string `json:"catalog_id"`
				Snapshot string `json:"snapshot_hash"`
			}
			if json.Unmarshal(raw, &index) != nil || index.Version != marketIndexVersion || index.ID != store.MarketCatalog || index.Snapshot == emptyString {
				return nil, ErrCatalog
			}
			if digest, err := hex.DecodeString(index.Snapshot); err != nil || len(digest) != sha256.Size {
				return nil, ErrCatalog
			}
			if index.Snapshot == snapshot {
				return nil, nil
			}
			return c.Market.Catalog(ctx, b.Commit, index.Snapshot)
		}
		// A legacy publication can be read directly from its official
		// commit. An unverified file is never forwarded to a relay.
		if c.Raw == nil {
			return nil, ErrCatalog
		}
		return c.rawJSON(ctx, b.Name, b.Commit, network.CatalogList, catalogLimit)
	}
	// Ordinary subscriptions and publisher verification retain Contents.
	if c.Raw != nil {
		data, err := c.rawJSON(ctx, b.Name, b.Commit, network.CatalogList, catalogLimit)
		if !network.RawFallback(ctx, err) || errors.Is(err, ErrCatalogIdentity) || errors.Is(err, ErrCatalog) {
			return data, err
		}
		network.RouteFallback(ctx, err)
	}
	data, _, err := c.read(ctx, b.Name, catalogFile+b.Commit, CatalogBinding{})
	return data, err
}

func (c CatalogReader) rawJSON(ctx context.Context, repo, commit string, kind network.CatalogResource, limit int64) ([]byte, error) {
	res, err := c.Raw(ctx, repo, commit, kind)
	if err != nil {
		return nil, err
	}
	data, err := network.ReadRawResponse(res, limit)
	if err == nil && !json.Valid(data) {
		return nil, network.ErrMarketFile
	}
	return data, err
}
