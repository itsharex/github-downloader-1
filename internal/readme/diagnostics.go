package readme

import (
	"context"
	"errors"
	"time"

	"github.com/lifei6671/github-downloader/internal/network"
)

type loadStage string

const (
	stageParent      loadStage = "repository"
	stageRaw         loadStage = "default_raw"
	stageAPI         loadStage = "default_api"
	stageLanguageRaw loadStage = "language_raw"
	stageLanguageAPI loadStage = "language_api"
	stageDirectory   loadStage = "directory"
	reasonMissing              = "missing"
	reasonInvalid              = "invalid_content"
	reasonLarge                = "too_large"
	reasonRevoked              = "identity_revoked"
	reasonStale                = "revalidation_required"
	tagChinese                 = "zh"
	tagTraditional             = "zh-Hant"
	tagEnglish                 = "en"
	tagDefault                 = "default"
)

// LoadReport groups failures of one shared read. Never include repository
// names, paths, response data or error strings supplied by a transport.
type LoadReport struct {
	RepositoryID int64         `json:"repository_id"`
	Refresh      bool          `json:"refresh"`
	Selected     bool          `json:"language_selected"`
	Cached       bool          `json:"cached_fallback"`
	Returned     string        `json:"returned_language,omitempty"`
	Error        string        `json:"error,omitempty"`
	Failures     []loadFailure `json:"failures,omitempty"`
}

type loadFailure struct {
	Stage      loadStage `json:"stage"`
	Language   string    `json:"language,omitempty"`
	Reason     string    `json:"reason"`
	DurationMS int64     `json:"duration_ms"`
}

func loadReason(err error) string {
	switch {
	case errors.Is(err, ErrMissing):
		return reasonMissing
	case errors.Is(err, ErrInvalid):
		return reasonInvalid
	case errors.Is(err, ErrLarge):
		return reasonLarge
	case errors.Is(err, ErrRevoked):
		return reasonRevoked
	case errors.Is(err, ErrStale):
		return reasonStale
	}
	return network.RouteReason(err)
}

func (r *round) failure(stage loadStage, file string, start time.Time, err error) {
	if err == nil || r.s.LogLoad == nil {
		return
	}
	f := loadFailure{Stage: stage, Reason: loadReason(err), DurationMS: time.Since(start).Milliseconds()}
	if stage == stageLanguageRaw || stage == stageLanguageAPI {
		f.Language = languageTag(r.b.Options, file)
	}
	r.report.Failures = append(r.report.Failures, f)
}

func languageTag(options []Option, file string) string {
	lang := languageFile(file)
	for _, o := range options {
		if o.Path == file {
			lang = o.Lang
			break
		}
	}
	switch lang {
	case Simplified:
		return targetCode
	case Chinese:
		return tagChinese
	case Traditional:
		return tagTraditional
	case English:
		return tagEnglish
	}
	return tagDefault
}

func (r *round) finish(req Request, b Book, err error) {
	if r.s.LogLoad == nil || errors.Is(err, context.Canceled) || err == nil && len(r.report.Failures) == first {
		return
	}
	r.report.RepositoryID = req.ID
	r.report.Refresh = req.Refresh
	r.report.Selected = req.Path != empty
	r.report.Cached = b.Stale
	if b.Path != empty {
		r.report.Returned = languageTag(b.Options, b.Path)
	}
	r.report.Error = loadReason(err)
	r.s.LogLoad(r.report)
}
