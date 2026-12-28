package assetmatch

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	androidMinPattern = `(?i)(?:^|[-_.])(?:minsdk|minapi|sdk|api)[-_.]?(\d{2})(?:[-_.]|$)`
	apkSplit          = "split"
	apkConfig         = "config"
	apkBundle         = "bundle"
	apkABIUnknown     = -1
)

var minimumAPI = regexp.MustCompile(androidMinPattern)

// AndroidChoice is evidence for one release, not an installation verdict.
// A missing recommendation never removes an attachment from manual selection.
type AndroidChoice struct {
	APK     bool
	Rank    int
	Variant string
}

func AndroidCandidate(a github.Asset, repo, tag string, abis []string, api int) AndroidChoice {
	c := AndroidChoice{Rank: apkABIUnknown}
	f := ParseFeatures(a.Name, tag)
	if f.Format != formatAPK || classify(a, strings.ToLower(repo)).System != systemAndroid {
		return c
	}
	c.APK = true
	c.Variant = f.Template
	if f.Build == tokenDebug || f.Build == tokenSymbols || f.Arch == emptyString {
		return c
	}
	for _, keyword := range f.Keywords {
		switch keyword {
		case apkSplit, apkConfig, apkBundle, tokenDebug, tokenSymbols, tokenAlpine, tokenOpenwrt:
			return c
		}
	}
	if min := minimumAPI.FindStringSubmatch(a.Name); len(min) > emptyCount {
		level, _ := strconv.Atoi(min[indexStep])
		if level > api {
			return c
		}
	}
	if f.Arch == archUniversal {
		c.Rank = len(abis)
		return c
	}
	c.Rank = slices.IndexFunc(abis, func(abi string) bool {
		return canonical(strings.ToLower(abi), architectures) == f.Arch
	})
	return c
}

// StandaloneAPK excludes known split artifacts from the install action.
// Neither the name nor the ABI recommendation establishes installability.
func StandaloneAPK(a github.Asset, repo, tag string) bool {
	if !AndroidCandidate(a, repo, tag, nil, firstIndex).APK {
		return false
	}
	for _, word := range ParseFeatures(a.Name, tag).Keywords {
		switch word {
		case apkSplit, apkConfig, apkBundle:
			return false
		}
	}
	return true
}

// RecommendAndroid ranks architectures only within one unambiguous variant.
func RecommendAndroid(r github.Release, complete bool, abis []string, api int) int64 {
	if !complete || r.ID <= emptyCount || len(abis) == emptyCount {
		return emptyCount
	}
	var variant string
	best := len(abis) + indexStep
	var id int64
	for _, a := range r.Assets {
		c := AndroidCandidate(a, r.Repo, r.Tag, abis, api)
		if !c.APK {
			continue
		}
		if c.Rank < firstIndex {
			f := ParseFeatures(a.Name, r.Tag)
			if f.Arch == emptyString && f.Build != tokenDebug {
				return emptyCount
			}
			continue
		}
		if variant != emptyString && c.Variant != variant {
			return emptyCount
		}
		variant = c.Variant
		if c.Rank < best {
			id, best = a.ID, c.Rank
		} else if c.Rank == best {
			id = emptyCount
		}
	}
	return id
}
