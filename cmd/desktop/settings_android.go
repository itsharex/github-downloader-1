package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/ui/brand"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
	"github.com/lifei6671/github-downloader/locales"
)

const (
	projectRepository = repoRoot + projectPath
	themeSystem       = "theme_system"
	themeLight        = "theme_light"
	themeDark         = "theme_dark"
	languageName      = "language_name"
)

func (p *phone) tintTabs() {
	mode := p.appearance.Get()
	dark := mode == themeDark || mode == themeSystem && mygo.Theme.IsDark()
	p.post(func() {
		p.failure(mygo.Native(devicePlugin).Call(context.Background(), barColorsMethod, struct{ Dark bool }{dark}, nil))
	})
}

func (p *phone) applySettings(pref app.Preferences) {
	p.appearance.Set(pref.Theme)
	switch pref.Theme {
	case themeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	case themeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
	p.lang.Set(pref.Language)
	p.market.Set(pref.Recommendations)
	if !p.market.Get() {
		if p.cancelArtwork != nil {
			p.cancelArtwork()
			p.cancelArtwork = nil
		}
		if p.cancelMarket != nil {
			p.cancelMarket()
			p.cancelMarket = nil
		}
		p.catalog.Set(new(marketList))
		p.loading.Set(false)
		p.marketRefreshing.Set(false)
	}
	p.tintTabs()
}

const (
	themeIcon      = "palette"
	lightThemeIcon = "sun"
	wifiIcon       = "wifi"
	tasksIcon      = "list-ordered"
	folderIcon     = "folder"
	mappingIcon    = "flashlight"
	channelIcon    = "git-fork"
	diagnosticIcon = "dashboard-3"
	notifyIcon     = "notification-3"
	languageIcon   = "translate"
)

// docs/design/android/settings/general-light.html
const (
	settingIconSize     = 18
	settingTile         = 32
	switchWidth         = 44
	switchHeight        = 24
	switchKnob          = 20
	switchPadding       = 2
	labelAppSettings    = "android_app_settings"
	labelThemeHint      = "android_theme_hint"
	labelSecurityGroup  = "android_security_group"
	labelVerifyHash     = "android_verify_hash"
	labelVerifyHint     = "android_verify_hint"
	labelGrantInstall   = "android_grant_install"
	labelGranted        = "android_granted"
	labelNotGranted     = "android_not_granted"
	labelMaxHint        = "android_parallel_hint"
	labelToggleDark     = "android_toggle_dark"
	labelToggleLight    = "android_toggle_light"
	versionMark         = "v"
	settingChevronSize  = 20
	settingInkLight     = "#4B5563"
	settingOutlineLight = "#6B7280"
	settingMarkSize     = 16
	segmentInset        = 4
	segmentHeight       = 32
)

var (
	settingInk     = s.LightDark(s.Hex(settingInkLight), s.Hex(secondaryDark))
	settingOutline = s.LightDark(s.Hex(settingOutlineLight), s.Hex(secondaryDark))
	settingTitle   = s.Of(scaledFont(bodySize), s.LineHeight(apkLabelLine), s.TextColor(ink))
	settingHint    = s.Of(muted, s.LineHeight(apkSubtitleLine), s.TextColor(settingInk))
	settingGlyph   = s.Of(s.Width(settingIconSize), s.Height(settingIconSize), s.TextColor(settingInk))
	settingRow     = s.Of(line, panelPress, s.PaddingY(pad), s.HitSlopX(pad))
	settingPanel   = s.Of(glassCard, s.PaddingX(pad))
)

func settingsTopRule() {
	ui.Row().Style(s.MarginTop(-pad), s.MarginBottom(segmentInset), s.MarginX(-pad), s.Height(hairline), s.Background(rule))
}

func settingDivider() {
	ui.Row().Style(s.MarginX(-pad), s.Height(hairline), s.Background(rule))
}

// Keep the same touch targets alive while translating a settings page.
func (p *phone) settingText(key string) func() string {
	return func() string { return p.tr(key) }
}

func (p *phone) group(key string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
		ui.Text(p.settingText(key)).Style(settingHint, s.TextColor(secondary), s.FontWeight(s.Semibold), s.PaddingX(segmentInset))
		ui.Column().Style(settingPanel).Children(body)
	})
}

// The full row is a single native checkbox, including its trailing mark.
func settingCheck(on *ui.Signal[bool]) {
	ui.Row().Style(iconMotion, s.Width(settingMarkSize), s.Height(settingMarkSize), s.Radius(segmentInset), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
		if on.Get() {
			return s.Background(blue)
		}
		return s.Of(s.Background(canvas), s.BorderWidth(hairline), s.BorderColor(settingOutline))
	})).Children(func() {
		ui.Show(on.Get, func() {
			ui.Icon(icons.Must(sortCheck)).Style(sectionEntrance(first), s.Width(settingMarkSize), s.Height(settingMarkSize), s.TextColor(onBlue))
		})
	})
}

