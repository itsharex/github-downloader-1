package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

const (
	autoRoundLimit      = 10
	installedMethod     = "installed"
	monitorMethod       = "monitor"
	opportunityEvent    = "opportunity"
	updatesEvent        = "updates"
	alertsMethod        = "alerts"
	requestAlertsMethod = "requestAlerts"
	eligibleMethod      = "eligible"
	packageFormat       = "%s %s (%d)"
)

type devicePackage struct {
	Package, Version string
	Code             int64
}

func (p *phone) installations(ctx context.Context, entries []app.MobileEntry) map[string]devicePackage {
	var tasks []string
	for _, e := range entries {
		if !e.Tracking || e.RepositoryID == first {
			continue
		}
		for _, h := range e.History {
			if h.ContentURI != emptyString && h.AssetID != first {
				tasks = append(tasks, h.TaskID)
			}
		}
	}
	var found map[string]devicePackage
	if len(tasks) > first {
		p.failure(mygo.Native(devicePlugin).Call(ctx, installedMethod, struct{ Tasks []string }{tasks}, &found))
	}
	return found
}

func (p *phone) refreshAlerts(list *libraryList) {
	items := map[string]string{}
	if p.policy.Get().Alerts {
		for _, e := range list.rows {
			if key := e.UpdateKey(time.Now()); key != emptyString {
				items[key] = e.Repo + space + e.Tag
			}
		}
	}
	args := struct {
		Title string
		Items map[string]string
	}{p.tr(labelAlerts), items}
	p.post(func() {
		var key string
		p.failure(mygo.Native(devicePlugin).Call(context.Background(), alertsMethod, args, &key))
		if key != emptyString {
			mygo.RunOnMain(func() {
				if !p.policy.Get().Alerts {
					return
				}
				for _, e := range p.shelf.Get().rows {
					if e.UpdateKey(time.Now()) == key {
						if p.tabs.Selected() != libraryTab {
							p.selectTab(libraryTab)
						}
						p.manage(e)
						return
					}
				}
			})
		}
	})
}
func (m *marketList) choice(id int64) *app.CatalogChoice {
	for _, e := range m.entries {
		if e.project.id == id {
			return e.project.choice
		}
	}
	return nil
}

func (p *phone) mobileControls(ctx context.Context, e *app.MobileEntry, change func(func() error), busy *ui.Signal[bool]) {
	db := p.app.Store
	if e.Rule.Learned == emptyString {
		return
	}
	var matched string
	for _, h := range e.History {
		if h.TaskID == e.Rule.Learned {
			matched = h.OriginalName
			break
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS), s.PaddingY(gap)).Children(func() {
		ui.Text(p.tr(labelLearned)+space+apkArchitecture(p.lang.Get(), e.Rule.Arch)).Style(detailBody, s.TextColor(ink))
		ui.Text(matched).Style(apkMetadata).TruncateMiddle()
	})
	divider()
	p.detailRow(detailRefreshIcon, labelForgetRule, emptyString, nil, func() { change(func() error { return db.ForgetMobile(ctx, e.RepositoryID, e.Rule) }) }).Disabled(busy.Get)
	if e.Rule.Authorization != emptyString {
		p.detailRow(iconDownloads, labelUnsubscribe, emptyString, nil, func() { change(func() error { return db.SubscribeMobile(ctx, e.RepositoryID, e.Rule, false) }) }).Disabled(busy.Get)
		return
	}
	confirm := ui.NewSignal(false)
	p.detailRow(iconDownloads, labelSubscribe, chevron, nil, func() { confirm.Set(true) }).Disabled(busy.Get)
	ui.Show(confirm.Get, func() {
		scope := labelScopeStable
		if p.app.Preferences().Library.IncludePrereleases {
			scope = labelScopeMixed
		}
		ui.Column().Style(card).Children(func() {
			ui.Text(e.Repo + space + p.tr(scope)).Style(heading)
			ui.Text(matched)
			ui.Text(e.Rule.Arch).Style(muted)
			ui.Text(p.tr(labelBeginLatest)).Style(muted)
			p.confirm(func() { confirm.Set(false) }, func() { change(func() error { return db.SubscribeMobile(ctx, e.RepositoryID, e.Rule, true) }) })
		})
	})
}

