package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/library"
)

const vaultMethod = "vault"

func vaultCall(op auth.VaultOp, key string, data []byte) ([]byte, error) {
	var result []byte
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := mygo.Native(devicePlugin).Call(ctx, vaultMethod, struct {
		Op   auth.VaultOp
		Key  string
		Data []byte
	}{op, key, data}, &result)
	return result, err
}
func (p *phone) account() {
	p.push(p.tr(labelAccount), func(ctx context.Context, w *mygo.Window) {
		a := p.app.Account
		state := ui.NewSignal(a.Snapshot())
		if state.Peek().Status == auth.StorageError {
			p.actionError(p.tr(labelSecureError))
		}
		busy := ui.NewSignal(false)
		lang := p.lang.Get()
		w.OnClosed(a.Cancel)
		run := func(fn func() error) {
			if busy.Get() {
				return
			}
			p.interruptCheck()
			busy.Set(true)

			go func() {
				generation := a.Snapshot().Generation
				err := fn()
				if generation != a.Snapshot().Generation {
					p.app.ClearProjectSearch()
				}
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					busy.Set(false)
					state.Set(a.Snapshot())
					p.reloadLibrary()
					if err != nil && !errors.Is(err, auth.ErrSwitch) && !errors.Is(err, context.Canceled) {
						p.actionError(p.problem(err))
					}
				})
			}()
		}
		ui.Column().Style(card).Children(func() {
			ui.Text(func() string {
				v := state.Get()
				switch v.Status {
				case auth.Unconfigured:
					return p.tr(labelAnonymous)
				case auth.ReauthRequired:
					return p.tr(labelReauth)
				case auth.StorageError:
					return p.tr(labelAnonymous)
				}
				return v.Login
			})
			if state.Get().Status != auth.Unconfigured {
				ui.Show(busy.Get, func() { button(p.tr(labelCancelLogin)).OnClick(a.Cancel) }, func() {
					ui.Show(func() bool { return state.Get().PendingLogin != emptyString }, func() {
						ui.Text(func() string { return p.tr(labelSwitchAccount) + space + state.Get().PendingLogin })
						p.confirm(func() { a.Cancel(); state.Set(a.Snapshot()) }, func() { run(func() error { return a.Accept(ctx, false) }) })
					}, func() {
						primary(p.tr(labelConnect)).OnClick(func() { run(func() error { return a.Connect(ctx, lang, mygo.Shell.OpenExternal) }) })
					})
					ui.Show(func() bool { return state.Get().ID != first }, func() {
						button(p.tr(labelRevoke)).OnClick(func() { run(func() error { return a.Manage(mygo.Shell.OpenExternal) }) })
						button(p.tr(labelDisconnect)).OnClick(func() { run(func() error { return a.Disconnect(ctx) }) })
					})
				})
			}
		})

		ui.Show(func() bool { return state.Get().Active }, func() { button(p.tr(labelMyStars)).Disabled(busy.Get).OnClick(func() { p.stars(emptyString, true) }) })
		user := ui.NewSignal(emptyString)
		ui.TextInput(user).Capitalize(ui.CapitalizeNone).Autocorrect(false).Label(p.tr(labelPublicName)).Placeholder(p.tr(labelPublicName)).Style(s.Width(s.Fill), s.MinHeight(touch))
		primary(p.tr(labelStars)).Disabled(func() bool { return busy.Get() || strings.TrimSpace(user.Get()) == emptyString }).OnClick(func() {
			name, err := github.StarUser(user.Get())
			if err != nil {
				p.actionError(p.tr(labelStarInvalid))
				return
			}
			p.stars(name, false)
		})
	})
}

type starChoice struct {
	row      library.StarRow
	selected *ui.Signal[bool]
}

