package ui

import (
	"fmt"
	"net/url"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

func sourceArchives(r github.Release) []assetmatch.Match {
	if releaseURL(r) == emptyString || r.Draft {
		return nil
	}
	base := githubBaseURL + r.Owner + pathSlash + r.Repo + archiveTagPath + url.PathEscape(r.Tag)
	stem := r.Repo + hyphen + strings.Map(func(c rune) rune {
		if strings.ContainsRune(invalidFilenameChars, c) || c < firstPrintableASCII {
			return hyphenRune
		}
		return c
	}, r.Tag)
	var rows []assetmatch.Match
	for _, ext := range []string{zipFormat, pathTarGz} {
		rows = append(rows, assetmatch.Match{Asset: github.Asset{Name: stem + dot + ext, URL: base + dot + ext, Size: unknownSize}, Kind: assetmatch.Kind(ext)})
	}
	return rows
}

func nativeFilters(rows []assetmatch.Match) (string, string) {
	if len(rows) > emptyCount && rows[firstIndex].Candidate {
		return keyReleaseWindows, keyReleaseArch
	}
	if len(rows) > emptyCount && rows[firstIndex].Recommended {
		if rows[firstIndex].MacUniversal {
			return keyReleaseDarwin, prefixRelease + runtime.GOARCH
		}
		return prefixRelease + rows[firstIndex].System, prefixRelease + rows[firstIndex].Arch
	}
	return keyReleasePlatform, keyReleaseArch
}

func assetGroup(m assetmatch.Match) string {
	switch {
	case m.AliasOf != emptyString:
		return keyReleaseAliases
	case m.Recommended:
		return keyReleaseSuggested
	case m.Program():
		return keyReleasePackages
	}
	switch m.Kind {
	case assetmatch.Delta, assetmatch.Component, assetmatch.Container, assetmatch.Debug:
		return keyReleaseComponents
	case assetmatch.Checksum, assetmatch.Signature:
		return keyReleaseChecks
	case assetmatch.Source:
		return keyReleaseSourceGroup
	default:
		return keyReleaseExtras
	}
}

var (
	assetSecondary   = s.Of(controlStyle, hairline, s.Background(s.Palette.Surface), s.TextColor(accentText))
	assetActionStyle = s.Of(releaseAction, s.Height(dip26), s.Radius(dip7), s.FontSize(fontSize12), s.Gap(dip4), s.Padding(dip0, dip10))
)

// releaseRanking caches lowercase names alongside immutable ranked rows.
// Search only scans this index, without running the classifier on each key.
type releaseRanking struct {
	rows      []assetmatch.Match
	names     []string
	targets   platformTargets
	fileCount int
}

const largeRelease = 64
const detailSearchWidth = 256
const digestFragment = 4

func (v *desktopShell) rankAssets(release func() github.Release, system, arch *ui.Signal[string]) *ui.Signal[*releaseRanking] {
	type request struct {
		r    github.Release
		lang string
	}
	result := ui.NewSignal[*releaseRanking](nil)
	sameRelease := func(a, b github.Release) bool {
		return a.RepositoryID == b.RepositoryID && a.ID == b.ID && a.Owner == b.Owner && a.Repo == b.Repo && a.Tag == b.Tag
	}
	ui.WatchFunc(func() request { return request{release(), v.language.Get()} }, func(next, prev request) {
		r := next.r
		reset := result.Peek() == nil || !sameRelease(r, prev.r)
		if reset {
			system.Set(keyReleasePlatform)
			arch.Set(keyReleaseArch)
		}
		beforeOS, beforeArch := system.Peek(), arch.Peek()
		rank := func() *releaseRanking {
			rows := assetmatch.RankForLanguage(r, runtime.GOOS, runtime.GOARCH, next.lang)
			names := make([]string, len(rows))
			index := &releaseRanking{rows: rows, names: names, targets: make(platformTargets)}
			for i, row := range rows {
				names[i] = strings.ToLower(row.Name)
				switch row.Kind {
				case assetmatch.Source, assetmatch.Checksum, assetmatch.Signature, assetmatch.Metadata:
					continue
				}
				index.fileCount++
				if row.MacUniversal {
					index.targets.add(keyReleaseDarwin, keyReleaseAmd64)
					index.targets.add(keyReleaseDarwin, keyReleaseArm64)
				} else if row.Program() || row.System != systemOther || row.Arch != systemOther {
					index.targets.add(prefixRelease+row.System, prefixRelease+row.Arch)
				}
			}
			return index
		}
		apply := func(index *releaseRanking) {
			// Preserve a manual choice on refresh if it is still available.
			// A filter picked while ranking was in flight wins over automatic defaults.
			unchanged := system.Peek() == beforeOS && arch.Peek() == beforeArch
			if index.fileCount <= singleItem {
				// A hidden toolbar cannot clear a filter hiding checksums or sources.
				system.Set(keyReleasePlatform)
				arch.Set(keyReleaseArch)
			} else if unchanged && (reset || !slices.ContainsFunc(index.rows, func(row assetmatch.Match) bool {
				return releaseTargetMatches(row, system.Peek(), arch.Peek())
			})) {
				osKey, cpuKey := nativeFilters(index.rows)
				system.Set(osKey)
				arch.Set(cpuKey)
			}
			result.Set(index)
		}
		if len(r.Assets) <= largeRelease && len(r.Body) <= releaseBodyKiB<<kibShift {
			apply(rank())
			return
		}
		// Never let an earlier release's rows dispatch downloads on a new one.
		result.Set(nil)
		active := true
		ui.OnCleanup(func() { active = false })
		v.background(func() {
			index := rank()
			v.post(func() {
				if active {
					apply(index)
				}
			})
		})
	}, func(a, b request) bool {
		return sameRelease(a.r, b.r) && a.lang == b.lang && a.r.Body == b.r.Body && a.r.Prerelease == b.r.Prerelease && slices.Equal(a.r.Assets, b.r.Assets)
	})
	return result
}

func releaseTargetMatches(row assetmatch.Match, system, arch string) bool {
	if system != keyReleasePlatform && system != prefixRelease+row.System {
		return false
	}
	if row.MacUniversal {
		return arch == keyReleaseArch || arch == keyReleaseAmd64 || arch == keyReleaseArm64
	}
	return arch == keyReleaseArch || arch == prefixRelease+row.Arch
}

func (v *desktopShell) filterTabs(selection *ui.Signal[string], size tabMetrics, keys ...string) ui.Element {
	return ui.Row().Role(ui.RoleTabList).FocusGroup(ui.Horizontal).Style(
		s.Gap(size.gap), s.Padding(size.gap), s.Height(size.height+dip2*size.gap),
		s.Radius(size.radius+size.gap), recessed, s.Shrink(dip0),
	).Children(func() { v.tabStrip(keys, selection, size) })
}

// Index architectures by system and keep their union for the all-systems tab.
type platformTargets map[string]map[string]bool

func (t platformTargets) add(system, arch string) {
	for _, key := range []string{keyReleasePlatform, system} {
		if t[key] == nil {
			t[key] = make(map[string]bool)
		}
		t[key][arch] = true
	}
}

func (v *desktopShell) platformTabs(system, arch *ui.Signal[string], size tabMetrics, targets func() platformTargets, keepArches bool) {
	v.platformControls(system, arch, size, targets, keepArches, false)
}

func (v *desktopShell) platformControls(system, arch *ui.Signal[string], size tabMetrics, targets func() platformTargets, keepArches, dropdown bool) {
	if targets != nil {
		// Don't limit phone builds to the desktop's CPU in release and market details.
		ui.Watch(system.Get, func(key, previous string) {
			if key == keyReleaseAndroid && previous == prefixRelease+runtime.GOOS && arch.Peek() == prefixRelease+runtime.GOARCH {
				arch.Set(keyReleaseArch)
			}
		})
	}
	if size.inset == nil {
		size.inset = func() float32 {
			if v.appGridWidth() < dip880 {
				return dip4
			}
			return dip8
		}
	}
	group := func(field *ui.Signal[string], metrics tabMetrics, all string, options ...string) {
		if targets == nil {
			v.filterTabs(field, metrics, append([]string{all}, options...)...)
			return
		}
		keys := ui.NewMemoFunc(func() []string {
			available := targets()
			if available == nil {
				return nil // Ranking is still in flight. Keep the current selection.
			}
			var out []string
			platform := keyReleasePlatform
			if field == arch && !keepArches {
				platform = system.Get()
			}
			for _, key := range options {
				if field == system && available[key] != nil || field == arch && available[platform][key] {
					out = append(out, key)
				}
			}
			if len(out) <= singleItem {
				return []string{all}
			}
			return append([]string{all}, out...)
		}, slices.Equal[[]string])
		ui.Watch(func() bool {
			values := keys.Get()
			return values != nil && (!slices.Contains(values, field.Get()) || metrics.disabled != nil && metrics.disabled(field.Get()))
		}, func(invalid, _ bool) {
			if invalid {
				field.Set(all)
			}
		})
		ui.Dynamic(func() {
			if values := keys.Get(); len(values) > singleItem {
				if !dropdown {
					v.filterTabs(field, metrics, values...)
					return
				}
				text := metrics.label
				if text == nil {
					text = func(k string) string { return v.tr(k)() }
				}
				labelKey := keyRuleOS
				if field == arch {
					labelKey = keyRuleArch
				}
				sel := choiceTrigger(v, field, labelKey, text)
				sel.Trigger.Style(detailOutline).Value(func() string { return text(field.Get()) })
				sel.Popup(func(panel ui.Element) {
					menuScroll(glassMenuPanel(panel)).Style(s.Overflow(s.Scroll))
					for _, key := range values {
						label := func() string { return text(key) }
						sel.Item(key).Label(label).Style(menuItemStyle).Disabled(func() bool { return metrics.disabled != nil && metrics.disabled(key) }).Children(func() {
							ui.Text(label).Style(flexible, s.SingleLine(true))
							ui.Show(func() bool { return field.Get() == key }, menuCheck)
						})
					}
				}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: dip5})
			}
		})
	}
	ui.Row().Style(s.Gap(dip10), s.Shrink(dip0), s.MaxWidth(s.Fill), s.Wrap(true)).Children(func() {
		group(system, size, keyReleasePlatform, keyReleaseWindows, keyReleaseDarwin, keyReleaseLinux, keyReleaseAndroid, keyReleaseIOS, keyReleaseOther)
		size.label = func(key string) string { return v.tr(architectureLabelKey(system.Get(), key))() }
		if keepArches {
			size.disabled = func(key string) bool { return key != keyReleaseArch && !targets()[system.Get()][key] }
		}
		group(arch, size, keyReleaseArch, keyReleaseAmd64, keyReleaseArm64, keyReleaseX86, keyReleaseArmv7, keyReleaseOther)
	})
}

