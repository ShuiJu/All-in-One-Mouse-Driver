package main

import (
	"strings"
	"testing"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

func TestFilteredBindingRetainsExactScope(t *testing.T) {
	u := scopedProgramsFixture()
	u.config.Bindings = append(u.config.Bindings, hub.Binding{Process: "editor.exe", Brand: "lamzu", DeviceID: "left", ProfileID: "game"})
	u.programFilter = " EdIT "
	u.layout()
	if len(u.editSpecs) != 2 || u.editSpecs[1].key != "programFilter" || u.text.programMatches != 1 || u.dirty {
		t.Fatal(u.editSpecs, u.text.programMatches)
	}
	h := u.hitAt(hitCenter(t, u, "program-card:editor.exe:lamzu:left"))
	if h.process != "editor.exe" || h.brand != "lamzu:left" {
		t.Fatal(h)
	}
	u.programFilter = "no-match"
	u.layout()
	if u.text.programMatches != 0 || u.text.programs[0].id != "" {
		t.Fatal("retained filtered-out actions")
	}
}

func TestDropdownKeyboardScrollCommitCancel(t *testing.T) {
	u := uiFixture("parameters", "endgame")
	u.layout()
	u.toggleDropdown("lod")
	u.keyDown(vkDown)
	u.keyDown(vkEscape)
	if u.menuID != "" || u.dirty {
		t.Fatal("escape committed an option")
	}
	u.toggleDropdown("lod")
	for range 12 {
		u.keyDown(vkDown)
	}
	if u.menuScroll == 0 || u.menuCursor != 10 {
		t.Fatal(u.menuScroll, u.menuCursor)
	}
	u.keyDown(vkUp)
	u.keyDown(vkReturn)
	if u.menuID != "" || !u.dirty || u.tuningParameters().LOD != 16 {
		t.Fatal("keyboard selection was lost")
	}
}

func TestTargetChangeCancelsCaptureAndProtectsParkedEdits(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	u.layout()
	start, end := hitCenter(t, u, "profile-card:game"), hitCenter(t, u, "program-card:cs2.exe:")
	u.pressAt(start)
	u.dragTo(end)
	if !u.dragging {
		t.Fatal("drag did not start")
	}
	u.state.Devices = nil
	u.layout()
	if u.pressID != "" || u.dragging || u.dropProcess != "" || !strings.Contains(u.text.headerNotice, "断开") {
		t.Fatal("disconnected target retained capture")
	}
	u.pressAt(start)
	u.editingProfile = "game"
	u.layout()
	if u.pressID != "" {
		t.Fatal("changed profile retained press")
	}
	u.parkedEdits = map[uiEditKey]string{{"sleep", uiEditContext{"lost", "daily"}}: "bad"}
	u.dirty = true
	u.layout()
	if !u.text.profiles[0].dirty || u.text.profiles[1].dirty {
		t.Fatal("wrong profile marked dirty")
	}
	clickTuningControl(t, u, "header:reset")
	if u.prompt == nil || len(u.parkedEdits) != 1 {
		t.Fatal("lost parked text without confirmation")
	}
	u.keyDown(vkEscape)
	if len(u.parkedEdits) != 1 {
		t.Fatal("cancel discarded text")
	}
	clickTuningControl(t, u, "header:reset")
	clickTuningControl(t, u, "prompt:accept")
	if len(u.parkedEdits) != 0 || u.dirty {
		t.Fatal("confirmed reset retained invalid edit")
	}
}

func TestOpticalConfirmationUsesEffectiveValuesAndRetainsFirmware(t *testing.T) {
	u, d := rapooVT3sOpticalFixture(t, "parameters", false)
	opt := rapoo.OpticalSettings{Set: true, KeyScanHz: 4000, DisableReleaseFloor: true, ReleaseDebounceMS: 2}
	u.parameters().RapooOptical = opt
	u.state.Config = hub.Clone(u.config)
	u.layout()
	clickTuningControl(t, u, "rapooOpticalMod")
	msg := strings.Join(u.prompt.lines, " ")
	for _, s := range []string{"4000 Hz", "下限关闭", "2 ms"} {
		if !strings.Contains(msg, s) {
			t.Fatal(msg)
		}
	}
	u.keyDown(vkEscape)
	if u.config.OpticalModEnabled(d) {
		t.Fatal("cancel enabled management")
	}
	clickTuningControl(t, u, "rapooOpticalMod")
	clickTuningControl(t, u, "prompt:accept")
	clickTuningControl(t, u, "rapooOpticalMod")
	msg = strings.Join(u.prompt.lines, " ")
	if !strings.Contains(msg, "仍会保留") || !strings.Contains(msg, "恢复原厂默认") || !u.config.OpticalModEnabled(d) {
		t.Fatal(msg)
	}
	clickTuningControl(t, u, "prompt:accept")
	if u.config.OpticalModEnabled(d) || u.tuningParameters().RapooOptical != opt {
		t.Fatal("disabling rewrote optical parameters")
	}
}

func TestImportPreviewRequiresExplicitOpticalChoice(t *testing.T) {
	u := uiFixture("profiles", "endgame")
	u.visible, u.foregroundActive = true, true
	src := hub.Clone(u.config)
	src.DeviceOpticalMod["vt"] = true
	u.importing = newImport(u.state, src)
	u.layout()
	clickTuningControl(t, u, "import:replace")
	clickTuningControl(t, u, "import:commit")
	if u.prompt == nil || u.busy || !strings.Contains(strings.Join(u.prompt.lines, " "), "8000 Hz") {
		t.Fatal("missing optical confirmation")
	}
	u.keyDown(vkEscape)
	u.keyDown(vkEscape)
	if u.importing != nil || !equalDraft(u.config, u.state.Config) {
		t.Fatal("cancel mutated configuration")
	}
}
func TestGainSourceSeparatesDraftAndObservation(t *testing.T) {
	u := uiFixture("parameters", "moondrop")
	d := &u.state.Devices[0]
	d.Applied = &hub.Parameters{MicGainEnabled: true, MicGain: 7}
	u.layout()
	if u.text.headset.source != "继承品牌设置" || !strings.Contains(u.text.headset.observed, "7 dB") {
		t.Fatal(u.text.headset)
	}
	u.parameters().MicGain = 4
	u.layout()
	if u.text.headset.source != "设备独立覆盖" || !strings.Contains(u.text.headset.observed, "7 dB") {
		t.Fatal(u.text.headset)
	}
}
