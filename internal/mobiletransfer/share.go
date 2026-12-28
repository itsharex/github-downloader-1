package mobiletransfer

import (
	"net/url"
	"path"
	"strings"
	"unicode"

	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	unknownSize = -1
	pathSep     = "/"
	unsafeLink  = "?#"
	invalidName = "\\\x00"
	dotName     = "."
	parentName  = ".."
)

const publicPrefix = "https://github.com/"

// SharedQueries discards prose and signed links before the UI sees them.
func SharedQueries(text string) []github.Query {
	var out []github.Query
	seen := make(map[github.Query]bool)
	for _, word := range strings.Fields(text) {
		if !strings.HasPrefix(word, publicPrefix) || strings.ContainsAny(word, unsafeLink) {
			continue
		}
		u, err := url.Parse(word)
		if err != nil || path.Clean(u.Path) != strings.TrimSuffix(u.Path, pathSep) || strings.IndexFunc(u.Path, unicode.IsControl) >= unset || strings.ContainsAny(u.Path, invalidName) {
			continue
		}
		q, err := github.Parse(word)
		if err != nil {
			continue
		}
		k := q
		k.Owner, k.Repo = strings.ToLower(q.Owner), strings.ToLower(q.Repo)
		if q.AssetURL != emptyID {
			if _, ok := DirectAsset(q); !ok {
				continue
			}
			k.AssetURL = strings.TrimPrefix(u.EscapedPath(), pathSep+q.Owner+pathSep+q.Repo)
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, q)
		}
	}
	return out
}

// An unconfirmed URL carries no guessed release tag, ID or digest.
func DirectAsset(q github.Query) (downloader.Selection, bool) {
	u, err := url.Parse(q.AssetURL)
	if err != nil || q.AssetURL == emptyID || strings.HasSuffix(u.Path, pathSep) {
		return downloader.Selection{}, false
	}
	name, err := url.PathUnescape(path.Base(u.EscapedPath()))
	if err != nil || name == emptyID || strings.ContainsAny(name, invalidName+pathSep) || name == dotName || name == parentName {
		return downloader.Selection{}, false
	}
	return downloader.Selection{Name: name, Resource: downloader.Resource{Owner: q.Owner, Repo: q.Repo, URL: q.AssetURL, Size: unknownSize}}, true
}
