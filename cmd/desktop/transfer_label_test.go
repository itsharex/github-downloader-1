package main

import (
	"slices"
	"testing"
	"time"

	"github.com/lifei6671/github-downloader/internal/downloader"
	mt "github.com/lifei6671/github-downloader/internal/mobiletransfer"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	taskNewExecution       = "new-execution"
	taskSampleCommitted    = 12
	taskSampleTransferred  = 40
	taskSamplePercent      = "40%"
	taskSampleRoundingSize = 81
	taskSampleRounded      = "15%"
	taskSampleLargeSize    = 1024
	taskSampleAlmost       = "99%"
	taskSampleFull         = "100%"
	taskSampleNow          = "2026-12-26T00:04:00+08:00"
	taskSampleJust         = "刚刚下载"
	taskSampleToday        = "今天 00:02"
	taskSampleYesterday    = "昨天 23:04"
	taskSampleOld          = "2026-12-24"
	taskSampleMinutes      = 2
	taskSampleDays         = 2
)

func TestMobileTLSFeedback(t *testing.T) {
	for reason, want := range map[network.TLSFailure]string{
		network.TLSTimeout:     string(network.TLSTimeout),
		network.TLSInterrupted: string(network.TLSInterrupted),
		network.TLSAuthority:   taskCertificate,
		network.TLSHandshake:   labelNetError,
		downloader.ReasonFile:  emptyString,
	} {
		if got := mobileTLSLabel(reason); got != want {
			t.Errorf("%s: got %q, want %q", reason, got, want)
		}
	}
}

func TestTransferStages(t *testing.T) {
	job := mt.Ticket{Job: one}
	for _, tc := range []struct {
		state  string
		ticket mt.Ticket
		action mt.Action
		want   transferStage
	}{
		{downloader.StateQueued, job, mt.Waiting, transferQueued},
		{downloader.StateQueued, mt.Ticket{}, mt.Finish, transferPaused},
		{downloader.StateDownloading, job, mt.Progress, transferRunning},
		{downloader.StatePaused, job, mt.NetworkWait, transferWaiting},
		{downloader.StatePaused, mt.Ticket{}, mt.Finish, transferPaused},
		{downloader.StateVerifying, job, mt.Progress, transferVerifying},
		{downloader.StateFinalizing, mt.Ticket{}, mt.Saving, transferSaving},
		{downloader.StateFinalizing, mt.Ticket{}, mt.Finish, transferSaveFailed},
		{downloader.StateCompleted, mt.Ticket{}, mt.Finish, transferCompleted},
		{downloader.StateUnknown, mt.Ticket{}, mt.Finish, transferUnknown},
		{downloader.StateFailed, mt.Ticket{}, mt.Finish, transferFailed},
	} {
		r := transferRow{downloader.Task{State: tc.state}, tc.ticket, tc.action}
		if r.stage() != tc.want {
			t.Error(tc, r.stage())
		}
	}
	r := transferRow{task: downloader.Task{State: downloader.StateFinalizing, Media: downloader.Publication{Review: true}}}
	if r.stage() != transferReview || r.cancelable() {
		t.Fatal(r)
	}
}

func TestDownloadFilterGroups(t *testing.T) {
	// A review or unknown result must not enable retry or look like a completed publication.
	for _, tc := range []struct {
		stage  transferStage
		groups []downloadFilter
	}{
		{transferQueued, []downloadFilter{downloadsAll, downloadsActive}},
		{transferRunning, []downloadFilter{downloadsAll, downloadsActive}},
		{transferPaused, []downloadFilter{downloadsAll, downloadsActive}},
		{transferWaiting, []downloadFilter{downloadsAll, downloadsActive}},
		{transferVerifying, []downloadFilter{downloadsAll, downloadsActive}},
		{transferSaving, []downloadFilter{downloadsAll, downloadsActive}},
		{transferFailed, []downloadFilter{downloadsAll, downloadsFailed}},
		{transferSaveFailed, []downloadFilter{downloadsAll, downloadsFailed}},
		{transferReview, []downloadFilter{downloadsAll}},
		{transferUnknown, []downloadFilter{downloadsAll}},
		{transferCompleted, []downloadFilter{downloadsAll, downloadsDone}},
		{transferCanceled, nil},
	} {
		var got []downloadFilter
		for _, filter := range []downloadFilter{downloadsAll, downloadsActive, downloadsDone, downloadsFailed} {
			if filter.matches(tc.stage) {
				got = append(got, filter)
			}
		}
		if !slices.Equal(got, tc.groups) {
			t.Error(tc.stage, got, tc.groups)
		}
	}
}

