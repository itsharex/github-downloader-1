package main

import (
	"testing"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
)

const (
	apkSampleTag       = "v5.2.9"
	apkSampleBase      = "weather-5.2.9-"
	apkSampleBare      = apkSampleBase + "arm64-v8a.apk"
	apkSampleStandard  = apkSampleBase + "arm64-v8a-standard.apk"
	apkSampleFoss      = apkSampleBase + "arm64-v8a-foss.apk"
	apkSampleLegacy    = apkSampleBase + "armeabi-v7a.apk"
	apkSampleUniversal = apkSampleBase + "universal.apk"
	apkSampleUnknown   = apkSampleBase + "android.apk"
	apkSampleDebug     = apkSampleBase + "debug-x86_64.apk"
	apkSampleEnglish   = "en"
	apkTitleArm64      = "ARM64"
	apkTitleStandard   = "ARM64  标准版"
	apkTitleFoss       = "ARM64  FOSS 版"
	apkTitleUniversal  = "通用版  全架构"
	apkTitleUnknown    = "架构未注明"
	apkTitleDebug      = "x86_64  Debug"
)

func TestAPKVariantTitles(t *testing.T) {
	for _, tc := range []struct{ lang, file, want string }{
		{languageChinese, apkSampleBare, apkTitleArm64},
		{languageChinese, apkSampleStandard, apkTitleStandard},
		{languageChinese, apkSampleFoss, apkTitleFoss},
		{languageChinese, apkSampleLegacy, displayARMv7},
		{languageChinese, apkSampleUniversal, apkTitleUniversal},
		{languageChinese, apkSampleUnknown, apkTitleUnknown},
		{apkSampleEnglish, apkSampleDebug, apkTitleDebug},
	} {
		got := apkTitle(tc.lang, assetmatch.ParseFeatures(tc.file, apkSampleTag))
		if got != tc.want {
			t.Error(tc.file, got, tc.want)
		}
	}
}
