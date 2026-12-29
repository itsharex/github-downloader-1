package ui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	iconCompactUpdate       = "download-cloud-2"
	keyCompactNotDownloaded = "compact_not_downloaded"
	keyCompactPreview       = "compact_preview"
	keyCompactVersions      = "compact_versions"
	compactViolet3          = "#F4F0FE"
	compactVioletDark3      = "#291F43"
	compactMinKB            = 1
	compactGBFormat         = "%.1f%s"
	compactSizeFormat       = "%.0f%s"
	compactMB               = "MB"
	compactKB               = "KB"
	compactGB               = "GB"
	compactArtSide          = dip64
	compactRadius           = dip16
)

var (
	compactMetaStyle  = s.Of(s.FontSize(fontSize13), s.FontWeight(s.Regular), s.TextColor(marketTagInk), s.SingleLine(true))
	compactWarning    = marketInks[marketAmber]
	compactPreviewInk = marketInks[marketViolet]
	compactSuccess    = marketInks[marketGreen]
	compactAccent     = marketInks[marketBlue]
	compactProgress   = s.Of(s.Height(dip26), s.Width(dip136), s.Radius(dip9))
	compactLayout     = s.Of(s.Padding(dip0), s.Gap(dip0), s.Align(s.Center), s.Justify(s.Center))
	compactCorner     = s.Of(s.Position(s.Absolute), s.Top(dip11), s.Left(dip11), s.Height(dip22), s.Width(dip22), s.Radius(dip11), s.Padding(dip0), s.Align(s.Center), s.Justify(s.Center))
	// Swap ink and fill together so the glyph remains visible mid-hover.
	compactLibraryCorner = s.Of(compactCorner, gridCardPin, pressOnlyTransition,
		s.Hover(s.Background(s.Hex(marketIndigo10)), s.TextColor(white)),
		s.FocusVisible(s.Background(s.Hex(marketIndigo10)), s.TextColor(white)),
		s.Pressed(s.Background(s.Hex(hex003794)), s.TextColor(white)))
)

func compactFileSize(n int64) string {
	switch {
	case n >= thousand*million:
		return fmt.Sprintf(compactGBFormat, float64(n)/(thousand*million), compactGB)
	case n >= million:
		return fmt.Sprintf(compactSizeFormat, float64(n)/million, compactMB)
	default:
		return fmt.Sprintf(compactSizeFormat, max(compactMinKB, float64(n)/thousand), compactKB)
	}
}

func (v *desktopShell) compactSizeMenu(name string, bytes int64, menu func(*ui.MenuParts)) {
	label := func() string { return fmt.Sprintf(v.tr(keyCategoryMore)(), name) }
	more := ui.Button(compactFileSize(bytes)).Label(label).Style(quietButtonStyle,
		s.Position(s.Absolute), s.Top(dip10), s.Right(dip8), s.Height(dip20), s.Radius(dip7), s.TextColor(marketTagInk),
		s.FontSize(fontSize12), s.FontWeight(s.Medium), s.MaxWidth(dip48), s.SingleLine(true), s.Padding(dip0, dip4), s.Background(marketTagInk.Alpha(ratio0p1))).Tooltip(func() string { return size(bytes) + fourSpaces + label() })
	libraryMenu(more.MenuBase(ui.NewSignal(false)), menu, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip4})
}

