package network

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type searchRequest struct{}
type searchPageScope struct {
	term string
	page int
}

const SearchPageLimit = 10

// WithSearchPage permits only the locally selected term and page. A response
// Link is never used as the target of an anonymous or authenticated request.
func WithSearchPage(ctx context.Context, term string, page int) context.Context {
	return context.WithValue(ctx, searchPageScope{}, searchPageScope{term, page})
}

const (
	SearchTermLimit = 128
	SearchFetchSize = 100
	searchRoot      = "/search/"
	searchPath      = searchRoot + "repositories"
	searchBase      = httpsPrefix + apiHost + searchPath + "?"
	searchScope     = " in:name,description is:public"
	searchTermKey   = "q"
	searchSpace     = " "
	searchSymbols   = "-_.+#"
	searchExclusion = "-"
	searchReserved  = `(?i)^(?:(?:and|or|not|bearer)$|gh[pousr]_|github_pat_)`
	errSearchSize   = "repository search response too large"
)

var (
	reservedSearchWord = regexp.MustCompile(searchReserved)
	ErrSearchSize      = errors.New(errSearchSize)
)

// ValidSearchTerm accepts normalized words, never caller-supplied qualifiers.
func ValidSearchTerm(term string) bool {
	if term == emptyString || utf8.RuneCountInString(term) > SearchTermLimit {
		return false
	}
	hasName := false
	for word := range strings.SplitSeq(term, searchSpace) {
		if word == emptyString || strings.HasPrefix(word, searchExclusion) || reservedSearchWord.MatchString(word) {
			return false
		}
		for _, r := range word {
			switch {
			case unicode.IsLetter(r), unicode.IsDigit(r):
				hasName = true
			case unicode.IsMark(r), strings.ContainsRune(searchSymbols, r):
			default:
				return false
			}
		}
	}
	return hasName
}

// RepositorySearchURL is shared by the anonymous and authenticated transports.
func RepositorySearchURL(term string) (string, error) {
	return RepositorySearchPageURL(term, firstPage)
}

func RepositorySearchPageURL(term string, page int) (string, error) {
	if page < firstPage || page > SearchPageLimit || !ValidSearchTerm(term) {
		return emptyString, ErrAccountEndpoint
	}
	query := url.Values{
		searchTermKey: {term + searchScope},
		pageParam:     {strconv.Itoa(page)},
		pageSizeParam: {strconv.Itoa(SearchFetchSize)},
	}
	return searchBase + query.Encode(), nil
}

// Reconstruct the endpoint to reject duplicate keys, other scopes and
// non-canonical paths, ports or encodings before credentials are attached.
func allowedSearchURL(ctx context.Context, u *url.URL) bool {
	scope, scoped := ctx.Value(searchPageScope{}).(searchPageScope)
	if !scoped {
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return false
		}
		term, ok := strings.CutSuffix(query.Get(searchTermKey), searchScope)
		if !ok {
			return false
		}
		scope = searchPageScope{term, firstPage}
	}
	want, err := RepositorySearchPageURL(scope.term, scope.page)
	return err == nil && u.String() == want
}
