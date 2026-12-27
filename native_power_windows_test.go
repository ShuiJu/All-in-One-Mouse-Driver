package main

import (
	"slices"
	"testing"

	"mousehub/internal/hub"
)

func TestHardwareReadbackDriftAndDraft(t *testing.T) {
	u := uiFixture("overview", "lamzu")
	u.visible, u.foregroundActive = true, true
	d := &u.state.Devices[0]
	u.config.Profiles[0].Settings["lamzu"].Trajectory = "stable"
	u.state.Config = hub.Clone(u.config)
	u.layout()
	if u.text.hardware.status != "请刷新设备以读取设置" || u.text.hardware.current != [3]string{} || u.text.hardware.observed {
		t.Fatalf("inferred readback: %+v", u.text.hardware)
	}
	actual := u.tuningParameters()
	actual.Poll, actual.Trajectory = 4000, ""
	d.Applied = &actual
	u.layout()
	hitCenter(t, u, "device:reapply")
	if got := u.text.hardware.rows; !slices.Equal(got, []uiDifference{{"回报率", "4000 Hz", "1000 Hz"}}) {
		t.Fatalf("diff contains unchanged or unobserved settings: %+v", got)
	}
	clickTuningControl(t, u, "device:adopt")
	if !u.dirty || u.tuningParameters().Poll != 4000 || u.tuningParameters().Trajectory != "stable" ||
		u.state.Config.Current().ForDevice(*d).Poll != 1000 || *d.Applied != actual {
		t.Fatal("adoption changed committed state or lost an unspecified field")
	}
	u.state.Conflicts = map[string]bool{"lamzu": true}
	u.layout()
	if u.text.hardware.observed || u.text.hardware.status != "请先退出其他驱动软件" {
		t.Fatal("exposed blocked observation")
	}
}

func choosePowerRow(t *testing.T, u *nativeUI, index int) {
	t.Helper()
	if index >= len(u.popupHits) {
		t.Fatalf("no row %d in %s", index, u.menuID)
	}
	r := u.popupHits[index].area
	p := point{(r.L + r.R) / 2, (r.T + r.B) / 2}
	if !u.pressAt(p) {
		t.Fatal("popup row cannot be pressed")
	}
	u.mouseUp(p)
}

func TestTuningCopyPreviewAndReset(t *testing.T) {
	u := uiFixture("performance", "endgame")
	other := u.state.Devices[0]
	other.ID = "other"
	u.state.Devices = append(u.state.Devices, other, hub.Device{ID: "other-brand", Brand: "vaxee"})
	u.layout()
	if u.text.draft.scope != "同品牌通用" {
		t.Fatal(u.text.draft)
	}
	clickTuningControl(t, u, "poll:4000")
	if u.text.draft.scope != "仅此设备" {
		t.Fatal(u.text.draft)
	}
	clickTuningControl(t, u, "draft:copy")
	if len(u.popupHits) != 1 {
		t.Fatalf("copy targets: %v", u.popupHits)
	}
	choosePowerRow(t, u, 0)
	if u.text.draft.target != u.displayName(other) || u.text.draft.fields != "回报率、省电" || u.profile().Overrides(other) {
		t.Fatalf("invalid preview: %+v", u.text.draft)
	}
	clickTuningControl(t, u, "draft:confirm")
	clickTuningControl(t, u, "draft:inherit")
	if u.profile().Overrides(u.tuningDevice()) || u.tuningParameters().Poll != 1000 || u.profile().ForDevice(other).Poll != 4000 ||
		u.state.Config.Current().Overrides(other) || !u.dirty {
		t.Fatal("copy/reset crossed device or commit boundaries")
	}
}

func TestResolutionPreviewAndExactBinding(t *testing.T) {
	u := uiFixture("overview", "endgame")
	u.state.Foreground = "mousehub.exe"
	u.layout()
	if r := u.text.resolution; r.listed || r.program != "当前窗口" || r.brand != "" || r.global != "" || r.reason != "默认配置" {
		t.Fatalf("unlisted program displays unused rules: %+v", r)
	}
	hitCenter(t, u, "source:manage")
	before := hub.Clone(u.config)
	clickTuningControl(t, u, "source:program")
	choosePowerRow(t, u, 3) // valorant.exe
	if u.previewProgram != "valorant.exe" || u.text.resolution.reason != "所有设备共用" || u.text.resolution.final != "游戏配置" || u.text.hardware.target != "日常配置" ||
		!equalDraft(before, u.config) || u.dirty {
		t.Fatalf("preview changed actual target: %+v", u.text.resolution)
	}
	clickTuningControl(t, u, "source:device")
	choosePowerRow(t, u, 1)
	if !u.dirty || u.text.resolution.reason != "仅此设备" || u.text.resolution.final != "日常配置" ||
		!equalDraft(before, u.state.Config) {
		t.Fatal("exact edit escaped the draft")
	}
	clickTuningControl(t, u, "source:device")
	choosePowerRow(t, u, 0)
	if u.dirty || !equalDraft(before, u.config) {
		t.Fatal("clearing device binding lost global binding")
	}
}
