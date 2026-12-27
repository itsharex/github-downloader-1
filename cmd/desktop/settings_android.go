package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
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
	title := p.tr(labelMarket)
	if !p.market.Get() {
		title = p.tr(labelDiscover)
		if p.cancelMarket != nil {
			p.cancelMarket()
			p.cancelMarket = nil
		}
		p.catalog.Set(new(marketList))
		p.loading.Set(false)
		p.marketRefreshing.Set(false)
	}
	p.root.SetTitle(title)
	p.tabs.SetTitle(homeTab, title)
	p.tabs.SetTitle(libraryTab, p.tr(labelLibrary))
	p.tabs.SetTitle(downloadsTab, p.tr(labelTransfers))
	p.tintTabs()
}

const (
	themeIcon      = "palette"
	wifiIcon       = "wifi"
	tasksIcon      = "list-ordered"
	folderIcon     = "folder"
	mappingIcon    = "flashlight"
	channelIcon    = "git-fork"
	diagnosticIcon = "dashboard-3"
	notifyIcon     = "notification-3"
	languageIcon   = "translate"
	aboutIcon      = "information"
)

// docs/design/android/settings/{general,third-party-channels}-light.html
const (
	settingIconSize     = 22
	settingChevronSize  = 20
	settingInkLight     = "#4B5563"
	settingOutlineLight = "#6B7280"
	settingMarkSize     = 16
	segmentInset        = 4
	segmentHeight       = 24
	segmentDay          = "#F0F2F6"
	segmentNight        = "#1E222B"
)

var (
	settingInk     = s.LightDark(s.Hex(settingInkLight), s.Hex(secondaryDark))
	settingOutline = s.LightDark(s.Hex(settingOutlineLight), s.Hex(secondaryDark))
	settingTitle   = s.Of(scaledFont(bodySize), s.LineHeight(apkLabelLine), s.TextColor(ink))
	settingHint    = s.Of(muted, s.LineHeight(apkSubtitleLine), s.TextColor(settingInk))
	settingGlyph   = s.Of(s.Width(settingIconSize), s.Height(settingIconSize), s.TextColor(settingInk))
	settingRow     = s.Of(line, panelPress, s.PaddingY(pad), s.HitSlopX(pad))
	settingPanel   = s.Of(s.Width(s.Fill), s.Background(panel), s.Radius(pad), s.PaddingX(pad))
	segmentFill    = s.LightDark(s.Hex(segmentDay), s.Hex(segmentNight))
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
		ui.Text(p.settingText(key)).Style(settingHint, s.TextColor(blue), s.FontWeight(s.Medium), s.PaddingX(segmentInset))
		ui.Column().Style(settingPanel).Children(body)
	})
}

