package main

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	successDark    = "#104821"
	successLight   = "#146C2E"
	successFill    = "#C4EED0"
	panelLight     = "#F6F7FA"
	secondaryLight = "#475569"
	inkLight       = "#111827"
	blueSoftLight  = "#EBF1FF"
	ruleLight      = "#E5E7EB"
	canvasDark     = "#111318"
	panelDark      = "#181B22"
	secondaryDark  = "#9CA3AF"
	inkDark        = "#F3F4F6"
	blueDark       = "#93B4FF"
	onBlueDark     = "#00297B"
	blueSoftDark   = "#1A2947"
	ruleDark       = "#2B303C"

	shieldIcon  = "shield-check"
	gearIcon    = "settings-3"
	searchIcon  = "search"
	plusIcon    = "add"
	chevron     = "arrow-right-s"
	pill        = 24
	chipHeight  = 26
	iconSide    = 21
	toolSize    = 36
	rowHeight   = 72
	appNameSize = 16
	heroWidth   = 288
	heroNameMin = 72
	heroCount   = 4
	twoLines    = 2
	hairline    = 0.5
	countPrefix = " ("
	countEnd    = ")"
)

var (
	successInk  = s.LightDark(s.Hex(successLight), s.Hex(successFill))
	successTint = s.LightDark(s.Hex(successFill), s.Hex(successDark))
	canvas      = s.LightDark(s.Hex(onCobalt), s.Hex(canvasDark))
	panel       = s.LightDark(s.Hex(panelLight), s.Hex(panelDark))
	secondary   = s.LightDark(s.Hex(secondaryLight), s.Hex(secondaryDark))
	ink         = s.LightDark(s.Hex(inkLight), s.Hex(inkDark))
	blue        = s.LightDark(s.Hex(cobalt), s.Hex(blueDark))
	onBlue      = s.LightDark(s.Hex(onCobalt), s.Hex(onBlueDark))
	blueSoft    = s.LightDark(s.Hex(blueSoftLight), s.Hex(blueSoftDark))
	rule        = s.LightDark(s.Hex(ruleLight), s.Hex(ruleDark))
	appName     = s.Of(s.TextColor(ink), scaledFont(appNameSize), s.FontWeight(s.Bold), s.SingleLine(true))
	flatRow     = s.Of(line, s.MinHeight(rowHeight), s.PaddingY(gap))
	flex        = s.Of(s.Width(first), s.Grow(one))
)

// Explicit font sizes bypass the theme's text scaling in MyGo.
func scaledFont(size float32) s.Attr {
	return s.FontSize(func() float32 { return size * ui.Current().Preferences().TextScale })
}

func countText(text string, n int) string { return text + countPrefix + strconv.Itoa(n) + countEnd }
func divider()                            { ui.Row().Style(s.Width(s.Fill), s.Height(hairline), s.Background(rule)) }
func rail(spacing float32, body func()) {
	ui.ScrollView().Scrollbars(false).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.MarginX(-pad), s.PaddingX(pad), s.Gap(spacing)).Children(body)
}
func (p *phone) tool(icon, key string, action func()) {
	iconButton(p.tr(key), toolSize, action).Children(func() { iconGlyph(icon, iconSide, secondary) })
}

func compact(text string, filled bool, click func()) ui.Element {
	bg, fg := blueSoft, blue
	if filled {
		bg, fg = blue, onBlue
	}
	return ui.Row().Role(ui.RoleButton).Label(text).Style(s.Background(bg), s.Radius(pill), s.MinHeight(chipHeight), s.HitSlopY((touch-chipHeight)/twoLines), pillPress, s.PaddingX(pad), s.Align(s.Center)).OnClick(click).Children(func() {
		ui.Text(text).Style(scaledFont(captionSize), s.FontWeight(s.Bold), s.TextColor(fg), s.SingleLine(true))
	})
}
func logo(src ui.ImageSource) {
	if src == nil {
		src = icons.Must(gitIcon)
	}
	ui.Image(func() ui.ImageSource { return src }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
}

const gitIcon = "github"

const (
	pressTint         = 0.10
	pillPressedScale  = 0.96
	iconPressedScale  = 0.84
	iconWarning       = "error-warning"
	iconConfirmedMark = "checkbox-circle"
	iconRemovedMark   = "indeterminate-circle"
)

var (
	iconMotion = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: iconFade}})
	// Paint only the pressed target. Keep its bounds and its siblings fixed.
	rowPress   = s.Of(s.Pressed(s.Background(canvas.Mix(ink, pressTint))), iconMotion)
	panelPress = s.Of(s.Pressed(s.Background(panel.Mix(ink, pressTint))), iconMotion)
	pillPress  = s.Of(s.Pressed(s.Scale(pillPressedScale)), iconMotion)
)

// Navigation and dismiss buttons acknowledge the press without delaying
// the destination or inventing a second success message.
func iconButton[V ui.StringValue](label V, size int, click func()) ui.Element {
	slop := (touch - size) / twoLines
	return ui.Row().Role(ui.RoleButton).Label(label).Tooltip(label).OnClick(click).Style(
		s.Width(size), s.Height(size), s.Radius(pill), s.HitSlopX(slop), s.HitSlopY(slop),
		s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(panel)), s.Focused(s.Background(blueSoft)),
		s.Pressed(s.Scale(iconPressedScale), s.Background(blueSoft)), iconMotion)
}

func iconGlyph(name string, size int, color s.Color) {
	ui.Icon(icons.Must(name)).Style(s.Width(size), s.Height(size), s.TextColor(color))
}

func feedbackGlyph(size int, phase iconPhase, idle func()) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center),
		s.Enter(s.Scale(iconPressedScale), s.Opacity(first)), iconMotion).Children(func() {
		switch phase {
		case iconWorking:
			loadingIndicator(float32(size))
		case iconConfirmed:
			iconGlyph(iconConfirmedMark, size, successInk)
		case iconRemoved:
			iconGlyph(iconRemovedMark, size, blue)
		case iconFailed:
			iconGlyph(iconWarning, size, transferRed)
		case iconReady:
			idle()
		}
	})
}