func (v *desktopShell) compactStatus(c library.Card, checking func() bool) {
	r := c.DisplayRelease()
	ui.DynamicOn(checking, func(busy bool) {
		icon, key, ink := emptyString, emptyString, compactAccent
		switch why := gridCardProblem(c); {
		case busy:
			icon, key = iconTime, keyLibraryChecking
		case why != emptyString:
			key, ink = why, compactWarning
		case r.Prerelease:
			key, ink = keyReleasePreview, compactPreviewInk
		case c.State == keyDownloadedLatest && r.Tag != emptyString:
			icon, key, ink = iconShieldCheck, keyDownloadedLatest, compactSuccess
		case c.State == keyUpdateAvailable:
			icon, key = iconArrowUp, keyUpdateAvailableHint
		case c.State == keyDifferentVersion || c.State == keyUnknownVersion:
			icon, key, ink = iconHistory, c.State, s.Palette.TextMuted
		default:
			return
		}
		var mark ui.Element
		if icon == emptyString {
			mark = ui.Box().Style(s.Width(dip9), s.Height(dip9), s.Radius(dip5), s.Background(ink))
		} else {
			mark = ui.Icon(icons.Must(icon)).Style(s.Width(dip15), s.Height(dip15), s.TextColor(ink))
			if icon == iconArrowUp {
				mark.Style(s.BorderWidth(hairlineWidth), s.BorderColor(ink), s.Radius(dip9))
			}
		}
		mark.Style(s.Shrink(dip0)).Label(v.tr(key)).Tooltip(v.tr(key))
	})
}

func (v *desktopShell) compactVersionButton(c library.Card, label string, run func()) ui.Element {
	r := c.DisplayRelease()
	update := c.State == keyUpdateAvailable
	ink := s.Palette.Text
	switch {
	case gridCardProblem(c) != emptyString && !update:
		ink = compactWarning
	case r.Prerelease:
		ink = compactPreviewInk
	case update:
		ink = compactAccent
	}
	hint := func() string {
		last := c.Last().Tag
		if last == emptyString {
			last = v.tr(keyCompactNotDownloaded)()
		}
		return v.tr(label)() + fourSpaces + orDash(r.Tag) + fourSpaces + v.tr(keyLibraryDownloaded)() + singleSpace + last
	}
	button := ui.Button(emptyString).Label(v.tr(label)).OnClick(run).Tooltip(hint).Style(quietButtonStyle, s.Height(dip26), s.MaxWidth(s.Fill), s.Padding(dip0, dip8), s.Radius(dip14), s.Gap(dip4), s.TextColor(ink), s.Hover(s.Background(ink.Alpha(ratio0p12))))
	if update && r.Prerelease {
		button.Style(s.Background(pair(compactViolet3, compactVioletDark3)))
	}
	button.Children(func() {
		if r.Prerelease && !update {
			ui.Text(v.tr(keyCompactPreview)).Style(captionStyle, s.TextColor(compactPreviewInk), s.Background(pair(compactViolet3, compactVioletDark3)), s.Radius(dip6), s.Padding(dip0, dip3), s.Shrink(dip0))
		}
		ui.Text(orDash(r.Tag)).Style(s.FontSize(fontSize13), s.FontWeight(s.Regular), s.SingleLine(true), s.TextColor(ink), s.MinWidth(dip0), s.Shrink(flexUnit))
	})
	return button
}

