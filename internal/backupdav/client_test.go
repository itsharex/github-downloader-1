package backupdav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"
)

const (
	testUser           = "test-user"
	testProductAgent   = "GitTrove"
	testDevice         = "1234567890abcdef1234567890abcdef"
	otherDevice        = "1234567890abcdef1234567890abcde0"
	firstFolder        = "/应用 备份/"
	testFolder         = "/应用 备份/GitTrove/"
	testLabel          = "个人电脑"
	otherLabel         = "Other laptop"
	davPrefix          = "/webdav"
	testPayload        = "synthetic backup bytes"
	corruptBody        = "changed during transfer"
	testEpoch          = 1777777777
	testNanos          = 123
	keepNewest         = 1
	keepPair           = 2
	keepNone           = 0
	emptyFolder        = 0
	firstRecord        = 0
	singleRecord       = 1
	testPath           = "/private"
	locationHeader     = "Location"
	sizeHeader         = "Content-Length"
	rangeRequestHeader = "Range"
	entireRange        = "bytes=0-"
	rangePayload       = "abcd"
	validRange         = "bytes 0-3/4"
	offsetRange        = "bytes 1-4/5"
	prefixRange        = "bytes 0-3/5"
	unknownRange       = "bytes 0-3/*"
	truncatedRange     = "bytes 0-4/5"
	excessRange        = "bytes 0-2/3"
	wrongRangeUnit     = "items 0-3/4"
	invalidRequest     = "unexpected WebDAV request"
	notIsolated        = "test WebDAV endpoint received unexpected credentials"
	unexpectedRedirect = "redirect followed"
	duplicateName      = "reused a name for simultaneous snapshots"
	invalidConfig      = "invalid config accepted"
	failedProbe        = "a failed probe was accepted"
	actualList         = "listing: got %v, want %v"
	invalidRecord      = "unsafe record accepted"
	reverseProxy       = "https://example.invalid"
	httpURL            = "http://example.invalid/"
	badURL             = "https://user@example.invalid"
	external           = "https://other.invalid"
	opaquePath         = "/%2e%2e/"
	encodedPath        = "/dav%2fbackup"
	query              = "?some=value"
	fragmentPart       = "#other"
	unsafePath         = "../other"
	malformedXML       = "<html>login</html>"
	unnamed            = " "
	invalidUser        = "a:b"
	testMultiStatus    = `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s%s</D:href>%s</D:response></D:multistatus>`
	testDevicePath     = devicePrefix + testDevice + slash
	testSnapshotName   = "20261229T123456.000000000Z-auto-" + testDevice + "-YWJj.gtbak"
	testFileType       = `<D:propstat><D:prop><D:resourcetype/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`
	testDeniedStatus   = `<D:status>HTTP/1.1 403 Forbidden</D:status>`
	testDeniedType     = `<D:propstat><D:prop><D:resourcetype/></D:prop>` + testDeniedStatus + `</D:propstat>`
	testAuthStatus     = `<D:status>HTTP/1.1 401 Unauthorized</D:status>`
	testUnavailable    = `<D:status>HTTP/1.1 503 Service Unavailable</D:status>`
	testMissingSize    = `<D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>
	<D:propstat><D:prop><D:getcontentlength/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`
)

func TestBackupListPartialFailure(t *testing.T) {
	for _, tc := range []struct {
		path, detail string
		want         error
	}{
		{testDevicePath, testDeniedStatus, ErrForbidden},
		{testDevicePath, testDeniedType, ErrForbidden},
		{testDevicePath, testAuthStatus, ErrAuth},
		{testDevicePath, testUnavailable, ErrRequest},
		{empty, testDeniedStatus, ErrForbidden},
		{testPayload, testDeniedStatus, nil},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			fmt.Fprintf(w, testMultiStatus, r.URL.EscapedPath(), tc.path, tc.detail)
		}))
		c := testClient(t, srv, testConfig(srv.URL), nonce())
		_, err := c.List(t.Context())
		srv.Close()
		if !errors.Is(err, tc.want) {
			t.Errorf(actualList, err, tc.want)
		}
	}
}