func eligible(ctx context.Context) bool {
	var ok bool
	return mygo.Native(devicePlugin).Call(ctx, eligibleMethod, nil, &ok) == nil && ok
}

func (p *phone) submitPlan(ctx context.Context, plan app.MobilePlan, policy store.MobilePolicy) error {
	done := make(chan error, one)
	p.post(func() {
		if ctx.Err() != nil {
			done <- ctx.Err()
			return
		}
		done <- p.app.SubmitMobile(ctx, plan, policy, func(s downloader.Selection) error {
			if policy.Automatic && !eligible(ctx) {
				return context.Canceled
			}
			return p.controller.Start(context.Background(), s, policy.Automatic || p.savedMobile.WiFi)
		})
	})
	return <-done
}

// One foreground pass; no polling service and no UIDT for unattended work.
func (p *phone) runAutomatic() {
	policy := p.policy.Get()
	if !policy.Automatic || p.automatic || p.checking.Get() || !p.foreground || p.cancelMarket != nil && p.nextMaintenance.IsZero() {
		return
	}
	p.automatic = true
	catalog := p.catalog.Get()
	go func() {
		defer mygo.RunOnMain(func() { p.automatic = false })
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if !eligible(ctx) {
			return
		}
		rows, err := p.app.MobileSubscriptionUpdates(ctx, p.target())
		if err != nil {
			p.failure(err)
			return
		}
		ctx, allowance := network.WithMetadataAllowance(ctx, autoRoundLimit)
		for _, e := range rows {
			if allowance.Remaining() < app.MobileCheckMinSends || !eligible(ctx) {
				return
			}
			e.Target = p.target()
			e.Target.Mixed = p.app.Preferences().Library.IncludePrereleases
			plan, err := p.app.PlanMobile(ctx, e, true, catalog.choice(e.RepositoryID))
			if err != nil {
				continue
			}
			if err = p.submitPlan(ctx, plan, policy); err != nil && !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, context.Canceled) {
				p.failure(err)
			}
			return
		}
	}()
}

type batchRow struct {
	entry    *app.MobileEntry
	plan     app.MobilePlan
	selected *ui.Signal[bool]
	status   *ui.Signal[string]
}

