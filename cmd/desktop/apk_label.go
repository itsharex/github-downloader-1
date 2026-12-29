package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	labelUnknownArch  = "release_unknown_arch"
	labelUniversalAPK = "android_universal_apk"
	labelAllABIs      = "android_all_abis"
	labelStandardAPK  = "android_standard_apk"
	labelFossAPK      = "android_foss_apk"
	labelDebugAPK     = "android_debug_apk"

	apkUniversal = "universal"
	apkARMv7     = "armv7"
	apkAMD64     = "amd64"
	apk386       = "386"
	apkStandard  = "standard"
	apkFoss      = "foss"
	apkDebug     = "debug"

	displayARMv7 = "ARMv7"
	displayX64   = "x86_64"
	displayX86   = "x86"
)

func apkArchitecture(language, value string) string {
	arch := strings.ToUpper(value)
	switch value {
	case emptyString:
		arch = locales.T(language, labelUnknownArch)
	case apkUniversal:
		arch = locales.T(language, labelUniversalAPK)
	case apkARMv7:
		arch = displayARMv7
	case apkAMD64:
		arch = displayX64
	case apk386:
		arch = displayX86
	}
	return arch
}

// An unmarked APK can sit beside a distinct "standard" build of the same ABI.
func apkTitle(language string, f assetmatch.Features) string {
	arch := apkArchitecture(language, f.Arch)
	switch {
	case f.Build == apkDebug:
		return fmt.Sprintf(locales.T(language, labelDebugAPK), arch)
	case f.Build == apkFoss || slices.Contains(f.Keywords, apkFoss):
		return fmt.Sprintf(locales.T(language, labelFossAPK), arch)
	case slices.Contains(f.Keywords, apkStandard):
		return fmt.Sprintf(locales.T(language, labelStandardAPK), arch)
	case f.Arch == apkUniversal:
		return fmt.Sprintf(locales.T(language, labelAllABIs), arch)
	}
	return arch
}
