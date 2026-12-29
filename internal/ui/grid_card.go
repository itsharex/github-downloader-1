package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/lifei6671/github-downloader/internal/library"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	keyCardAssetChanged = "asset_changed"
	compactIndigoDark6  = "#304384"
	compactIndigo6      = "#C1D0FF"
	compactAmber3       = "#FFF4D5"
	compactAmber6       = "#F3D673"
	compactAmberDark7   = "#714F19"
	compactAmberDark3   = "#302008"
	compactTeal9        = "#12A594"
	compactViolet9      = "#6E56CF"
	compactBlue8        = "#5EB1EF"
	compactBlueDark6    = "#104D87"
	compactBlueDark7    = "#205D9E"
	gridCardRadius      = dip16
	standardArtSide     = dip40
	standardArtRadius   = dip10
)

var (
	gridCanvas            = pair(marketSlate3Light, canvasColorDarkHex)
	gridCardSurface       = s.Of(s.Radius(gridCardRadius), s.Background(panelColor), s.BorderWidth(float32(dip0)), s.Shadow(s.BoxShadow{Y: dip2, Blur: dip8, Spread: -dip2, Color: pair(hex13204412, hex00000040)}))
	gridCardBase          = pair(whiteHex, hex292E40)
	gridCardSelected      = pair(detailBlueEdge, compactBlueDark6)
	gridCardSelectedHover = pair(compactBlue8, compactBlueDark7)
	gridCategoryFill      = s.LightDark(white.Alpha(ratio0p75), white.Alpha(ratio0p1))
	gridCardHover         = pair(compactIndigo6, compactIndigoDark6)
	gridCardAlert         = pair(compactAmber3, compactAmberDark3)
	gridCardAlertHover    = pair(compactAmber6, compactAmberDark7)
	gridIconColors        = [...]string{marketIndigo9, compactTeal9, compactViolet9, hueRedHex, hueOrangeHex, hueBlueHex, hueGreenHex, scrollInkLight}

	compactCategoryStyle = s.Of(s.Justify(s.Center), s.Padding(dip0, dip10), s.MaxWidth(s.Fill))
	gridCardPin          = s.Of(s.Background(pair(marketSlate3Light, detailEdgeDark)), s.TextColor(marketTagInk), s.Radius(dip11), s.Width(dip22), s.Height(dip22), s.Align(s.Center), s.Justify(s.Center))
	gridCardMeta         = s.Of(captionStyle, s.TextColor(marketTagInk), s.SingleLine(true))
	gridCategory         = s.Of(s.Align(s.Center), s.Gap(dip4), s.Height(dip20), s.Radius(dip10), s.Padding(dip0, dip7), s.Background(gridCategoryFill), s.TextColor(marketTagInk))
	gridCardButton       = s.Of(quietButtonStyle, labelStyle, s.Height(dip36), s.Radius(dip10), s.Background(marketInset), s.Hover(s.Background(navSelectionColor), s.TextColor(accentText)), s.Pressed(s.Background(marketActionInk.Alpha(ratio0p18))))
	gridDownload         = s.Of(gridCardButton, s.Background(marketActionFill), s.TextColor(marketActionInk), s.Hover(marketActionActive), s.FocusVisible(marketActionActive), s.Pressed(s.Background(s.Hex(hex003794)), s.TextColor(white)))
)

func gridCategoryBadge(icon, name string, style s.Attr) {
	ui.Row().Style(gridCategory, style).Children(func() {
		ui.Icon(icons.Must(icon)).Style(s.Width(dip12), s.Height(dip12), s.TextColor(marketTagInk), s.Shrink(dip0))
		ui.Text(name).Style(gridCardMeta, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
	})
}

func gridCardProblem(c library.Card) string {
	if c.Problem != emptyString {
		return c.Problem
	}
	if c.State == keyCardAssetChanged {
		return c.State
	}
	if c.Candidate != emptyString {
		return keyLibraryPending
	}
	return emptyString
}

type gridCardGlass struct {
	idle, hover s.Color
	progress    float32
}

// Keep the animation on the mounted cell so moving between children or
// reversing direction continues from the current tint.
func bindGridCardGlass(panel ui.Element, active func() bool, colors func() (s.Color, s.Color)) {
	progress := ui.AnimateTo(func() float32 {
		if active() {
			return fullProgress
		}
		return noProgress
	}, ui.Animation{Duration: motionMillis200 * time.Millisecond, Ease: ui.EaseOut})
	panel.MaterialFunc(func() ui.Material {
		idle, hover := colors()
		return gridCardGlass{idle, hover, progress.Get()}
	})
}

func (g gridCardGlass) PaintMaterial(p *ui.Painter, box ui.Rect, radii [cornerCount]float32) {
	theme := p.Theme()
	base := theme.Resolve(g.idle).Mix(theme.Resolve(g.hover), g.progress)
	if pref := p.Preferences(); pref.HighContrast || pref.ReduceTransparency {
		p.FillRadii(box, radii, base)
		return
	}

	// Let the canvas supply the variation across the grid. Only the opacity
	// changes down the face so there is no repeated highlight on each tile.
	p.FillGradient(box, ui.LinearGradient{
		Angle: gradientAngle180, From: base.Alpha(ratio0p88), To: base.Alpha(ratio0p78),
	}, radii[firstIndex])
}

func gridCardColors(c library.Card) (s.Color, s.Color) {
	if gridCardProblem(c) != emptyString {
		return gridCardAlert, gridCardAlertHover
	}
	return gridCardBase, gridCardHover
}

func gridCardArt(name string, bitmap func() *ui.Bitmap, compact bool) {
	side, radius, font := float32(standardArtSide), float32(standardArtRadius), float32(fontSize15)
	if compact {
		side, radius, font = compactArtSide, compactRadius, fontSize20
	}
	ui.Box().IgnoreInput(true).Style(s.Width(side), s.Height(side), s.Align(s.Center), s.Justify(s.Center), s.Shrink(dip0)).Children(func() {
		ui.Show(func() bool { return bitmap() != nil }, func() {
			ui.Image(func() ui.ImageSource { return bitmap() }).Style(s.Width(side), s.Height(side), s.Radius(radius))
		}, func() {
			initial := []rune(name + questionMark)[firstIndex]
			hue := s.Hex(gridIconColors[int(initial)%len(gridIconColors)])
			ui.Box().Style(s.Width(side), s.Height(side), s.Radius(radius), s.Background(hue), s.Align(s.Center), s.Justify(s.Center),
				s.Shadow(s.BoxShadow{Y: dip2, Blur: dip7, Color: hue.Alpha(ratio0p1)})).Children(func() {
				ui.Text(strings.ToUpper(string(initial))).Style(s.FontSize(font), s.FontWeight(s.Bold), s.TextColor(white))
			})
		})
	})
}
