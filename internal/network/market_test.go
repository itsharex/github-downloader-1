package network

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

const (
	marketTestCommit = "0123456789abcdef0123456789abcdef01234567"
	marketTestData   = "verified public marketplace bytes"
	marketWrongData  = "<html>error</html>"
	marketTestPage   = httpsPrefix + githubHost + slash + ProjectCatalog + "/tree/catalog"
)

func marketResponse(req *http.Request, data string) *http.Response {
	res := budgetResponse(req, http.StatusOK)
	res.Body = io.NopCloser(strings.NewReader(data))
	return res
}

func marketDigest() string {
	sum := sha256.Sum256([]byte(marketTestData))
	return hex.EncodeToString(sum[:])
}

func TestMarketServiceUnavailableCooldown(t *testing.T) {
	for _, delay := range []string{emptyString, zeroText, test120} {
		err := &StatusError{Status: http.StatusServiceUnavailable, RetryAfter: delay}
		if MarketFallback(err) != (delay != test120) {
			t.Fatal(delay)
		}
	}
}

func TestMarketRawWithoutRelay(t *testing.T) {
	s := isolatedDNS(t)
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal(msgUnapprovedFallbackStarted)
		return nil, ErrMarketFile
	})
	var paths []string
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString {
			t.Fatal(r.Header)
		}
		paths = append(paths, r.URL.String())
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if m == nil {
		t.Fatal(marketIndex)
	}
	if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
		t.Fatal(err)
	}
	base := marketRawBase + marketTestCommit + slash
	if !slices.Equal(paths, []string{base + marketIndex, base + marketCatalog, base + marketPartPrefix + strconv.Itoa(firstIndex) + marketPartSuffix}) {
		t.Fatal(paths)
	}
}

func TestMarketFilesSwitchAndVerify(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		sources := RelaySources()
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != marketRawBase+marketTestCommit+slash+marketIndex {
				t.Fatal(r.URL)
			}
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if !strings.HasPrefix(r.URL.String(), httpsPrefix+r.URL.Host+slash+marketRawBase+marketTestCommit+slash) || r.Header.Get(headerAuthorization) != emptyString || r.Header.Get(headerCookie) != emptyString || r.Header.Get(headerIfRange) != emptyString {
				t.Fatal(r.URL, r.Header)
			}
			calls = append(calls, r.URL.Host)
			switch r.URL.Host {
			case sources[firstIndex].Host:
				<-r.Context().Done()
				return nil, r.Context().Err()
			case sources[secondIndex].Host:
				return marketResponse(r, marketWrongData), nil
			default:
				return marketResponse(r, marketTestData), nil
			}
		})
		m := s.MarketRoutes()
		if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), marketTestCommit, emptyString); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		if _, err := m.Catalog(t.Context(), parentDir, marketDigest()); !errors.Is(err, ErrMarketFile) {
			t.Fatal(err)
		}
		start := time.Now()
		ctx, events := captureRoutes(t, MarketList)
		b, err := m.Catalog(ctx, marketTestCommit, marketDigest())
		if err != nil || string(b) != marketTestData || time.Since(start) != marketAttempt {
			t.Fatal(calls, err, time.Since(start))
		}
		if len(*events) != sampleCount3 || (*events)[firstIndex].Fallback ||
			(*events)[secondIndex].Reason != string(registryTimeout) || (*events)[thirdIndex].Reason != routeDigest ||
			(*events)[thirdIndex].Source != sources[thirdIndex].ID || !(*events)[thirdIndex].Fallback {
			t.Fatal(*events)
		}
		if _, err = m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		// A separate artwork fetch should also skip both unhealthy sites.
		if _, err = s.MarketRoutes().IconPart(t.Context(), marketTestCommit, secondIndex, marketDigest()); err != nil {
			t.Fatal(err)
		}
		want := []string{sources[firstIndex].Host, sources[secondIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host, sources[thirdIndex].Host}
		if !slices.Equal(calls, want) || s.RelayOrder()[firstIndex] != RelayID {
			t.Fatal(calls, s.RelayOrder())
		}
	})
}

func TestMarketFallbackAndRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		s := isolatedDNS(t)
		s.SetFallbackEnabled(true)
		var calls []string
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			return marketResponse(r, marketTestData), nil
		})
		s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls = append(calls, r.URL.Host)
			if revoke {
				s.SetFallbackEnabled(false)
			}
			res := budgetResponse(r, http.StatusTooManyRequests)
			res.Header.Set(headerRetryAfter, test120)
			return res, nil
		})
		m := s.MarketRoutes()
		b, err := m.Catalog(t.Context(), marketTestCommit, marketDigest())
		want := []string{RelayHost, pathGhproxyNet, iconHost}
		if revoke {
			want = []string{RelayHost, iconHost}
		}
		if err != nil || string(b) != marketTestData || !slices.Equal(calls, want) {
			t.Fatal(calls, err)
		}
	}
}

