package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	marketRawBase           = rawRepositoryBase + ProjectCatalog + slash
	marketIndex             = "icons-index.json"
	marketCatalog           = "catalog.json"
	marketPartPrefix        = "icons-"
	marketPartSuffix        = ".part"
	marketAttempt           = 6 * time.Second
	marketRelayBudget       = 15 * time.Second
	marketRelayWait         = 2 * time.Second
	marketCooldown          = time.Minute
	marketRawTimeout        = 8 * time.Second
	marketRawIdleTimeout    = 3 * time.Second
	marketWebTimeout        = 3 * time.Second
	marketWebFailureLimit   = 2
	marketWebCooldown       = 5 * time.Minute
	marketPreferredTimeout  = 2 * time.Second
	marketPreferredCooldown = 5 * time.Minute
	marketInvalid           = "invalid marketplace file"
)

var ErrMarketFile = errors.New(marketInvalid)
var errMarketDigest = errors.New(routeDigest)
var errMarketWebCooling = errors.New(routeWebCooling)

type marketConnectKey struct{}

// MarketRequest scopes the shorter budgets to built-in marketplace traffic.
func MarketRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, marketConnectKey{}, true)
}

func IsMarketRequest(ctx context.Context) bool { return ctx.Value(marketConnectKey{}) != nil }

type marketWebBody struct {
	io.ReadCloser
	once   sync.Once
	finish func(error)
}

func (b *marketWebBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		b.once.Do(func() { b.finish(err) })
	}
	return n, err
}

func (b *marketWebBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { b.finish(err) })
	return err
}