func (p *phone) stars(user string, mine bool) {
	p.pushList(p.tr(labelStars), func(ctx context.Context, scroll, content ui.Element) {
		var preview *library.StarPreview
		summary, busy, more, done := ui.NewSignal(emptyString), ui.NewSignal(false), ui.NewSignal(true), ui.NewSignal(false)
		rows := ui.NewSignalFunc([]*starChoice{}, nil)
		failed := ui.NewSignal(false)
		refreshing := ui.NewSignal(false)
		loading := func() bool { return busy.Get() || refreshing.Get() }
		load := func(refresh bool) {
			if busy.Get() || done.Get() || ctx.Err() != nil {
				if refresh {
					refreshing.Set(false)
				}
				return
			}
			var selected map[int64]bool
			if refresh {
				selected = make(map[int64]bool)
				for _, c := range rows.Get() {
					if c.selected.Get() {
						selected[c.row.ID] = true
					}
				}
			} else {
				if refreshing.Get() || !more.Get() {
					return
				}
				busy.Set(true)
				failed.Set(false)
			}
			current := preview
			go func() {
				req, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				var err error
				var items []library.StarRow
				var next bool
				if refresh && current != nil {
					current, items, next, err = current.Refresh(req, selected)
				} else {
					if current == nil {
						current, err = p.app.PreviewStars(req, user, mine)
					}
					if err == nil {
						items, next, err = current.Next(req)
					}
				}
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if refresh {
						defer refreshing.Set(false)
					} else {
						defer busy.Set(false)
					}
					list := rows.Get()
					// Next can return validated rows with a pagination error.
					// A pull, in contrast, only replaces the entire preview on success.
					if !refresh || err == nil {
						preview = current
						if refresh {
							list = nil
						}
						for _, r := range items {
							checked := selected[r.ID] && !r.Existing && !r.Conflict
							list = append(list, &starChoice{r, ui.NewSignal(checked)})
						}
						rows.Set(list)
					}
					if err == nil {
						failed.Set(false)
						more.Set(next)
						return
					}
					message := p.problem(err)
					if refresh {
						message = p.loadProblem(err, labelChanged, labelRefreshFail)
					} else if len(list) > first {
						message = p.loadProblem(err, labelChanged, labelPageFail)
					}
					switch {
					case errors.Is(err, github.ErrStarLimit):
						if !refresh {
							more.Set(false)
						}
						message = p.tr(labelStarLimit)
					case errors.Is(err, github.ErrStarUser):
						message = p.tr(labelStarInvalid)
					case errors.Is(err, auth.ErrChanged), errors.Is(err, auth.ErrReconnect):
						message = p.tr(labelStarChanged)
					default:
						failed.Set(true)
					}
					p.actionError(message)
				})
			}()
		}
		read := func() { load(false) }
		scroll.PullToRefresh(refreshing, func() { load(true) })
		watchPageEnd(scroll, content, read)
		ids := func() []int64 {
			var out []int64
			for _, c := range rows.Get() {
				if c.selected.Get() {
					out = append(out, c.row.ID)
				}
			}
			return out
		}
		ui.Show(done.Get, func() { ui.Text(summary.Get).Style(muted, sectionEntrance(first)) })
		ui.Show(func() bool { return !more.Get() && len(rows.Get()) == first }, func() { ui.Text(p.tr(labelEmpty)).Style(muted) })
		ui.Show(func() bool { return !done.Get() }, func() {
			primary(p.tr(labelImport)).Disabled(func() bool { return loading() || len(ids()) == first }).OnClick(func() {
				chosen := ids()
				busy.Set(true)
				go func() {
					result, err := p.app.ImportStars(ctx, preview, chosen, first)
					mygo.RunOnMain(func() {
						p.reloadLibrary()
						if ctx.Err() != nil {
							return
						}
						busy.Set(false)
						text := fmt.Sprintf(p.tr(labelImportResult), result.Added, result.Skipped, result.Conflicts, result.Failed, result.Canceled)
						if err != nil {
							p.actionError(p.problem(err))
						}
						if err == nil && (result.Failed > first || result.Conflicts > first) {
							p.actionError(text)
						}
						if result.Added == first && (err != nil || result.Failed > first || result.Conflicts > first) {
							return
						}
						summary.Set(fmt.Sprintf(p.tr(labelImportedCount), result.Added))
						done.Set(true)
					})
				}()
			})
			ui.For(rows.Get, func(c *starChoice) int64 { return c.row.ID }, func(c *starChoice) {
				selectionRow(c.selected, c.row.Name, func() bool { return loading() || c.row.Existing || c.row.Conflict })
			})
			pageLoading(busy, more, func() bool { return len(rows.Get()) > first })
			ui.Show(func() bool { return failed.Get() && !loading() && len(rows.Get()) == first }, func() {
				button(p.tr(labelRetryLoad)).OnClick(read)
			})
		})
		read()
	})
}
