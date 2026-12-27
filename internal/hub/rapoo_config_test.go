package hub

import (
	"errors"
	"path/filepath"
	"testing"

	"mousehub/internal/rapoo"
)

type rapooProfileTestHardware struct {
	fakeHardware
	actual Parameters
	bank   rapoo.ModeBank
	err    error
	reads  int
}

func (h *rapooProfileTestHardware) ReadRapooProfileDefaults(Device) (Parameters, rapoo.ModeBank, error) {
	h.reads++
	return h.actual, h.bank, h.err
}

func TestRapooMigratesBeforeGameCanOverwriteDailySettings(t *testing.T) {
	d := Device{ID: "receiver", Brand: "rapoo"}
	base := Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 13, MotionSyncSet: true,
		RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo, Sleep: 300}
	hw := &rapooProfileTestHardware{actual: base, bank: rapoo.ModeBank{4: 4}}
	hw.devices = []Device{d}
	path := filepath.Join(t.TempDir(), "config.json")
	c := DefaultConfig()
	game := c.Profiles[1].EditDevice(d)
	game.Poll, game.RFPower, game.RadioProtocol = 2000, rapoo.RFPowerFull, rapoo.RadioProtocolInitial
	if err := c.Bind("game.exe", "game"); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	fg := "game.exe"
	e, err := NewEngine(path, hw, func() (string, error) { return fg, nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	staleDraft := e.Snapshot().Config
	wantDaily := base
	wantDaily.Sleep = 120
	wantGame := Parameters{Poll: 2000, Mode: rapoo.ModeCompetitive, Sleep: 600, LOD: 13, MotionSyncSet: true,
		RFPower: rapoo.RFPowerFull, RadioProtocol: rapoo.RadioProtocolInitial}
	hw.beforeApply = func(Device, Parameters) {
		persisted, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := persisted.Profiles[0].ForDevice(d); got != wantDaily {
			t.Fatalf("daily baseline not saved before applying: %+v, want %+v", got, wantDaily)
		}
	}
	e.Tick()
	fg = "notepad.exe"
	e.step(false)
	if hw.reads != 1 || len(hw.values) != 2 || hw.values[0] != wantGame || hw.values[1] != wantDaily {
		t.Fatalf("reads=%d, game → daily writes=%+v", hw.reads, hw.values)
	}
	hw.beforeApply = nil
	draft := staleDraft.Profiles[0].EditDevice(d)
	draft.Sleep, draft.MotionSync, draft.MotionSyncSet = 0, true, true
	if err := e.Update(staleDraft); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	wantDaily.Sleep, wantDaily.MotionSync = 0, true
	if hw.reads != 1 || len(hw.values) != 3 || hw.values[2] != wantDaily {
		t.Fatalf("saving an open draft discarded migration: reads=%d, writes=%+v", hw.reads, hw.values)
	}

	hw.actual.RFPower = rapoo.RFPowerFull
	if err := e.ReplaceConfig(c); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	wantDaily = hw.actual
	wantDaily.Sleep = 120
	if hw.reads != 2 || len(hw.values) != 4 || hw.values[3] != wantDaily {
		t.Fatalf("import retained settings from the previous configuration: reads=%d, writes=%+v", hw.reads, hw.values)
	}
}

func TestRapooDefersWritesWhileInitialReadFails(t *testing.T) {
	d := Device{ID: "receiver", Brand: "rapoo"}
	hw := &rapooProfileTestHardware{err: errors.New("mouse not responding")}
	hw.devices = []Device{d}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return "notepad.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	e.Tick()
	e.step(false)
	if hw.reads != 1 || len(hw.values) != 0 {
		t.Fatalf("foreground events retried the initial read or wrote settings: reads=%d, writes=%+v", hw.reads, hw.values)
	}
	hw.err = nil
	hw.actual = Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true,
		RFPower: rapoo.RFPowerFull, RadioProtocol: rapoo.RadioProtocolTurbo}
	activateWindow(e)
	e.RefreshDevices()
	e.step(false)
	want := hw.actual
	want.Sleep = 120
	if len(hw.values) != 1 || hw.values[0] != want {
		t.Fatalf("successful refresh did not apply the initialized daily profile: %+v", hw.values)
	}
}

