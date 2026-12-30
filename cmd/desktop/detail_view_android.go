package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/app-detail/overview-light.html
const (
	detailStarIcon         = "star"
	detailInstallIcon      = "mobile-download"
	detailForbidIcon       = "forbid"
	detailRefreshIcon      = "refresh"
	detailNameSize         = 20
	detailTitleLine        = 28.0 / detailNameSize
	detailButtonHeight     = 44
	detailButtonSlop       = (touch - detailButtonHeight) / twoLines
	detailWarningSize      = 40
	detailWarningBg        = "#FFDCBE"
	detailWarningInk       = "#2C1600"
	detailReleases         = "/releases"
	detailSeparatorSize    = 3
	labelDetailStart       = "android_detail_start"
	labelDetailRecommended = "android_detail_recommended"
	labelDetailAssets      = "android_detail_assets"
	labelDetailEmpty       = "android_detail_empty"
	labelDetailVisit       = "android_detail_releases"
)

var (
	detailBody         = s.Of(scaledFont(bodySize), s.TextColor(secondary), s.LineHeight(apkLabelLine))
	detailSectionTitle = s.Of(appName, s.FontWeight(s.Semibold), s.LineHeight(historyTitleLine))
)

func detailHeader(pr project, name string, meta *ui.Signal[github.Repository]) {
	ui.Row().Style(line, s.Gap(pad), s.Align(s.Center)).Children(func() {
		if pr.icon == nil && pr.art == nil {
			ui.Row().Style(s.Width(detailLogo), s.Height(detailLogo), s.Radius(titleSize), s.Background(panel), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(icons.Must(gitIcon)).Style(s.Width(toolSize), s.Height(toolSize), s.TextColor(secondary))
			})
		} else {
			ui.Image(pr.image).Style(s.Width(detailLogo), s.Height(detailLogo), s.Radius(titleSize))
		}
		ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
			ui.Text(name).Style(s.TextColor(ink), scaledFont(detailNameSize), s.LineHeight(detailTitleLine), s.FontWeight(s.Semibold), s.MaxLines(twoLines))
			ui.Text(pr.query.Owner+sep+pr.query.Repo).Style(muted, s.SingleLine(true)).TruncateMiddle()
			license := func() string {
				id := meta.Get().License.SPDX
				if id == detailUnknownLicense {
					return emptyString
				}
				return id
			}
			repo := func() github.Repository {
				if pr.stats != nil {
					return pr.stats.Get().RepositoryMetadata(meta.Get())
				}
				return meta.Get()
			}
			hasStars := func() bool { return repo().Stars != nil }
			language := func() string { return repo().Language }
			ui.Show(func() bool {
				return pr.category != emptyString || hasStars() || license() != emptyString || language() != emptyString
			}, func() {
				// A late SPDX label must not move the segment bar or scroll origin.
				ui.Row().Style(line, s.Gap(apkGapXS), s.PaddingTop(apkGapXS), s.MinHeight(func() float32 {
					return apkGapXS + apkGapSM + captionSize*apkSubtitleLine*ui.Current().Preferences().TextScale
				}), s.Wrap(true)).Children(func() {
					if pr.category != emptyString {
						historyBadge(pr.category, blueSoft, blue)
					}
					ui.Show(hasStars, func() {
						ui.Icon(icons.Must(detailStarIcon)).Style(s.Width(pad), s.Height(pad), s.TextColor(secondary))
						ui.Text(func() string {
							if n := repo().Stars; n != nil {
								return detailStars(*n)
							}
							return emptyString
						}).Style(muted, s.LineHeight(apkSubtitleLine), s.FontWeight(s.Medium))
					})
					ui.Show(func() bool { return language() != emptyString }, func() {
						ui.Text(language).Style(muted, s.LineHeight(apkSubtitleLine), s.FontWeight(s.Medium))
					})
					ui.Show(func() bool { return license() != emptyString }, func() {
						ui.Text(license).Style(muted, s.LineHeight(apkSubtitleLine), s.Background(panel), s.PaddingX(apkGapSM), s.PaddingY(apkGapXS), s.Radius(apkGapSM), s.SingleLine(true), s.FontWeight(s.Medium))
					})
				})
			})
			ui.Show(func() bool { return len(repo().Topics) > first }, func() {
				ui.Text(func() string { return strings.Join(repo().Topics, space) }).Style(muted, s.LineHeight(apkSubtitleLine), s.Width(s.Fill))
			})
			if pr.query.AssetURL != emptyString {
				ui.Text(pr.query.AssetURL).Style(muted)
			}
		})
	})
}

