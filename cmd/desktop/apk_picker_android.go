package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

// docs/design/android/app-detail/apk-selector-light.html
const (
	apkGapXS        = 4
	apkGapSM        = 8
	apkIndicator    = 36
	apkVisibleRows  = 4
	apkRowHeight    = 64
	apkHeaderHeight = 80
	apkFooterHeight = 70
	apkMinHeight    = 282
	apkTitleLine    = 24.0 / titleSize
	apkSubtitleLine = 16.0 / captionSize
	apkLabelLine    = 20.0 / bodySize
	apkMonoLine     = 14.0 / captionSize
	apkDisabled     = 0.4
	apkMono         = "monospace"
	apkBadgeLight   = "#0A328F"
	apkBadgeDark    = "#D6E2FF"
)

var (
	apkMetadata = s.Of(muted, s.Font(apkMono), s.LineHeight(apkMonoLine), s.SingleLine(true))
	apkBadgeInk = s.LightDark(s.Hex(apkBadgeLight), s.Hex(apkBadgeDark))
)

func apkDetents(count int) []float32 {
	c := ui.Current()
	// Leave room for the selected file's trust notice even with just one APK.
	content := max(apkMinHeight, apkHeaderHeight+apkFooterHeight+apkGapSM+apkGapSM+min(count, apkVisibleRows)*apkRowHeight)
	height := float32(content)*c.Preferences().TextScale + c.SafeArea().Get().Bottom
	return []float32{min(pickerMaxHeight, height/c.Size().Get().Height)}
}

func (p *phone) apkHeader(name, tag string, show *ui.Signal[bool]) {
	ui.Column().Style(s.Width(s.Fill), s.PaddingX(pad), s.PaddingY(gap), s.Gap(apkGapSM)).Children(func() {
		ui.Box().Style(s.AlignSelf(s.Center), s.Width(apkIndicator), s.Height(apkGapXS), s.Radius(pill), s.Background(rule))
		ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(p.tr(labelSelectApk)).Style(heading, s.TextColor(ink), s.FontWeight(s.Semibold), s.LineHeight(apkTitleLine))
				ui.Text(fmt.Sprintf(p.tr(labelPickVariant), name, tag)).Style(muted, s.LineHeight(apkSubtitleLine))
			})
			p.tool(closeIcon, labelClose, func() { show.Set(false) })
		})
	})
}

func (p *phone) apkOption(r github.Release, a github.Asset, recommended int64) {
	f := assetmatch.ParseFeatures(a.Name, r.Tag)
	c := assetmatch.AndroidCandidate(a, r.Repo, r.Tag, p.info.ABIs, p.info.API)
	ui.Column().Style(flex, s.Gap(apkGapXS), s.PaddingY(gap)).Children(func() {
		ui.Row().Style(line, s.Wrap(true), s.Gap(apkGapSM)).Children(func() {
			if c.APK {
				ui.Text(apkTitle(p.lang.Get(), f)).Style(scaledFont(bodySize), s.TextColor(ink), s.FontWeight(s.Semibold), s.LineHeight(apkLabelLine))
			}
			if a.Size >= first {
				ui.Text(p.attachmentSize(a.Size)).Style(apkMetadata)
			}
			if recommended == a.ID || c.APK && c.Rank >= first && c.Rank < len(p.info.ABIs) {
				badge := labelArchMatch
				if recommended == a.ID {
					badge = labelRecommended
				}
				ui.Text(p.tr(badge)).Style(muted, s.LineHeight(apkMonoLine), s.FontWeight(s.Medium), s.TextColor(apkBadgeInk), s.Background(blueSoft), s.PaddingX(apkGapSM), s.PaddingY(apkGapXS), s.Radius(apkGapXS))
			}
		})
		ui.Text(a.Name).Style(apkMetadata).TruncateMiddle()
	})
}
