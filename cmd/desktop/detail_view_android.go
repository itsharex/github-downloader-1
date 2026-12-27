package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/app-detail/{overview,no-compatible-apk,install-ready}-light.html
const (
	detailStarIcon        = "star"
	detailStackIcon       = "stack"
	detailInstallIcon     = "mobile-download"
	detailForbidIcon      = "forbid"
	detailExternalIcon    = "external-link"
	detailRefreshIcon     = "refresh"
	detailNameSize        = 22
	detailTitleLine       = 28.0 / detailNameSize
	detailButtonHeight    = 44
	detailButtonSlop      = (touch - detailButtonHeight) / twoLines
	detailWarningSize     = 40
	detailWarningBg       = "#FFDCBE"
	detailWarningInk      = "#2C1600"
	detailNoteDot         = 5
	detailSeparatorSize   = 3
	detailDockSpace       = 80
	detailVisibleFraction = 0.1
)

var (
	detailBody         = s.Of(scaledFont(bodySize), s.TextColor(secondary), s.LineHeight(apkLabelLine))
	detailSectionTitle = s.Of(appName, s.FontWeight(s.Semibold), s.LineHeight(historyTitleLine))
)

func detailHeader(pr project, name string, meta *ui.Signal[github.Repository]) {
	ui.Row().Style(line, s.Gap(pad), s.Align(s.Start)).Children(func() {
		if pr.icon == nil {
			ui.Row().Style(s.Width(detailLogo), s.Height(detailLogo), s.Radius(titleSize), s.Background(panel), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(icons.Must(gitIcon)).Style(s.Width(toolSize), s.Height(toolSize), s.TextColor(secondary))
			})
		} else {
			ui.Image(func() ui.ImageSource { return pr.icon }).Style(s.Width(detailLogo), s.Height(detailLogo), s.Radius(titleSize))
		}
		ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
			ui.Text(name).Style(s.TextColor(ink), scaledFont(detailNameSize), s.LineHeight(detailTitleLine), s.FontWeight(s.Semibold), s.MaxLines(twoLines))
			ui.Text(pr.query.Owner+sep+pr.query.Repo).Style(detailBody, s.TextColor(blue))
			license := func() string {
				id := meta.Get().License.SPDX
				if id == detailUnknownLicense {
					return emptyString
				}
				return id
			}
			hasStars := func() bool { return meta.Get().Stars != nil }
			ui.Show(func() bool { return hasStars() || license() != emptyString }, func() {
				ui.Row().Style(line, s.Gap(apkGapXS), s.PaddingTop(apkGapXS), s.Wrap(true)).Children(func() {
					ui.Show(hasStars, func() {
						ui.Icon(icons.Must(detailStarIcon)).Style(s.Width(pad), s.Height(pad), s.TextColor(secondary))
						ui.Text(func() string {
							if n := meta.Get().Stars; n != nil {
								return detailStars(*n)
							}
							return emptyString
						}).Style(muted, s.LineHeight(apkSubtitleLine), s.FontWeight(s.Medium))
					})
					ui.Show(func() bool { return license() != emptyString }, func() {
						ui.Text(license).Style(muted, s.PaddingLeft(apkGapSM), s.SingleLine(true), s.FontWeight(s.Medium))
					})
				})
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
		ui.Text(title).Style(s.TextColor(onBlue), scaledFont(bodySize), s.FontWeight(s.Semibold), s.LineHeight(apkLabelLine))
	})
}

func (p *phone) detailPickerLink(choose func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(apkGapXS), s.HitSlopY(gap)).Role(ui.RoleButton).Label(p.tr(labelFiles)).OnClick(choose).Children(func() {
		ui.Text(p.tr(labelFiles)).Style(muted, s.TextColor(blue), s.FontWeight(s.Medium))
		ui.Icon(icons.Must(chevron)).Style(s.Width(pad), s.Height(pad), s.TextColor(blue))
	})
}

