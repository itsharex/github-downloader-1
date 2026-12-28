package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

type installStatus string

const (
	installMethod                 = "install"
	installEvent                  = "installation"
	installRead                   = "installState"
	installSettings               = "installSettings"
	installLeave                  = "installLeave"
	permission      installStatus = "permission"
	writingAPK      installStatus = "writing"
	continueAPK     installStatus = "continue"
	confirmingAPK   installStatus = "confirming"
	unknownAPK      installStatus = "unknown"
	failedAPK       installStatus = "failed"
	spaceAPK        installStatus = "space"
	successAPK      installStatus = "success"
	blockedAPK      installStatus = "blocked"
	conflictAPK     installStatus = "conflict"
	canceledAPK     installStatus = "canceled"
	invalidAPK      installStatus = "invalid"
	busyAPK         installStatus = "busy"
	changedAPK      installStatus = "changed"
)

var installLabels = map[installStatus]string{
	permission: labelInstallPermit, writingAPK: labelInstallWriting, continueAPK: labelInstallContinue, confirmingAPK: labelInstallConfirm, unknownAPK: labelInstallUnknown, failedAPK: labelInstallFailed, spaceAPK: labelInstallSpace, successAPK: labelInstallSuccess, blockedAPK: labelInstallBlocked, conflictAPK: labelInstallConflict, canceledAPK: labelInstallCanceled, invalidAPK: labelInstallInvalid, busyAPK: labelInstallBusy, changedAPK: labelInstallChanged,
}

type installResult struct {
	Task   string
	Status installStatus
}

func (p *phone) leaveInstall() {
	if r := p.installation.Get(); r.Task != emptyString {
		go func() { p.failure(mygo.Native(devicePlugin).Call(context.Background(), installLeave, r, nil)) }()
	}
}

const installPermission = "installPermission"

func (p *phone) watchInstall() {
	n := mygo.Native(devicePlugin)
	refreshPermission := func() {
		go func() {
			var granted bool
			err := n.Call(context.Background(), installPermission, nil, &granted)
			mygo.RunOnMain(func() {
				switch {
				case err != nil:
					p.permissionText.Set(labelPermissionUnknown)
				case granted:
					p.permissionText.Set(labelGranted)
				default:
					p.permissionText.Set(labelNotGranted)
				}
			})
		}()
	}
	mygo.App.OnDidBecomeActive(refreshPermission)
	refreshPermission()
	n.On(installEvent, func(data []byte) {
		var r installResult
		if err := json.Unmarshal(data, &r); err != nil {
			p.failure(err)
			return
		}
		mygo.RunOnMain(func() { p.installResult(r) })
	})
	go func() {
		var r installResult
		if err := n.Call(context.Background(), installRead, nil, &r); err != nil {
			p.failure(err)
			return
		}
		mygo.RunOnMain(func() {
			if p.installation.Get().Task == emptyString {
				p.installation.Set(r)
			}
		})
	}()
}

func (p *phone) installResult(r installResult) {
	if p.installation.Get() == r {
		return
	}
	p.installation.Set(r)
	switch r.Status {
	case permission, writingAPK, confirmingAPK, continueAPK, emptyString:
		return
	case successAPK, canceledAPK:
		// Android can report the result while the installer is still in front.
		p.queueToast(ui.Toast{ID: installEvent, Title: p.tr(installLabels[r.Status]), Timeout: iconToastTime})
	default:
		key, known := installLabels[r.Status]
		if !known {
			key = labelInstallUnknown
		}
		p.actionToast(installEvent, p.tr(key))
	}
}

type installLayout uint8

const (
	installFull installLayout = iota
	installCompact
	installDetail
	installLibrary
)

func (p *phone) installButton(ctx context.Context, t downloader.Task, layout installLayout) {
	p.installAction(ctx, t, layout, nil)
}

