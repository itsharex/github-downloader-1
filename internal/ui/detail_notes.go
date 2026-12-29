package ui

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/lifei6671/github-downloader/internal/github"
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

func (v *desktopShell) searchNotes(tab *ui.Signal[string], id int64, repo string, release func() github.Release) {
	v.detailNotes(appDetail{
		source: introSearch, tab: tab, id: id, repo: repo, release: release,
		version: func() detailVersion {
			r := release()
			return detailVersion{tag: r.Tag, published: r.PublishedAt}
		},
	})
}

func (v *desktopShell) detailNotes(d appDetail) {
	edge, toolbar := s.Of(), detailToolbar
	if d.source == introSearch {
		edge = s.Of(hairline, s.BorderColor(detailEdge))
		toolbar = s.Of(detailToolbar, s.Background(detailBase), edge)
	}
	// Build the Markdown view on first visit and preserve its scroll position across tabs.
	engine := ui.NewSignal(v.prefs.Peek().Translator)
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
			ui.Column().Hidden(func() bool { return d.tab.Get() != keyReleaseNotes }).Style(pageFill, detailPanel, edge).Children(func() {
				ui.Row().Style(rowStyle, toolbar, s.Wrap(true)).Children(func() {
					v.notesHeading(d)
					ui.Row().Style(s.Align(s.Center), s.Gap(dip8)).Children(func() {
						if v.app != nil && v.app.Introductions != nil && (d.id > unsetID || d.source == introSearch) {
							v.notesTranslation(d, id.body, engine, translated, show)
						}
						if d.refreshNotes != nil {
							d.refreshNotes()
						}
					})
				})
				// The native scrollbar overlays its viewport. Reserve a track directly
				// beside the reading column, even when the dialog is wider.
				scrollView().TrackScroll(scroll).Style(flexible, s.Width(s.Fill), s.MaxWidth(detailNotesWidth+dip24+scrollTrack), s.AlignSelf(s.Center), s.Padding(dip24, scrollTrack, dip24, dip24)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(dip10)).Children(func() {
						ui.Show(show.Get, func() { ui.Text(v.tr(keyIntroMachine)).Style(captionStyle, s.TextColor(s.Palette.Success)) })
						renderMarkdownNotes(func() string {
							if show.Get() {
								return translated.Get()
							}
							return id.body
						}, v.openPolicy, func(block *markdown.CodeBlockView) { v.renderNotesCode(block, edge) })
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
				if d.card != nil {
					if c := d.card(); c != nil {
						name = c.Name()
					}
				}
				return strings.Join([]string{name, d.version().tag, v.tr(keyReleaseNotes)()}, singleSpace)
			}).Style(headingStyle, s.MinWidth(dip0), s.Shrink(flexUnit)).TooltipTruncated()
			ui.Text(func() string { return v.releaseKind(d.release()) }).Style(badgeStyle(s.Palette.Success, pair(subMatchLight, subMatchDark)), s.When(func() bool { return d.source != introSearch }, s.BorderWidth(float32(dip0)))).Hidden(func() bool { return d.release().Provider != sourceOfficialAPI })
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

func (v *desktopShell) notesTranslation(d appDetail, body string, engine *ui.Signal[network.Translator], translated *ui.Signal[string], show *ui.Signal[bool]) {
	ready := ui.NewSignal[*introDocument](nil)
	ctx, cancel := context.WithCancel(v.ctx)
	ui.OnCleanup(cancel)
	v.background(func() {
		doc := notesProse(body)
		if len(doc.text) == emptyCount {
			return
		}
		v.post(func() {
			if ctx.Err() == nil {
				ready.Set(doc)
			}
		})
	})
	ui.Show(func() bool { return ready.Get() != nil }, func() {
		v.notesTranslationControls(d, ready.Peek(), engine, translated, show)
	})
}

func (v *desktopShell) notesTranslationControls(d appDetail, doc *introDocument, engine *ui.Signal[network.Translator], translated *ui.Signal[string], show *ui.Signal[bool]) {
	target := readme.Target{ID: d.id, Repo: d.repo}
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
	// A failed refresh can keep the same tag and body while a translation
	// still holds the previous, fresh snapshot.
	ui.Watch(func() bool { return d.release().Fallback }, func(fallback, previous bool) {
		if fallback && !previous {
			stop()
		}
	})
	translate := func() {
		ctx, end := context.WithCancel(v.ctx)
		cancel = end
		busy.Set(true)
		svc, e, release := v.app.Introductions, engine.Peek(), d.release()
		v.background(func() {
			out, err := translateNotes(ctx, svc, target, release, e, doc)
			v.post(func() {
				if ctx.Err() != nil {
					return
				}
				stop()
				if err != nil {
					v.toastError(keyIntroFailed, v.tr(introError(err, keyIntroFailed))())
					return
				}
				if out != emptyString {
					translated.Set(out)
					show.Set(true)
				}
			})
		})
	}
	// The notes panel stays mounted on other tabs. Never start a background
	// translation for a new version until the user actually views its notes.
	attempted := false
	ui.Watch(d.tab.Get, func(tab, _ string) {
		if tab != keyReleaseNotes {
			stop()
		} else if !attempted && v.prefs.Peek().AutoTranslateNotes {
			attempted = true
			translate()
		}
	})
	action := detailHeaderAction
	if d.source == introSearch {
		action = detailAction
	}
	v.translationEngine(engine, d.source != introSearch).Style(action).Disabled(busy.Get)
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
		}).Style(action, s.TextColor(accentText), s.Background(insetColor)).OnClick(func() {
			if translated.Peek() != emptyString {
				show.Set(!show.Peek())
				return
			}
			translate()
		})
	})
}

func translateNotes(ctx context.Context, svc *readme.Service, target readme.Target, release github.Release, engine network.Translator, doc *introDocument) (string, error) {
	result, err := svc.TranslateRelease(ctx, target, release, engine, doc.text)
	if err != nil {
		return emptyString, err
	}
	return renderIntroPieces(doc.pieces, result), nil
}