func detailPrimary[V ui.StringValue](icon string, title V) ui.Element {
	return primary(emptyString).Label(title).Style(s.Width(s.Fill), s.MinHeight(detailButtonHeight), s.HitSlopY(detailButtonSlop), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(apkGapSM)).Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(onBlue))
		ui.Text(title).ContentTransition(resultChange).Style(s.TextColor(onBlue), scaledFont(bodySize), s.FontWeight(s.Semibold), s.LineHeight(apkLabelLine))
	})
}

func (p *phone) detailPickerLink(choose func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(apkGapXS), s.HitSlopY(gap), pillPress).Role(ui.RoleButton).Label(p.tr(labelFiles)).OnClick(choose).Children(func() {
		ui.Text(p.tr(labelFiles)).Style(muted, s.TextColor(blue), s.FontWeight(s.Medium))
		ui.Icon(icons.Must(chevron)).Style(s.Width(pad), s.Height(pad), s.TextColor(blue))
	})
}

func detailDownloadButton(title string, action func()) {
	ui.Row().Role(ui.RoleButton).Label(title).OnClick(action).Style(pillPress, s.Background(blue), s.Radius(pill), s.MinHeight(toolSize), s.PaddingX(pad), s.HitSlopY((touch-toolSize)/twoLines), s.Align(s.Center), s.Gap(apkGapXS)).Children(func() {
		iconGlyph(iconDownloads, pad, onBlue)
		ui.Text(title).Style(scaledFont(bodySize), s.TextColor(onBlue), s.FontWeight(s.Semibold))
	})
}

func (p *phone) detailVersion(r github.Release, ready, direct bool, versions func()) {
	ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
		ui.Row().Style(line, s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
			ui.Text(r.Tag).Style(appName, s.Shrink(one)).TruncateMiddle()
			if !r.PublishedAt.IsZero() {
				ui.Text(r.PublishedAt.UTC().Format(time.DateOnly)).Style(muted)
			}
			if ready {
				historyBadge(p.tr(labelReadyAPK), successTint, successInk)
			}
			if r.Prerelease {
				historyBadge(p.tr(labelPre), blueSoft, blue)
			}
		})
		if !direct {
			ui.Row().Role(ui.RoleButton).Label(p.tr(labelVersions)).OnClick(versions).Style(pillPress, s.Align(s.Center), s.Gap(apkGapXS), s.HitSlopY(gap)).Children(func() {
				ui.Text(p.tr(labelVersions)).Style(muted, s.TextColor(blue), s.FontWeight(s.Medium))
				iconGlyph(chevron, pad, blue)
			})
		}
	})
}

func (p *phone) noAPK(r github.Release, complete bool, versions, visit, bookmark func()) {
	title, hint := labelNoMatch, labelNoMatchHint
	if !complete {
		title, hint = labelMissingAPK, labelIncompleteHint
	}
	ui.Row().Style(line).Children(func() {
		ui.Row().Style(s.Width(detailWarningSize), s.Height(detailWarningSize), s.Radius(pill), s.Align(s.Center), s.Justify(s.Center), s.Background(s.LightDark(s.Hex(detailWarningBg), s.Hex(detailWarningInk)))).Children(func() {
			ui.Icon(icons.Must(detailForbidIcon)).Style(s.Width(detailNameSize), s.Height(detailNameSize), s.TextColor(s.LightDark(s.Hex(detailWarningInk), s.Hex(detailWarningBg))))
		})
		ui.Column().Style(flex).Children(func() {
			ui.Text(p.tr(title)).Style(detailSectionTitle, s.SingleLine(false))
			tag := r.Tag
			if r.Prerelease {
				tag += space + p.tr(labelPre)
			}
			if len(p.info.ABIs) > first {
				arch := assetmatch.ParseFeatures(p.info.ABIs[first], emptyString).Arch
				if arch != emptyString {
					tag += space + space + fmt.Sprintf(p.tr(labelDeviceArch), apkArchitecture(p.lang.Get(), arch))
				}
			}
			ui.Text(tag).Style(apkMetadata).TruncateMiddle()
		})
		bookmark()
	})
	ui.Text(p.tr(hint)).Style(detailBody)
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		primary(p.tr(labelViewHistory)).Style(flex, s.MinHeight(toolSize), s.HitSlopY(smallGap), s.FontWeight(s.Semibold)).OnClick(versions)
		button(p.tr(labelDetailVisit)).Style(s.BorderWidth(first), s.Background(rule), s.TextColor(ink), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.PaddingX(pad)).OnClick(visit)
	})
}