func batchStatus(err error) string {
	switch {
	case err == nil:
		return labelQueued
	case errors.Is(err, context.Canceled):
		return labelUnprocessed
	case errors.Is(err, app.ErrMobileSkip):
		return labelSkipped
	case errors.Is(err, app.ErrSelectAsset), errors.Is(err, sql.ErrNoRows), errors.Is(err, app.ErrMarketDisabled), errors.Is(err, downloader.ErrAssetChanged):
		return labelReselect
	default:
		return labelFailed
	}
}
func (p *phone) batch(entries []*app.MobileEntry) {
	p.interruptCheck()
	catalog := p.catalog.Get()
	p.push(p.tr(labelBatch), func(ctx context.Context, _ *mygo.Window) {
		var rows []*batchRow
		ready, finished := ui.NewSignal(false), ui.NewSignal(false)
		for _, e := range entries {
			row := &batchRow{entry: e, selected: ui.NewSignal(false), status: ui.NewSignal(labelUnprocessed)}
			rows = append(rows, row)
			ui.Column().Style(card).Children(func() {
				ui.Text(e.Repo + space + e.Tag).Style(appName)
				ui.Text(func() string {
					if row.status.Get() == labelChooseApps {
						return row.plan.File.Name
					}
					if row.status.Get() == labelFailed {
						return emptyString
					}
					return p.tr(row.status.Get())
				}).ContentTransition(resultChange).Style(muted)
				ui.Show(func() bool { return row.status.Get() == labelChooseApps && !finished.Get() }, func() {
					selectionRow(row.selected, p.tr(labelGet), func() bool { return !ready.Get() })
				})
			})
		}
		go func() {
			var previewErr error
			for _, r := range rows {
				if ctx.Err() != nil {
					return
				}
				req, cancel := context.WithTimeout(ctx, timeout)
				plan, err := p.app.PlanMobile(req, *r.entry, false, catalog.choice(r.entry.RepositoryID))
				cancel()
				if previewErr == nil && batchStatus(err) == labelFailed {
					previewErr = err
				}
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						r.status.Set(batchStatus(err))
					} else {
						r.plan = plan
						r.status.Set(labelChooseApps)
						r.selected.Set(true)
					}
				})
			}
			mygo.RunOnMain(func() {
				if ctx.Err() != nil {
					return
				}
				ready.Set(true)
				if previewErr != nil {
					p.actionError(p.failureMessage(previewErr, labelBatchPreviewFailed))
				}
			})
		}()
		selected := func() []*batchRow {
			var out []*batchRow
			for _, r := range rows {
				if r.selected.Get() && r.status.Get() == labelChooseApps {
					out = append(out, r)
				}
			}
			return out
		}
		showLoading(func() bool { return !ready.Get() })
		retry := func() []*app.MobileEntry {
			var out []*app.MobileEntry
			for _, r := range rows {
				if r.status.Get() == labelFailed || r.status.Get() == labelUnprocessed {
					for _, e := range p.shelf.Get().rows {
						if e.ID == r.entry.ID && e.AddedAt == r.entry.AddedAt {
							out = append(out, e)
							break
						}
					}
				}
			}
			return out
		}
		ui.Show(func() bool { return ready.Get() && len(retry()) > first }, func() {
			button(p.tr(labelRepreview)).Style(sectionEntrance(first)).OnClick(func() { p.batch(retry()) })
		})
		ui.Show(func() bool { return !finished.Get() }, func() {
			primary(p.tr(labelStart)).Disabled(func() bool { return !ready.Get() || len(selected()) == first }).OnClick(func() {
				if !ready.Get() || finished.Get() {
					return
				}
				locked := selected()
				if len(locked) == first {
					return
				}

				ready.Set(false)
				finished.Set(true)
				for _, r := range rows {
					if r.status.Get() == labelChooseApps {
						if r.selected.Get() {
							r.status.Set(labelUnprocessed)
						} else {
							r.status.Set(labelSkipped)
						}
					}
				}
				go func() {
					failed := false
					for _, r := range locked {
						if ctx.Err() != nil {
							return
						}
						req, cancel := context.WithTimeout(ctx, timeout)
						fresh, err := p.app.PlanMobile(req, *r.entry, false, catalog.choice(r.entry.RepositoryID))
						if err == nil && (fresh.File.Name != r.plan.File.Name || fresh.File.URL != r.plan.File.URL || fresh.File.Size != r.plan.File.Size || fresh.File.UpdatedAt != r.plan.File.UpdatedAt || fresh.File.SHA256() != r.plan.File.SHA256() || fresh.Account != r.plan.Account) {
							err = app.ErrSelectAsset
						}
						if err == nil {
							err = p.submitPlan(req, fresh, store.MobilePolicy{})
						}
						cancel()
						if err != nil && ctx.Err() == nil {
							failed = true
						}
						mygo.RunOnMain(func() {
							if ctx.Err() == nil {
								r.status.Set(batchStatus(err))
							}
						})
					}
					mygo.RunOnMain(func() {
						if ctx.Err() != nil {
							return
						}
						ready.Set(true)
						if failed {
							p.actionError(p.tr(labelBatchFailed))
						}
					})
				}()
			})
		})
	})
}

func (p *phone) setPolicy(policy store.MobilePolicy) {
	p.policy.Set(policy)
	p.post(func() {
		p.failure(mygo.Native(devicePlugin).Call(context.Background(), monitorMethod, struct{ Enabled bool }{policy.Automatic}, nil))
	})
}