func (p *phone) setting(icon, key string, value func() string, click func(), on *ui.Signal[bool]) {
	var row ui.Element
	if on != nil {
		row = ui.CheckboxBase(on)
	} else {
		row = ui.Row().Role(ui.RoleButton).OnClick(click)
	}
	row.Label(p.settingText(key)).Style(settingRow).Children(func() {
		settingTileIcon(icon)
		ui.Column().Style(flex).Children(func() {
			ui.Text(p.settingText(key)).Style(settingTitle)
			if value != nil && key != labelLanguage {
				ui.Text(value).Style(settingHint)

			}
		})
		switch {
		case key == labelLanguage:
			ui.Text(value).Style(settingHint)
		case on != nil:
			settingSwitch(on.Get)
		default:
			ui.Icon(icons.Must(chevron)).Style(s.Width(settingChevronSize), s.Height(settingChevronSize), s.TextColor(settingInk))
		}
	})
}

func settingTileIcon(icon string) {
	ui.Box().Style(s.Width(settingTile), s.Height(settingTile), s.Background(blueSoft), s.Radius(apkGapSM), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		iconGlyph(icon, settingIconSize, blue)
	})
}

func settingSwitch(on func() bool) {
	ui.Row().Style(s.Width(switchWidth), s.Height(switchHeight), s.Radius(pill), s.Padding(switchPadding), iconMotion, s.Background(func() s.Color {
		if on() {
			return blue
		}
		return settingOutline.Alpha(glassOpacity)
	})).Children(func() {
		ui.Box().Style(s.Width(switchKnob), s.Height(switchKnob), s.Radius(pill), s.Background(s.Hex(onCobalt)), iconMotion, s.Dynamic(func() s.Attr {
			if on() {
				return s.Translate(switchWidth-switchKnob-switchPadding*twoLines, first)
			}
			return s.Translate(first, first)
		}))
	})
}

// The dark mockups expose a one-tap switch back to light mode. Read
// the window theme so following the system works without a saved override.
func (p *phone) lightThemeAction() {
	view := ui.Current()
	ui.Show(func() bool { return view.Theme().Dark }, func() {
		busy := ui.NewSignal(false)
		iconButton(p.tr(labelToggleLight), searchFieldHeight, func() {
			busy.Set(true)
			p.saveSetting(labelAppTheme, func(pref *app.Preferences, _ *app.MobileSettings) { pref.Theme = themeLight }, func(bool) { busy.Set(false) })
		}).Disabled(busy.Get).Style(glassCard, s.Width(searchFieldHeight), s.Radius(pill), sectionEntrance(first)).Children(func() {
			ui.Show(busy.Get, func() { loadingIndicator(iconSide) }, func() { iconGlyph(lightThemeIcon, settingIconSize, ink) })
		})
	})
}

func (p *phone) themePicker(theme *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.PaddingY(pad), s.Gap(gap)).Children(func() {
		ui.Row().Style(line).Children(func() {
			settingTileIcon(themeIcon)
			ui.Column().Style(flex).Children(func() {
				ui.Text(p.settingText(labelAppTheme)).Style(settingTitle)
				ui.Text(p.settingText(labelThemeHint)).Style(settingHint)
			})
			ui.DynamicOn(theme.Get, func(mode string) {
				key, next := labelToggleDark, themeDark
				if mode == themeDark || mode == themeSystem && mygo.Theme.IsDark() {
					key, next = labelToggleLight, themeLight
				}
				compact(p.tr(key), false, func() { theme.Set(next) })
			})
		})
		ui.RadioGroup(func() {
			for _, key := range []string{themeLight, themeDark, themeSystem} {
				ui.RadioBase(theme, key).Label(p.settingText(key)).Style(flex, pillPress, s.MinHeight(segmentHeight), s.HitSlopY((touch-segmentHeight)/twoLines), s.Radius(apkGapSM), s.Justify(s.Center), s.Align(s.Center), s.Checked(s.Background(blueSoft))).Children(func() {
					ui.Text(p.settingText(key)).Style(settingHint, s.FontWeight(s.Medium), s.TextColor(func() s.Color {
						if theme.Get() == key {
							return blue
						}
						return settingInk
					}))
				})
			}
		}).Label(p.settingText(labelAppTheme)).Style(line, s.Direction(s.Horizontal), s.Gap(segmentInset), s.Padding(segmentInset), s.Background(glassFill), s.BorderWidth(hairline), s.BorderColor(glassEdge), s.Radius(gap))
	})
}