func TestRapooReadbackMatchesOnlyManagedFields(t *testing.T) {
	rt := rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3, RTLeft: true, RTRight: true,
		RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0, VibrationPressLeft: 4, VibrationReleaseLeft: 4,
		VibrationPressRight: 3, VibrationReleaseRight: 3, BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
		BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0}
	actual := Parameters{Poll: 4000, Mode: "frenzy", LOD: 15, MotionSyncSet: true, MotionSync: true, Sleep: 120,
		RFPower: "full", RadioProtocol: "turbo", RapooRT: rt}
	want := Parameters{Sleep: 120}
	if !matchesParameters("rapoo", actual, want) {
		t.Fatal("an unmanaged sensor field or RT page was reported as drift")
	}
	wantRT := want
	wantRT.RapooRT = rt
	if !matchesParameters("rapoo", actual, wantRT) {
		t.Fatal("matching RT settings were reported as drift")
	}
	for _, p := range []Parameters{
		{Sleep: 120, Poll: 1000}, {Sleep: 120, Poll: 4000, Mode: "turbo"},
		{Sleep: 120, LOD: 20}, {Sleep: 120, MotionSyncSet: true},
		{Sleep: 120, RFPower: "adaptive"}, {Sleep: 120, RadioProtocol: "initial"},
	} {
		if matchesParameters("rapoo", actual, p) {
			t.Errorf("managed setting drift was ignored: %+v", p)
		}
	}
	drift := actual
	drift.RapooRT.BeepVolumeLeft = 50
	if matchesParameters("rapoo", drift, wantRT) {
		t.Error("RT drift was ignored")
	}
}

func TestRapooVT2RTInitializesRTForEveryProfile(t *testing.T) {
	d := Device{ID: "receiver", Brand: "rapoo", MousePID: rapoo.PIDVT2RT}
	rt := rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3, RTLeft: true, RTRight: true,
		RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0, VibrationPressLeft: 4, VibrationReleaseLeft: 4,
		VibrationPressRight: 3, VibrationReleaseRight: 3, BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
		BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0}
	base := Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true,
		RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo, RapooRT: rt}
	hw := &rapooProfileTestHardware{actual: base, bank: rapoo.ModeBank{2: 4}}
	hw.devices = []Device{d}
	path := filepath.Join(t.TempDir(), "config.json")
	e, err := NewEngine(path, hw, func() (string, error) { return "notepad.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	e.Tick()
	persisted, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, sleep := range []int{120, 600} {
		got := persisted.Profiles[i].ForDevice(d)
		if !got.RapooRT.Set || got.RapooRT != rt || got.Sleep != sleep || got.Poll != base.Poll || got.Mode != base.Mode {
			t.Errorf("profile %d = %+v", i, got)
		}
	}
	if hw.reads != 1 || len(hw.values) != 1 || hw.values[0] != persisted.Profiles[0].ForDevice(d) {
		t.Fatalf("reads=%d writes=%+v", hw.reads, hw.values)
	}
	e.Tick()
	if hw.reads != 1 || len(hw.values) != 1 {
		t.Fatalf("complete RT profile re-read or rewrote hardware: reads=%d writes=%d", hw.reads, len(hw.values))
	}
}

func TestRapooPresetsResolveAndPreserveExplicitOff(t *testing.T) {
	c := DefaultConfig()
	d := Device{ID: "rapoo-vt3s", Brand: "rapoo"}
	delete(c.Profiles[0].Settings, "rapoo")
	delete(c.Profiles[1].Settings, "rapoo")
	if err := c.Bind("game.exe", "game"); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for process, want := range map[string]int{"notepad.exe": 120, "game.exe": 600} {
		if got, _ := c.Resolve(d, process); got.Sleep != want {
			t.Errorf("%s: sleep=%d seconds, want %d", process, got.Sleep, want)
		}
	}
	c.Profiles[0].EditDevice(d).Sleep = 0
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Resolve(d, "notepad.exe"); got.Sleep != 0 {
		t.Errorf("explicit off was lost: %+v", got)
	}
}