// Keep the selected CPU stable when switching between desktop and Android labels.
func architectureLabelKey(system, key string) string {
	if system == keyReleaseAndroid {
		switch key {
		case keyReleaseAmd64:
			return keyAndroidX64
		case keyReleaseArm64:
			return keyAndroidArm64
		case keyReleaseArmv7:
			return keyAndroidArmv7
		}
	}
	return key
}

type inspectorAssets struct {
	system, arch *ui.Signal[string]
	ranking      *ui.Signal[*releaseRanking]
	sources      func() []assetmatch.Match
	files        func() []github.Asset
	status       func(github.Asset) assetStatus
}

func (v *desktopShell) prepareInspectorAssets(release func() github.Release) inspectorAssets {
	system, arch := ui.NewSignal(keyReleasePlatform), ui.NewSignal(keyReleaseArch)
	ranking := v.rankAssets(release, system, arch)
	sources := ui.NewMemoFunc(func() []assetmatch.Match { return sourceArchives(release()) }, nil)
	assets := ui.NewMemoFunc(func() []github.Asset {
		files := append([]github.Asset(nil), release().Assets...)
		for _, row := range sources.Get() {
			files = append(files, row.Asset)
		}
		return files
	}, nil)
	status := v.observeAssets(v.page.Peek(), release, assets.Get)
	return inspectorAssets{system, arch, ranking, sources.Get, assets.Get, status}
}

