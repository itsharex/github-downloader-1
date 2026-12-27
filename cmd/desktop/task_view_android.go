package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/downloader"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/ui/icons"
)

// docs/design/android/downloads/task-detail-light.html
const (
	taskNeutralLight     = "#F0F2F6"
	taskExpandIcon       = "arrow-down-s"
	taskOfficial         = "official"
	taskRecovery         = "task_recovery"
	taskCertificate      = "check_certificate"
	taskRelay            = "task_relay"
	taskRemoved          = "relay_removed"
	taskEnter            = 220 * time.Millisecond
	taskExit             = 180 * time.Millisecond
	taskExpandedRotation = 180
)

var taskNeutral = s.LightDark(s.Hex(taskNeutralLight), s.Hex(ruleDark))

func taskButton[V ui.StringValue, I ui.SVGValue](title V, icon I, bg, fg s.Color) ui.Element {
	return ui.Row().Style(flex, s.Gap(apkGapXS), s.PaddingX(apkGapSM), s.PaddingY(apkGapSM), s.MinHeight(toolSize), s.Radius(pill), s.Background(bg), s.HitSlopY(smallGap), s.Align(s.Center), s.Justify(s.Center)).Role(ui.RoleButton).Label(title).Children(func() {
		ui.Icon(icon).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(fg))
		ui.Text(title).Style(s.Shrink(one), scaledFont(bodySize), s.LineHeight(apkLabelLine), s.FontWeight(s.Medium), s.TextColor(fg))
	})
}

func (p *phone) taskProblem(r transferRow, compact bool) string {
	t := r.task
	switch {
	case t.IntegrityFailure():
		return p.tr(labelBadDigest)
	case t.Error == downloader.ReasonCertificate:
		return p.tr(taskCertificate)
	case t.Error == network.ErrNoRange.Error():
		return p.tr(labelNoRange)
	case t.Error == downloader.ReasonPrivateCopy:
		return p.tr(labelDamaged)
	case t.Error == downloader.ReasonSpace || t.Error == downloader.ErrDiskSpace.Error():
		return p.tr(labelSpace)
	case t.Media.Intent || t.Media.Review:
		return p.tr(labelCheckAgain)
	case t.State == downloader.StateUnknown:
		return p.tr(labelUnknown)
	case r.stage() == transferSaveFailed:
		return p.tr(labelSave)
	case t.Error == downloader.ReasonNetwork || t.Error == downloader.ReasonDNS || t.Error == io.ErrUnexpectedEOF.Error() || t.Error == context.DeadlineExceeded.Error():
		if compact {
			return p.tr(labelTaskRetryHint)
		}
		return p.tr(labelNetError)
	}
	if compact {
		return p.tr(labelTaskCheckHint)
	}
	return p.tr(taskRecovery)
}

func (p *phone) taskHeader(row *ui.Signal[transferRow]) {
	t := row.Get().task
	app := ui.NewMemo(func() project { return p.taskProject(t) })
	ui.Row().Style(line).Children(func() {
		ui.Image(func() ui.ImageSource { return app.Get().icon }).Style(s.Width(logoSize), s.Height(logoSize), s.Radius(gap))
		ui.Column().Style(flex, s.Gap(apkGapXS)).Children(func() {
			ui.Text(func() string { return strings.TrimSpace(app.Get().name + historySpacing + t.Resource.Tag) }).Style(detailSectionTitle)
			ui.Text(func() string { return fileName(row.Get().task) }).Style(apkMetadata, s.SingleLine(false))
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapSM)).Children(func() {
		ui.Row().Style(line, s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string {
				r := row.Get()
				if r.stage() == transferWaiting && r.ticket.WiFi {
					return p.tr(labelTaskWaitWifi)
				}
				return p.tr(transferTitles[r.stage()])
			}).Style(transferText, s.FontWeight(s.Medium), s.TextColor(func() s.Color { return row.Get().stage().color() }))
			ui.Text(func() string {
				r := row.Get()
				if r.stage() != transferRunning {
					return r.percent()
				}
				return strings.TrimSpace(r.percent() + historySpacing + p.taskRate(r))
			}).Style(apkMetadata, s.TextColor(ink))
		})
		taskProgress(row, apkGapSM)
		ui.Row().Style(line, s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf(p.tr(labelTaskReceived), p.attachmentSize(row.Get().received())) }).Style(apkMetadata)
			ui.Show(func() bool { return row.Get().task.Resource.Size > first }, func() {
				ui.Text(func() string {
					return fmt.Sprintf(p.tr(labelTaskTotal), p.attachmentSize(row.Get().task.Resource.Size))
				}).Style(apkMetadata)
			})
		})
		ui.Show(func() bool {
			r := row.Get()
			stage := r.stage()
			return stage == transferFailed || stage == transferSaveFailed || stage == transferReview || stage == transferUnknown
		}, func() {
			ui.Text(func() string { return p.taskProblem(row.Get(), false) }).Style(transferText, s.TextColor(transferRed))
		})
	})
}
func (p *phone) taskSource(source string) string {
	if source == taskOfficial {
		return p.tr(taskOfficial)
	}
	if network.IsCustomRelay(source) {
		for _, choice := range p.app.Preferences().Relays {
			if choice.ID == source {
				return fmt.Sprintf(p.tr(taskRelay), choice.Name)
			}
		}
		return fmt.Sprintf(p.tr(taskRelay), p.tr(taskRemoved))
	}
	if name := network.RelayName(source); name != emptyString {
		return fmt.Sprintf(p.tr(taskRelay), name)
	}
	return p.tr(labelUndetermined)
}