func TestBackupListDevicePartialFailure(t *testing.T) {
	for _, tc := range []struct {
		detail string
		want   error
	}{
		{testFileType, nil},
		{testDeniedType, ErrForbidden},
		{testUnavailable, ErrRequest},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusMultiStatus)
			if strings.HasSuffix(r.URL.Path, testDevicePath) {
				fmt.Fprintf(w, testMultiStatus, r.URL.EscapedPath(), testSnapshotName, tc.detail)
				return
			}
			fmt.Fprintf(w, testMultiStatus, r.URL.EscapedPath(), testDevicePath, testMissingSize)
		}))
		c := testClient(t, srv, testConfig(srv.URL), nonce())
		rows, err := c.List(t.Context())
		srv.Close()
		if !errors.Is(err, tc.want) {
			t.Errorf(actualList, err, tc.want)
		}
		if tc.want == nil && (len(rows) != singleRecord || rows[firstRecord].Name != testSnapshotName || rows[firstRecord].Size != unknownSize) {
			t.Fatal(rows)
		}
	}
}

func TestBackupPruneClockRollback(t *testing.T) {
	ctx := t.Context()
	srv, password := testServer(t, nil)
	c := testClient(t, srv, testConfig(srv.URL), password)
	now := time.Unix(testEpoch, testNanos).UTC()
	_, err := c.Upload(ctx, []byte(testPayload), false, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	current, err := c.Upload(ctx, []byte(testPayload), false, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prune(ctx, keepNewest, current); err != nil {
		t.Fatal(err)
	}
	rows, err := c.List(ctx)
	if err != nil || !slices.Equal(rows, []Record{current}) {
		t.Fatal(rows, err)
	}
}

func TestBackupPruneRequiresVisibleUpload(t *testing.T) {
	ctx := t.Context()
	srv, password := testServer(t, nil)
	c := testClient(t, srv, testConfig(srv.URL), password)
	now := time.Unix(testEpoch, testNanos).UTC()
	old, err := c.Upload(ctx, []byte(testPayload), false, now)
	if err != nil {
		t.Fatal(err)
	}
	missing := c.record(now.Add(time.Hour), false, int64(len(testPayload)))
	if err := c.Prune(ctx, keepNewest, missing); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := c.Download(ctx, old); err != nil {
		t.Fatal(err)
	}
}

func TestBackupPruneEmptyFile(t *testing.T) {
	ctx := t.Context()
	srv, password := testServer(t, nil)
	c := testClient(t, srv, testConfig(srv.URL), password)
	now := time.Unix(testEpoch, testNanos).UTC()
	old, err := c.Upload(ctx, []byte(testPayload), false, now)
	if err != nil {
		t.Fatal(err)
	}
	broken := c.record(now.Add(time.Minute), false, noBytes)
	if _, err := c.call(ctx, http.MethodPut, c.folder(testDevice)+broken.Name, noDestination, nil); err != nil {
		t.Fatal(err)
	}
	current, err := c.Upload(ctx, []byte(testPayload), false, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Prune(ctx, keepPair, current); err != nil {
		t.Fatal(err)
	}
	for _, record := range []Record{old, current} {
		if _, err := c.Download(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
}

func testConfig(endpoint string) Config {
	return Config{URL: endpoint + davPrefix, Username: testUser, Directory: testFolder, DeviceID: testDevice, DeviceName: testLabel}
}

func testClient(t *testing.T, srv *httptest.Server, cfg Config, password string) *Client {
	t.Helper()
	client, err := New(cfg, password)
	if err != nil {
		t.Fatal(err)
	}
	transport := client.http.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.TLSClientConfig != nil {
		t.Fatal(ErrConfig)
	}
	// Trust only this server's ephemeral CA, while retaining the production
	// redirect policy, limits, timeouts, and direct transport.
	transport.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	t.Cleanup(client.http.CloseIdleConnections)
	return client
}

func testServer(t *testing.T, wrap func(http.Handler) http.Handler) (*httptest.Server, string) {
	t.Helper()
	var handler http.Handler = &webdav.Handler{Prefix: davPrefix, FileSystem: webdav.NewMemFS(), LockSystem: webdav.NewMemLS()}
	if wrap != nil {
		handler = wrap(handler)
	}
	password := nonce()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != testProductAgent {
			t.Error(invalidRequest, r.Method, r.UserAgent())
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != testUser || pass != password {
			t.Error(notIsolated)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.HasPrefix(r.URL.Path, davPrefix+testFolder) && r.URL.Path != davPrefix+firstFolder {
			t.Error(invalidRequest, r.URL.Path)
		}
		if r.Method == string(move) && r.Header.Get(headerOverwrite) != noOverwrite {
			t.Error(invalidRequest, r.Method)
		}
		if r.Method == http.MethodPut && r.Header.Get(headerIfNoneMatch) != anyMatch {
			t.Error(invalidRequest, r.Method)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, password
}

func TestBackupLifecycle(t *testing.T) {
	ctx := t.Context()
	srv, password := testServer(t, nil)
	cfg := testConfig(srv.URL)
	one := testClient(t, srv, cfg, password)
	cfg.DeviceID, cfg.DeviceName = otherDevice, otherLabel
	two := testClient(t, srv, cfg, password)
	if err := one.Test(ctx); err != nil {
		t.Fatal(err)
	}
	entries, err := one.children(ctx, one.folder(testDevice), nil)
	if err != nil || len(entries) != emptyFolder {
		t.Fatal(entries, err)
	}
	payload := []byte(testPayload)
	now := time.Unix(testEpoch, testNanos).UTC()
	upload := func(client *Client, manual bool, stamp time.Time) Record {
		t.Helper()
		r, err := client.Upload(ctx, payload, manual, stamp)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	old := upload(one, false, now)
	manual := upload(one, true, now.Add(time.Minute))
	other := upload(two, false, now.Add(time.Hour))
	recent := upload(one, false, now.Add(time.Hour+time.Minute))
	expect := func(want ...Record) {
		t.Helper()
		records, err := two.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(records, want) {
			t.Fatalf(actualList, records, want)
		}
	}
	expect(recent, other, manual, old)
	if err := one.Prune(ctx, keepNewest, recent); err != nil {
		t.Fatal(err)
	}
	expect(recent, other, manual)
	data, err := two.Download(ctx, manual)
	if err != nil || !bytes.Equal(data, payload) {
		t.Fatal(err)
	}
	if err := two.Delete(ctx, manual); err != nil {
		t.Fatal(err)
	}
	expect(recent, other)
	again := upload(one, false, recent.Created)
	if again.Name == recent.Name {
		t.Fatal(duplicateName)
	}
	if err := one.Prune(ctx, keepNone, recent); !errors.Is(err, ErrConfig) {
		t.Fatal(err)
	}
}

func TestPublishFailure(t *testing.T) {
	for _, phase := range []method{http.MethodGet, move, propfind, http.MethodDelete} {
		t.Run(string(phase), func(t *testing.T) {
			srv, password := testServer(t, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if method(r.Method) == phase {
						if phase == http.MethodGet {
							io.WriteString(w, corruptBody)
						} else {
							w.WriteHeader(http.StatusForbidden)
						}
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			client := testClient(t, srv, testConfig(srv.URL), password)
			ctx := t.Context()
			err := client.Test(ctx)
			if phase == http.MethodGet && !errors.Is(err, ErrInvalid) || phase != http.MethodGet && !errors.Is(err, ErrForbidden) {
				t.Fatal(failedProbe, err)
			}
			if phase == move || phase == http.MethodGet {
				if _, err := client.Upload(ctx, []byte(testPayload), false, time.Now()); err == nil {
					t.Fatal(failedProbe)
				}
				items, err := client.children(ctx, client.folder(testDevice), nil)
				if err != nil || len(items) != emptyFolder {
					t.Fatal(items, err)
				}
			}
		})
	}
}

func TestIsolatedRequests(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error(unexpectedRedirect) }))
	defer target.Close()
	for _, code := range []int{http.StatusFound, http.StatusUnauthorized, http.StatusForbidden, http.StatusBadGateway, http.StatusMultiStatus} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(locationHeader, target.URL+testPath)
			w.WriteHeader(code)
			io.WriteString(w, malformedXML)
		}))
		t.Cleanup(srv.Close)
		client := testClient(t, srv, testConfig(srv.URL), nonce())
		_, err := client.List(t.Context())
		want := ErrRequest
		switch code {
		case http.StatusUnauthorized:
			want = ErrAuth
		case http.StatusForbidden:
			want = ErrForbidden
		case http.StatusMultiStatus:
			want = ErrInvalid
		}
		if !errors.Is(err, want) || strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), client.password) {
			t.Fatal(code, err)
		}
	}
}

func TestBackupCompleteRangeResponse(t *testing.T) {
	// Simulate a Worker returning a full 206 even for a plain GET.
	srv, password := testServer(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				if r.Header.Get(rangeRequestHeader) != empty {
					t.Error(invalidRequest, r.Method)
				}
				r.Header.Set(rangeRequestHeader, entireRange)
			}
			next.ServeHTTP(w, r)
		})
	})
	c := testClient(t, srv, testConfig(srv.URL), password)
	ctx := t.Context()
	if err := c.Test(ctx); err != nil {
		t.Fatal(err)
	}
	record, err := c.Upload(ctx, []byte(testPayload), false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if data, err := c.Download(ctx, record); err != nil || string(data) != testPayload {
		t.Fatal(err, len(data))
	}
}

