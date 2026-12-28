package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	mobilePreviewTTL       = 12 * time.Hour
	historyRefreshPrefix   = "history-refresh/"
	legacyTrackingPageSize = 5
	reducedReleasePageSize = 5
	minReleasePageSize     = 1
	MaxPickerPage          = 100
	nextReleaseLink        = `rel="next"`
	menuHeadPrefix         = "path-menu/"
	listedAPKSuffix        = ".apk"
)

type ReleaseListPage struct {
	Items              []Release
	Number, Size       int
	More               bool
	ETag, LastModified string
	FetchedAt          time.Time
	Stale              bool `json:"-"` // Display only. Refresh failed, keep the original observation time.
	TrackingUpdated    bool `json:"-"`
	ConfirmedEmpty     bool `json:"-"` // A complete search traversal found no public releases.
	links              []string
	rawCount           int
	reduced            bool
}

func releasePageKey(prefix, owner, repo string, size, page int) string {
	return prefix + releasePageCachePrefix + fmt.Sprintf(releasePageURLFormat, owner, repo, size, page)
}

// A nil Items slice indicates a validated 304. An empty 200 response must
// remain distinguishable even if every release on this page is a draft.
func (c *Client) readList(ctx context.Context, q Query, a auth.Snapshot, page, size int, etag, modified string) (result ReleaseListPage, err error) {
	result, err = c.fetchListPage(ctx, q, a, page, size, etag, modified)
	// Tracking relies on a continuous sequence. Interactive search can
	// instead let the user explicitly advance past an empty page.
	if err == nil && result.More && result.rawCount == previewNoRows {
		return result, ErrSubscriptionPage
	}
	return result, err
}