func (p *phone) taskInformation(row *ui.Signal[transferRow]) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		divider()
		ui.Row().Style(line, s.Wrap(true), s.Justify(s.SpaceBetween), s.PaddingY(gap)).Children(func() {
			ui.Text(p.tr(labelIntegrity)).Style(detailBody)
			ui.Text(func() string {
				t := row.Get().task
				switch {
				case t.IntegrityFailure():
					return p.tr(labelBadDigest)
				case t.Verified():
					return p.tr(labelDone)
				case t.CatalogVerified():
					return p.tr(labelTaskCatalogVerified)
				case t.State == downloader.StateCompleted || t.Resource.SHA256 == emptyString && t.ExpectedSHA256 == emptyString:
					return p.tr(labelTaskUnverified)
				default:
					return p.tr(labelTaskVerifyLater)
				}
			}).Style(transferText, s.TextColor(ink), s.FontWeight(s.Medium))
		})
		divider()
		ui.Column().Style(s.Width(s.Fill), s.PaddingY(gap), s.Gap(apkGapXS)).Children(func() {
			ui.Text(p.tr(labelTaskFolder)).Style(detailBody)
			ui.Text(p.tr(labelTaskPath)).Style(transferText, s.TextColor(ink))
		})
		divider()
	})
	expanded := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Radius(pad), s.Background(panel)).Children(func() {
		ui.Row().Style(line, s.PaddingX(pad), s.PaddingY(gap), s.HitSlopY(detailButtonSlop)).Role(ui.RoleButton).Label(p.tr(labelSources)).OnClick(func() { expanded.Set(!expanded.Get()) }).Children(func() {
			ui.Text(p.tr(labelSources)).Style(detailBody, flex, s.TextColor(ink), s.FontWeight(s.Semibold))
			ui.Icon(icons.Must(taskExpandIcon)).Style(s.Width(titleSize), s.Height(titleSize), s.TextColor(secondary), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: taskEnter, Ease: ui.EaseOut}}), s.Dynamic(func() s.Attr {
				if expanded.Get() {
					return s.Rotate(taskExpandedRotation)
				}
				return s.Rotate(first)
			}))
		})
		ui.Show(expanded.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.PaddingX(pad), s.PaddingBottom(pad), s.Gap(gap), s.Shrink(first), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: taskEnter, Ease: ui.EaseOut}, ExitDuration: taskExit}), s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true))).Children(func() {
				divider()
				ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
					ui.Text(p.tr(labelTaskChannel)).Style(transferText)
					ui.Text(func() string { return p.taskSource(row.Get().task.Source) }).Style(transferText, s.TextColor(ink))
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
					ui.Text(p.tr(labelTaskRelease)).Style(transferText)
					ui.Text(func() string { return row.Get().task.Resource.URL }).Style(apkMetadata, s.SingleLine(false))
				})
				ui.Show(func() bool { return row.Get().done() && row.Get().task.FinalSHA256 != emptyString }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(apkGapXS)).Children(func() {
						ui.Text(p.tr(labelTaskHash)).Style(transferText)
						ui.Text(func() string { return row.Get().task.FinalSHA256 }).Style(apkMetadata, s.SingleLine(false))
					})
				})
			})
		})
	})
}
