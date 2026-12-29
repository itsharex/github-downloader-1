// Package backupdav moves application snapshots only to the user's WebDAV endpoint.
package backupdav

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/brand"
)

type Config struct {
	URL, Username, Directory, DeviceID, DeviceName string
}

type Client struct {
	cfg      Config
	password string
	base     url.URL
	root     string
	http     *http.Client
}

var (
	ErrConfig    = errors.New(configMessage)
	ErrAuth      = errors.New(authMessage)
	ErrForbidden = errors.New(forbiddenMessage)
	ErrRequest   = errors.New(requestMessage)
	ErrInvalid   = errors.New(invalidMessage)
)

type method string

const (
	MaxSize                   = 32 << 20
	maxListingSize            = 4 << 20
	maxHeaderSize             = 64 << 10
	maxResponseSize           = 4 << 10
	overflowByte              = 1
	maxDepth                  = 16
	maxDeviceName             = 64
	requestTimeout            = 90 * time.Second
	operationTimeout          = 3 * time.Minute
	idleTimeout               = 15 * time.Second
	handshakeTimeout          = 10 * time.Second
	empty                     = ""
	noDestination             = empty
	noBytes                   = 0
	noMatch                   = -1
	https                     = "https"
	slash                     = "/"
	backslash                 = `\`
	dot                       = "."
	parent                    = ".."
	colon                     = ":"
	fragment                  = "#"
	encodedSlash              = "%2f"
	devicePattern             = "^[0-9a-f]{32}$"
	mkcol              method = "MKCOL"
	propfind           method = "PROPFIND"
	move               method = "MOVE"
	headerType                = "Content-Type"
	headerUserAgent           = "User-Agent"
	headerContentRange        = "Content-Range"
	fullRangeFormat           = "bytes 0-%d/%d"
	singleRange               = 1
	lastByteOffset            = 1
	headerDepth               = "Depth"
	headerIfNoneMatch         = "If-None-Match"
	headerOverwrite           = "Overwrite"
	headerDestination         = "Destination"
	oneLevel                  = "1"
	noOverwrite               = "F"
	anyMatch                  = "*"
	binaryType                = "application/octet-stream"
	xmlType                   = "application/xml; charset=utf-8"
	statusFormat              = "%w: HTTP %d"
	configMessage             = "invalid WebDAV settings"
	authMessage               = "WebDAV authentication failed"
	forbiddenMessage          = "WebDAV access denied"
	requestMessage            = "WebDAV request failed"
	invalidMessage            = "invalid WebDAV data"
)

var deviceID = regexp.MustCompile(devicePattern)

func safeText(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, unicode.IsControl) == noMatch
}

func safePath(value string) bool {
	if !safeText(value) || strings.Contains(value, backslash) || strings.Contains(value, slash+slash) {
		return false
	}
	for segment := range strings.SplitSeq(value, slash) {
		if segment == dot || segment == parent {
			return false
		}
	}
	return true
}

func plainURL(u *url.URL) bool {
	return u.User == nil && u.RawQuery == empty && !u.ForceQuery && u.Fragment == empty &&
		u.Opaque == empty && !strings.Contains(strings.ToLower(u.RawPath), encodedSlash) && safePath(u.Path)
}

func (cfg Config) Validate() error {
	base, err := url.Parse(cfg.URL)
	if err != nil || base.Scheme != https || base.Hostname() == empty || !plainURL(base) ||
		strings.Contains(cfg.URL, fragment) || strings.TrimSpace(cfg.Username) == empty ||
		strings.Contains(cfg.Username, colon) || !safeText(cfg.Username) ||
		strings.TrimSpace(cfg.Directory) == empty || !safePath(cfg.Directory) ||
		strings.Count(cfg.Directory, slash) > maxDepth || !deviceID.MatchString(cfg.DeviceID) ||
		!safeText(cfg.DeviceName) || len(cfg.DeviceName) > maxDeviceName {
		return ErrConfig
	}
	return nil
}

func New(cfg Config, password string) (*Client, error) {
	if cfg.Validate() != nil || password == empty {
		return nil, ErrConfig
	}
	base, _ := url.Parse(cfg.URL)
	base.Path = strings.TrimRight(base.Path, slash) + slash
	base.RawPath = empty
	root := base.Path
	if folder := strings.Trim(cfg.Directory, slash); folder != empty {
		root += folder + slash
	}
	// This dedicated transport never uses the GitHub proxy, environment proxy,
	// or GitHub route selection. A redirect is not permission to forward Basic auth.
	client := &http.Client{
		Transport: &http.Transport{
			DisableCompression:     true,
			MaxResponseHeaderBytes: maxHeaderSize,
			IdleConnTimeout:        idleTimeout,
			TLSHandshakeTimeout:    handshakeTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       requestTimeout,
	}
	return &Client{cfg: cfg, password: password, base: *base, root: root, http: client}, nil
}

func (c *Client) address(path string) string {
	u := c.base
	u.Path = path
	return u.String()
}

func accepts(verb method, status int) bool {
	switch verb {
	case mkcol:
		// RFC 4918 returns 405 when a collection already exists.
		return status == http.StatusCreated || status == http.StatusMethodNotAllowed
	case propfind:
		return status == http.StatusMultiStatus
	case move:
		return status == http.StatusCreated
	case http.MethodPut:
		return status == http.StatusCreated || status == http.StatusOK || status == http.StatusNoContent
	case http.MethodDelete:
		return status == http.StatusOK || status == http.StatusNoContent
	case http.MethodGet:
		return status == http.StatusOK || status == http.StatusPartialContent
	default:
		return status == http.StatusOK
	}
}

// Return only safe errors. A url.Error, server reason phrase, or XML error can
// contain account names, URLs or a portion of the backup.
func requestError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrRequest
}

func statusError(code int) error {
	switch code {
	case http.StatusUnauthorized:
		return ErrAuth
	case http.StatusForbidden:
		return ErrForbidden
	default:
		return fmt.Errorf(statusFormat, ErrRequest, code)
	}
}

func (c *Client) call(ctx context.Context, verb method, path, destination string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, string(verb), c.address(path), bytes.NewReader(body))
	if err != nil {
		return nil, ErrConfig
	}
	req.SetBasicAuth(c.cfg.Username, c.password)
	req.Header.Set(headerUserAgent, brand.ProductName)
	limit := int64(maxResponseSize)
	switch verb {
	case propfind:
		req.Header.Set(headerDepth, oneLevel)
		req.Header.Set(headerType, xmlType)
		limit = maxListingSize
	case http.MethodGet:
		limit = MaxSize
	case http.MethodPut:
		req.Header.Set(headerIfNoneMatch, anyMatch)
		req.Header.Set(headerType, binaryType)
	case move:
		req.Header.Set(headerDestination, c.address(destination))
		req.Header.Set(headerOverwrite, noOverwrite)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	defer resp.Body.Close()
	if !accepts(verb, resp.StatusCode) {
		return nil, statusError(resp.StatusCode)
	}
	if verb != http.MethodGet && verb != propfind {
		// Drain small status bodies for connection reuse.
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
		if err != nil {
			return nil, requestError(ctx, err)
		}
		return nil, nil
	}
	if resp.ContentLength > limit {
		return nil, ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+overflowByte))
	if err != nil {
		return nil, requestError(ctx, err)
	}
	if int64(len(data)) > limit || len(data) == noBytes {
		return nil, ErrInvalid
	}
	// Some WebDAV servers return 206 for a plain GET. Only accept a single
	// range covering the entire object, checked against the actual body.
	if resp.StatusCode == http.StatusPartialContent {
		expected := fmt.Sprintf(fullRangeFormat, len(data)-lastByteOffset, len(data))
		if len(resp.Header.Values(headerContentRange)) != singleRange ||
			!strings.EqualFold(resp.Header.Get(headerContentRange), expected) {
			return nil, ErrInvalid
		}
	}
	return data, nil
}

func (c *Client) ensureFolder(ctx context.Context) error {
	path := c.base.Path
	for part := range strings.SplitSeq(strings.TrimPrefix(c.folder(c.cfg.DeviceID), path), slash) {
		if part == empty {
			continue
		}
		path += part + slash
		if _, err := c.call(ctx, mkcol, path, noDestination, nil); err != nil {
			return err
		}
	}
	return nil
}