func TestBackupRejectIncompleteRange(t *testing.T) {
	for _, values := range [][]string{nil, {offsetRange}, {prefixRange}, {unknownRange}, {truncatedRange}, {excessRange}, {wrongRangeUnit}, {validRange, validRange}} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, value := range values {
				w.Header().Add(headerContentRange, value)
			}
			w.WriteHeader(http.StatusPartialContent)
			w.(http.Flusher).Flush()
			io.WriteString(w, rangePayload)
		}))
		t.Cleanup(srv.Close)
		c := testClient(t, srv, testConfig(srv.URL), nonce())
		record := c.record(time.Now(), false, unknownSize)
		if data, err := c.Download(t.Context(), record); !errors.Is(err, ErrInvalid) || data != nil {
			t.Error(values, err, len(data))
		}
	}
}

func TestBoundedResponse(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(sizeHeader, strconv.Itoa(MaxSize+overflowByte))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	client := testClient(t, srv, testConfig(srv.URL), nonce())
	rec := client.record(time.Now(), true, MaxSize)
	if _, err := client.Download(t.Context(), rec); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Download(ctx, rec); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUntrustedPaths(t *testing.T) {
	cfg := testConfig(reverseProxy)
	for _, endpoint := range []string{httpURL, badURL, reverseProxy + opaquePath, reverseProxy + encodedPath, reverseProxy + query, reverseProxy + fragmentPart} {
		bad := cfg
		bad.URL = endpoint
		if _, err := New(bad, nonce()); !errors.Is(err, ErrConfig) {
			t.Fatal(invalidConfig, endpoint)
		}
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Directory = unsafePath },
		func(c *Config) { c.DeviceID = unsafePath },
		func(c *Config) { c.Username = unnamed },
		func(c *Config) { c.Username = invalidUser },
	} {
		bad := cfg
		change(&bad)
		if bad.Validate() == nil {
			t.Fatal(invalidConfig)
		}
	}
	c, err := New(cfg, nonce())
	if err != nil {
		t.Fatal(err)
	}
	r := c.record(time.Now(), false, MaxSize)
	folder := c.folder(testDevice)
	valid := c.address(folder + r.Name)
	u, err := url.Parse(valid)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{valid, u.EscapedPath(), r.Name} {
		if name, ok := c.child(folder, v); !ok || name != r.Name {
			t.Error(v)
		}
	}
	for _, v := range []string{external + u.EscapedPath(), folder + unsafePath + slash + r.Name, folder + opaquePath + r.Name,
		c.folder(otherDevice) + r.Name, valid + query, valid + fragmentPart, folder + encodedPath + r.Name} {
		if _, ok := c.child(folder, v); ok {
			t.Error(v)
		}
	}
	for _, bad := range []Record{{DeviceID: unsafePath, Name: r.Name}, {DeviceID: testDevice, Name: unsafePath}, {DeviceID: testDevice, Name: r.Name + tempExtension}} {
		if _, err := c.Download(t.Context(), bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(invalidRecord, err)
		}
		if err := c.Delete(t.Context(), bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(invalidRecord, err)
		}
	}
}
