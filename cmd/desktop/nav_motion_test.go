package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	navTestWidth  = 408
	navTestStep   = navTravel / 3
	navTestFrames = 20
	navBadBounds  = "highlight escaped dock or collapsed: %+v"
	navBadFlow    = "expected a stretched highlight between adjacent slots, got %+v"
	navBadRest    = "incorrect settings endpoint: %+v"
	navBadHandoff = "interrupted switch jumped: before=%+v after=%+v"
	navBadMotion  = "unexpected selected pose: %+v"
)

func TestNavHighlightGeometry(t *testing.T) {
	dock := ui.Rect{W: navTestWidth, H: navSize}
	home := navRest(homeTab).bounds(dock)
	library := navRest(libraryTab).bounds(dock)
	mid := navRest(homeTab).toward(libraryTab, navTestStep, false).bounds(dock)
	if mid.W <= home.W || mid.H >= home.H || mid.Center().X <= home.Center().X || mid.Center().X >= library.Center().X {
		t.Fatalf(navBadFlow, mid)
	}
	settings := navRest(settingsTab).bounds(dock)
	if settings != (ui.Rect{X: dock.W - navSize, W: navSize, H: navSize}) {
		t.Fatalf(navBadRest, settings)
	}
	for from := range tabCount {
		for to := range tabCount {
			for n := range navTestFrames {
				r := navRest(from).toward(to, navTravel/navTestFrames*time.Duration(n), false).bounds(dock)
				if r.X < first || r.X+r.W > dock.W || r.W < r.H || r.Y < first || r.Y+r.H > dock.H {
					t.Fatalf(navBadBounds, r)
				}
			}
		}
	}
}

func TestNavShortReversal(t *testing.T) {
	home := navRest(homeTab)
	fleeing := home.toward(libraryTab, navTravel/navTestFrames, false)
	returning := fleeing.toward(homeTab, navTestStep, false)
	full := home.toward(libraryTab, navTestStep, false)
	if returning.stretch >= full.stretch*navHalf || returning.weight[homeTab] <= fleeing.weight[homeTab] {
		t.Fatalf(navBadMotion, returning)
	}
}

func TestNavMotionAcrossSurfaces(t *testing.T) {
	motion := newNavMotion()
	var surfaces [tabCount]*ui.Tester
	var poses [tabCount]*ui.Signal[navPose]
	for i := range surfaces {
		surfaces[i] = ui.NewTester(func() {
			poses[i] = motion.bind(i, func() bool { return true }, ui.Box())
		}, navTestWidth, navSize)
		t.Cleanup(surfaces[i].Close)
	}
	motion.target.Set(settingsTab)
	surfaces[settingsTab].Frame()
	surfaces[settingsTab].Advance(navTestStep)
	mid := poses[settingsTab].Peek()
	if mid.stretch <= first || mid.weight[homeTab] <= first || mid.weight[settingsTab] <= first {
		t.Fatalf(navBadMotion, mid)
	}
	motion.target.Set(homeTab)
	surfaces[homeTab].Frame()
	if next := poses[homeTab].Peek(); next != mid {
		t.Fatalf(navBadHandoff, mid, next)
	}
	surfaces[homeTab].Advance(navTravel)
	if motion.shown != navRest(homeTab) {
		t.Fatalf(navBadMotion, motion.shown)
	}
	surfaces[libraryTab].SetReduceMotion(true)
	motion.target.Set(libraryTab)
	surfaces[libraryTab].Frame()
	if motion.shown != navRest(libraryTab) {
		t.Fatalf(navBadMotion, motion.shown)
	}
}