func (p *phone) parallelChoice(limit *ui.Signal[int]) {
	show := ui.NewSignal(false)
	ui.Row().Role(ui.RoleButton).Label(p.settingText(labelTwoTasks)).OnClick(func() { show.Set(true) }).Style(settingRow).Children(func() {
		settingTileIcon(tasksIcon)
		ui.Column().Style(flex).Children(func() {
			ui.Text(p.settingText(labelTwoTasks)).Style(settingTitle)
			ui.Text(p.settingText(labelMaxHint)).Style(settingHint)
		})
		ui.Text(func() string { return strconv.Itoa(limit.Get()) }).Style(settingTitle, s.TextColor(blue), s.Background(blueSoft), s.Radius(apkGapSM), s.PaddingX(navSpace), s.PaddingY(segmentInset), s.FontWeight(s.Bold))
	})
	ui.DialogBase(show, func(back, box ui.Element) {
		back.Style(s.Padding(pad), s.Background(s.Hex(inkLight).Alpha(permissionShade)))
		box.Style(s.Width(s.Fill), s.MaxWidth(permissionMaxWidth), s.Radius(pill), s.Background(panel), s.Padding(pill), s.Gap(pad))
		ui.Text(p.settingText(labelTwoTasks)).Style(heading, s.TextColor(ink))
		ui.Row().Style(line).Children(func() {
			for n := app.MobileSingle; n <= app.DefaultMaxActive; n++ {
				ui.Row().Role(ui.RoleButton).Label(strconv.Itoa(n)).Style(s.Dynamic(func() s.Attr { return glassChip(limit.Get() == n) }), flex, s.MinHeight(touch)).OnClick(func() { limit.Set(n); show.Set(false) }).Children(func() {
					ui.Text(strconv.Itoa(n)).Style(appName, s.TextColor(blue))
				})
			}
		})
	})
}

const labelCheckSuccess = "android_check_success"

// Keep completion local to the initiating control. A second request cancels
// the old timeout before it can overwrite the next result.
func confirmation(busy *ui.Signal[bool]) (func() bool, func()) {
	closed := false
	view := ui.Current()
	confirmed := ui.NewSignal(false)
	var stop func()
	reset := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		confirmed.Set(false)
	}
	ui.OnCleanup(func() {
		closed = true
		if stop != nil {
			stop()
		}
	})
	ui.Watch(busy.Get, func(active, _ bool) {
		if active {
			reset()
		}
	})
	return confirmed.Get, func() {
		if closed {
			return
		}
		reset()
		confirmed.Set(true)
		stop = view.After(iconResultHold, func() { stop = nil; confirmed.Set(false) })
	}
}

func (p *phone) checkButton(idle string, busy *ui.Signal[bool]) (ui.Element, func()) {
	confirmed, done := confirmation(busy)
	title := func() string {
		if busy.Get() {
			return p.tr(labelChecking)
		}
		if confirmed() {
			return p.tr(labelCheckSuccess)
		}
		return p.tr(idle)
	}
	control := button(emptyString).Label(title).Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(title).ContentTransition(resultChange).Style(settingTitle, iconMotion, s.TextColor(func() s.Color {
			if confirmed() {
				return successInk
			}
			return ink
		}))
	})
	return control, done
}