func TestMarketOfficialOrderAndAccessPolicy(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.SetAssetOrder(officialFirstOrder())
	status := http.StatusForbidden
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if status == noHTTPStatus {
			return nil, TLSTimeout
		}
		return budgetResponse(r, status), nil
	})
	calls := emptyCount
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return marketResponse(r, marketTestData), nil
	})
	m := s.MarketRoutes()
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err == nil || calls != emptyCount {
		t.Fatal(err, calls)
	}
	status = noHTTPStatus
	if _, err := m.Catalog(t.Context(), marketTestCommit, marketDigest()); err != nil || calls != singleItem {
		t.Fatal(err, calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Catalog(ctx, marketTestCommit, marketDigest()); !errors.Is(err, context.Canceled) || calls != singleItem {
		t.Fatal(err, calls)
	}
}

func TestMarketPreferredTLSBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		s.SystemDNS = false
		s.Hosts = &Hosts{snapshot: HostsSnapshot{ConfirmedAt: time.Now(), Entries: map[string][]string{githubHost: {test8888}}}}
		s.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(test1111)}, nil
		}
		var mapped int
		s.dialSocket = func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != net.JoinHostPort(test8888, httpsPort) {
				return nil, errors.New(testOffline)
			}
			mapped++
			client, server := net.Pipe()
			t.Cleanup(func() { server.Close() })
			return client, nil
		}
		ctx, events := captureRoutes(t, MarketWeb)
		ctx = MarketRequest(ctx)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetTestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		dial, hop := beginHop(ctx, req, nil, false)
		start := time.Now()
		_, err = s.dialTLS(dial, transportTCP, net.JoinHostPort(githubHost, httpsPort))
		hop.finish(ctx, nil, err)
		if err == nil || time.Since(start) != marketPreferredTimeout || !s.marketCooling(githubHost, test8888) ||
			len(*events) < sampleCount2 || (*events)[firstIndex].TLSMS != milliseconds(marketPreferredTimeout) ||
			(*events)[firstIndex].Failure != string(TLSTimeout) {
			t.Fatal(err, time.Since(start), *events)
		}
		_, _ = s.dialTLS(ctx, transportTCP, net.JoinHostPort(githubHost, httpsPort))
		if mapped != singleItem || !slices.Contains(s.candidates(githubHost), test8888) {
			t.Fatal(mapped)
		}
		time.Sleep(marketPreferredCooldown)
		if s.marketCooling(githubHost, test8888) {
			t.Fatal(test8888)
		}
	})
}

func TestMarketConcurrentPartRoutes(t *testing.T) {
	s := isolatedDNS(t)
	s.SetFallbackEnabled(true)
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return marketResponse(r, marketTestData), nil })
	s.relayClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return marketResponse(r, marketTestData), nil })
	m := s.MarketRoutes()
	var wg sync.WaitGroup
	for n := range maxHostRequests {
		wg.Go(func() {
			b, err := m.IconPart(t.Context(), marketTestCommit, n, marketDigest())
			if err != nil || string(b) != marketTestData {
				t.Error(n, err)
			}
		})
	}
	wg.Wait()
}

func TestMarketWebInterruptedBodyCooldown(t *testing.T) {
	s := isolatedDNS(t)
	req, err := http.NewRequestWithContext(MarketRequest(t.Context()), http.MethodGet, marketTestPage, nil)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		res := budgetResponse(r, http.StatusOK)
		res.Body = io.NopCloser(io.MultiReader(strings.NewReader(marketTestData), iotest.ErrReader(io.ErrUnexpectedEOF)))
		return res, nil
	})
	for range marketWebFailureLimit {
		res, err := s.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if !errors.Is(err, io.ErrUnexpectedEOF) || string(data) != marketTestData {
			t.Fatal(err, string(data))
		}
	}
	res, err := s.Do(req)
	if res != nil {
		res.Body.Close()
	}
	if !errors.Is(err, errMarketWebCooling) || calls != marketWebFailureLimit {
		t.Fatal(err, calls)
	}
}

func TestMarketWebDeadlineAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ctx, events := captureRoutes(t, MarketWeb)
		req, err := http.NewRequestWithContext(MarketRequest(ctx), http.MethodGet, marketTestPage, nil)
		if err != nil {
			t.Fatal(err)
		}
		var calls int
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		for range marketWebFailureLimit {
			start := time.Now()
			if _, err = s.Do(req); !errors.Is(err, context.DeadlineExceeded) || !MarketFallback(err) || time.Since(start) != marketWebTimeout {
				t.Fatal(err, time.Since(start))
			}
		}
		if _, err = s.Do(req); !errors.Is(err, errMarketWebCooling) || !MarketFallback(err) || calls != marketWebFailureLimit {
			t.Fatal(err, calls)
		}
		if last := (*events)[len(*events)-lastIndexOffset]; last.Stage != MarketWebSkipped || last.Failure != routeWebCooling {
			t.Fatal(*events)
		}
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return marketResponse(r, marketTestData), nil
		})
		// Ordinary GitHub pages must remain accessible during a marketplace cooldown.
		check := func(r *http.Request) {
			t.Helper()
			res, err := s.Do(r)
			if err != nil {
				t.Fatal(err)
			}
			if err = res.Body.Close(); err != nil {
				t.Fatal(err)
			}
		}
		check(req.WithContext(t.Context()))
		time.Sleep(marketWebCooldown)
		check(req)
		if !s.local.webRetryAt.IsZero() || s.local.webFailures != emptyCount {
			t.Fatal(s.local.webRetryAt, s.local.webFailures)
		}
	})
}