func TestTransferPercent(t *testing.T) {
	r := transferRow{task: downloader.Task{Committed: taskSampleCommitted, Transferred: taskSampleTransferred}}
	if r.percent() != emptyString {
		t.Fatal(r.percent())
	}
	r.task.Resource.Size = percentScale
	if r.percent() != taskSamplePercent {
		t.Fatal(r.percent())
	}
	r.task.Transferred = first
	r.task.Resource.Size = taskSampleRoundingSize
	if r.percent() != taskSampleRounded {
		t.Fatal(r.percent())
	}
	r.task.Resource.Size = taskSampleLargeSize
	r.task.Transferred = taskSampleLargeSize - one
	if r.percent() != taskSampleAlmost {
		t.Fatal(r.percent())
	}
	r.task.Transferred++
	if r.percent() != taskSampleFull {
		t.Fatal(r.percent())
	}
}

func TestCompletedTime(t *testing.T) {
	now, err := time.Parse(time.RFC3339, taskSampleNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{time.Time{}, emptyString}, {now.UTC(), taskSampleJust}, {now.Add(-taskSampleMinutes * time.Minute), taskSampleToday},
		{now.Add(-time.Hour).UTC(), taskSampleYesterday}, {now.AddDate(first, first, -taskSampleDays), taskSampleOld},
	} {
		if got := completedTime(languageChinese, tc.at, now); got != tc.want {
			t.Error(tc, got)
		}
	}
}

func TestTransferControlsShareAssetAndExpireConfirmation(t *testing.T) {
	actions := make(transferActions)
	asset := downloader.Resource{AssetID: one, RepositoryID: one}
	other := asset
	other.AssetID++
	alias := asset
	alias.Size = -one
	if !actions.begin(asset) || actions.begin(alias) || !actions.begin(other) {
		t.Fatal(actions)
	}
	delete(actions, asset)
	if !actions.begin(alias) || !actions.busy(other) {
		t.Fatal(actions)
	}
	shown := transferRow{task: downloader.Task{State: downloader.StateDownloading, Resource: asset}, ticket: mt.Ticket{Job: one}}
	current := shown
	current.task.Transferred++
	if !current.matchesConfirmation(shown) {
		t.Fatal(current)
	}
	current.ticket.Job++
	if current.matchesConfirmation(shown) {
		t.Fatal(current)
	}
	current = shown
	current.ticket.Execution = taskNewExecution
	if current.matchesConfirmation(shown) {
		t.Fatal(current)
	}
	current = shown
	current.task.Generation++
	if current.matchesConfirmation(shown) {
		t.Fatal(current)
	}
	current = shown
	current.task.Media.Intent = true
	if current.matchesConfirmation(shown) {
		t.Fatal(current)
	}
}

const (
	transferBurstCount = 7
	transferTapSpacing = 100 * time.Millisecond
)

func TestTransferTapsKeepOneIntentAcrossControlChanges(t *testing.T) {
	var taps, other transferTaps
	now := time.Now()
	for range twoTaps {
		if !taps.accept(now) {
			t.Fatal(now)
		}
		for range transferBurstCount - one {
			now = now.Add(transferTapSpacing)
			if taps.accept(now) {
				t.Fatal(now)
			}
		}
		if !other.accept(now) {
			t.Fatal(now)
		}
		now = now.Add(iconWait)
	}
}

func TestDownloadFiltersWithoutTasks(t *testing.T) {
	for _, filter := range []downloadFilter{downloadsAll, downloadsActive, downloadsDone, downloadsFailed} {
		if !filter.available(false) || filter.displayed(false) != filter {
			t.Fatal(filter)
		}
		shown := filter.displayed(true)
		if !shown.available(true) || (filter == downloadsDone) != (shown == downloadsDone) || (shown != downloadsActive && shown != downloadsDone) {
			t.Fatal(filter, shown)
		}
	}
}
