package main

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

const (
	navSelectionMix = .56
	navGrid         = "apps"
	canvasLight     = "#EDF2FF"
	canvasEnd       = "#F4F3FC"
	canvasNight     = "#182240"
	glassNight      = "#202C48"
	glassAngle      = 155
	glassOpacity    = .72
	glassRim        = .14
	navOpacity      = .96
	navShadow       = .09
	navReserve      = 112
	toastBottom     = 96
	navBottom       = 20
	navMaxWidth     = 480
	navBadgeOffset  = -3
	navTextGap      = 2
	emptyHeight     = 300
	emptyMarkSize   = 88
	emptyWidth      = 280
)

var (
	glassBackdrop = ui.GradientFill(ui.LinearGradient{From: canvas, To: s.LightDark(s.Hex(canvasEnd), s.Hex(canvasNight)), Angle: glassAngle})
	glassFill     = s.LightDark(s.Hex(onCobalt).Alpha(glassOpacity), s.Hex(glassNight).Alpha(glassOpacity))
	glassEdge     = s.LightDark(s.Hex(onCobalt), s.Hex(onCobalt).Alpha(glassRim))
	glassCard     = s.Of(s.Width(s.Fill), s.Background(glassFill), s.BorderColor(glassEdge), s.BorderWidth(hairline), s.Radius(pad))
	navSurface    = s.Of(s.Background(s.LightDark(s.Hex(panelLight), s.Hex(panelDark)).Alpha(navOpacity)), s.BorderColor(glassEdge), s.BorderWidth(hairline), s.Radius(navSize), s.MinHeight(navSize), s.Shadow(s.BoxShadow{Y: segmentInset, Blur: pad, Color: s.Hex(canvasDark).Alpha(navShadow)}))
)

func glassChip(selected bool) s.Attr {
	fill, edge := glassFill, glassEdge
	if selected {
		fill, edge = blueSoft, blue.Mix(blueSoft, navSelectionMix)
	}
	return s.Of(s.Background(fill), s.BorderColor(edge), s.BorderWidth(hairline), s.Radius(pill), s.MinHeight(toolSize), s.HitSlopY(smallGap), s.PaddingX(gap), s.Align(s.Center), s.Justify(s.Center), pillPress)
}

func glassHeader(title string, actions func()) {
	ui.Row().Style(line, s.MinHeight(touch)).Children(func() {
		ui.Text(title).Style(heading, flex, s.TextColor(ink), s.SingleLine(true))
		if actions != nil {
			actions()
		}
	})
}

func glassEmpty(icon, title, description, action string, click func()) {
	emptyContent(icon, title, description, func() {
		if action != emptyString && click != nil {
			primary(action).Style(s.PaddingX(pill), s.MarginTop(smallGap)).OnClick(click)
		}
	})
}

func (p *phone) emptyStore(icon, title, description, action string) {
	emptyContent(icon, p.tr(title), p.tr(description), func() {
		label := p.tr(action)
		ui.Row().Style(glassChip(false), s.MinHeight(touch), s.PaddingX(pad), s.Gap(apkGapSM)).Role(ui.RoleButton).Label(label).OnClick(func() { p.selectTab(homeTab) }).Children(func() {
			iconGlyph(iconMarket, iconSide, blue)
			ui.Text(label).Style(settingTitle, s.TextColor(blue), s.FontWeight(s.Semibold))
		})
	})
}

func emptyContent(icon, title, description string, actions func()) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(one), s.MinHeight(emptyHeight), s.Align(s.Center), s.Justify(s.Center), s.Gap(gap), sectionEntrance(smallGap)).Children(func() {
		radius := emptyMarkSize
		if icon == shelfEmptyIcon {
			radius = pad
		}
		ui.Box().Style(s.Width(emptyMarkSize), s.Height(emptyMarkSize), s.Radius(radius), s.Background(glassFill), s.BorderColor(blueSoft), s.BorderWidth(apkGapXS), s.Align(s.Center), s.Justify(s.Center), s.MarginBottom(gap)).Children(func() {
			ui.Box().Style(s.Width(touch), s.Height(touch), s.Radius(radius), s.Background(blueSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() { iconGlyph(icon, toolSize, blue) })
		})
		ui.Text(title).Style(heading, s.TextColor(ink), s.TextAlign(s.Center))
		if description != emptyString {
			ui.Text(description).Style(muted, s.TextAlign(s.Center), s.MaxWidth(emptyWidth), s.LineHeight(apkLabelLine))
		}
		actions()
	})
}

func tabGlyph(i int) *ui.SVG {
	return icons.Must([tabCount]string{iconMarket, searchIcon, navGrid, iconDownloads, gearIcon}[i])
}

func (p *phone) tabChanged(i int) {
	p.leaveInstall()
	p.nav.target.Set(i)
}

func (p *phone) selectTab(i int) {
	if p.tabs.Selected() != i {
		p.tabChanged(i)
		p.tabs.Select(i)
		return
	}
	if child := p.firstChild[i]; child != nil {
		child.Pop()
		return
	}
	pane := &p.panes[i]
	if pane.selection != nil && pane.selection.Peek() != nil {
		p.leaveInstall()
		pane.selection.Set(nil)
	} else if top := p.scrollTop[i]; top != nil {
		top()
	}
}