func (c *Client) fetchListPage(ctx context.Context, q Query, a auth.Snapshot, page, size int, etag, modified string) (result ReleaseListPage, err error) {
	endpoint := fmt.Sprintf(releasePageURLFormat, q.Owner, q.Repo, size, page)
	req, err := apiRequest(network.SubscriptionRequest(ctx, q.Owner, q.Repo), endpoint)
	if err != nil {
		return result, err
	}
	if !a.Active {
		setValidators(req, etag, modified)
	}
	res, err := c.releaseREST(req, a, q.Owner, q.Repo)
	if err != nil {
		return result, metadataFailure(a, err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	result.Number, result.Size = page, size
	result.FetchedAt = time.Now()
	if !a.Active && res.StatusCode == http.StatusNotModified && (etag != emptyString || modified != emptyString) {
		return result, nil
	}
	var rows []Release
	if err = decodeLimitedAPI(res, &rows, network.ReleaseListResponseLimit); err != nil {
		return result, err
	}
	if rows == nil || len(rows) > size {
		return result, errors.New(errMsgInvalidReleaseList)
	}
	result.ETag, result.LastModified = res.Header.Get(headerETag), res.Header.Get(headerLastModified)
	result.links = res.Header.Values(previewLinkHeader)
	result.rawCount = len(rows)
	for _, link := range result.links {
		if strings.Contains(link, nextReleaseLink) {
			result.More = true
		}
	}
	result.Items = make([]Release, previewNoRows, len(rows))
	for _, r := range rows {
		if r.Draft {
			continue
		}
		if err = validateRelease(&r, Query{Owner: q.Owner, Repo: q.Repo, Tag: r.Tag}); err != nil {
			return result, err
		}
		r.FetchedAt = result.FetchedAt
		result.Items = append(result.Items, r)
	}
	return result, nil
}

func smallerListSize(size int, err error) (int, bool) {
	if size <= minReleasePageSize || !errors.Is(err, network.ErrSubscriptionPageSize) {
		return size, false
	}
	if size > reducedReleasePageSize {
		return reducedReleasePageSize, true
	}
	return minReleasePageSize, true
}

const listedNotesRunes = 160
const listedNotesEnd = "…"

// Keep a small display hint without turning a list response into a detail record.
func (r *Release) summarizeNotes() {
	if r.Body == emptyString {
		return
	}
	notes := strings.TrimSpace(r.Body)
	count := firstIndex
	for i := range notes {
		if count == listedNotesRunes {
			r.ListedNotes = strings.TrimSpace(notes[:i]) + listedNotesEnd
			r.Body = emptyString
			return
		}
		count++
	}
	r.ListedNotes = strings.Clone(notes)
	r.Body = emptyString
}

func (p *ReleaseListPage) summarize() {
	for i := range p.Items {
		p.Items[i].summarizeAssets()
		p.Items[i].summarizeNotes()
	}
}

func (r *Release) summarizeAssets() {
	if r.Assets == nil {
		return
	}
	r.ListedAPKs = []string{}
	for _, a := range r.Assets {
		if a.State == assetUploaded && strings.HasSuffix(strings.ToLower(a.Name), listedAPKSuffix) {
			r.ListedAPKs = append(r.ListedAPKs, a.Name)
		}
	}
	r.Assets = nil
}

// Take a copy before summarize drops the body and assets. A reduced page
// establishes order, but its validators cannot be sent for a standard page.
func (p ReleaseListPage) trackedHead() Release {
	r := FirstPublished(p.Items)
	r.ETag, r.LastModified = emptyString, emptyString
	if p.Number == previewFirstPage && p.Size == ReleasesPageSize {
		r.ETag, r.LastModified = p.ETag, p.LastModified
	}
	return r
}

func (c *Client) saveMixed(ctx context.Context, q Query, r Release) error {
	c.mixedMu.Lock()
	defer c.mixedMu.Unlock()
	if previous, ok := c.readRelease(ctx, q, emptyString); ok && previous.FetchedAt.After(r.FetchedAt) {
		return nil
	}
	return c.Store.Put(ctx, releaseKey(q), r)
}

func (q Query) menuHead(bound int64) Query {
	q.repositoryID = bound
	q.cachePrefix += menuHeadPrefix
	return q
}

func (q Query) menuPageKey() string {
	return releasePageKey(q.cachePrefix, q.Owner, q.Repo, ReleasesPageSize, previewFirstPage)
}

// Older pickers saved only summaries. The first page proves order, while a
// matching official tag lookup supplies the missing body and assets.
func (c *Client) menuDetail(ctx context.Context, q Query, checked time.Time) (Release, bool) {
	var page ReleaseListPage
	key := q.menuPageKey()
	if !c.loadCache(ctx, key, &page) || page.Number != previewFirstPage || page.Size != ReleasesPageSize || !page.FetchedAt.After(checked) {
		return Release{}, false
	}
	head := page.trackedHead()
	if head.ID <= previewUnknownID || head.Provider != sourceOfficialAPI || !strings.EqualFold(head.Owner, q.Owner) || !strings.EqualFold(head.Repo, q.Repo) {
		return Release{}, false
	}
	q.Tag, q.includePrereleases = head.Tag, false
	detail, ok := c.readRelease(ctx, q, emptyString)
	if !ok || detail.Provider != sourceOfficialAPI || detail.ID != head.ID || detail.Prerelease != head.Prerelease ||
		!detail.PublishedAt.Equal(head.PublishedAt) || detail.FetchedAt.Before(head.FetchedAt) {
		return Release{}, false
	}
	detail.FetchedAt = page.FetchedAt
	detail.ETag, detail.LastModified = emptyString, emptyString
	return detail, true
}

// trackedRelease retains the full first eligible release. Subsequent pages
// cannot validate the first page, even when the first page was all drafts.
func (c *Client) trackedRelease(ctx context.Context, q Query, a auth.Snapshot) (Release, error) {
	preview := c.previewFor(q.Owner, q.Repo, q.repositoryID, a)
	previous, ok := c.readRelease(ctx, q, emptyString)
	var etag, modified string
	if ok && previous.Provider == sourceOfficialAPI && previous.ID > previewUnknownID && !previous.PublishedAt.IsZero() {
		etag, modified = previous.ETag, previous.LastModified
	}
	src := SubscriptionSource{owner: q.Owner, repo: q.Repo, id: q.repositoryID}
	key := q.menuPageKey()
	for page, size := previewFirstPage, ReleasesPageSize; page <= MaxPickerPage; {
		list, err := c.readList(ctx, q, a, page, size, etag, modified)
		etag, modified = emptyString, emptyString
		if smaller, retry := smallerListSize(size, err); retry {
			page, size = previewFirstPage, smaller
			continue
		}
		if err != nil {
			return Release{}, err
		}
		if list.Items == nil {
			// A 304 confirms only the exact page that supplied the validators.
			// Refresh its menu summary even after a manual check cleared memory.
			var saved ReleaseListPage
			if c.Store != nil && c.loadCache(ctx, key, &saved) && saved.Size == size && saved.Number == page &&
				saved.ETag == previous.ETag && saved.LastModified == previous.LastModified {
				saved.FetchedAt = list.FetchedAt
				if err := c.Store.Put(ctx, key, saved); err != nil {
					return Release{}, err
				}
			}
			previous.FetchedAt = list.FetchedAt
			return previous, nil
		}
		if id := c.ConfirmedRepositoryID(ctx, q.Owner, q.Repo); id > unsetID {
			c.observeReleases(ctx, q.Owner, q.Repo, id, list.Items, page == firstPage && !list.More, list.FetchedAt)
		}
		selected := list.trackedHead()
		list.summarize()
		list.reduced = size < ReleasesPageSize
		c.rememberPickerPage(preview, list)
		if selected.ID > previewUnknownID {
			if page == previewFirstPage && size == ReleasesPageSize {
				if c.Store != nil {
					if err := c.Store.Put(ctx, key, list); err != nil {
						return Release{}, err
					}
				}
			}
			c.confirmAssets(preview, &selected)
			return selected, nil
		}
		if !list.More {
			break
		}
		if more, err := src.next(list.links, slash+releasesSegment, size, page); err != nil || !more {
			return Release{}, ErrSubscriptionPage
		}
		page++
	}
	return Release{}, errors.New(errMsgInvalidReleaseResponse)
}

// ListReleases returns summaries only.
func (c *Client) ListReleases(ctx context.Context, owner, repo string, page int) ([]Release, error) {
	list, err := c.MenuReleases(ctx, owner, repo, page, ReleasesPageSize)
	return list.Items, err
}

func (c *Client) cachedRepositoryMenu(ctx context.Context, q Query, page, size int) (ReleaseListPage, bool) {
	key := releasePageKey(q.cachePrefix, q.Owner, q.Repo, size, page)
	var saved ReleaseListPage
	if c.Store == nil || !c.loadCache(ctx, key, &saved) || saved.Number != page || saved.Size != size {
		return ReleaseListPage{}, false
	}
	if !freshPreview(saved.FetchedAt, pickerPageTTL) || !c.PreviewFresh(ctx, q.Owner, q.Repo, saved.FetchedAt) {
		return ReleaseListPage{}, false
	}
	return c.validRepositoryMenu(ctx, q, saved)
}

func (c *Client) validRepositoryMenu(ctx context.Context, q Query, saved ReleaseListPage) (ReleaseListPage, bool) {
	if saved.FetchedAt.IsZero() || saved.FetchedAt.After(time.Now()) {
		return ReleaseListPage{}, false
	}
	var bound int64
	var err error
	if c.Store != nil {
		bound, err = c.Store.ReleaseCacheID(ctx, previewPath(q.Owner, q.Repo))
	}
	if err != nil || bound != unsetID && bound != q.repositoryID {
		return ReleaseListPage{}, false
	}
	for i := range saved.Items {
		if c.checkRevocation(ctx, q, saved.Items[i]) != nil {
			return ReleaseListPage{}, false
		}
		saved.Items[i].RepositoryID = q.repositoryID
	}
	return saved, true
}

// RequestHistoryRefresh expires all older pages without deleting the offline
// copy or invalidating verified release details and asset scans.
func (c *Client) RequestHistoryRefresh(ctx context.Context, owner, repo string, at time.Time) error {
	if c.Store == nil {
		c.discardPreview(owner, repo)
		return nil
	}
	return c.Store.Put(ctx, historyRefreshPrefix+previewPath(owner, repo), at)
}

// PublishHistory keeps the complete, unfiltered pages already read by a
// successful Android check. A latest-only check cannot supply a list: mark
// older pages for refresh on next open if the release was not in the list.
func (s *SubscriptionSource) PublishHistory(ctx context.Context, started time.Time, latest Release, manual bool) error {
	c := s.client
	if c.Store == nil {
		return nil
	}
	q := repositoryQuery(s.owner, s.repo, s.id, emptyString, true)
	refresh := manual
	var previous ReleaseListPage
	if !manual && latest.ID != unsetID && c.loadCache(ctx, q.menuPageKey(), &previous) && previous.FetchedAt.Before(started) {
		refresh = !slices.ContainsFunc(previous.Items, func(r Release) bool {
			return r.ID == latest.ID && r.Tag == latest.Tag && r.Prerelease == latest.Prerelease
		})
	}
	if refresh {
		if err := c.RequestHistoryRefresh(ctx, s.owner, s.repo, started); err != nil {
			return err
		}
	}
	for page := previewFirstPage; page <= previewPageLimit; page++ {
		v, ok := c.previewPage(s.preview, page, mobilePreviewTTL)
		if !ok || v.historyID != s.id || v.at.Before(started) || v.size != ReleasesPageSize {
			break
		}
		list := ReleaseListPage{Number: page, Size: v.size, Items: v.rows, More: v.more, FetchedAt: v.at}
		if err := c.Store.Put(ctx, releasePageKey(q.cachePrefix, s.owner, s.repo, v.size, page), list); err != nil {
			return err
		}
		if !v.more {
			break
		}
	}
	return nil
}

func (c *Client) historyFresh(ctx context.Context, q Query, at time.Time) bool {
	if !freshPreview(at, mobilePreviewTTL) {
		return false
	}
	if c.Store != nil {
		path := previewPath(q.Owner, q.Repo)
		for _, prefix := range []string{historyRefreshPrefix, previewInvalidationPrefix} {
			var refresh time.Time
			if c.loadCache(ctx, prefix+path, &refresh) && at.Before(refresh) {
				return false
			}
		}
	}
	return true
}

// HistoryPage shares verified summaries without updating a tracking head.
// A selection may already have checked the public parent for a missing latest.
func (s *SearchSelection) HistoryPage(ctx context.Context, page, size int, refresh bool) (ReleaseListPage, error) {
	if err := s.ready(ctx); err != nil {
		return ReleaseListPage{}, err
	}
	c, owner, repo, id := s.shared, s.Owner, s.Repo, s.ID
	if err := c.CheckRepositoryIdentity(ctx, owner, repo, id); err != nil {
		return ReleaseListPage{}, err
	}
	q := repositoryQuery(owner, repo, id, emptyString, true)
	bucket := c.previewFor(owner, repo, id, s.source.account)
	key := releasePageKey(q.cachePrefix, owner, repo, size, page)
	cached := func() (ReleaseListPage, bool) {
		// A separate check may have published a newer page to SQLite.
		// On ties keep the memory-only APK counts for the same observation.
		var saved ReleaseListPage
		disk := c.Store != nil && c.loadCache(ctx, key, &saved) && saved.Number == page &&
			(saved.Size == size || page == previewFirstPage && saved.Size < size && (saved.Size == reducedReleasePageSize || saved.Size == minReleasePageSize))
		if v, ok := c.previewPage(bucket, page, mobilePreviewTTL); ok && v.historyID == id &&
			(v.size == size || page == previewFirstPage && v.reduced && v.size < size) && (!disk || !v.at.Before(saved.FetchedAt)) {
			saved = ReleaseListPage{Number: page, Size: v.size, Items: v.rows, More: v.more, FetchedAt: v.at}
		} else if !disk {
			return ReleaseListPage{}, false
		}
		return c.validRepositoryMenu(ctx, q, saved)
	}
	if !refresh {
		if saved, ok := cached(); ok && c.historyFresh(ctx, q, saved.FetchedAt) {
			return saved, nil
		}
	}
	list, err := s.Menu(ctx, page, size)
	if err != nil {
		// Age and manual refresh require a live attempt, but never erase the
		// last good list. Recheck identity and withdrawals after the attempt.
		if !refresh && CanReuseRelease(ctx, err) && s.ready(ctx) == nil && c.CheckRepositoryIdentity(ctx, owner, repo, id) == nil {
			if saved, ok := cached(); ok && len(saved.Items) != previewNoRows {
				saved.Stale = true
				return saved, nil
			}
		}
		return ReleaseListPage{}, err
	}
	if c.Store != nil {
		// Only a successful pull can move page boundaries. Keep older
		// pages for offline use, but revalidate them when scrolling.
		if refresh && page == previewFirstPage {
			if err := c.RequestHistoryRefresh(ctx, owner, repo, list.FetchedAt); err != nil {
				return ReleaseListPage{}, err
			}
		}
		// A size-limited first page must be findable by the initial request
		// after restart. Subsequent pages continue with the returned size.
		if list.Number != page {
			key = releasePageKey(q.cachePrefix, owner, repo, list.Size, list.Number)
		}
		if err := c.Store.Put(ctx, key, list); err != nil {
			return ReleaseListPage{}, err
		}
	}
	c.verifiedParent(ctx, bucket)
	c.savePreviewPage(bucket, list.Number, previewPage{historyID: id, size: list.Size, reduced: list.Size < size, rows: list.Items, more: list.More, at: list.FetchedAt, pickerLinks: list.links, rawCount: list.rawCount})
	return list, nil
}

// RepositoryHistory resolves an unknown path once and reuses that public
// parent check for the first page.
func (c *Client) RepositoryHistory(ctx context.Context, owner, repo string, id int64, page, size int, refresh bool) (ReleaseListPage, error) {
	if id < unsetID || !validRepo(owner, repo) {
		return ReleaseListPage{}, ErrSubscriptionIdentity
	}
	if id == unsetID {
		id = c.PreviewRepositoryID(owner, repo)
	}
	if id == unsetID {
		selection, err := c.SelectRepository(ctx, owner, repo, id)
		if err != nil {
			return ReleaseListPage{}, err
		}
		return selection.HistoryPage(ctx, page, size, refresh)
	}
	return c.searchSelection(owner, repo, id).HistoryPage(ctx, page, size, refresh)
}

// RepositoryMenuReleases never joins an unverified path preview. Only the
// first verified page can establish the mixed tracking head.
func (c *Client) RepositoryMenuReleases(ctx context.Context, owner, repo string, id int64, page, size int) (ReleaseListPage, error) {
	if id == unsetID {
		return c.MenuReleases(ctx, owner, repo, page, size)
	}
	if id < unsetID || !validRepo(owner, repo) {
		return ReleaseListPage{}, ErrSubscriptionIdentity
	}
	q := repositoryQuery(owner, repo, id, emptyString, true)
	if saved, ok := c.cachedRepositoryMenu(ctx, q, page, size); ok {
		return saved, nil
	}
	list, err := c.searchSelection(owner, repo, id).readMenu(ctx, page, size)
	if err != nil {
		return ReleaseListPage{}, err
	}
	if c.Store != nil && list.Number == previewFirstPage {
		if head := list.trackedHead(); head.ID > unsetID {
			if err := c.SaveRepositoryRelease(ctx, id, head, emptyString, true); err != nil {
				return ReleaseListPage{}, err
			}
			list.TrackingUpdated = true
		}
	}
	list.summarize()
	if c.Store != nil {
		key := releasePageKey(q.cachePrefix, owner, repo, list.Size, list.Number)
		if err := c.Store.Put(ctx, key, list); err != nil {
			return ReleaseListPage{}, err
		}
	}
	return list, nil
}

func (c *Client) MenuReleases(ctx context.Context, owner, repo string, page, size int) (ReleaseListPage, error) {
	if !validRepo(owner, repo) || page < previewFirstPage || page > MaxPickerPage || (size != ReleasesPageSize && size != reducedReleasePageSize && size != minReleasePageSize) {
		return ReleaseListPage{}, errors.New(errMsgInvalidReleasePage)
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	prefix, id, err := c.releaseIdentity(ctx, owner, repo)
	if err != nil {
		return ReleaseListPage{}, err
	}
	a := c.account()
	p := c.previewFor(owner, repo, id, a)
	if a.Active {
		bound, stop := c.Account.Bind(ctx, a.Generation)
		defer stop()
		ctx = bound
	}
	if currentCheck(ctx) == nil {
		ctx = WithReleaseCheck(ctx)
	}
	requestedSize := size
	// A path-only picker may supply unbound downloads but must not overwrite
	// a card's tracking snapshot.
	q := Query{Owner: owner, Repo: repo, cachePrefix: prefix, includePrereleases: true}.menuHead(id)
	for {
		if cached, ok := c.previewPage(p, page, pickerPageTTL); ok && ctx.Err() == nil && (cached.size == size || page == previewFirstPage && cached.reduced && cached.size < size) {
			return ReleaseListPage{Items: cached.rows, Number: page, Size: cached.size, More: cached.more, FetchedAt: cached.at}, nil
		}
		key := releasePageKey(prefix, owner, repo, size, page)
		var saved ReleaseListPage
		if c.Store != nil && c.loadCache(ctx, key, &saved) && saved.Size == size && saved.Number == page {
			if freshPreview(saved.FetchedAt, pickerPageTTL) && c.PreviewFresh(ctx, owner, repo, saved.FetchedAt) {
				return saved, nil
			}
		} else {
			saved = ReleaseListPage{}
		}
		list, err := c.readList(ctx, q, a, page, size, saved.ETag, saved.LastModified)
		publicFallback := canReadPublicRelease(ctx, err)
		if publicFallback {
			list, err = c.readList(ctx, q, auth.Snapshot{}, page, size, emptyString, emptyString)
		}
		if smaller, retry := smallerListSize(size, err); retry {
			page = (page-previewFirstPage)*size/smaller + previewFirstPage
			size = smaller
			if page > MaxPickerPage {
				return ReleaseListPage{}, errors.New(errMsgInvalidReleasePage)
			}
			continue
		}
		if err != nil {
			return ReleaseListPage{}, err
		}
		var head Release
		if list.Items == nil {
			saved.FetchedAt = list.FetchedAt
			list = saved
			if page == previewFirstPage && size == ReleasesPageSize {
				previous, ok := c.readRelease(ctx, q, emptyString)
				if ok && previous.ID == FirstPublished(saved.Items).ID && previous.ETag == saved.ETag && previous.LastModified == saved.LastModified {
					head = previous
					head.FetchedAt = list.FetchedAt
				}
			}
		} else {
			if verified := c.ConfirmedRepositoryID(ctx, owner, repo); !publicFallback && verified > unsetID {
				c.observeReleases(ctx, owner, repo, verified, list.Items, page == firstPage && !list.More, list.FetchedAt)
			}
			if page == previewFirstPage {
				head = list.trackedHead()
			}
			if !publicFallback && page <= previewPageLimit {
				c.mu.Lock()
				c.picker = pickerDetails{prefix: prefix, page: page, rows: slices.Clone(list.Items)}
				c.mu.Unlock()
			}
			list.summarize()
			list.reduced = size < requestedSize
			// Keep anonymous rows out of the account's subscription preview.
			if !publicFallback {
				c.rememberPickerPage(p, list)
			}
		}
		if c.Store != nil {
			if err = c.Store.Put(ctx, key, list); err != nil {
				return ReleaseListPage{}, err
			}
			if head.ID > previewUnknownID {
				if err = c.saveMixed(ctx, q, head); err != nil {
					return ReleaseListPage{}, err
				}
				list.TrackingUpdated = true
			}
		}
		return list, nil
	}
}
