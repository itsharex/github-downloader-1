package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	searchResultLifetime = 5 * time.Minute
	mobileSearchLifetime = 12 * time.Hour
	searchEmptyLifetime  = time.Minute
	searchCacheLimit     = 32
	searchCacheEvent     = "mobile_search_cache"
	searchScopeFormat    = "%d/%t/%s"
	searchDigestFormat   = "%x"
)

// Generation is process-local. The disk key binds the account and canonical search URL.
type searchAccount struct {
	id         int64
	generation uint64
	active     bool
}

type searchPageKey struct {
	searchAccount
	term string
	page int
}

type storedSearchPage struct {
	github.SearchPage
	Saved time.Time
}

func (k searchPageKey) digest() string {
	endpoint, err := network.RepositorySearchPageURL(k.term, k.page)
	if err != nil {
		return emptyString
	}
	scope := fmt.Sprintf(searchScopeFormat, k.id, k.active, endpoint)
	return fmt.Sprintf(searchDigestFormat, sha256.Sum256([]byte(scope)))
}

type cachedSearchPage struct {
	result               github.SearchPage
	saved, expires, used time.Time
}

type searchWaiter struct{ ctx context.Context }
type pendingSearch struct {
	done     chan struct{}
	cancel   context.CancelFunc
	waiters  map[*searchWaiter]struct{}
	refresh  bool
	result   github.SearchPage
	fallback *github.SearchPage
	err      error
}

// Check actual contexts too: a second submission can arrive before a cancelled
// caller has run its cleanup, including when searching A, B, then A again.
func (p *pendingSearch) wanted() bool {
	for waiter := range p.waiters {
		if waiter.ctx.Err() == nil {
			return true
		}
	}
	return false
}

type projectSearchCache struct {
	mu      sync.Mutex
	owner   *searchAccount
	pages   map[searchPageKey]cachedSearchPage
	pending map[searchPageKey]*pendingSearch
}

func (a *App) projectAccount() searchAccount {
	if a.GitHub.Account == nil {
		return searchAccount{}
	}
	s := a.GitHub.Account.Snapshot()
	return searchAccount{s.ID, s.Generation, s.Active}
}

// ClearProjectSearch drops the account's query strings and detaches any in-flight requests.
func (a *App) ClearProjectSearch() {
	cache := &a.search
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.reset()
	a.dropSearchPages(unsetID)
}

func (cache *projectSearchCache) reset() {
	cache.owner = nil
	clear(cache.pages)
	for _, p := range cache.pending {
		p.cancel()
	}
	clear(cache.pending)
}

func (a *App) dropSearchPages(id int64) {
	if a.mobile && a.Store != nil {
		if err := a.Store.DropSearchPages(context.Background(), id); err != nil {
			a.RecordEvent(searchCacheEvent, err)
		}
	}
}

// InvalidateProjectSearch drops all pages containing a stale repository
// identity without invalidating unrelated search terms.
func (a *App) InvalidateProjectSearch(id int64) {
	a.search.mu.Lock()
	defer a.search.mu.Unlock()
	for key, page := range a.search.pages {
		if slices.ContainsFunc(page.result.Items, func(item github.SearchResult) bool { return item.ID == id }) {
			delete(a.search.pages, key)
		}
	}
	a.dropSearchPages(id)
}

func (a *App) rememberSearchPage(key searchPageKey, result github.SearchPage, saved time.Time) {
	cache := &a.search
	if cache.pages == nil {
		cache.pages = make(map[searchPageKey]cachedSearchPage)
	}
	if _, replacing := cache.pages[key]; !replacing && len(cache.pages) >= searchCacheLimit {
		var oldest searchPageKey
		var used time.Time
		for k, p := range cache.pages {
			if used.IsZero() || p.used.Before(used) {
				oldest, used = k, p.used
			}
		}
		delete(cache.pages, oldest)
	}
	ttl := searchResultLifetime
	if a.mobile {
		ttl = mobileSearchLifetime
	} else if len(result.Items) == emptyCount {
		ttl = searchEmptyLifetime
	}
	result.FetchedAt = saved
	cache.pages[key] = cachedSearchPage{result: result, saved: saved, expires: saved.Add(ttl), used: time.Now()}
}

func (a *App) restoreSearchPage(ctx context.Context, key searchPageKey) {
	digest := key.digest()
	if digest == emptyString {
		return
	}
	var saved storedSearchPage
	err := a.Store.Get(ctx, store.SearchPagePrefix+digest, &saved)
	if errors.Is(err, sql.ErrNoRows) || ctx.Err() != nil {
		return
	}
	if err != nil {
		a.RecordEvent(searchCacheEvent, err)
		return
	}
	if saved.Saved.IsZero() || saved.Saved.After(time.Now()) || !saved.ValidCache() {
		return
	}
	a.rememberSearchPage(key, saved.SearchPage, saved.Saved)
}

func copySearchPage(p github.SearchPage) github.SearchPage {
	p.Items = slices.Clone(p.Items)
	return p
}

// SearchProjects caches the complete validated candidate set per term and account. Local state is merged by Match.
func (a *App) SearchProjects(ctx context.Context, term string) (github.SearchPage, error) {
	return a.SearchProjectPage(ctx, term, firstSearchPage)
}

const firstSearchPage = 1

func (a *App) SearchProjectPage(ctx context.Context, term string, page int) (github.SearchPage, error) {
	return a.searchProjectPage(ctx, term, page, false)
}