// A page lookup shares one deadline across candidate IPs, DNS and retries.
// The caller owns identity validation and fallback to the official API.
func (s *Service) doMarketWeb(req *http.Request) (*http.Response, error) {
	parent := req.Context()
	l := &s.local
	l.mu.Lock()
	cooling := time.Now().Before(l.webRetryAt)
	since := l.since
	l.mu.Unlock()
	if cooling {
		RouteDuration(parent, MarketWebSkipped, noLatency, errMarketWebCooling)
		return nil, errMarketWebCooling
	}
	ctx, cancel := context.WithTimeout(parent, marketWebTimeout)
	res, err := s.do(req.WithContext(ctx), nil)
	finish := func(bodyErr error) {
		defer cancel()
		if parent.Err() != nil {
			return
		}
		failure := err
		if res != nil {
			failure = CheckStatus(res)
			if failure == nil {
				failure = ctx.Err()
			}
			if failure == nil {
				failure = bodyErr
			}
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.since != since {
			return
		}
		if !MarketFallback(failure) {
			l.webFailures = emptyCount
			l.webRetryAt = time.Time{}
			return
		}
		l.webFailures++
		if l.webFailures >= marketWebFailureLimit {
			l.webRetryAt = time.Now().Add(marketWebCooldown)
			l.webFailures = emptyCount
		}
	}
	if err != nil {
		finish(nil)
	} else {
		res.Body = &marketWebBody{ReadCloser: res.Body, finish: finish}
	}
	return res, err
}

func (s *Service) marketCooling(host, ip string) bool {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	return time.Now().Before(s.local.marketSlow[host+slash+ip])
}

func (s *Service) coolMarketIP(host, ip string) {
	s.local.mu.Lock()
	defer s.local.mu.Unlock()
	if s.local.marketSlow == nil {
		s.local.marketSlow = make(map[string]time.Time)
	}
	s.local.marketSlow[host+slash+ip] = time.Now().Add(marketPreferredCooldown)
}

// MarketRoutes is scoped to one catalog or artwork read. Skip
// failed sites for later parts, without demoting them for Release downloads.
type MarketRoutes struct {
	service    *Service
	mu         sync.Mutex
	order      []string
	relayFirst bool
}

func (s *Service) MarketRoutes() *MarketRoutes {
	if !s.hasEnabledRelay() {
		return &MarketRoutes{service: s}
	}
	return &MarketRoutes{service: s, order: s.RelayOrder(), relayFirst: s.AssetOrder()[firstIndex] == ThirdParty}
}

// Index is the trust anchor. It never goes through a relay.
func (m *MarketRoutes) Index(ctx context.Context, commit string) ([]byte, error) {
	return m.read(ctx, commit, marketIndex, CatalogMetadataLimit, emptyString, RelaySource{})
}

func (m *MarketRoutes) Catalog(ctx context.Context, commit, digest string) ([]byte, error) {
	return m.verified(ctx, commit, marketCatalog, CatalogLimit, digest)
}

func (m *MarketRoutes) IconPart(ctx context.Context, commit string, part int, digest string) ([]byte, error) {
	if part < firstIndex {
		return nil, ErrMarketFile
	}
	return m.verified(ctx, commit, marketPartPrefix+strconv.Itoa(part)+marketPartSuffix, CatalogMetadataLimit, digest)
}

// MarketFallback excludes explicit denials, policy limits and proxy failures.
func MarketFallback(err error) bool {
	if err == nil || IsProxyFailure(err) || errors.Is(err, ErrBudget) || errors.Is(err, context.Canceled) {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) {
		// Raw can return 503 with Retry-After: 0. No cooldown applies.
		return status.Retryable() && (status.RetryAfter == emptyString || status.RetryAfter == zeroText)
	}
	return true
}

func (m *MarketRoutes) verified(ctx context.Context, commit, file string, limit int64, digest string) ([]byte, error) {
	if sum, err := hex.DecodeString(digest); err != nil || len(sum) != sha256.Size || !ValidCatalogCommit(commit) {
		return nil, ErrMarketFile
	}
	var officialErr error
	m.mu.Lock()
	order, relayFirst := slices.Clone(m.order), m.relayFirst
	m.mu.Unlock()
	if !relayFirst {
		data, err := m.read(ctx, commit, file, limit, digest, RelaySource{})
		if len(order) == emptyCount || !MarketFallback(err) {
			return data, err
		}
		officialErr = err
		RouteFallback(ctx, err)
	}
	relayCtx, cancel := context.WithTimeout(ctx, marketRelayBudget)
	defer cancel()
	sources := m.service.availableRelays(order, emptyString)
	if relayFirst && len(sources) == emptyCount {
		RouteFallback(ctx, errNoAvailableRelay)
	}
	// Only retry occupied slots. Snapshot the wake channel before trying
	// them so a slot released during the scan cannot be missed.
	remaining := marketRelayWait
	for len(sources) > emptyCount && relayCtx.Err() == nil {
		m.service.mu.Lock()
		wake := m.service.relayWake
		m.service.mu.Unlock()
		pending := sources[:firstIndex]
		for _, source := range sources {
			if relayCtx.Err() != nil {
				break
			}
			data, err := m.read(relayCtx, commit, file, limit, digest, source)
			if err == nil {
				// Keep subsequent parts on the working group after an official failure.
				m.mu.Lock()
				m.relayFirst = true
				m.mu.Unlock()
				return data, nil
			}
			if IsProxyFailure(err) {
				return nil, err
			}
			RouteFallback(ctx, err)
			if errors.Is(err, errRelayBusy) {
				pending = append(pending, source)
			} else if !errors.Is(err, context.Canceled) {
				m.mu.Lock()
				m.order = slices.DeleteFunc(m.order, func(id string) bool { return id == source.ID })
				m.mu.Unlock()
			}
		}
		if len(pending) == emptyCount || remaining <= noDelay || relayCtx.Err() != nil {
			break
		}
		start := time.Now()
		wait, stop := context.WithTimeout(relayCtx, remaining)
		select {
		case <-wake:
		case <-wait.Done():
		}
		err := wait.Err()
		stop()
		remaining -= time.Since(start)
		RouteStep(ctx, MarketRelayWait, start, err)
		if err != nil {
			break
		}
		sources = pending
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if officialErr != nil {
		return nil, officialErr
	}
	return m.read(ctx, commit, file, limit, digest, RelaySource{})
}

func (m *MarketRoutes) read(ctx context.Context, commit, file string, limit int64, digest string, source RelaySource) (data []byte, err error) {
	if !ValidCatalogCommit(commit) {
		return nil, ErrMarketFile
	}
	s := m.service
	var res *http.Response
	if source.ID == emptyString {
		start := time.Now()
		defer func() { RouteStep(ctx, MarketRawDone, start, err) }()
		res, err = s.rawFile(MarketRequest(ctx), ProjectCatalog, commit, file)
	} else {
		ctx, cancel := context.WithTimeout(FirstHop(ctx), marketAttempt)
		defer cancel()
		req, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, marketRawBase+commit+slash+file, nil)
		if requestErr != nil {
			return nil, requestErr
		}
		s.mu.Lock()
		state := s.relays[source.ID]
		allowed := state != nil && state.status.RelaySource == source && !time.Now().Before(state.marketUntil) && s.relayAllowedLocked(state, false)
		s.mu.Unlock()
		if !allowed {
			return nil, errNoAvailableRelay
		}
		var version uint64
		res, version, err = s.requestRelay(req, source, state, false, emptyString)
		// A relay may support Release assets but not Raw. Don't keep retrying
		// it for artwork or manual refreshes, or affect attachment downloads.
		defer func() {
			if err == nil || IsProxyFailure(err) || errors.Is(err, context.Canceled) ||
				errors.Is(err, errRelayBusy) || errors.Is(err, errNoAvailableRelay) || errors.Is(err, ErrBudget) {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if version == s.exitVersion && s.relays[source.ID] == state {
				state.marketUntil = time.Now().Add(marketCooldown)
			}
		}()
	}
	if err != nil {
		return nil, err
	}
	data, err = ReadRawResponse(res, limit)
	if err != nil {
		return nil, err
	}
	if digest != emptyString {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != digest {
			return nil, errors.Join(ErrMarketFile, errMarketDigest)
		}
	}
	return data, nil
}