func compactMetadata(c library.Card) {
	ui.Row().Style(s.Height(dip20), s.Margin(dip2, dip0, dip0, dip0), s.Align(s.Center), s.Justify(s.Center), s.Gap(dip6), s.MaxWidth(s.Fill)).Children(func() {
		if c.Metadata.Stars != nil {
			ui.Icon(icons.Filled(iconStar)).Style(s.Width(dip13), s.Height(dip13), s.TextColor(marketTagInk), s.Shrink(dip0))
			ui.Text(starCount(c.Metadata.Stars)).Style(compactMetaStyle, s.Shrink(dip0))
		}
		if c.Metadata.Language != emptyString {
			ui.Text(c.Metadata.Language).Style(compactMetaStyle, s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
		}
	})
}

type compactTile struct {
	name                                string
	bytes                               int64
	open, art, corner, action, category func()
	disabled, checking                  func() bool
	menu                                func(*ui.MenuParts)
}

func (v *desktopShell) compactCard(c library.Card, t compactTile) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Padding(dip14, dip10, dip0)).Children(func() {
		detail := ui.Button(emptyString).Label(v.tr(keyAppDetails)).Tooltip(func() string { return c.Repo }).Style(titleButtonStyle, s.Padding(dip0), s.Width(compactArtSide), s.Height(compactArtSide), s.Shrink(dip0), s.Radius(compactRadius)).OnClick(t.open)
		if t.disabled != nil {
			detail.Disabled(t.disabled)
		}
		detail.Children(t.art)
		ui.Row().Style(s.Margin(dip8, dip0, dip0, dip0), s.Align(s.Center), s.Justify(s.Center), s.Gap(dip4), s.MaxWidth(s.Fill), s.Height(dip22), s.Shrink(dip0)).Children(func() {
			title := selectableTitle(func() string { return t.name }, t.open).Style(s.FontWeight(s.Medium), s.FontSize(fontSize15), s.MinWidth(dip0), s.Shrink(flexUnit), s.SingleLine(true)).TooltipTruncated()
			if t.disabled != nil {
				title.Disabled(t.disabled)
			}
			if t.menu != nil {
				libraryMenu(ui.ContextMenuBase(title, ui.NewSignal(false)), t.menu)
			}
			v.compactStatus(c, t.checking)
			if c.Subscribed {
				ui.Icon(icons.Must(keyDownload)).Style(s.Width(dip13), s.Height(dip13), s.TextColor(compactAccent), s.Shrink(dip0)).Label(v.tr(keySubRecurring)).Tooltip(v.tr(keySubRecurring))
			}
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(dip26), s.Margin(dip4, dip0, dip0, dip0), s.Align(s.Center), s.Justify(s.Center), s.Shrink(dip0)).Children(t.action)
		compactMetadata(c)
		ui.Box().Style(s.Margin(dip6, dip0, dip0, dip0), s.MaxWidth(s.Fill), s.Align(s.Center)).Children(t.category)
		t.corner()
		if t.menu != nil && t.bytes > emptyCount && c.Problem != keyIdentityChanged {
			v.compactSizeMenu(t.name, t.bytes, t.menu)
		}
	})
}

func (v *desktopShell) compactLibraryCard(c library.Card, preview *movingCard, showPins, checking func() bool, open func(), action func(bool)) {
	menu := func(m *ui.MenuParts) { v.categories.cardMenu(m, c) }
	if preview != nil {
		menu = nil
	}
	v.compactCard(c, compactTile{
		name: c.Name(), bytes: c.RecommendedBytes, menu: menu, open: open, checking: checking,
		art: func() { v.cardArt(c, preview) },
		corner: func() {
			ui.Show(v.categories.organizing.Get, func() {
				ui.Show(func() bool {
					if preview != nil {
						return preview.selected
					}
					return v.categories.selected.Has(c.ID)
				}, func() {
					ui.Box().Style(compactCorner, s.Background(s.Hex(marketIndigo9))).Children(func() {
						ui.Icon(icons.Must(iconCheck)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(white))
					})
				})
			}, func() {
				ui.Show(func() bool { return c.Pinned && showPins() }, func() {
					iconControl(v.tr(keyUnpinApp), func() { v.changeApp(c.ID, keyUnpinApp, nil) }).Style(compactLibraryCorner).Children(func() {
						ui.Icon(icons.Filled(iconPushpin)).Style(s.Width(dip13), s.Height(dip13))
					})
				}, func() {
					if c.State == keyUpdateAvailable && c.Problem != keyIdentityChanged {
						iconButton(iconCompactUpdate, v.tr(keyDownloadUpdate), func() {
							v.inspecting.Set(appInspection{id: c.ID, tab: keyReleaseAssets})
						}).Style(compactLibraryCorner)
					}
				})
			})
		},
		action:   func() { action(true) },
		category: func() { v.categories.cardCategory(c, compactCategoryStyle) },
	})
}