// MyGo owns the independent page stacks. Each surface paints the same
// dock below its dialogs, so a pushed page inherits its source tab.
func (p *phone) glassWindow(selected int, window *mygo.Window, pushed bool, body func()) {
	safe := ui.Current().SafeArea()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), glassBackdrop).Children(func() {
		// Move the content, not the Android SurfaceView containing the dock.
		view := ui.Current()
		fade := ui.NewAnimated(one, ui.Animation{Duration: pageFade, Ease: ui.EaseOut})
		shift := ui.NewAnimated(first, ui.Animation{Duration: sectionLead, Ease: ui.EaseOut})
		enter := func(distance float32) {
			if view.Preferences().ReduceMotion {
				return
			}
			fade.Jump(pageFadeStart)
			fade.Set(one)
			shift.Jump(distance)
			shift.Set(first)
		}
		p.reveal[window] = func() { enter(-sectionOffset) }
		ui.OnCleanup(func() { delete(p.reveal, window) })
		ui.Watch(p.nav.target.Get, func(target, _ int) {
			if target == selected && p.top[selected] == window {
				enter(first)
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), ui.LiveOpacity(fade), ui.LivePose(ui.AnimatedPose{X: shift})).Children(body)
		if pushed {
			enter(sectionOffset)
		}
		ui.Show(func() bool { return safe.Get().Bottom <= navReserve }, func() {
			ui.Row().Style(s.Position(s.Absolute), s.Bottom(navBottom), s.Left(pad), s.Right(pad), s.Justify(s.Center)).Children(func() {
				ui.Row().Style(line, s.MaxWidth(navMaxWidth), s.Gap(navSpace)).Children(func() {
					layer := s.Of(s.Position(s.Absolute), s.Top(first), s.Bottom(first))
					ui.Box().Style(navSurface, layer, s.Left(first), s.Right(navSize+navSpace))
					ui.Box().Style(navSurface, layer, s.Right(first), s.Width(navSize))
					indicator := ui.Box().Style(layer, s.Left(first), s.Right(first))
					view := ui.Current()
					pose := p.nav.bind(selected, func() bool { return p.views[p.top[selected]] == view }, indicator)
					indicator.Draw(func(canvas *ui.Painter, dock ui.Rect) {
						drawNavHighlight(canvas, dock, pose.Peek())
					})
					ui.Row().Style(flex, s.Padding(navInset)).Children(func() {
						for i := homeTab; i < settingsTab; i++ {
							p.navItem(i, i == selected, pose)
						}
					})
					p.navItem(settingsTab, selected == settingsTab, pose)
				})
			})
		})
	})
}

func (p *phone) navItem(i int, selected bool, pose *ui.Signal[navPose]) {
	label := func() string {
		if i == homeTab && !p.market.Get() {
			return p.tr(labelDiscover)
		}
		return p.tr([tabCount]string{labelMarket, labelSearchTab, labelLibrary, labelTransfers, labelSettings}[i])
	}
	color := func() s.Color { return secondary.Mix(blue, pose.Get().weight[i]) }
	item := ui.Column().Role(ui.RoleButton).Label(label).AccessSelected(func() bool { return selected }).OnClick(func() { p.selectTab(i) }).Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(navTextGap), s.Radius(navSize), pillPress)
	if i == settingsTab {
		item.Style(s.MinHeight(navSize), s.Width(navSize))
	} else {
		item.Style(flex, s.MinHeight(navSize-navInset*twoLines))
	}
	item.Children(func() {
		ui.Box().Children(func() {
			ui.Icon(tabGlyph(i)).Style(s.Width(iconSide), s.Height(iconSide), s.TextColor(color))
			if i == downloadsTab {
				ui.Show(func() bool { return p.activeCount.Get() != emptyString }, func() {
					ui.Text(p.activeCount.Get).ContentTransition(ui.ContentTransition{Numeric: true, Animation: resultChange.Animation}).Style(s.Enter(s.Opacity(first), s.Scale(pillPressedScale)), s.Exit(s.Opacity(first)), iconMotion, s.Position(s.Absolute), s.Top(navBadgeOffset), s.Left(gap), s.Background(blue), s.TextColor(onBlue), s.Radius(pad), s.MinWidth(pad), s.PaddingX(navInset), s.TextAlign(s.Center), scaledFont(captionSize))
				})
			}
		})
		ui.Text(label).Style(scaledFont(captionSize), s.TextColor(color), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

const (
	navWaist      = 4
	navQuarterArc = .55228475 // Control distance for a cubic quarter circle.
)

func drawNavHighlight(canvas *ui.Painter, dock ui.Rect, pose navPose) {
	r := pose.bounds(dock)
	fill := canvas.Theme().Resolve(blueSoft)
	edge := canvas.Theme().Resolve(blue.Mix(blueSoft, navSelectionMix))
	radius := min(r.W, r.H) * navHalf
	if pose.stretch == first {
		canvas.Fill(r, fill, radius)
		canvas.Border(r, edge, hairline, radius)
		return
	}
	// Pull the two long sides inward between the rounded ends.
	l, right := r.X+radius, r.X+r.W-radius
	top, bottom, mid := r.Y, r.Y+r.H, r.Center().Y
	arc, waist := radius*navQuarterArc, navWaist*pose.stretch
	cx := r.Center().X
	shoulder := (cx - l) * navHalf
	var path ui.Path
	path.MoveTo(l, top).
		CubeTo(l+shoulder, top, cx-shoulder, top+waist, cx, top+waist).
		CubeTo(cx+shoulder, top+waist, right-shoulder, top, right, top).
		CubeTo(right+arc, top, r.X+r.W, mid-arc, r.X+r.W, mid).
		CubeTo(r.X+r.W, mid+arc, right+arc, bottom, right, bottom).
		CubeTo(right-shoulder, bottom, cx+shoulder, bottom-waist, cx, bottom-waist).
		CubeTo(cx-shoulder, bottom-waist, l+shoulder, bottom, l, bottom).
		CubeTo(l-arc, bottom, r.X, mid+arc, r.X, mid).
		CubeTo(r.X, mid-arc, l-arc, top, l, top).Close()
	canvas.FillPath(&path, fill)
	canvas.StrokePath(&path, hairline, edge)
}
