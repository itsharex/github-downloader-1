package library

import (
	"strings"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/store"
	"golang.org/x/mod/semver"
)

type AndroidState string

const (
	AndroidMissing   AndroidState = "missing"
	AndroidReview    AndroidState = "review"
	AndroidChanged   AndroidState = "changed"
	AndroidCurrent   AndroidState = "current"
	AndroidUpdate    AndroidState = "update"
	AndroidAvailable AndroidState = "available"
	AndroidEmpty     AndroidState = "empty"
	androidOS                     = "android"
)

type AndroidTarget struct {
	ABIs          []string
	API           int
	Mixed         bool
	Variant, Arch string `json:"-"`
}
type AndroidVersion struct {
	State              AndroidState
	Latest, Tag, Base  string
	ReleaseID, AssetID int64
	Checked            int
}

func (t AndroidTarget) comparable(tag string) bool {
	v := github.ComparableTag(tag)
	return semver.IsValid(v) && (t.Mixed || semver.Prerelease(v) == emptyString)
}

// Compare only complete official asset lists. Missing is the sole result
// permitting a scan to continue to an older release.
func (t AndroidTarget) Compare(r github.Release, history []store.History) AndroidVersion {
	v := AndroidVersion{State: AndroidMissing, ReleaseID: r.ID, Tag: r.Tag}
	variant := t.Variant
	seen := map[int64]bool{}
	for _, h := range history {
		if h.ReleaseID == unsetID || h.AssetID == unsetID {
			if h.Tag != emptyString {
				v.State = AndroidReview
			}
			continue
		}
		same := h.ReleaseID == r.ID
		if same != (r.Tag == h.Tag) {
			v.State = AndroidChanged
			return v
		}
		if h.TargetOS == emptyString {
			v.State = AndroidReview
			continue
		}
		if h.TargetOS != androidOS || (!t.Mixed && h.Prerelease && !same) {
			continue
		}
		c := assetmatch.AndroidCandidate(github.Asset{Name: h.OriginalName}, r.Repo, h.Tag, t.ABIs, t.API)
		if !c.APK || c.Variant == emptyString || c.Variant != h.TargetVariant || h.TargetArch == emptyString {
			v.State = AndroidReview
			continue
		}
		if c.Rank < firstIndex {
			continue
		}
		if same && !seen[h.AssetID] {
			seen[h.AssetID] = true
			found := false
			for _, a := range r.Assets {
				if a.ID != h.AssetID {
					continue
				}
				digest := a.SHA256()
				found = a.Name == h.OriginalName && a.Size == h.Size && (h.OriginalURL == emptyString || a.URL == h.OriginalURL) && (h.UpdatedAt == emptyString || h.UpdatedAt == a.UpdatedAt) && (digest == emptyString || (h.FinalSHA256 == emptyString || strings.EqualFold(digest, h.FinalSHA256)) && (h.SHA256 == emptyString || strings.EqualFold(digest, h.SHA256)))
				break
			}
			if !found {
				v.State = AndroidChanged
				return v
			}
		}
		if t.Variant != emptyString && (c.Variant != t.Variant || assetmatch.ParseFeatures(h.OriginalName, h.Tag).Arch != t.Arch) {
			continue
		}
		if variant != emptyString && variant != c.Variant || !t.comparable(h.Tag) {
			v.State = AndroidReview
			continue
		}
		variant = c.Variant
		if v.Base == emptyString || semver.Compare(github.ComparableTag(h.Tag), github.ComparableTag(v.Base)) > equalOrder {
			v.Base = h.Tag
		}
	}
	if v.State == AndroidReview {
		return v
	}
	// A known channel can disambiguate several APK families in one release.
	// Do not switch to a different family when the old one disappears.
	candidates := r
	if variant != emptyString {
		candidates.Assets = nil
		for _, a := range r.Assets {
			c := assetmatch.AndroidCandidate(a, r.Repo, r.Tag, t.ABIs, t.API)
			if c.APK && (c.Variant == variant && (t.Arch == emptyString || assetmatch.ParseFeatures(a.Name, r.Tag).Arch == t.Arch) || assetmatch.ParseFeatures(a.Name, r.Tag).Arch == emptyString) {
				candidates.Assets = append(candidates.Assets, a)
			}
		}
	}
	id := assetmatch.RecommendAndroid(candidates, true, t.ABIs, t.API)
	for _, a := range r.Assets {
		c := assetmatch.AndroidCandidate(a, r.Repo, r.Tag, t.ABIs, t.API)
		if !c.APK {
			continue
		}
		if id == unsetID {
			if c.Rank >= firstIndex || assetmatch.ParseFeatures(a.Name, r.Tag).Arch == emptyString {
				v.State = AndroidReview
			}
			continue
		}
		if a.ID != id {
			continue
		}
		switch {
		case v.Base == emptyString:
			v.State = AndroidAvailable
		case variant != c.Variant || !t.comparable(r.Tag):
			v.State = AndroidReview
			return v
		case semver.Compare(github.ComparableTag(r.Tag), github.ComparableTag(v.Base)) > equalOrder:
			v.State = AndroidUpdate
		default:
			v.State = AndroidCurrent
		}
		v.AssetID = id
		break
	}
	return v
}