// RefreshProjectSearch requests a complete first page even when the saved page is fresh.
func (a *App) RefreshProjectSearch(ctx context.Context, term string) (github.SearchPage, error) {
	return a.searchProjectPage(ctx, term, firstSearchPage, true)
}

func (a *App) searchProjectPage(ctx context.Context, term string, page int, refresh bool) (github.SearchPage, error) {
	if err := ctx.Err(); err != nil {
		return github.SearchPage{}, err
	}
	cache := &a.search
	cache.mu.Lock()
	key := searchPageKey{a.projectAccount(), term, page}
	if a.mobile && a.Store != nil {
		if cache.owner == nil || *cache.owner != key.searchAccount {
			if cache.owner != nil {
				cache.reset()
				a.dropSearchPages(unsetID)
			}
			owner := key.searchAccount
			cache.owner = &owner
		}
		if _, ok := cache.pages[key]; !ok && cache.pending[key] == nil {
			a.restoreSearchPage(ctx, key)
		}
		if err := ctx.Err(); err != nil {
			cache.mu.Unlock()
			return github.SearchPage{}, err
		}
		if key.searchAccount != a.projectAccount() {
			cache.mu.Unlock()
			return github.SearchPage{}, auth.ErrChanged
		}
	}
	now := time.Now()
	if hit, ok := cache.pages[key]; ok && !refresh {
		if now.Before(hit.expires) {
			hit.used = now
			cache.pages[key] = hit
			cache.mu.Unlock()
			return copySearchPage(hit.result), nil
		}
		// Keep an expired Android page until its replacement succeeds.
		// Invalidation and account changes must still win during the request.
		if !a.mobile {
			delete(cache.pages, key)
		}
	}
	p := cache.pending[key]
	waiter := &searchWaiter{ctx}
	if p == nil || !p.wanted() {
		if p != nil {
			p.cancel()
		}
		if cache.pending == nil {
			cache.pending = make(map[searchPageKey]*pendingSearch)
		}
		call, cancel := context.WithCancel(context.WithoutCancel(ctx))
		p = &pendingSearch{done: make(chan struct{}), cancel: cancel, waiters: map[*searchWaiter]struct{}{waiter: {}}}
		cache.pending[key] = p
		go a.fetchProjectPage(call, key, p)
	} else {
		p.waiters[waiter] = struct{}{}
	}
	p.refresh = p.refresh || refresh
	cache.mu.Unlock()
	select {
	case <-p.done:
		if err := ctx.Err(); err != nil {
			return github.SearchPage{}, err
		}
		// A normal query and a manual refresh can share one network call.
		// Only the normal query may treat a cached fallback as a result.
		if !refresh && p.fallback != nil {
			return copySearchPage(*p.fallback), nil
		}
		if refresh && p.err == nil && p.result.Partial {
			return github.SearchPage{}, github.ErrSearchResponse
		}
		return copySearchPage(p.result), p.err
	case <-ctx.Done():
		cache.mu.Lock()
		delete(p.waiters, waiter)
		last := len(p.waiters) == emptyCount
		if last {
			if cache.pending[key] == p {
				delete(cache.pending, key)
			}
			p.cancel()
		}
		cache.mu.Unlock()
		if last {
			<-p.done
		}
		return github.SearchPage{}, ctx.Err()
	}
}

func (a *App) fetchProjectPage(ctx context.Context, key searchPageKey, p *pendingSearch) {
	defer p.cancel()
	defer close(p.done)
	account := auth.Snapshot{ID: key.id, Generation: key.generation, Active: key.active}
	p.result, p.err = a.GitHub.SearchPageFor(ctx, key.term, key.page, account)
	cache := &a.search
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.pending[key] != p {
		p.result, p.err = github.SearchPage{}, context.Canceled
		return
	}
	delete(cache.pending, key)
	if key.searchAccount != a.projectAccount() {
		p.result, p.err = github.SearchPage{}, auth.ErrChanged
	} else if p.wanted() {
		if p.err == nil && !p.result.Partial {
			p.err = a.commitSearchPage(ctx, key, p.result, p.refresh)
		} else if a.mobile && (github.CanReuseRelease(ctx, p.err) || p.err == nil && p.result.Partial) {
			if old, ok := cache.pages[key]; ok {
				old.result.StaleAt = old.saved
				p.fallback = &old.result
			}
		}
	}
}

// Called under search.mu. A refreshed ranking makes earlier page boundaries invalid.
func (a *App) commitSearchPage(ctx context.Context, key searchPageKey, result github.SearchPage, refresh bool) error {
	now := result.FetchedAt
	var obsolete []searchPageKey
	if refresh {
		for next := key; next.page < network.SearchPageLimit; {
			next.page++
			obsolete = append(obsolete, next)
		}
	}
	if a.mobile && a.Store != nil {
		var digests []string
		for _, k := range obsolete {
			digests = append(digests, k.digest())
		}
		page := storedSearchPage{SearchPage: result, Saved: now}
		if err := a.Store.SaveSearchPage(ctx, key.digest(), page, searchCacheLimit, digests...); err != nil {
			a.RecordEvent(searchCacheEvent, err)
			if refresh {
				return err
			}
		}
	}
	for _, k := range obsolete {
		delete(a.search.pages, k)
		if pending := a.search.pending[k]; pending != nil {
			delete(a.search.pending, k)
			pending.cancel()
		}
	}
	a.rememberSearchPage(key, result, now)
	return nil
}