func (p *phone) installAction(ctx context.Context, t downloader.Task, layout installLayout, missing *ui.Signal[bool]) {
	if t.State != downloader.StateCompleted || t.Media.URI == emptyString || t.FinalSHA256 == emptyString || !assetmatch.StandaloneAPK(github.Asset{Name: t.Media.OriginalName}, t.Resource.Repo, t.Resource.Tag) {
		return
	}
	status := func() installStatus {
		if r := p.installation.Get(); r.Task == t.ID {
			return r.Status
		}
		return emptyString
	}
	disabled := func() bool { s := p.installation.Get().Status; return s == writingAPK || s == confirmingAPK }
	askPermission := ui.NewSignal(false)
	title := func() string {
		switch status() {
		case writingAPK, confirmingAPK, continueAPK:
			return p.tr(installLabels[status()])
		}
		return p.tr(labelInstall)
	}
	invoke := func() {
		if ctx.Err() != nil || disabled() {
			return
		}
		p.clearActionError(installEvent)
		w := p.top[p.tabs.Selected()]
		req := struct {
			Task, Digest string
			Size         int64
			Target       downloader.Publication
		}{t.ID, t.FinalSHA256, t.Resource.Size, t.Media}
		op := installResult{t.ID, writingAPK}
		p.installation.Set(op)
		go func() {
			err := p.app.Downloads.CheckInstall(ctx, t)
			mygo.RunOnMain(func() {
				if ctx.Err() != nil || p.top[p.tabs.Selected()] != w {
					p.installation.Set(installResult{})
					return
				}
				if err != nil {
					switch {
					case errors.Is(err, downloader.ErrMediaMissing):
						if missing != nil {
							missing.Set(true)
						}
						p.installResult(installResult{t.ID, changedAPK})
					case errors.Is(err, downloader.ErrInvalidAPK):
						p.installResult(installResult{t.ID, invalidAPK})
					default:
						p.installation.Set(installResult{})
						p.actionToast(installEvent, p.tr(labelUnclear))
					}
					return
				}
				go func() {
					var r installResult
					if mygo.Native(devicePlugin).Call(ctx, installMethod, req, &r) != nil {
						r = installResult{t.ID, failedAPK}
					}
					mygo.RunOnMain(func() {
						if p.installation.Get() != op {
							return
						}
						// Permission is a prompt for this tap, never a task state
						// to replay when the same APK appears on another page.
						if r.Status == permission {
							p.installation.Set(installResult{})
							if ctx.Err() == nil && p.top[p.tabs.Selected()] == w {
								askPermission.Set(true)
							}
							return
						}
						p.installResult(r)
					})
				}()
			})
		}()
	}
	switch layout {
	case installCompact:
		libraryPill(title, blue, onBlue, gap, invoke).Disabled(disabled)
	case installLibrary:
		libraryPill(title, blueSoft, apkBadgeInk, pad, invoke).Disabled(disabled)
	case installDetail:
		detailPrimary(detailInstallIcon, title).Disabled(disabled).OnClick(invoke)
	case installFull:
		primary(title).Style(s.Width(s.Fill)).Disabled(disabled).OnClick(invoke)
	}
	p.installPermissionDialog(askPermission, func() { p.openSystemSettings(ctx, installSettings) })
}

const (
	permissionIcon     = "shield-user"
	permissionMaxWidth = 420
	permissionShade    = 0.4
	permissionEnter    = 180 * time.Millisecond
	permissionExit     = 140 * time.Millisecond
)

func (p *phone) installPermissionDialog(open *ui.Signal[bool], settings func()) {
	ui.DialogBase(open, func(back, box ui.Element) {
		back.Style(s.Padding(pad), s.Background(s.Hex(inkLight).Alpha(permissionShade)))
		box.Style(s.Width(s.Fill), s.MaxWidth(permissionMaxWidth), s.Radius(pill), s.Padding(pill), s.Background(canvas), s.Gap(pad), s.BorderWidth(hairline), s.BorderColor(rule),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: permissionEnter, Ease: ui.EaseOut}, ExitDuration: permissionExit}), s.Enter(s.Opacity(first)), s.Exit(s.Opacity(first)))
		ui.Row().Style(line).Children(func() {
			ui.Row().Style(s.Width(downloadLogo), s.Height(downloadLogo), s.Radius(pill), s.Background(s.Hex(detailWarningBg)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(icons.Must(permissionIcon)).Style(s.Width(pill), s.Height(pill), s.TextColor(s.Hex(detailWarningInk)))
			})
			ui.Column().Style(flex).Children(func() {
				ui.Text(p.tr(labelPermissionTitle)).Style(detailSectionTitle, s.SingleLine(false))
				ui.Text(p.tr(labelTaskInstallSubtitle)).Style(transferText)
			})
		})
		ui.Text(p.tr(labelInstallPermit)).Style(detailBody)
		ui.Column().Style(s.Width(s.Fill), s.Padding(gap), s.Gap(apkGapXS), s.Background(panel), s.Radius(gap)).Children(func() {
			ui.Text(p.tr(labelTaskInstallPath)).Style(transferText, s.TextColor(ink), s.FontWeight(s.Medium))
			ui.Text(p.tr(labelPermissionPath)).Style(transferText)
		})
		ui.Row().Style(line, s.Wrap(true), s.Justify(s.End), s.Gap(apkGapSM), s.PaddingTop(apkGapXS)).Children(func() {
			ui.Row().Style(pillPress, s.MinHeight(toolSize), s.HitSlopY(smallGap), s.Align(s.Center), s.PaddingX(pad)).Role(ui.RoleButton).Label(p.tr(labelPermitLater)).OnClick(func() { open.Set(false) }).Children(func() {
				ui.Text(p.tr(labelPermitLater)).Style(detailBody, s.FontWeight(s.Medium))
			})
			primary(p.tr(labelInstallSettings)).Style(s.MinHeight(toolSize), s.HitSlopY(smallGap), s.PaddingX(pad), s.FontWeight(s.Semibold)).OnClick(func() { open.Set(false); settings() })
		})
	})
}