const (
	detailHeaderLimit = .42
	pageFade          = 180 * time.Millisecond
	pageFadeStart     = .36
	sectionOffset     = 24
	sectionLead       = 205 * time.Millisecond
)

var fillRemaining = s.Of(s.Width(s.Fill), s.Height(first), s.Grow(one))

func sectionEntrance(x float32) s.Attr {
	return s.Of(s.Enter(s.Translate(x, first), s.Opacity(first)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pageFade, Ease: ui.EaseOut}}))
}

func (p *phone) releaseRefresh(busy *ui.Signal[bool], refresh func()) {
	iconButton(p.tr(labelRefresh), toolSize, refresh).Style(glassCard, s.Width(toolSize), s.Radius(pill)).Disabled(busy.Get).Children(func() {
		ui.Show(busy.Get, func() { loadingIndicator(iconSide) }, func() { iconGlyph(detailRefreshIcon, settingIconSize, blue) })
	})
}

func (p *phone) detailSections(ctx context.Context, w *mygo.Window, tab *ui.Signal[detailTab], reader *detailReader, list *ui.Signal[*app.MobilePreview], busy *ui.Signal[bool], refresh func()) {
	// Two independently eased edges keep their actual positions on reversal.
	lead := ui.NewAnimated(float32(tab.Peek()), ui.Animation{Duration: sectionLead, Ease: ui.EaseOut})
	tail := ui.NewAnimated(float32(tab.Peek()), ui.Animation{Duration: navTravel, Ease: ui.EaseInOut})
	var direction float32
	var fetchedNotes bool
	var positions [detailTabCount]*ui.ScrollState
	positions[detailIntro] = reader.viewer.ReadingPosition()
	positions[detailChangelog], positions[detailAssets] = ui.NewScrollState(), ui.NewScrollState()
	ui.Row().Style(glassCard, line, s.Gap(apkGapXS), s.Padding(apkGapXS)).Children(func() {
		indicator := ui.Box().Style(s.Position(s.Absolute), s.Left(apkGapXS), s.Top(apkGapXS), s.Bottom(apkGapXS), s.Right(apkGapXS))
		ui.Watch(func() [twoLines]float32 { return [twoLines]float32{lead.Get(), tail.Get()} }, func(_, _ [twoLines]float32) { indicator.Repaint() })
		indicator.Draw(func(canvas *ui.Painter, dock ui.Rect) {
			rect := sectionHighlight(dock, apkGapXS, lead.Peek(), tail.Peek())
			canvas.Fill(rect, canvas.Theme().Resolve(blueSoft), gap)
			canvas.Border(rect, canvas.Theme().Resolve(blue.Mix(blueSoft, navSelectionMix)), hairline, gap)
		})
		for section := range detailTabCount {
			title := func() string {
				switch section {
				case detailIntro:
					return p.tr(labelIntro)
				case detailChangelog:
					return p.tr(labelNotes)
				default:
					return countText(p.tr(labelDetailAssets), len(list.Get().Release.Assets))
				}
			}
			selected := func() bool { return tab.Get() == section }
			choose := func() {
				if selected() {
					return
				}
				direction = sectionOffset
				if section < tab.Peek() {
					direction = -sectionOffset
				}
				lead.Set(float32(section))
				tail.Set(float32(section))
				tab.Set(section)
				v := list.Peek()
				if section == detailChangelog && !fetchedNotes && v.Release.Body == emptyString && v.Release.Provider == app.MarketSnapshotProvider && !busy.Peek() {
					fetchedNotes = true
					refresh()
				}
			}
			ui.Row().Role(ui.RoleButton).Label(title).AccessSelected(selected).OnClick(choose).Style(flex, pillPress, s.Radius(gap), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(title).Style(scaledFont(captionSize), s.TextColor(func() s.Color {
					center := (lead.Get() + tail.Get()) * navHalf
					delta := float32(section) - center
					return secondary.Mix(blue, max(first, one-max(delta, -delta)))
				}), s.FontWeight(s.Semibold), s.MaxLines(twoLines))
			})
		}
	})
	ui.DynamicOn(tab.Get, func(section detailTab) {
		ui.ScrollView().TrackScroll(positions[section]).Style(fillRemaining, sectionEntrance(direction)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(gap), s.PaddingBottom(navReserve)).Children(func() {
				if section == detailIntro {
					reader.intro()
					return
				}
				drawRefresh := func() { p.releaseRefresh(busy, refresh) }
				ui.DynamicOn(list.Get, func(v *app.MobilePreview) {
					if section == detailChangelog {
						reader.notes(v.Release, drawRefresh, busy)
						return
					}
					ui.Row().Style(line, s.Justify(s.End)).Children(drawRefresh)
					p.detailAttachments(ctx, w, *v)
				})
			})
		})
	})
}