type stalledMarketBody struct{ contextBody }

func (b *stalledMarketBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return emptyCount, b.ctx.Err()
}

func TestMarketRawIdleDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := isolatedDNS(t)
		ctx, events := captureRoutes(t, MarketIndex)
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		check := func() {
			t.Helper()
			start := time.Now()
			_, err := s.MarketRoutes().Index(ctx, marketTestCommit)
			last := (*events)[len(*events)-lastIndexOffset]
			if !errors.Is(err, context.DeadlineExceeded) || !RawFallback(ctx, err) || time.Since(start) != marketRawIdleTimeout ||
				last.Stage != MarketRawDone || last.Failure != string(registryTimeout) {
				t.Fatal(err, time.Since(start), *events)
			}
		}
		check()
		if (*events)[firstIndex].Failure != string(registryTimeout) {
			t.Fatal(*events)
		}
		checkListings := func() {
			t.Helper()
			start := time.Now()
			res, err := s.RawCatalog(MarketRequest(ctx), ProjectCatalog, marketTestCommit, CatalogListings)
			if err == nil {
				_, err = ReadRawResponse(res, CatalogMetadataLimit)
			}
			if !errors.Is(err, context.DeadlineExceeded) || !RawFallback(ctx, err) || time.Since(start) != marketRawIdleTimeout {
				t.Fatal(err, time.Since(start))
			}
		}
		checkListings()
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			res := budgetResponse(r, http.StatusOK)
			res.Body = &stalledMarketBody{contextBody{r.Context()}}
			return res, nil
		})
		check()
		checkListings()
		s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return marketResponse(r, marketTestData), nil
		})
		res, err := s.RawCatalog(MarketRequest(ctx), ProjectCatalog, marketTestCommit, CatalogList)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(marketRawIdleTimeout + time.Second)
		if err = res.Request.Context().Err(); err != nil {
			t.Fatal(err)
		}
		if err = res.Body.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestMarketWaitsOnlyForBusyRelays(t *testing.T) {
	for _, free := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			s := isolatedDNS(t)
			s.SetRelayChoices(DefaultRelays()[:singleItem])
			s.SetFallbackEnabled(true)
			slot := s.relays[RelayID].slot
			slot <- struct{}{}
			if free {
				go func() {
					time.Sleep(time.Second)
					<-slot
					s.mu.Lock()
					s.wakeRelaysLocked()
					s.mu.Unlock()
				}()
			} else {
				defer func() { <-slot }()
			}
			var hosts []string
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hosts = append(hosts, r.URL.Host)
				return marketResponse(r, marketTestData), nil
			})
			s.client.Transport, s.relayClient.Transport = transport, transport
			ctx, events := captureRoutes(t, MarketIcons)
			start := time.Now()
			_, err := s.MarketRoutes().IconPart(ctx, marketTestCommit, firstIndex, marketDigest())
			want, delay, count := iconHost, marketRelayWait, sampleCount3
			if free {
				want, delay, count = RelayHost, time.Second, sampleCount2
			}
			if err != nil || !slices.Equal(hosts, []string{want}) || time.Since(start) != delay ||
				len(*events) != count || (*events)[firstIndex].Stage != MarketRelayWait || (*events)[firstIndex].DurationMS != milliseconds(delay) ||
				(*events)[secondIndex].Host != want || !free && (*events)[thirdIndex].Stage != MarketRawDone {
				t.Fatal(err, hosts, time.Since(start), *events)
			}
		})
	}
}

func TestMarketOfficialArtworkOnly(t *testing.T) {
	s := isolatedDNS(t)
	m := s.MarketRoutes()
	s.SetFallbackEnabled(true)
	var calls []string
	s.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Host)
		if r.URL.Host != iconHost {
			t.Fatal(r.URL)
		}
		if strings.HasSuffix(r.URL.Path, marketIndex) {
			return marketResponse(r, marketTestData), nil
		}
		return marketResponse(r, marketWrongData), nil
	})
	if _, err := m.Index(t.Context(), marketTestCommit); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IconPart(t.Context(), marketTestCommit, firstIndex, marketDigest()); !errors.Is(err, ErrMarketFile) || len(calls) != sampleCount2 {
		t.Fatal(err, calls)
	}
}