func (v *desktopShell) releaseAssets(release func() github.Release, activeTab *ui.Signal[string], list inspectorAssets, detail bool, market *marketAssetActions) {
	system, arch, ranking, status := list.system, list.arch, list.ranking, list.status
	multi := ui.NewSignal(false)
	search, searchOpen := ui.NewSignal(emptyString), ui.NewSignal(false)
	var field *ui.TextInputElement
	find := func() {
		if (detail || searchOpen.Peek()) && field != nil {
			field.Focus()
			field.SetTextSelection(firstIndex, len([]rune(search.Peek())))
			return
		}
		searchOpen.Set(true)
	}
	hasTools := func() bool {
		index := ranking.Get()
		return index != nil && index.fileCount > singleItem
	}
	ui.Show(func() bool { return activeTab.Get() == keyReleaseAssets && hasTools() }, func() { ui.Shortcut(ui.Cmd, ui.KeyF, find) })
	// Keep only unchanged resources from the same release. Asset includes URL,
	// size, update time and digest, including for web releases without IDs.
	type releaseKey struct {
		owner, repo, tag string
		id, repositoryID int64
	}
	identity := func() releaseKey { r := release(); return releaseKey{r.Owner, r.Repo, r.Tag, r.ID, r.RepositoryID} }
	var previous releaseKey
	var picks map[github.Asset]*ui.Signal[bool]
	checked := ui.NewMemoFunc(func() map[github.Asset]*ui.Signal[bool] {
		key := identity()
		items := make(map[github.Asset]*ui.Signal[bool])
		for _, asset := range list.files() {
			if key == previous && picks[asset] != nil {
				items[asset] = picks[asset]
			} else {
				items[asset] = ui.NewSignal(false)
			}
		}
		previous, picks = key, items
		return items
	}, nil)
	ui.WatchFunc(func() []github.Asset {
		var unavailable []github.Asset
		for a, pick := range checked.Get() {
			if pick.Get() && !status(a).available() {
				unavailable = append(unavailable, a)
			}
		}
		return unavailable
	}, func(items, _ []github.Asset) {
		for _, a := range items {
			if pick := checked.Get()[a]; pick != nil {
				pick.Set(false)
			}
		}
	}, nil)
	ui.Watch(ranking.Get, func(index, _ *releaseRanking) {
		if index != nil && index.fileCount <= singleItem {
			multi.Set(false)
			search.Set(emptyString)
			searchOpen.Set(false)
			for _, pick := range checked.Get() {
				pick.Set(false)
			}
		}
	})
	expanded := make(map[string]*ui.Signal[bool])
	for _, key := range []string{keyReleaseAliases, keyReleaseComponents, keyReleaseChecks, keyReleaseExtras, keyReleaseSourceGroup, keyReleaseSources} {
		expanded[key] = ui.NewSignal(false)
	}
	ui.Watch(identity, func(_, _ releaseKey) {
		for k, open := range expanded {
			open.Set(k == keyReleaseSources && len(release().Assets) == emptyCount)
		}
		multi.Set(false)
		search.Set(emptyString)
		searchOpen.Set(false)
	})
	groups := ui.NewMemoFunc(func() map[string][]assetmatch.Match {
		osKey, cpuKey := system.Get(), arch.Get()
		query := strings.ToLower(strings.TrimSpace(search.Get()))
		out := make(map[string][]assetmatch.Match)
		index := ranking.Get()
		if index == nil {
			return out
		}
		for i, row := range index.rows {
			if market != nil {
				file := market.files[row.Asset]
				if !marketTabMatch(file.platform, file.arch, osKey, cpuKey) {
					continue
				}
			} else if !releaseTargetMatches(row, osKey, cpuKey) {
				continue
			}
			if query != emptyString && !strings.Contains(index.names[i], query) {
				continue
			}
			key := assetGroup(row)
			if market != nil && !row.Recommended {
				key = keyReleasePackages
			}
			out[key] = append(out[key], row)
		}
		if list.sources != nil && osKey == keyReleasePlatform && cpuKey == keyReleaseArch {
			for _, row := range list.sources() {
				if query == emptyString || strings.Contains(strings.ToLower(row.Name), query) {
					out[keyReleaseSources] = append(out[keyReleaseSources], row)
				}
			}
		}
		return out
	}, nil)
	count := func() int {
		n := firstIndex
		for _, group := range groups.Get() {
			n += len(group)
		}
		return n
	}
	clearPicks := func() {
		for _, pick := range checked.Get() {
			pick.Set(false)
		}
	}
	if market != nil {
		ui.WatchFunc(groups.Get, func(_, _ map[string][]assetmatch.Match) { clearPicks() }, nil)
	}
	var modeControl ui.Element
	modeButton := func() {
		modeLabel := func() string {
			if multi.Get() {
				return v.tr(keyCancel)()
			}
			return v.tr(keyMultiSelect)()
		}
		modeControl = ui.Button(emptyString).Label(modeLabel).Style(assetSecondary, assetActionStyle, s.When(func() bool { return detail }, detailAction)).OnClick(func() {
			if multi.Peek() {
				clearPicks()
			}
			multi.Set(!multi.Peek())
		}).Children(func() {
			ui.DynamicOn(multi.Get, func(active bool) {
				icon := iconCheckboxCircle
				if active {
					icon = iconClose
				}
				ui.Icon(icons.Must(icon)).Style(s.Width(dip14), s.Height(dip14))
			})
			ui.Text(modeLabel).Style(s.SingleLine(true))
		})
	}
	if detail {
		ui.Row().Hidden(func() bool { return !hasTools() }).Style(rowStyle, detailToolbar, s.Wrap(true)).Children(func() {
			ui.Row().Style(rowStyle, detailOutline, flexible, s.MinWidth(dip110), s.MaxWidth(detailSearchWidth), s.Padding(dip0, dip10), s.Gap(dip6)).Children(func() {
				ui.Icon(icons.Must(iconSearch)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(s.Palette.TextMuted))
				field = ui.TextInput(search).Placeholder(v.tr(keyFindAsset)).OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape {
						search.Set(emptyString)
						modeControl.Focus(ui.FocusOptions{PreventScroll: true})
						return true
					}
					return false
				})
				field.Label(v.tr(keyFindAsset)).Style(flexible, s.Height(dip28), s.Padding(dip0), s.FontSize(fontSize12), s.Background(s.Transparent), s.BorderWidth(dip0))
				ui.Show(func() bool { return search.Get() != emptyString }, func() {
					iconButton(iconClose, v.tr(keyCloseSearch), func() { search.Set(emptyString) }).Style(s.Width(dip22), s.Height(dip22))
				})
			})
			v.platformControls(system, arch, compactTabs, func() platformTargets {
				if index := ranking.Get(); index != nil {
					return index.targets
				}
				return nil
			}, market != nil, true)
			total := func() int { return len(release().Assets) }
			ui.Button(func() string { return fmt.Sprintf(v.tr(keyShowAllAssets)(), total()) }).Style(detailAction).Disabled(func() bool {
				return search.Get() == emptyString && system.Get() == keyReleasePlatform && arch.Get() == keyReleaseArch
			}).OnClick(func() {
				search.Set(emptyString)
				system.Set(keyReleasePlatform)
				arch.Set(keyReleaseArch)
			})
			space()
			ui.Text(func() string {
				return fmt.Sprintf(v.tr(keyReleaseCount)(), count()-len(groups.Get()[keyReleaseSources]), total())
			}).Style(captionStyle, s.SingleLine(true)).Hidden(func() bool { return readingWidth(v.viewport.Get()) < dip860 })
			modeButton()
		})
	} else {
		var trigger ui.Element
		ui.Row().Hidden(func() bool { return !hasTools() }).Style(rowStyle, s.Padding(dip0, dip10, dip0, dip0), s.Shrink(dip0), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(dip8)).Children(func() {
				ui.Show(func() bool {
					return strings.TrimSpace(search.Get()) != emptyString || system.Get() != keyReleasePlatform || arch.Get() != keyReleaseArch
				}, func() {
					ui.Button(func() string { return fmt.Sprintf(v.tr(keyShowAllAssets)(), len(list.files())) }).Style(quietButtonStyle, s.Height(dip26), s.FontSize(fontSize12), s.Padding(dip0, dip6), s.TextColor(accentText)).OnClick(func() {
						search.Set(emptyString)
						system.Set(keyReleasePlatform)
						arch.Set(keyReleaseArch)
					})
				}, func() {
					ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseCount)(), count(), len(list.files())) }).Style(captionStyle)
				})
				modeButton()
				trigger = iconButton(iconSearch, v.tr(keyFindAsset), find).KeyShortcuts(ui.Cmd, ui.KeyF)
			})
			v.platformTabs(system, arch, compactTabs, func() platformTargets {
				if index := ranking.Get(); index != nil {
					return index.targets
				}
				return nil
			}, false)
		})
		ui.Show(searchOpen.Get, func() {
			closeSearch := func() {
				search.Set(emptyString)
				searchOpen.Set(false)
				trigger.Focus(ui.FocusOptions{PreventScroll: true})
			}
			ui.Row().Style(rowStyle, searchStyle, s.Height(dip32), s.Padding(dip0, dip4, dip0, dip10), s.Shrink(dip0)).Children(func() {
				field = ui.TextInput(search).Placeholder(v.tr(keyFindAsset)).OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape {
						closeSearch()
						return true
					}
					return false
				})
				field.Label(v.tr(keyFindAsset)).Style(flexible, s.Height(dip28), s.Padding(dip0), s.Background(s.Transparent), s.BorderWidth(float32(dip0))).AutoFocus()
				iconButton(iconClose, v.tr(keyCloseSearch), closeSearch)
			})
		})
	}
	selection := func() {
		visible := func() []github.Asset {
			var rows []github.Asset
			for key, group := range groups.Get() {
				if open := expanded[key]; open != nil && !open.Get() {
					continue
				}
				for _, row := range group {
					if status(row.Asset).available() {
						rows = append(rows, row.Asset)
					}
				}
			}
			return rows
		}
		selected := func() []github.Asset {
			var picked []github.Asset
			for _, a := range list.files() {
				if checked.Get()[a].Get() && status(a).available() {
					picked = append(picked, a)
				}
			}
			return picked
		}
		if market != nil {
			market.selection(visible, selected, checked.Get, clearPicks)
			return
		}
		v.selectionBar(visible, selected, checked.Get, status, func(picked []github.Asset) {
			items := make([]downloader.Selection, emptyCount, len(picked))
			for _, a := range picked {
				items = append(items, downloader.Selection{Resource: v.releaseResource(release(), a), Name: a.Name})
			}
			v.downloadBatch(items)
		})
	}
	if !detail {
		ui.Show(multi.Get, selection)
	}
	ui.Show(func() bool { return count() == emptyCount }, func() {
		emptyState(iconSearch, func() string {
			if ranking.Get() == nil {
				return v.tr(keyWorking)()
			}
			if len(list.files()) == emptyCount {
				if market != nil {
					return v.tr(catNoFiles)()
				}
				return v.tr(keyNoAssets)()
			}
			return v.tr(keyReleaseNoMatches)()
		})
	})
	scroll := ui.NewScrollState()

	type filterKey struct{ system, arch string }
	offsets := map[filterKey]float32{}
	ui.Watch(identity, func(_, _ releaseKey) { clear(offsets); scroll.ScrollTo(dip0, dip0) })
	ui.Watch(func() filterKey {
		if strings.TrimSpace(search.Get()) != emptyString {
			return filterKey{}
		}
		return filterKey{system.Get(), arch.Get()}
	}, func(next, prev filterKey) {
		if prev.system != emptyString {
			offsets[prev] = scroll.Y()
		}
		scroll.ScrollTo(dip0, offsets[next])
	})
	keys := []string{keyReleaseSuggested, keyReleasePackages, keyReleaseAliases, keyReleaseComponents, keyReleaseChecks, keyReleaseExtras, keyReleaseSourceGroup, keyReleaseSources}
	drawAsset := func(key string, row assetmatch.Match) {
		state := func() assetStatus { return status(row.Asset) }
		toggle := func() {
			if multi.Peek() && state().available() {
				pick := checked.Get()[row.Asset]
				pick.Set(!pick.Peek())
			}
		}
		action := func(button s.Attr) {
			ui.Show(func() bool { return multi.Get() && state().available() }, func() {
				ui.Checkbox(checked.Get()[row.Asset], emptyString).Label(func() string { return fmt.Sprintf(v.tr(keySelectAsset)(), row.Name) }).Style(s.Padding(dip8))
			}, func() {
				if market != nil {
					market.action(market.files[row.Asset], button)
					return
				}
				v.assetAction(state, func() { v.downloadRelease(release(), row.Asset) }, func(st assetStatus) {
					v.resumeReleaseAsset(release(), row.Asset, st)
				}, button)
			})
		}
		v.assetItem(row, key == keyReleaseSources, detail, market, toggle, action)
	}
	heading := func(key string) {
		rows := func() []assetmatch.Match { return groups.Get()[key] }
		if key == keyReleaseSuggested || key == keyReleasePackages {
			ui.Row().Style(rowStyle, s.Padding(dip2, dip4), s.When(func() bool { return detail }, s.Padding(dip8, dip0, dip4, dip0))).Children(func() {
				ui.Text(func() string {
					if key == keyReleasePackages && len(groups.Get()[keyReleaseSuggested]) > emptyCount {
						return v.tr(keyReleaseOthers)()
					}
					return v.tr(key)()
				}).Style(captionStyle, s.FontWeight(s.Medium), s.When(func() bool { return detail }, headingStyle))
				if detail && key == keyReleaseSuggested {
					badge := keyReleaseRecommended
					if market != nil {
						badge = keyMarketRuleMatch
					}
					ui.Text(v.tr(badge)).Style(badgeStyle(accentText, navSelectionColor)).Tooltip(v.tr(keyReleaseRecommendedHint))
					return
				}
				if !detail {
					space()
				}
				ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseItems)(), len(rows())) }).Style(captionStyle)
			})
			return
		}
		open := expanded[key]
		ui.Button(emptyString).Label(v.tr(key)).Expanded(open.Get).Style(quietButtonStyle, rowStyle, s.Height(dip32), s.Radius(dip12), s.Padding(dip0, dip12), s.Background(pair(hexF6F7FF, hex202635)), s.When(func() bool { return detail }, detailOutline, s.Background(detailBase), s.Height(dip40), s.Radius(dip10))).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			if detail {
				disclosureArrow(open.Get)
			}
			ui.Text(v.tr(key)).Style(captionStyle, s.FontWeight(s.Medium), s.When(func() bool { return detail }, labelStyle))
			space()
			ui.Text(func() string { return fmt.Sprintf(v.tr(keyReleaseItems)(), len(rows())) }).Style(captionStyle)
			if !detail {
				disclosureArrow(open.Get)
			}
		})
	}
	// Use the same headers, actions and selection model for long releases.
	// Base the choice on the full release so typing never switches list types.
	listStyle := s.Of(flexible, s.Padding(dip0), insetScrollStyle, s.When(func() bool { return detail }, s.Padding(dip10, dip20+scrollTrack, dip16, dip20)))
	ui.Show(func() bool { return len(list.files()) > largeRelease }, func() {
		type entry struct {
			group  string
			header bool
			row    assetmatch.Match
		}
		rows := ui.NewMemoFunc(func() []entry {
			groups := groups.Get()
			out := make([]entry, emptyCount, count()+len(keys))
			for _, key := range keys {
				if len(groups[key]) == emptyCount {
					continue
				}
				out = append(out, entry{group: key, header: true})
				if open := expanded[key]; open != nil && !open.Get() {
					continue
				}
				for _, row := range groups[key] {
					out = append(out, entry{group: key, row: row})
				}
			}
			return out
		}, slices.Equal[[]entry])
		list := ui.List(rows.Get, func(e entry) entry { return e }, func(e entry, _ ui.ListRow) {
			if e.header {
				heading(e.group)
			} else {
				drawAsset(e.group, e.row)
			}
		}).EstimatedRowHeight(dip68).RowStyle(s.Of(s.Padding(dip0, dip0, dip6, dip0), s.Background(s.Transparent), s.Hover(s.Background(s.Transparent)))).Style(listStyle).Hidden(func() bool { return count() == emptyCount })
		verticalScroll(list.TrackScroll(scroll))
	}, func() {
		list := scrollView().Hidden(func() bool { return count() == emptyCount }).Style(listStyle).TrackScroll(scroll)
		list.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(dip6)).Children(func() {
				for _, key := range keys {
					rows := func() []assetmatch.Match { return groups.Get()[key] }
					ui.Show(func() bool { return len(rows()) > emptyCount }, func() {
						heading(key)
						render := func() {
							ui.For(rows, func(row assetmatch.Match) assetmatch.Match { return row }, func(row assetmatch.Match) { drawAsset(key, row) })
						}
						content := func() {
							if detail && key != keyReleaseSuggested {
								ui.Column().Style(s.Width(s.Fill), hairline, s.BorderColor(detailEdge), s.Radius(dip10), s.Overflow(s.Clip)).Children(render)
							} else {
								render()
							}
						}
						if open := expanded[key]; open != nil {
							disclosure(open.Get, s.Gap(dip6), content)
						} else {
							content()
						}
					})
				}
			})
		})
	})
	if detail {
		ui.Show(multi.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Shrink(dip0), s.Padding(dip10, dip16), s.Background(detailBase), hairline, s.BorderColor(detailEdge), s.Radius(dip0, dip0, dip16, dip16)).Children(selection)
		})
	}
}