// The event loop merges one change at a time. Leaving the screen must not
// cancel a write or let a later toggle overwrite a different pending option.
func (p *phone) saveSetting(key string, edit func(*app.Preferences, *app.MobileSettings), done func(bool)) {
	p.post(func() {
		bg := context.Background()
		before, old := p.app.Preferences(), p.savedMobile
		draft, next := before, old
		edit(&draft, &next)
		if old.Policy.Automatic != next.Policy.Automatic {
			next.Policy.Epoch = rand.Text()
		}
		if err := p.app.SaveMobile(bg, draft, next); err != nil {
			mygo.RunOnMain(func() {
				done(false)
				p.actionError(fmt.Sprintf(p.tr(labelSaveFailed), p.tr(key)))
			})
			return
		}
		p.savedMobile = next
		var wifiErr error
		if old.WiFi != next.WiFi {
			wifiErr = p.controller.ApplyWiFi(next.WiFi)
		}
		if old.Fallback != next.Fallback || before.Mapping != draft.Mapping || before.AssetOrder != draft.AssetOrder || !slices.Equal(before.Relays, draft.Relays) {
			p.configure()
		}
		if next.Policy.Alerts && !old.Policy.Alerts {
			p.failure(mygo.Native(devicePlugin).Call(bg, requestAlertsMethod, nil, nil))
		}
		mygo.RunOnMain(func() {
			done(true)
			if old.WiFi != next.WiFi {
				p.wifi.Set(next.WiFi)
				if wifiErr != nil {
					p.actionError(p.tr(labelWifiApplyFailed))
				}
			}
			if old.Policy != next.Policy {
				p.setPolicy(next.Policy)
				if old.Policy.Alerts != next.Policy.Alerts {
					p.refreshAlerts(p.shelf.Get())
				}
			}
			if before.Theme != draft.Theme || before.Language != draft.Language || before.Recommendations != draft.Recommendations {
				p.applySettings(draft)
			}
			if before.Library != draft.Library || before.Recommendations != draft.Recommendations {
				p.interruptCheck()
				p.reloadLibrary()
				if draft.Library.Auto && before.Library != draft.Library {
					p.nextMaintenance = time.Time{}
				}
				if !draft.Recommendations || before.Recommendations {
					p.maintain()
				}
			}
			if next.Policy.Automatic && (!old.Policy.Automatic || before.Library != draft.Library) {
				p.runAutomatic()
			}
			if draft.Recommendations && !before.Recommendations {
				p.loadMarket(app.MarketStart)
			}
		})
	})
}

// A screen reopened immediately after Back must start from the result of
// the preceding saves, including their main-thread completion callbacks.
func (p *phone) pushSettings(key string, build func(context.Context, *mygo.Window)) {
	p.push(p.tr(key), func(ctx context.Context, w *mygo.Window) {
		ready := ui.NewSignal(false)
		ui.Show(ready.Get, func() {
			ui.Watch(p.lang.Get, func(string, string) { w.SetTitle(p.tr(key)) })
			build(ctx, w)
		})
		p.post(func() {
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					ready.Set(true)
				}
			})
		})
	})
}

func (p *phone) settings() {
	p.selectTab(settingsTab)
}

