package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	retrySeconds   = "60"
	digestMismatch = "SHA-256 mismatch"
	privateDetail  = "private diagnostic detail"
)

func TestAndroidRequestFeedback(t *testing.T) {
	for _, tc := range []struct {
		err error
		key string
	}{
		{&network.StatusError{Status: http.StatusForbidden}, labelRequestDenied},
		{&network.StatusError{Status: http.StatusForbidden, RetryAfter: retrySeconds}, labelRate},
		{errors.Join(&network.StatusError{Status: http.StatusForbidden}, network.ErrBudget), labelRate},
		{&network.StatusError{Status: http.StatusTooManyRequests}, labelRate},
		{&network.StatusError{Status: http.StatusUnauthorized}, labelRequestDenied},
		{&network.StatusError{Status: http.StatusNotFound}, labelRequestMissing},
		{&network.StatusError{Status: http.StatusGone}, labelRequestMissing},
		{&network.StatusError{Status: http.StatusServiceUnavailable}, labelRequestServer},
		{network.TLSAuthority, taskCertificate},
		{errors.Join(network.ErrProxyTargetTLS, network.TLSAuthority), taskCertificate},
		{errors.Join(network.ErrProxyConnect, network.TLSAuthority), labelProxyError},
		{network.ErrProxyAuth, labelProbeProxyAuth},
		{auth.ErrStorage, labelSecureError},
		{auth.ErrBrowser, labelBrowserFailed},
		{auth.ErrDenied, labelAuthDenied},
		{auth.ErrChanged, labelReauth},
		{context.DeadlineExceeded, labelRequestTimeout},
		{&net.DNSError{IsTimeout: true}, labelRequestTimeout},
		{&net.DNSError{IsNotFound: true}, labelNetError},
		{github.ErrReleaseWithdrawn, labelChanged},
		{downloader.ErrAssetChanged, labelChanged},
		{downloader.ErrDiskSpace, labelInstallSpace},
		{downloader.ErrCapacity, labelDownloadCapacity},
		{app.ErrMarketDisabled, labelTransferDisabled},
		{io.ErrClosedPipe, labelFailed},
	} {
		for _, lang := range []string{languageChinese, languageEnglish} {
			p := phone{lang: ui.NewSignal(lang)}
			want := locales.T(lang, tc.key)
			if got := p.problem(errors.Join(tc.err, errors.New(privateDetail))); got != want || got == emptyString || got == tc.key {
				t.Error(lang, tc.err, got, want)
			}
		}
	}
}

func TestAndroidTaskFeedback(t *testing.T) {
	p := phone{lang: ui.NewSignal(languageChinese)}
	for _, tc := range []struct {
		reason string
		key    string
	}{
		{network.ErrBudget.Error(), labelRate},
		{digestMismatch, labelBadDigest},
		{network.ErrNoRange.Error(), labelNoRange},
		{downloader.ReasonCertificate, taskCertificate},
		{downloader.ReasonSpace, labelSpace},
		{downloader.ReasonPrivateCopy, labelDamaged},
		{downloader.ReasonDNS, labelNetError},
		{io.ErrUnexpectedEOF.Error(), labelNetError},
		{privateDetail, taskRecovery},
	} {
		row := transferRow{task: downloader.Task{State: downloader.StateFailed, Error: tc.reason}}
		if got := p.taskProblem(row, false); got != p.tr(tc.key) {
			t.Error(tc.reason, got, tc.key)
		}
	}
	row := transferRow{task: downloader.Task{State: downloader.StateFinalizing}}
	if got := p.taskProblem(row, false); got != p.tr(labelSave) {
		t.Error(got)
	}
	row.task.Media.Intent = true
	if got := p.taskProblem(row, false); got != p.tr(labelCheckAgain) {
		t.Error(got)
	}
	row.task = downloader.Task{State: downloader.StateUnknown}
	if got := p.taskProblem(row, false); got != p.tr(labelUnknown) {
		t.Error(got)
	}
}