func (v *desktopShell) assetRow(row assetmatch.Match, source bool, toggle func(), action func(s.Attr)) {
	v.assetItem(row, source, false, nil, toggle, action)
}

func (v *desktopShell) assetItem(row assetmatch.Match, source, detail bool, market *marketAssetActions, toggle func(), action func(s.Attr)) {
	fill, border := pair(hexF6F7FF, hex202635), separatorColor
	button := s.Of(assetSecondary, assetActionStyle)
	icon, ink, bg := iconFolder, s.Palette.TextMuted, panelColor
	switch {
	case row.Recommended:
		fill, border = pair(borderLightHex, navSelectionDarkHex), pair(focusedBorderDarkHex, borderHoverDarkHex)
		icon, ink, bg = iconBox3, white, accentFill
		button = s.Of(primaryStyle, assetActionStyle)
	case source:
		icon = iconCodeSSlash
	case row.Kind == assetmatch.Checksum || row.Kind == assetmatch.Signature:
		icon = iconShieldCheck
	case prefixRelease+row.System == keyReleaseAndroid:
		icon = iconAndroid
	case prefixRelease+row.System == keyReleaseIOS:
		icon = iconApple
	case row.CLI || row.System == systemLinux:
		icon = iconTerminal
	}
	style := s.Of(hairline, s.BorderColor(border), s.Background(fill), s.Padding(dip9, dip10), s.Radius(dip12))
	titleStyle := labelStyle
	if detail {
		style = s.Of(listRowStyle, s.Padding(dip12, dip16))
		bg = insetColor
		titleStyle = s.Of(labelStyle, s.Font(monospaceFont), s.FontSize(fontSize13), s.FontWeight(s.Regular))
		button = s.Of(assetActionStyle, detailAction, s.TextColor(accentText))
		if row.Recommended {
			style = s.Of(hairline, s.BorderColor(pair(detailBlueEdge, borderHoverDarkHex)), s.Background(pair(detailBlueFill, navSelectionDarkHex)), s.Radius(dip10), s.Padding(dip16))
			ink, bg = accentText, s.Transparent
			titleStyle = s.Of(titleStyle, s.FontWeight(s.Semibold))
			button = s.Of(primaryStyle, assetActionStyle, detailFlat, s.Height(dip36), s.Radius(dip6))
		} else if icon == iconFolder {
			icon = iconFileText
		}
	}
	ui.Row().Style(rowStyle, style).Children(func() {
		ui.Box().Style(s.Width(dip32), s.Height(dip32), s.Padding(dip8), s.Radius(dip16), s.When(func() bool { return detail }, s.Radius(dip6)), s.Background(bg)).Children(func() {
			ui.Icon(icons.Must(icon)).Style(s.Width(dip16), s.Height(dip16), s.TextColor(ink))
		})
		ui.Column().Style(flexible, s.Gap(dip4)).Children(func() {
			line(func() {
				ui.Text(func() string {
					if source {
						return fmt.Sprintf(v.tr(keyReleaseSourceFile)(), row.Kind)
					}
					return row.Name
				}).Style(s.MinWidth(dip0), s.Shrink(flexUnit), titleStyle, s.SingleLine(true)).Tooltip(row.Name).OnClick(toggle)
				if row.Preview && row.Program() {
					ui.Text(v.tr(keyReleasePreview)).Style(badgeStyle(s.Palette.Warning, pair(hexFFEFD2, hex513917)))
				}
				if row.Recommended && !detail {
					ui.Text(v.tr(keyReleaseRecommended)).Style(badgeStyle(accentText, pair(hexC8D8FF, hex11264D))).Tooltip(v.tr(keyReleaseRecommendedHint))
				} else if row.Candidate {
					ui.Text(v.tr(keyReleaseUnknownArch)).Style(badgeStyle(s.Palette.Warning, pair(hexFFEFD2, hex513917)))
				}
			})
			integrity := func() {
				status, mark, color := keyReleaseUnverified, iconErrorWarning, pair(hex955300, hexFFBD77)
				digest, origin := row.SHA256(), keyReleaseDigestSource
				if digest == emptyString {
					digest, origin = row.CatalogSHA256, keyMarketDigestSource
				}
				if digest != emptyString {
					status, mark, color = keyTaskSha, iconShieldCheck, s.Palette.TextMuted
				} else if row.Companion != emptyString {
					status, mark, color = keyReleaseCompanion, iconShieldCheck, s.Palette.TextMuted
				}
				shield := ui.Icon(icons.Must(mark)).Style(s.Width(dip14), s.Height(dip14), s.TextColor(color))
				label := ui.Text(func() string {
					if detail && digest != emptyString {
						if !row.Recommended && len(digest) > digestFragment+digestFragment {
							return v.tr(status)() + singleSpace + digest[:digestFragment] + ellipsis + digest[len(digest)-digestFragment:]
						}
						return v.tr(status)() + doubleSpace + digest
					}
					return v.tr(status)()
				}).Style(captionStyle, s.TextColor(color), s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit))
				if digest != emptyString {
					hint := func() string { return v.tr(origin)() + lineBreak + digest }
					shield.Tooltip(hint)
					label.Tooltip(hint)
				} else if row.Companion != emptyString {
					label.Tooltip(row.Companion)
				}
			}
			line(func() {
				ui.Text(func() string {
					if source {
						return v.tr(keyReleaseGenerated)()
					}
					if market != nil {
						return market.files[row.Asset].label(v.language.Get())
					}
					var parts []string
					if row.Size >= emptyBytes {
						parts = append(parts, size(row.Size))
					}
					if row.System != emptyString && row.System != systemOther {
						parts = append(parts, v.tr(prefixRelease+row.System)())
					}
					if row.Arch != emptyString && row.Arch != systemOther {
						parts = append(parts, v.tr(architectureLabelKey(prefixRelease+row.System, prefixRelease+row.Arch))())
					}
					if row.Locale != emptyString {
						parts = append(parts, row.Locale)
					}
					if row.CLI && row.Program() {
						parts = append(parts, v.tr(keyReleaseCli)())
					}
					parts = append(parts, v.tr(prefixRelease+string(row.Kind))())
					if row.LinuxFormat != emptyString {
						parts = append(parts, v.tr(prefixRelease+row.LinuxFormat)())
					}
					if row.AliasOf != emptyString {
						parts = append(parts, fmt.Sprintf(v.tr(keyReleaseAliasOf)(), row.AliasOf))
					}
					if row.Inferred {
						parts = append(parts, v.tr(keyReleaseInferred)())
					}
					return strings.Join(parts, paddedSlash)
				}).Style(captionStyle, s.SingleLine(true), s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
				if market != nil {
					ui.Text(size(row.Size)).Style(captionStyle)
				}
				if !detail || !row.Recommended {
					integrity()
				}
			})
			if detail && row.Recommended {
				line(integrity)
			}
		})
		action(button)
	})
}

const (
	firstPrintableASCII = 32
	hyphenRune          = '-'
	releaseBodyKiB      = 64
)