func (p *phone) settingsPage() {
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	glassHeader(p.tr(labelAppSettings), nil)
	pref := p.app.Preferences()
	busy := ui.NewSignal(false)
	market := settingSignal(p.saveSetting, labelMarket, pref.Recommendations, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Recommendations = v })
	auto := settingSignal(p.saveSetting, labelAuto, pref.Library.Auto, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Library.Auto = v })
	mixed := settingSignal(p.saveSetting, labelMixed, pref.Library.IncludePrereleases, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Library.IncludePrereleases = v })
	mapping := settingSignal(p.saveSetting, labelOptimization, pref.Mapping, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Mapping = v })
	wifi := settingSignal(p.saveSetting, labelWifi, p.wifi.Get(), func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.WiFi = v })
	alerts := settingSignal(p.saveSetting, labelAlerts, p.policy.Get().Alerts, func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.Policy.Alerts = v })
	automatic := settingSignal(p.saveSetting, labelAutomation, p.policy.Get().Automatic, func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.Policy.Automatic = v })

	lang := settingSignal(p.saveSetting, labelLanguage, pref.Language, func(d *app.Preferences, _ *app.MobileSettings, v string) { d.Language = v })
	summary, channels := p.channelOptions()
	limit := settingSignal(p.saveSetting, labelTwoTasks, pref.MaxActive, func(d *app.Preferences, _ *app.MobileSettings, n int) { d.MaxActive = n })
	var resetChecks func()
	ui.Column().Style(s.Width(s.Fill), s.Gap(pad)).Children(func() {
		p.group(labelLook, func() {
			ui.DynamicOn(p.appearance.Get, func(current string) {
				theme := settingSignal(p.saveSetting, labelAppTheme, current, func(d *app.Preferences, _ *app.MobileSettings, v string) { d.Theme = v })
				p.themePicker(theme)
			})
		})
		p.group(labelTransferOptions, func() {
			p.setting(wifiIcon, labelWifi, func() string { return p.tr(labelWifiHint) }, nil, wifi)
			settingDivider()
			p.setting(channelIcon, labelChannels, summary, func() { resetChecks(); channels() }, nil)
			settingDivider()
			p.parallelChoice(limit)
		})
		p.group(labelSecurityGroup, func() {
			ui.Row().Style(line, s.PaddingY(pad)).Children(func() {
				settingTileIcon(shieldIcon)
				ui.Column().Style(flex).Children(func() {
					ui.Text(p.settingText(labelVerifyHash)).Style(settingTitle)
					ui.Text(p.settingText(labelVerifyHint)).Style(settingHint)
				})
				iconGlyph(iconConfirmedMark, iconSide, successInk)
			})
			settingDivider()
			p.setting(iconDownloads, labelGrantInstall, func() string { return p.tr(p.permissionText.Get()) }, func() {
				p.openSystemSettings(ctx, installSettings)
			}, nil)
		})
		ui.Row().Style(settingPanel, settingRow, s.HitSlopX(first)).Role(ui.RoleButton).Label(p.settingText(labelAboutApp)).OnClick(p.aboutApp).Children(func() {
			ui.Image(brand.App).Style(s.Width(switchWidth), s.Height(switchWidth))
			ui.Column().Style(flex, s.Gap(segmentInset)).Children(func() {
				ui.Row().Style(line).Children(func() {
					ui.Text(productName).Style(appName)
					ui.Text(versionMark+mygo.App.Version()).Style(settingHint, s.Font(apkMono), s.TextColor(blue), s.PaddingX(smallGap), s.Background(blueSoft), s.Radius(smallGap))
				})
				ui.Text(projectPath).Style(settingHint, s.Font(apkMono), s.SingleLine(true))
			})
			iconGlyph(chevron, settingChevronSize, settingInk)
		})
		p.group(labelNetworkGroup, func() {
			p.setting(mappingIcon, labelOptimization, func() string {
				if p.proxyEnabled.Get() {
					return p.tr(labelProxyHint)
				}
				return p.tr(labelMappingHint)
			}, nil, mapping)
			settingDivider()
			resetChecks = p.diagnosticRow(ctx)
			watchChange(mapping, resetChecks)
		})
		p.group(labelGeneralGroup, func() {
			p.setting(notifyIcon, labelNoticeOptions, nil, func() {
				p.push(p.tr(labelNoticeOptions), func(ctx context.Context, _ *mygo.Window) {
					ui.Column().Style(settingPanel).Children(func() { p.setting(notifyIcon, labelAlerts, nil, nil, alerts) })
					button(p.tr(labelNotify)).OnClick(func() { p.openSystemSettings(ctx, notificationsMethod) })
				})
			}, nil)
			settingDivider()
			p.setting(languageIcon, labelLanguage, func() string { return locales.T(lang.Get(), languageName) }, func() {
				if lang.Get() == languageChinese {
					lang.Set(languageEnglish)
				} else {
					lang.Set(languageChinese)
				}
			}, nil)
			settingDivider()
			p.setting(folderIcon, labelStorage, func() string { return p.tr(labelFolderName) }, func() {
				p.push(p.tr(labelStorage), func(context.Context, *mygo.Window) {
					ui.Column().Style(settingPanel, s.PaddingY(pad), s.Gap(apkGapSM)).Children(func() {
						ui.Text(p.tr(labelFolderName)).Style(settingTitle, s.FontWeight(s.Semibold))
						ui.Text(p.tr(labelStorageHint)).Style(settingHint)
					})
				})
			}, nil)
		})
		p.group(labelMoreSettings, func() {
			p.setting(diagnosticIcon, labelProxy, nil, func() { resetChecks(); p.proxyPage() }, nil)
			settingDivider()
			p.setting(iconMarket, labelCatalogs, nil, p.sourcesPage, nil)
		})
		p.group(labelLibrary, func() {
			p.setting(gitIcon, labelAccount, nil, p.account, nil)
			settingDivider()
			p.setting(iconMarket, labelMarket, nil, nil, market)
			settingDivider()
			p.setting(tasksIcon, labelAuto, nil, nil, auto)
			settingDivider()
			p.setting(channelIcon, labelMixed, nil, nil, mixed)
			settingDivider()
			p.setting(wifiIcon, labelAutomation, nil, nil, automatic)
		})
	})
	syncButton, synced := p.checkButton(labelMappingSync, busy)
	syncButton.Disabled(busy.Get).OnClick(func() {
		busy.Set(true)
		go func() {
			err := p.app.Hosts.Refresh(ctx)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err == nil {
					synced()
				} else {
					p.actionError(p.failureMessage(err, labelMappingFailed))
				}
			})
		}()
	})
}

func (p *phone) aboutApp() {
	p.push(p.tr(labelAboutApp), func(context.Context, *mygo.Window) {
		ui.Column().Style(settingPanel, s.PaddingY(pad), s.Gap(apkGapSM)).Children(func() {
			ui.Text(productName + space + mygo.App.Version()).Style(detailSectionTitle)
			ui.Text(p.tr(labelMIT)).Style(settingHint)
		})
		button(p.tr(labelVisit)).OnClick(func() { p.openExternal(projectRepository) })
	})
}
