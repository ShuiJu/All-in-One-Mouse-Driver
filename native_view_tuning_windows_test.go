package main

import (
	"mousehub/internal/hub"
	"slices"
	"testing"
)

func clickTuningControl(t *testing.T, u *nativeUI, id string) {
	t.Helper()
	p := hitCenter(t, u, id)
	if !u.pressAt(p) || u.pressID != id {
		t.Fatalf("%q is obscured by %q", id, u.pressID)
	}
	u.mouseUp(p)
}

func TestVaxeeStandardModeLocksHigherPollingRates(t *testing.T) {
	u := uiFixture("performance", "vaxee")
	u.layout()
	assertLocked := func() {
		t.Helper()
		for _, h := range u.hits {
			if h.id == "poll:2000" || h.id == "poll:4000" {
				t.Fatalf("standard mode left %q actionable", h.id)
			}
		}
	}
	assertLocked()
	clickTuningControl(t, u, "mode:competitive")
	hitCenter(t, u, "poll:2000")
	clickTuningControl(t, u, "poll:4000")
	if p := u.tuningParameters(); p.Poll != 4000 || !slices.Contains(u.text.tuningSummary, "4000 Hz") {
		t.Fatalf("competitive rate was not selected and summarized: %+v, %v", p, u.text.tuningSummary)
	}
	clickTuningControl(t, u, "mode:standard")
	assertLocked()
	if p := u.tuningParameters(); p.Poll != 1000 || !slices.Contains(u.text.tuningSummary, "1000 Hz") {
		t.Fatalf("standard mode did not restore the 1000 Hz cap: %+v, %v", p, u.text.tuningSummary)
	}
}

func TestVaxeeAdvancedControlsRemainIndependentlyActionable(t *testing.T) {
	u := uiFixture("parameters", "vaxee")
	u.layout()
	track := hitCenter(t, u, "motionSync")
	smooth, stable := hitCenter(t, u, "trajectory:smooth"), hitCenter(t, u, "trajectory:stable")
	if smooth.Y != stable.Y || smooth.X >= stable.X || track.Y >= smooth.Y || track.X <= stable.X {
		t.Fatalf("expected a right-aligned switch above side-by-side choices: %v, %v, %v", track, smooth, stable)
	}
	clickTuningControl(t, u, "motionSync")
	clickTuningControl(t, u, "trajectory:smooth")
	if p := u.tuningParameters(); !p.MotionSync || p.Trajectory != "smooth" ||
		!slices.Contains(u.text.tuningSummary, "移动同步 开") || !slices.Contains(u.text.tuningSummary, "轨迹 顺滑") {
		t.Fatalf("advanced edits were not retained and summarized: %+v, %v", p, u.text.tuningSummary)
	}
}

func TestLamzuTrajectorySeparatesDraftFromDeviceReadback(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	d := &u.state.Devices[0]
	d.Applied = &hub.Parameters{Trajectory: "stable"}
	u.layout()
	clickTuningControl(t, u, "trajectory:smooth")
	if !slices.Contains(u.text.tuningSummary, "轨迹 顺滑") {
		t.Fatalf("summary did not reflect the foreground edit: %v", u.text.tuningSummary)
	}
	if got, _, _ := lamzuTrajectoryStatus(d, u.incaTrajectorySupported()); got != "已生效：稳定" {
		t.Fatalf("draft replaced device readback: %q", got)
	}
	clickTuningControl(t, u, "trajectory:keep")
	if p := u.tuningParameters(); p.Trajectory != "" || !slices.Contains(u.text.tuningSummary, "轨迹 保持设备设置") {
		t.Fatalf("could not restore the device's existing setting: %+v, %v", p, u.text.tuningSummary)
	}

	d.TrajectorySupported = false
	u.layout()
	for _, h := range u.hits {
		if h.id == "trajectory:smooth" || h.id == "trajectory:stable" {
			t.Fatalf("unsupported firmware exposes %q", h.id)
		}
	}
	if got, _, _ := lamzuTrajectoryStatus(d, u.incaTrajectorySupported()); got != "需定制固件" {
		t.Fatalf("unsupported trajectory status = %q", got)
	}
	d.IdentityStatus = hub.IdentityCached
	if got, _, _ := lamzuTrajectoryStatus(d, u.incaTrajectorySupported()); got != "离线" {
		t.Fatalf("offline status should supersede the firmware hint and stale readback, got %q", got)
	}
}

func TestLamzuSleepShortcutSummarySurvivesNavigation(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	u.layout()
	clickTuningControl(t, u, "sleep:300")
	if p := u.tuningParameters(); p.Sleep != 300 || !slices.Contains(u.text.tuningSummary, "休眠 300 秒") {
		t.Fatalf("advanced sleep selection was not summarized: %+v, %v", p, u.text.tuningSummary)
	}
	if got := u.text.sleepDuration; got != "当前：300 秒" {
		t.Fatalf("shortcut left a stale sleep capsule: %q", got)
	}
	before := u.text.tuningSummary
	u.navigate("performance")
	if u.view != "performance" || !slices.Equal(before, u.text.tuningSummary) {
		t.Fatalf("performance and advanced summaries disagree: %v vs %v", before, u.text.tuningSummary)
	}
}

func TestLamzuSleepCapsuleShowsDisabledDuration(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	u.layout()
	for i, spec := range u.editSpecs {
		if spec.key == "sleep" {
			u.edits[i] = uiEdit{key: spec.key, context: u.editContext(spec.key), model: spec.value, text: "0"}
		}
	}
	u.layout()
	if got := u.text.sleepDuration; got != "已关闭" {
		t.Fatalf("custom duration of zero should show disabled sleep: %q", got)
	}
}