// The full row is a single native checkbox, including its trailing mark.
func settingCheck(on *ui.Signal[bool]) {
	ui.Row().Style(s.Width(settingMarkSize), s.Height(settingMarkSize), s.Radius(segmentInset), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
		if on.Get() {
			return s.Background(blue)
		}
		return s.Of(s.Background(canvas), s.BorderWidth(one), s.BorderColor(settingOutline))
	})).Children(func() {
		ui.Show(on.Get, func() {
			ui.Icon(icons.Must(sortCheck)).Style(s.Width(settingMarkSize), s.Height(settingMarkSize), s.TextColor(onBlue))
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
		ui.Icon(icons.Must(icon)).Style(settingGlyph)
		ui.Column().Style(flex).Children(func() {
			ui.Text(p.settingText(key)).Style(settingTitle)
			if value != nil && key != labelLanguage {
				hint := ui.Text(value).Style(settingHint)
				if key == labelAboutApp {
					hint.Style(s.Font(apkMono), s.LineHeight(apkMonoLine))
				}
			}
		})
		switch {
		case key == labelLanguage:
			ui.Text(value).Style(settingHint)
		case on != nil:
			settingCheck(on)
		default:
			ui.Icon(icons.Must(chevron)).Style(s.Width(settingChevronSize), s.Height(settingChevronSize), s.TextColor(settingInk))
		}
	})
}

func (p *phone) themePicker(theme *ui.Signal[string]) {
	ui.Column().Style(s.Width(s.Fill), s.PaddingY(pad), s.Gap(gap)).Children(func() {
		ui.Row().Style(line).Children(func() {
			ui.Icon(icons.Must(themeIcon)).Style(settingGlyph)
			ui.Text(p.settingText(labelAppTheme)).Style(settingTitle)
		})
		ui.RadioGroup(func() {
			for _, key := range []string{themeSystem, themeLight, themeDark} {
				ui.RadioBase(theme, key).Label(p.settingText(key)).Style(flex, s.MinHeight(segmentHeight), s.HitSlopY((touch-segmentHeight)/twoLines), s.Radius(pill), s.Justify(s.Center), s.Checked(s.Background(blue))).Children(func() {
					ui.Text(p.settingText(key)).Style(settingHint, s.FontWeight(s.Medium), s.TextColor(func() s.Color {
						if theme.Get() == key {
							return onBlue
						}
						return settingInk
					}))
				})
			}
		}).Label(p.settingText(labelAppTheme)).Style(line, s.Direction(s.Horizontal), s.Gap(segmentInset), s.Padding(segmentInset), s.Background(segmentFill), s.Radius(pill))
	})
}

// Show a short result on the button without adding a row to the page.
func (p *phone) checkTitle(idle, success string) (*ui.Signal[string], func() string) {
	key := ui.NewSignal(idle)
	view := ui.Current()
	ui.Effect(func() {
		if key.Get() == success {
			ui.OnCleanup(view.After(iconHold, func() { key.Set(idle) }))
		}
	})
	return key, func() string { return p.tr(key.Get()) }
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
	p.pushSettings(labelSettings, func(ctx context.Context, w *mygo.Window) {
		pref := p.app.Preferences()
		view := ui.Current()
		mappingKey, mappingTitle := p.checkTitle(labelMappingSync, labelMappingDone)
		busy := ui.NewSignal(false)
		market := settingSignal(p.saveSetting, labelMarket, pref.Recommendations, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Recommendations = v })
		auto := settingSignal(p.saveSetting, labelAuto, pref.Library.Auto, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Library.Auto = v })
		mixed := settingSignal(p.saveSetting, labelMixed, pref.Library.IncludePrereleases, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Library.IncludePrereleases = v })
		mapping := settingSignal(p.saveSetting, labelOptimization, pref.Mapping, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Mapping = v })
		wifi := settingSignal(p.saveSetting, labelWifi, p.wifi.Get(), func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.WiFi = v })
		alerts := settingSignal(p.saveSetting, labelAlerts, p.policy.Get().Alerts, func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.Policy.Alerts = v })
		automatic := settingSignal(p.saveSetting, labelAutomation, p.policy.Get().Automatic, func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.Policy.Automatic = v })
		theme := settingSignal(p.saveSetting, labelAppTheme, pref.Theme, func(d *app.Preferences, _ *app.MobileSettings, v string) { d.Theme = v })
		lang := settingSignal(p.saveSetting, labelLanguage, pref.Language, func(d *app.Preferences, _ *app.MobileSettings, v string) { d.Language = v })
		summary, channels := p.channelOptions()
		settingsTopRule()
		ui.Column().Style(s.Width(s.Fill), s.Gap(pill)).Children(func() {
			p.group(labelLook, func() { p.themePicker(theme) })
			p.group(labelTransferOptions, func() {
				p.setting(wifiIcon, labelWifi, func() string { return p.tr(labelWifiHint) }, nil, wifi)
				settingDivider()
				p.setting(tasksIcon, labelTwoTasks, func() string { return p.tr(labelPairLimit) }, func() {
					p.push(p.tr(labelTwoTasks), func(context.Context, *mygo.Window) {
						ui.Column().Style(settingPanel, s.PaddingY(pad), s.Gap(apkGapSM)).Children(func() {
							ui.Text(p.tr(labelPairLimit)).Style(settingTitle, s.FontWeight(s.Semibold))
							ui.Text(p.tr(labelPairHint)).Style(settingHint)
						})
					})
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
			var resetChecks func()
			p.group(labelNetworkGroup, func() {
				p.setting(mappingIcon, labelOptimization, func() string {
					if p.proxyEnabled.Get() {
						return p.tr(labelProxyHint)
					}
					return p.tr(labelMappingHint)
				}, nil, mapping)
				settingDivider()
				p.setting(channelIcon, labelChannels, summary, func() { resetChecks(); channels() }, nil)
				settingDivider()
				resetChecks = p.diagnosticRow(ctx)
				watchChange(mapping, resetChecks)
			})
			p.group(labelGeneralGroup, func() {
				p.setting(notifyIcon, labelNoticeOptions, nil, func() {
					p.push(p.tr(labelNoticeOptions), func(ctx context.Context, _ *mygo.Window) {
						ui.Column().Style(settingPanel).Children(func() { p.setting(notifyIcon, labelAlerts, nil, nil, alerts) })
						button(p.tr(labelNotify)).OnClick(func() { go func() { p.failure(mygo.Native(devicePlugin).Call(ctx, notificationsMethod, nil, nil)) }() })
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
				p.setting(aboutIcon, labelAboutApp, func() string { return fmt.Sprintf(p.tr(labelLicense), mygo.App.Version()) }, func() {
					p.push(p.tr(labelAboutApp), func(context.Context, *mygo.Window) {
						ui.Column().Style(settingPanel, s.PaddingY(pad), s.Gap(apkGapSM)).Children(func() {
							ui.Text(productName + space + mygo.App.Version()).Style(detailSectionTitle)
							ui.Text(p.tr(labelMIT)).Style(settingHint)
						})
						button(p.tr(labelVisit)).OnClick(func() { go func() { p.failure(mygo.Shell.OpenExternal(projectRepository)) }() })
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
		button(mappingTitle).Disabled(busy.Get).OnClick(func() {
			mappingKey.Set(labelLoading)
			busy.Set(true)
			go func() {
				err := p.app.Hosts.Refresh(ctx)
				mygo.RunOnMain(func() {
					busy.Set(false)
					if err != nil {
						mappingKey.Set(labelMappingSync)
						if ctx.Err() == nil {
							toastError(view, p.problem(err))
						}
					} else {
						mappingKey.Set(labelMappingDone)
					}
				})
			}()
		})
	})
}
