package ui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/github"
)

const (
	subMatchLight = "#E6F9EE"
	subMatchDark  = "#0F291E"
)

func (v *desktopShell) subPreview(e *subEditor, release func() github.Release, preview func() *assetmatch.Preview) {
	ui.Row().Style(rowStyle, s.Background(detailBase), s.Padding(dip14, dip16, dip8, dip16)).Children(func() {
		ui.Text(v.tr(keySubPreview)).Style(headingStyle)
		space()
		ui.Show(func() bool { return release().Tag != emptyString }, func() {
			ui.Text(func() string { return release().Tag }).Style(captionStyle, s.Font(monospaceFont), s.MaxWidth(dip110), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
		})
	})
	ui.Row().Hidden(func() bool { return len(e.fields.Get()) == emptyCount }).Style(rowStyle, s.Background(detailBase), s.Padding(dip0, dip16, dip12, dip16)).Children(func() {
		ui.Checkbox(e.matchedOnly, emptyString).Label(v.tr(keySubOnlyMatches)).Children(func() { ui.Text(v.tr(keySubOnlyMatches)).Style(captionStyle) })
		space()
		ui.Text(func() string {
			p := preview()
			if p == nil || release().Tag == emptyString || len(e.fields.Get()) == emptyCount {
				return emptyString
			}
			key := keySubResult
			if p.Count == singleItem {
				key = keySubOne
			}
			return fmt.Sprintf(v.tr(key)(), p.Count, size(p.Bytes))
		}).Style(captionStyle, s.TextColor(s.Palette.Success), s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
	})
	ui.Dynamic(func() {
		r := release()
		rules, err := assetmatch.NormalizeRules(e.rules())
		if r.Tag == emptyString {
			ui.Text(v.tr(keySubWait)).Style(captionStyle, s.Padding(dip16))
			return
		}

		if err != nil {
			key := keyInvalidSelection
			if len(e.fields.Get()) == emptyCount {
				emptyState(iconFocus3, v.tr(keySubRulesEmpty))
				return
			}
			ui.Text(v.tr(key)).Style(captionStyle, s.Padding(dip16))
			return
		}
		p := preview()
		if p == nil {
			ui.Text(v.tr(keyInvalidSelection)).Style(captionStyle, s.Padding(dip16))
			return
		}
		if len(p.Matches) == emptyCount {
			ui.Column().Style(s.Width(s.Fill), s.Padding(dip10, dip12), s.Radius(dip10), s.Gap(dip4), s.Background(pair(hexFFEFD2, hex513917))).Children(func() {
				ui.Text(v.tr(keySubNoMatches)).Style(labelStyle, s.TextColor(s.Palette.Warning))
				ui.Text(func() string {
					if len(rules) == singleItem && rules[firstIndex].Enabled && rules[firstIndex].Extension != emptyString {
						return fmt.Sprintf(v.tr(keySubCheckFormat)(), strings.Join(append([]string{rules[firstIndex].Extension}, rules[firstIndex].OtherExtensions...), ruleValueSeparator))
					}
					if !slices.ContainsFunc(rules, func(a assetmatch.Rule) bool { return a.Enabled }) {
						return v.tr(keySubNoActive)()
					}
					return v.tr(keySubCheckTerms)()
				}).Style(captionStyle)
			})
		}
		hits := make(map[github.Asset]assetmatch.Candidate, len(p.Matches))
		for _, c := range p.Matches {
			hits[c.Asset] = c
		}
		only := e.matchedOnly.Get()
		scrollView().Style(flexible, insetScrollStyle).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for i, a := range r.Assets {
					c, ok := hits[a]
					if only && len(c.Rules) == emptyCount {
						continue
					}
					key := keySubUnmatched
					if len(c.Rules) > emptyCount {
						key = keySubMatched
					} else if ok {
						key = keySubConflict
					}
					v.previewAsset(a, key, len(p.Matches) == emptyCount && i < initialReasonCount, func() string {
						var why []string
						for i, rule := range rules {
							if !rule.Enabled {
								continue
							}
							name := rule.Name
							if name == emptyString {
								name = fmt.Sprintf(v.tr(keySubRule)(), i+indexStep)
							}
							switch {
							case slices.Contains(c.Rules, rule.ID):
								why = append(why, name)
							case slices.Contains(c.Conflicts, rule.ID):
								why = append(why, name+spacedSlash+v.tr(keySubConflict)())
							case !ok:
								if condition, word := rule.MismatchAt(a.Name, r.Tag); condition != emptyString {
									info := fmt.Sprintf(v.tr(keySubMissPrefix+string(condition))(), word)
									if condition == assetmatch.MismatchFormat && assetmatch.Extension(a.Name) != emptyString {
										info += fmt.Sprintf(v.tr(keySubActual)(), assetmatch.Extension(a.Name))
									}
									if condition == assetmatch.MismatchFormat {
										for _, word := range rule.Exclude {
											if strings.Contains(strings.ToLower(a.Name), word) {
												info += spacedSlash + fmt.Sprintf(v.tr(keySubMissExclude)(), word)
												break
											}
										}
									}
									if len(rules) > singleItem {
										info = name + spacedSlash + info
									}
									why = append(why, info)
								}
							}
						}
						if len(why) == emptyCount {
							return v.tr(keySubNoActive)()
						}
						return strings.Join(why, lineBreak)
					})
				}
			})
		})
		ui.Text(func() string {
			parts := []string{v.releaseSource(r)}
			if !p.Complete {
				parts = append(parts, v.tr(keySubPartial)())
			}
			if !r.FetchedAt.IsZero() {
				parts = append(parts, r.FetchedAt.Local().Format(monthTimeLayout))
			}
			return strings.Join(parts, spacedSlash)
		}).Style(captionStyle, s.Width(s.Fill), s.Background(detailBase), s.Padding(dip10, dip16), s.SingleLine(true)).TooltipTruncated()
	})
}

func (v *desktopShell) previewAsset(a github.Asset, key string, showReason bool, reason func() string) {
	open := ui.NewSignal(showReason)
	matched := key == keySubMatched || key == keySubExpected
	style := detailBadgeStyle(s.Palette.TextMuted, insetColor)
	if matched {
		style = subSuccess
	} else if key != keySubUnmatched {
		style = subWarn
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(dip4, dip10), s.When(func() bool { return matched }, s.Background(pair(subMatchLight, subMatchDark)))).Children(func() {
		ui.Button(emptyString).Label(a.Name).Style(quietButtonStyle, s.Hover(s.Background(navSelectionColor)), s.Width(s.Fill), s.Padding(dip6, dip5), s.Gap(dip7), s.Align(s.Center)).Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			ui.Column().Style(flexible, s.Gap(dip3)).Children(func() {
				ui.Text(a.Name).Style(labelStyle, s.Font(monospaceFont), s.Width(s.Fill), s.SingleLine(true)).TooltipTruncated()
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(size(a.Size)).Style(captionStyle)
					if matched {
						ui.Text(func() string { return strings.ReplaceAll(reason(), lineBreak, spacedSlash) }).Style(captionStyle, flexible, s.TextColor(s.Palette.Success), s.SingleLine(true)).TooltipTruncated()
					}
				})
			})
			ui.Text(v.tr(key)).Style(style)
		})
		disclosure(open.Get, s.Padding(dip0, dip8, dip6, dip28), func() {
			ui.Text(reason).Style(captionStyle, s.Width(s.Fill), s.When(func() bool { return !matched }, s.TextColor(s.Palette.Danger)))
		})
	})
}

const (
	initialReasonCount = 3
)
