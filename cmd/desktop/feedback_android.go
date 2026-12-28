package main

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/egoist/mygo"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	labelRequestTimeout       = "android_request_timeout"
	labelRequestDenied        = "android_request_denied"
	labelRequestMissing       = "android_request_missing"
	labelRequestServer        = "android_request_server"
	labelDownloadCapacity     = "android_download_capacity"
	labelBrowserFailed        = "android_browser_failed"
	labelSystemSettingsFailed = "android_system_settings_failed"
	labelSourceFailed         = "android_source_failed"
	labelSourceReadFailed     = "android_source_read_failed"
	labelSearchIncomplete     = "android_search_incomplete"
	labelProbeFailed          = "android_probe_failed"
	labelDiagnosticFailed     = "android_diagnostic_failed"
	labelProbeProxyAuth       = "android_probe_proxy_auth"
	labelPermissionUnknown    = "android_permission_unknown"
	labelMappingFailed        = "android_mapping_failed"
	labelBatchPreviewFailed   = "android_batch_preview_failed"
	labelAuthDenied           = "android_auth_denied"
)

func (p *phone) problem(err error) string {
	return p.failureMessage(err, labelFailed)
}

func (p *phone) failureMessage(err error, fallback string) string {
	return p.loadProblem(err, labelChanged, fallback)
}

// Keep endpoint details, credentials and raw server headers out of UI messages.
// A bare 403 doesn't imply throttling. The network layer attaches the budget
// error when it has evidence of a rate limit.
func (p *phone) loadProblem(err error, changed, failed string) string {
	if key := mobileTLSLabel(network.TLSReason(err)); key != emptyString && !network.IsProxyFailure(err) {
		return p.tr(key)
	}
	var status *network.StatusError
	var connection net.Error
	switch {
	case errors.Is(err, network.ErrBudget):
		return p.tr(labelRate)
	case errors.Is(err, downloader.ErrAssetChanged), errors.Is(err, github.ErrSubscriptionIdentity), errors.Is(err, github.ErrReleaseWithdrawn), errors.Is(err, catalog.ErrChanged), errors.Is(err, store.ErrCatalogStale), errors.Is(err, github.ErrCatalogIdentity):
		return p.tr(changed)
	case errors.Is(err, auth.ErrStorage):
		return p.tr(labelSecureError)
	case errors.Is(err, auth.ErrBrowser):
		return p.tr(labelBrowserFailed)
	case errors.Is(err, auth.ErrDenied):
		return p.tr(labelAuthDenied)
	case errors.Is(err, auth.ErrReconnect), errors.Is(err, auth.ErrChanged):
		return p.tr(labelReauth)
	case errors.Is(err, network.ErrProxyAuth), errors.Is(err, network.ErrProxyCredentials):
		return p.tr(labelProbeProxyAuth)
	case errors.Is(err, network.ErrProxyConnect), errors.Is(err, network.ErrProxyTunnel), errors.Is(err, network.ErrProxyResponse), errors.Is(err, network.ErrProxyTargetTLS):
		return p.tr(labelProxyError)
	case errors.Is(err, downloader.ErrDiskSpace):
		return p.tr(labelInstallSpace)
	case errors.Is(err, downloader.ErrCapacity), errors.Is(err, downloader.ErrSubscriptionQueue):
		return p.tr(labelDownloadCapacity)
	case errors.Is(err, app.ErrMarketDisabled):
		return p.tr(labelTransferDisabled)
	case errors.Is(err, context.DeadlineExceeded):
		return p.tr(labelRequestTimeout)
	case errors.As(err, &status):
		switch {
		case status.Status == http.StatusTooManyRequests, status.Status == http.StatusForbidden && status.RetryAfter != emptyString:
			return p.tr(labelRate)
		case status.Status == http.StatusUnauthorized, status.Status == http.StatusForbidden:
			return p.tr(labelRequestDenied)
		case status.Status == http.StatusNotFound, status.Status == http.StatusGone:
			return p.tr(labelRequestMissing)
		case status.Retryable():
			return p.tr(labelRequestServer)
		}
	case errors.As(err, &connection):
		if connection.Timeout() {
			return p.tr(labelRequestTimeout)
		}
		return p.tr(labelNetError)
	}
	return p.tr(failed)
}

// Callers supply an already validated external URL.
func (p *phone) openExternal(url string) {
	go func() {
		if err := mygo.Shell.OpenExternal(url); err != nil {
			mygo.RunOnMain(func() { p.actionError(p.tr(labelBrowserFailed)) })
		}
	}()
}

func (p *phone) openSystemSettings(ctx context.Context, method string) {
	go func() {
		if err := mygo.Native(devicePlugin).Call(ctx, method, nil, nil); err != nil && ctx.Err() == nil {
			mygo.RunOnMain(func() { p.actionError(p.tr(labelSystemSettingsFailed)) })
		}
	}()
}
