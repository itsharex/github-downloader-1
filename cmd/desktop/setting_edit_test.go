package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/lifei6671/github-downloader/internal/app"
)

func TestSettingsCommitInOrderAndRollback(t *testing.T) {
	var updates []func(bool)
	var prefs app.Preferences
	var mobile app.MobileSettings
	save := func(_ string, edit func(*app.Preferences, *app.MobileSettings), done func(bool)) {
		updates = append(updates, func(ok bool) {
			if ok {
				edit(&prefs, &mobile)
			}
			done(ok)
		})
	}
	var market, wifi *ui.Signal[bool]
	view := ui.NewTester(func() {
		market = settingSignal(save, feedbackTap, prefs.Recommendations, func(d *app.Preferences, _ *app.MobileSettings, v bool) { d.Recommendations = v })
		wifi = settingSignal(save, feedbackClose, mobile.WiFi, func(_ *app.Preferences, m *app.MobileSettings, v bool) { m.WiFi = v })
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	if len(updates) != first {
		t.Fatal(len(updates))
	}
	market.Set(true)
	wifi.Set(true)
	if len(updates) != twoTaps {
		t.Fatal(len(updates))
	}
	updates[first](true)
	updates[one](true)
	if !mobile.WiFi || !prefs.Recommendations {
		t.Fatal(mobile, prefs)
	}
	updates = nil
	wifi.Set(false)
	wifi.Set(true)
	wifi.Set(false)
	if len(updates) != twoTaps+one {
		t.Fatal(len(updates))
	}
	updates[first](false)
	if wifi.Get() {
		t.Fatal(wifi.Get())
	}
	updates[one](true)
	updates[twoTaps](false)
	if !wifi.Get() || !market.Get() || len(updates) != twoTaps+one {
		t.Fatal(wifi.Get(), market.Get(), len(updates))
	}
}

func TestSettingsRejectWhileSaving(t *testing.T) {
	var writes settingWrites
	writes.start()
	if writes.reject() || !writes.finish(true) {
		t.Fatal(writes)
	}
	writes.start()
	writes.reject()
	writes.start()
	if writes.finish(false) || writes.finish(true) {
		t.Fatal(writes)
	}
}

func TestSettingsRestoreFieldsDoesNotResubmit(t *testing.T) {
	var restoreAddress func(string)
	var restoreEnabled func(bool)
	var address *ui.Signal[string]
	var enabled *ui.Signal[bool]
	calls := first
	view := ui.NewTester(func() {
		address = ui.NewSignal(emptyString)
		enabled = ui.NewSignal(false)
		changed := func() { calls++ }
		restoreAddress = watchChange(address, changed)
		restoreEnabled = watchChange(enabled, changed)
		ui.Button(feedbackTap).OnClick(func() {
			restoreAddress(emptyString)
			restoreEnabled(false)
		})
	}, feedbackWidth, feedbackHeight)
	defer view.Close()
	address.Set(feedbackClose)
	enabled.Set(true)
	if err := view.Click(feedbackTap); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if address.Get() != emptyString || enabled.Get() || calls != twoTaps {
		t.Fatal(address.Get(), enabled.Get(), calls)
	}
	enabled.Set(true)
	if calls != twoTaps+one {
		t.Fatal(calls)
	}
}