func (p *phone) detailAttachments(ctx context.Context, w *mygo.Window, v app.MobilePreview) {
	r := v.Release
	if len(r.Assets) == first {
		ui.Text(p.tr(labelNoAsset)).Style(muted)
		return
	}
	chosen := ui.NewSignal[*github.Asset](nil)
	ui.DynamicOn(chosen.Get, func(a *github.Asset) {
		if a == nil {
			return
		}
		show := ui.NewSignal(true)
		mobile.Sheet(show, mobile.SheetOptions{DetentsFunc: pickerDetents, Background: canvas, Label: p.tr(labelDetailAssets)}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(gap), s.Padding(pad), s.Overflow(s.Scroll)).Children(func() {
				p.sheetHeader(p.tr(labelDetailAssets), show)
				ui.Text(a.Name).Style(detailSectionTitle, s.SingleLine(false))
				p.pick(ctx, w, v, *a, downloader.Selection{}, show)
			})
		})
	})
	for _, a := range mobileAttachments(r, p.info.ABIs, p.info.API) {
		ui.Row().Style(glassCard, line, s.Padding(gap), rowPress).Role(ui.RoleButton).Label(a.Name).OnClick(func() { item := a; chosen.Set(&item) }).Children(func() {
			iconGlyph(attachmentIcon, iconSide, blue)
			ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
				ui.Text(a.Name).Style(appName, scaledFont(bodySize)).TruncateMiddle()
				if a.Size >= first {
					ui.Text(p.attachmentSize(a.Size)).Style(muted)
				}
				p.assetTrust(a)
			})
			iconGlyph(iconDownloads, iconSide, blue)
		})
	}
}

func (p *phone) detailRow(icon, key, end string, count *ui.Signal[int], click func()) ui.Element {
	row := ui.Row().Style(line, rowPress, s.MinHeight(detailButtonHeight), s.HitSlopY(detailButtonSlop)).Role(ui.RoleButton).Label(p.tr(key)).OnClick(click)
	row.Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(secondary))
		ui.Text(p.tr(key)).Style(detailBody, flex, s.TextColor(ink))
		if count != nil {
			row.Label(func() string { return countText(p.tr(key), count.Get()) })
			ui.Text(func() string { return strconv.Itoa(count.Get()) }).Style(muted)
		}
		if end != emptyString {
			ui.Icon(icons.Must(end)).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(secondary))
		}
	})
	divider()
	return row
}
