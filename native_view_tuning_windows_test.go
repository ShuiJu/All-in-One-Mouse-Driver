package main

import (
	"slices"
	"strings"
	"testing"

	"mousehub/internal/hub"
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
	d.Applied = &hub.Parameters{Trajectory: "stable", LOD: 7}
	u.layout()
	for _, h := range u.hits {
		if strings.HasPrefix(h.id, "trajectory:") && h.id != "trajectory:smooth" && h.id != "trajectory:stable" {
			t.Fatalf("unexpected trajectory action %q", h.id)
		}
	}
	for _, chip := range u.text.tuningSummary {
		if strings.Contains(chip, "轨迹") {
			t.Fatalf("unset trajectory shown in preview: %q", chip)
		}
	}
	if u.lamzuLOD(u.tuningParameters().LOD) != 7 || !slices.Contains(u.text.tuningSummary, "抬升高度 0.7 mm") || u.dirty {
		t.Fatalf("missing legacy readback: %v", u.text.tuningSummary)
	}
	clickTuningControl(t, u, "trajectory:smooth")
	if u.tuningParameters().LOD != 0 || !slices.Contains(u.text.tuningSummary, "轨迹 顺滑") {
		t.Fatalf("summary did not reflect the foreground edit: %v", u.text.tuningSummary)
	}
	if got, _, _ := lamzuTrajectoryStatus(d, u.incaTrajectorySupported()); got != "当前：稳定" {
		t.Fatalf("draft replaced device readback: %q", got)
	}
	clickTuningControl(t, u, "header:reset")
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
	for _, lod := range []int{7, 10, 20} {
		clickTuningControl(t, u, lodLabels[lod].id)
		if p := u.tuningParameters(); p.LOD != lod || p.Trajectory != "" || !u.dirty ||
			!slices.Contains(u.text.tuningSummary, "抬升高度 "+lodLabels[lod].label) ||
			u.text.lamzuLODStatus != "当前：0.7 mm" || u.state.Config.Current().ForDevice(*d).LOD != 0 {
			t.Fatalf("LOD %d changed the wrong state: %+v, %v", lod, p, u.text.tuningSummary)
		}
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
	before := u.text.tuningSummary
	u.navigate("performance")
	if u.view != "performance" || !slices.Equal(before, u.text.tuningSummary) {
		t.Fatalf("performance and advanced summaries disagree: %v vs %v", before, u.text.tuningSummary)
	}
}

func TestLamzuLayoutTracksReadbackAndAvailability(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	d := &u.state.Devices[0]
	d.Applied = &hub.Parameters{LOD: 7}
	u.state.Conflicts = map[string]bool{"lamzu": false}
	u.layout()
	d.Applied.LOD = 20
	u.layout()
	if u.text.lamzuLODStatus != "当前：2.0 mm" || !slices.Contains(u.text.tuningSummary, "抬升高度 2.0 mm") {
		t.Fatalf("stale readback: %s, %v", u.text.lamzuLODStatus, u.text.tuningSummary)
	}
	checkUnavailable := func() {
		t.Helper()
		u.layout()
		if u.text.lamzuLODStatus != "" || slices.Contains(u.text.tuningSummary, "抬升高度 2.0 mm") {
			t.Fatal("unavailable readback still shown as current")
		}
		for _, h := range u.hits {
			if strings.HasPrefix(h.id, "lod:") {
				t.Fatalf("stale action %s", h.id)
			}
		}
	}
	u.state.Conflicts["lamzu"] = true
	checkUnavailable()
	u.state.Conflicts["lamzu"] = false
	d.IdentityStatus = hub.IdentityCached
	checkUnavailable()
	d.IdentityStatus, d.MousePID = hub.IdentityCurrent, 0x0010
	checkUnavailable()
	d.MousePID, d.TrajectorySupported = 7, false
	u.layout()
	clickTuningControl(t, u, "lod:tick:10")
	if u.tuningParameters().LOD != 10 || u.text.lamzuLODStatus != "当前：2.0 mm" {
		t.Fatal("stock PARO could not edit LOD independently of its observed value")
	}
}

func TestRapooTuningSelectsCompatibleModeWhenRateChanges(t *testing.T) {
	u := uiFixture("performance", "rapoo")
	u.layout()
	clickTuningControl(t, u, "poll:8000")
	clickTuningControl(t, u, "mode:frenzy")
	clickTuningControl(t, u, "poll:125")
	if p := u.tuningParameters(); p.Poll != 125 || p.Mode != "office" {
		t.Fatalf("125 Hz carried over an incompatible mode: %+v", p)
	}
	for _, h := range u.hits {
		if h.id == "mode:frenzy" {
			t.Fatal("125 Hz exposes an incompatible mode")
		}
	}
	clickTuningControl(t, u, "mode:balanced")
	clickTuningControl(t, u, "poll:250")
	if p := u.tuningParameters(); p.Poll != 250 || p.Mode != "balanced" {
		t.Fatalf("250 Hz did not retain the compatible mode: %+v", p)
	}
	u.navigate("parameters")
	clickTuningControl(t, u, "motionSync")
	if p := u.tuningParameters(); !p.MotionSyncSet || !p.MotionSync {
		t.Fatalf("motion sync toggle did not turn on: %+v", p)
	}
	clickTuningControl(t, u, "motionSync")
	clickTuningControl(t, u, "lod:tick:20")
	if p := u.tuningParameters(); !p.MotionSyncSet || p.MotionSync || p.LOD != 20 {
		t.Fatalf("explicit sync off and 2.0 mm were not kept: %+v", p)
	}
}

func TestRapooLODRulerFollowsSelectedMouse(t *testing.T) {
	u := uiFixture("parameters", "rapoo")
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	vt3s, vt2 := devices[4], devices[5]
	u.state.Devices = devices
	u.selected = vt2.ID
	u.layout()
	for _, h := range u.hits {
		if h.id == "lod:tick:18" || h.id == "lod:tick:19" || h.id == "lod:tick:20" {
			t.Fatalf("VT2 RT exposes %s", h.id)
		}
	}
	for lod := 17; lod >= 7; lod-- {
		clickTuningControl(t, u, lodLabels[lod].id)
		if got := u.tuningParameters().LOD; got != lod {
			t.Fatalf("VT2 RT tick %d set LOD %d", lod, got)
		}
	}
	u.selected = vt3s.ID
	u.layout()
	for _, h := range u.hits {
		if h.id == "lod:tick:7" || h.id == "lod:tick:8" || h.id == "lod:tick:9" {
			t.Fatalf("VT3s exposes %s", h.id)
		}
	}
	clickTuningControl(t, u, "lod:tick:20")
	if u.tuningParameters().LOD != 20 || u.profile().ForDevice(vt2).LOD != 7 {
		t.Fatal("Rapoo LOD drafts did not stay separate by device")
	}
}

func TestRapooRadioControlsApplyIndependently(t *testing.T) {
	u := uiFixture("performance", "rapoo")
	u.layout()
	clickTuningControl(t, u, "rfPower:adaptive")
	clickTuningControl(t, u, "radioProtocol:initial")
	if p := u.tuningParameters(); p.RFPower != "adaptive" || p.RadioProtocol != "initial" {
		t.Fatalf("initial protocol and adaptive RF were not retained: %+v", p)
	}
	clickTuningControl(t, u, "rfPower:full")
	clickTuningControl(t, u, "radioProtocol:turbo")
	if p := u.tuningParameters(); p.RFPower != "full" || p.RadioProtocol != "turbo" {
		t.Fatalf("Turbo protocol and full RF were not retained: %+v", p)
	}
}

func TestRapooSleepShortcutsAndMinuteInput(t *testing.T) {
	u := uiFixture("parameters", "rapoo")
	u.layout()
	for _, tc := range []struct {
		id      string
		seconds int
	}{{"rapooSleep:10", 600}, {"rapooSleep:0", 0}, {"rapooSleep:2", 120}} {
		clickTuningControl(t, u, tc.id)
		if got := u.tuningParameters().Sleep; got != tc.seconds {
			t.Fatalf("%s set %d seconds, want %d", tc.id, got, tc.seconds)
		}
	}
	for i, spec := range u.editSpecs {
		u.edits[i] = uiEdit{key: spec.key, context: u.editContext(spec.key), model: spec.value, text: spec.value}
	}
	for _, tc := range []struct {
		text    string
		seconds int
	}{{"1", -1}, {"121", -1}, {"120", 7200}, {"0", 0}} {
		u.setInput("rapooSleep", tc.text)
		err := u.collect()
		if tc.seconds < 0 {
			if err == nil {
				t.Fatalf("accepted invalid duration %q", tc.text)
			}
		} else if err != nil || u.tuningParameters().Sleep != tc.seconds {
			t.Fatalf("duration %q: params=%+v, err=%v", tc.text, u.tuningParameters(), err)
		}
	}
}

func TestLamzuSummaryShowsDisabledDuration(t *testing.T) {
	u := uiFixture("parameters", "lamzu")
	u.layout()
	for i, spec := range u.editSpecs {
		if spec.key == "sleep" {
			u.edits[i] = uiEdit{key: spec.key, context: u.editContext(spec.key), model: spec.value, text: "0"}
		}
	}
	u.layout()
	if got := u.text.tuningSummary; !slices.Contains(got, "休眠 关闭") {
		t.Fatalf("custom duration of zero should show disabled sleep: %q", got)
	}
}