func (p *phone) detailVersion(r github.Release, ready bool, arch, size string, hasFiles bool, choose func()) {
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		if ready {
			historyBadge(p.tr(labelReadyAPK), successTint, successInk)
		}
		ui.Row().Style(flex, s.Align(s.Center), s.Gap(apkGapSM), s.Wrap(true)).Children(func() {
			version := ui.Text(r.Tag).Style(s.TextColor(ink), s.SingleLine(true), s.Shrink(one)).TruncateMiddle()
			if ready {
				version.Style(apkMetadata, s.TextColor(ink))
			} else {
				version.Style(scaledFont(bodySize), s.LineHeight(apkLabelLine), s.FontWeight(s.Semibold))
			}
			separator := func() {
				ui.Row().Style(s.Width(detailSeparatorSize), s.Height(detailSeparatorSize), s.Radius(detailSeparatorSize), s.Background(rule))
			}
			if arch != emptyString {
				separator()
				ui.Text(arch).Style(muted, s.TextColor(ink), s.FontWeight(s.Medium))
			}
			if size != emptyString {
				if !ready {
					separator()
				}
				ui.Text(size).Style(apkMetadata)
			}
		})
		if hasFiles {
			p.detailPickerLink(choose)
		}
	})
	if r.Prerelease {
		ui.Text(p.tr(labelPre)).Style(muted)
	}
}

func (p *phone) noAPK(r github.Release, complete bool, versions, visit func()) {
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
	})
	ui.Text(p.tr(hint)).Style(detailBody)
	ui.Row().Style(line, s.Gap(apkGapSM)).Children(func() {
		primary(p.tr(labelViewHistory)).Style(flex, s.MinHeight(toolSize), s.HitSlopY(smallGap), s.FontWeight(s.Semibold)).OnClick(versions)
		button(p.tr(labelVisitShort)).Style(s.BorderWidth(first), s.Background(rule), s.TextColor(ink), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.PaddingX(pad)).OnClick(visit)
	})
}

func (p *phone) detailSections(description string, r github.Release) {
	if description != emptyString {
		ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
			ui.Text(p.tr(labelIntro)).Style(detailSectionTitle)
			ui.Text(description).Style(detailBody)
		})
	}
	if notes := detailNotes(r.Body); len(notes) > first {
		ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM), rowPress).Role(ui.RoleButton).Label(p.tr(labelNotes)).OnClick(func() {
			p.push(p.tr(labelNotes), func(context.Context, *mygo.Window) { ui.Text(r.Body).Style(detailBody) })
		}).Children(func() {
			ui.Row().Style(line).Children(func() {
				ui.Text(p.tr(labelNotes)).Style(detailSectionTitle, flex)
				if !r.PublishedAt.IsZero() {
					ui.Text(r.PublishedAt.UTC().Format(time.DateOnly)).Style(apkMetadata)
				}
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
				for _, note := range notes {
					ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Start)).Children(func() {
						ui.Column().Style(s.PaddingTop(apkGapSM)).Children(func() {
							ui.Row().Style(s.Width(detailNoteDot), s.Height(detailNoteDot), s.Radius(detailNoteDot), s.Background(secondary))
						})
						ui.Text(note).Style(detailBody, flex, s.MaxLines(notesLines))
					})
				}
			})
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

func (p *phone) detailDock(releaseCard ui.Element, name, subtitle string, show, other, history *ui.Signal[bool]) {
	visible := releaseCard.InView(ui.InViewOptions{Amount: detailVisibleFraction})
	seen := ui.NewSignal(false)
	ui.Watch(visible.Get, func(in, prev bool) {
		if in {
			seen.Set(true)
		}
	})
	ui.Show(func() bool { return seen.Get() && !visible.Get() && !show.Get() && !other.Get() && !history.Get() }, func() {
		ui.Overlay(func() {
			c := ui.Current()
			ui.Column().Style(s.Position(s.Absolute), s.Left(first), s.Right(first), s.Bottom(first), s.Background(canvas), s.PaddingBottom(func() float32 { return c.SafeArea().Get().Bottom })).Children(func() {
				divider()
				ui.Row().Style(line, s.PaddingX(pad), s.PaddingY(gap)).Children(func() {
					ui.Column().Style(flex).Children(func() {
						ui.Text(name).Style(appName, scaledFont(bodySize))
						ui.Text(subtitle).Style(apkMetadata).TruncateMiddle()
					})
					primary(p.tr(labelSelectApk)).Style(s.MinHeight(toolSize), s.PaddingX(pad), s.HitSlopY(smallGap)).OnClick(func() { show.Set(true) })
				})
			})
		})
	})
}
