package ui

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/readme"
)

const (
	detailNotesWidth = 764
	keyNotesLink     = "notes_link"
)

// Keep the author's Markdown, including code and link destinations. Only the
// prose goes to the translator. renderIntroPieces escapes the returned text.
func notesProse(body string) *introDocument {
	doc := parser.Parse(body)
	src := doc.Source()
	d := &introDocument{}
	cursor := firstIndex
	for i := singleItem; i < doc.Len(); i++ {
		items := doc.Inlines(i)
		for j := firstIndex; j < len(items); j++ {
			in := items[j]
			if in.Kind == parser.Image || in.Kind == parser.Link && in.Auto {
				j = in.Next - singleItem
				continue
			}
			if in.Kind != parser.Text || in.Start < cursor || in.End > len(src) || in.End < in.Start {
				continue
			}
			d.raw(src[cursor:in.Start])
			d.words(in.Text)
			cursor = in.End
		}
	}
	d.raw(src[cursor:])
	return d
}

func (v *desktopShell) detailNotes(d appDetail) {
	// Build the Markdown view on first visit and preserve its scroll position across tabs.
	visited := ui.NewSignal(false)
	ui.Watch(d.tab.Get, func(tab, _ string) {
		if tab == keyReleaseNotes {
			visited.Set(true)
		}
	})
	ui.Show(func() bool {
		return visited.Get() && d.version().tag != emptyString && strings.TrimSpace(d.release().Body) != emptyString
	}, func() {
		type edition struct {
			tag, body  string
			generation uint64
		}
		ui.DynamicOn(func() edition {
			r := d.release()
			id := edition{tag: r.Tag, body: r.Body}
			if v.account.state != nil {
				id.generation = v.account.state.Get().Generation
			}
			return id
		}, func(id edition) {
			translated := ui.NewSignal(emptyString)
			show := ui.NewSignal(false)
			scroll := ui.NewScrollState()
			ui.Watch(show.Get, func(_, _ bool) { scroll.ScrollTo(dip0, dip0) })
			ui.Column().Hidden(func() bool { return d.tab.Get() != keyReleaseNotes }).Style(pageFill, detailPanel).Children(func() {
				ui.Row().Style(rowStyle, detailToolbar, s.Wrap(true)).Children(func() {
					v.notesHeading(d)
					ui.Row().Style(s.Align(s.Center), s.Gap(dip8)).Children(func() {
						if v.app != nil && v.app.Introductions != nil && d.id > unsetID {
							v.notesTranslation(readme.Target{ID: d.id, Repo: d.repo}, id.body, translated, show)
						}
						d.refreshNotes()
					})
				})
				// The native scrollbar overlays its viewport. Reserve a track directly
				// beside the reading column, even when the dialog is wider.
				scrollView().TrackScroll(scroll).Style(flexible, s.Width(s.Fill), s.MaxWidth(detailNotesWidth+dip24+scrollTrack), s.AlignSelf(s.Center), s.Padding(dip24, scrollTrack, dip24, dip24)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(dip10)).Children(func() {
						ui.Show(show.Get, func() { ui.Text(v.tr(keyIntroMachine)).Style(captionStyle, s.TextColor(s.Palette.Success)) })
						v.markdownNotes(func() string {
							if show.Get() {
								return translated.Get()
							}
							return id.body
						})
					})
				})
			})
		})
	})
}

func (v *desktopShell) notesHeading(d appDetail) {
	ui.Column().Style(flexible, s.MinWidth(dip260), s.Gap(dip6)).Children(func() {
		line(func() {
			ui.Text(func() string {
				name := d.repo
				if c := d.card(); c != nil {
					name = c.Name()
				}
				return strings.Join([]string{name, d.version().tag, v.tr(keyReleaseNotes)()}, singleSpace)
			}).Style(headingStyle, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
			ui.Text(func() string { return v.releaseKind(d.release()) }).Style(badgeStyle(s.Palette.Success, pair(subMatchLight, subMatchDark))).Hidden(func() bool { return d.release().Provider != sourceOfficialAPI })
			ui.Text(func() string {
				if at := d.version().published; !at.IsZero() {
					return date(at)
				}
				return emptyString
			}).Style(captionStyle, s.SingleLine(true))
		})
		line(func() {
			ui.Text(func() string {
				r := d.release()
				if r.Provider == emptyString && d.source == introMarket {
					return v.tr(keyMarketSnapshot)()
				}
				return v.releaseSource(r)
			}).Style(captionStyle, s.SingleLine(true), s.Shrink(flexUnit), s.MinWidth(dip0)).TooltipTruncated()
			ui.Show(func() bool { return releaseURL(d.release()) != emptyString }, func() {
				v.ioAction(iconExternalLink, v.tr(keyNotesLink), func() { v.openPolicy(releaseURL(d.release())) }).Style(quietButtonStyle, captionStyle, s.Padding(dip0), s.Height(dip20), s.Gap(dip4), s.Reverse(true), s.TextColor(accentText))
			})
		})
	})
}

func (v *desktopShell) notesTranslation(target readme.Target, body string, translated *ui.Signal[string], show *ui.Signal[bool]) {
	engine := ui.NewSignal(defaultTranslator)
	busy := ui.NewSignal(false)
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		busy.Set(false)
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Watch(engine.Get, func(_, _ network.Translator) { stop(); show.Set(false); translated.Set(emptyString) })
	v.translationEngine(engine).Style(detailAction).Disabled(busy.Get)
	ui.Show(busy.Get, func() { v.translationCancel(stop, nil) }, func() {
		ui.Button(func() string {
			switch {
			case show.Get():
				return v.tr(keyIntroOriginal)()
			case translated.Get() != emptyString:
				return v.tr(keyIntroTranslation)()
			default:
				return v.tr(keyIntroTranslate)()
			}
		}).Style(detailAction, s.TextColor(accentText), s.Background(insetColor)).OnClick(func() {
			if translated.Peek() != emptyString {
				show.Set(!show.Peek())
				return
			}
			ctx, end := context.WithCancel(v.ctx)
			cancel = end
			busy.Set(true)
			svc, e := v.app.Introductions, engine.Peek()
			v.background(func() {
				out, err := translateNotes(ctx, svc, target, e, body)
				v.post(func() {
					if ctx.Err() != nil {
						return
					}
					stop()
					if err != nil {
						v.toastError(keyIntroFailed, v.tr(introError(err, keyIntroFailed))())
						return
					}
					translated.Set(out)
					show.Set(true)
				})
			})
		})
	})
}

func translateNotes(ctx context.Context, svc *readme.Service, target readme.Target, engine network.Translator, body string) (string, error) {
	doc := notesProse(body)
	result, err := svc.TranslateRelease(ctx, target, engine, doc.text)
	if err != nil {
		return emptyString, err
	}
	return renderIntroPieces(doc.pieces, result), nil
}
