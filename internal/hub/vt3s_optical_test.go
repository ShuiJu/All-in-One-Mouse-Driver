package hub

import (
	"path/filepath"
	"strings"
	"testing"

	"mousehub/internal/rapoo"
)

type opticalTestHardware struct {
	rapooProfileTestHardware
	includeOpticalReads []bool
	optProfileReads     []bool
	diffCalls           int
	applyCalls          int
	lastPrev            *Parameters
	lastNext            Parameters
}

func (h *opticalTestHardware) ReadSettings(d Device) (Parameters, error) {
	return h.ReadSettingsOpt(d, false)
}

func (h *opticalTestHardware) ReadSettingsOpt(d Device, includeOptical bool) (Parameters, error) {
	h.includeOpticalReads = append(h.includeOpticalReads, includeOptical)
	return h.actual, h.err
}

func (h *opticalTestHardware) ReadRapooProfileDefaults(d Device) (Parameters, rapoo.ModeBank, error) {
	return h.ReadRapooProfileDefaultsOpt(d, false)
}

func (h *opticalTestHardware) ReadRapooProfileDefaultsOpt(d Device, includeOptical bool) (Parameters, rapoo.ModeBank, error) {
	h.optProfileReads = append(h.optProfileReads, includeOptical)
	h.reads++
	return h.actual, h.bank, h.err
}

func (h *opticalTestHardware) Apply(d Device, p Parameters) error {
	h.applyCalls++
	h.lastPrev = nil
	h.lastNext = p
	return h.fakeHardware.Apply(d, p)
}

func (h *opticalTestHardware) ApplyRapoo(d Device, prev *rapoo.Baseline, next Parameters) (byte, error) {
	if prev == nil {
		return 0, h.Apply(d, next)
	}
	h.diffCalls++
	cp := rapooParameters(prev.Settings)
	h.lastPrev = &cp
	h.lastNext = next
	return 0, h.fakeHardware.Apply(d, next)
}

func (h *opticalTestHardware) ReadRapooSettings(d Device, enabled bool) (Parameters, byte, error) {
	p, err := h.ReadSettingsOpt(d, enabled)
	return p, 0, err
}

func TestVT3sReconnectStoredScanDoesNotProveLiveRate(t *testing.T) {
	for _, hz := range []int{0, 1000, 8000} {
		d := Device{ID: "vt3s", path: "same", Brand: "rapoo", MousePID: rapoo.PID}
		hw := &opticalTestHardware{}
		hw.devices = []Device{d}
		e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw, func() (string, error) { return "app.exe", nil }, func() map[string]bool { return nil })
		if err != nil {
			t.Fatal(err)
		}
		c := e.Snapshot().Config
		c.DeviceOpticalMod[d.ID] = hz != 0
		for _, profile := range c.Profiles {
			p := completeVT3sBase(120)
			p.RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: max(1000, hz)}
			*profile.EditDevice(d) = p
		}
		if err := e.Update(c); err != nil {
			t.Fatal(err)
		}
		e.step(false)
		hw.actual = hw.lastNext
		e.DeviceRemoved(d.path, "")
		e.step(false)
		want := 1
		if hz > 1000 {
			want++
		}
		if hw.applyCalls != want || hw.diffCalls != 0 || len(hw.includeOpticalReads) != 1 ||
			hw.includeOpticalReads[0] != (hz != 0) || hw.lastNext.RapooOptical.Set != (hz != 0) {
			t.Fatalf("hz=%d full=%d diff=%d reads=%v target=%+v", hz, hw.applyCalls, hw.diffCalls, hw.includeOpticalReads, hw.lastNext)
		}
		// Even a stale cache with the correct bank cannot authorize a diff.
		stale := e.last[d.ID]
		stale.generation--
		e.last[d.ID] = stale
		c.Profiles[0].EditDevice(d).Sleep = 240
		if err := e.Update(c); err != nil {
			t.Fatal(err)
		}
		e.step(false)
		if hw.applyCalls != want+1 || hw.diffCalls != 0 {
			t.Fatal("stale session authorized diff")
		}
	}
}

func completeVT3sBase(sleep int) Parameters {
	return Parameters{
		Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true, MotionSync: false,
		Sleep: sleep, RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo,
	}
}

func TestVT3sOpticalModConfigPersistenceCloneAndValidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := DefaultConfig()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.DeviceOpticalMod == nil {
		t.Fatal("Validate did not initialize DeviceOpticalMod")
	}
	vt3s := Device{ID: "vt3s-1", Brand: "rapoo", MousePID: rapoo.PID}
	vt2 := Device{ID: "vt2-1", Brand: "rapoo", MousePID: rapoo.PIDVT2RT}

	c.DeviceOpticalMod[vt3s.ID] = true
	c.DeviceOpticalMod[vt2.ID] = true
	cloned := Clone(c)
	cloned.DeviceOpticalMod[vt3s.ID] = false
	if !c.DeviceOpticalMod[vt3s.ID] {
		t.Fatal("Clone did not deep copy DeviceOpticalMod")
	}

	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.OpticalModEnabled(vt3s) {
		t.Fatal("VT3s optical mod did not persist across Save/Load")
	}
	if loaded.OpticalModEnabled(vt2) {
		t.Fatal("VT2 RT must never report OpticalModEnabled=true")
	}
	effVT2 := effectiveParameters(loaded, vt2, Parameters{
		Sleep:        120,
		RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true},
	})
	if effVT2.RapooOptical.Set {
		t.Fatal("VT2 RT effectiveParameters kept RapooOptical.Set=true")
	}
}

func TestVT3sOpticalModGatingDiffAndCacheInvalidation(t *testing.T) {
	vt3s := Device{ID: "vt3s-1", Brand: "rapoo", MousePID: rapoo.PID}
	hw := &opticalTestHardware{
		rapooProfileTestHardware: rapooProfileTestHardware{
			actual: completeVT3sBase(120),
		},
	}
	hw.devices = []Device{vt3s}

	path := filepath.Join(t.TempDir(), "config.json")
	c := DefaultConfig()
	*c.Profiles[0].EditDevice(vt3s) = completeVT3sBase(120)
	*c.Profiles[1].EditDevice(vt3s) = completeVT3sBase(600)
	if err := c.Bind("game.exe", "game"); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}

	fg := "notepad.exe"
	e, err := NewEngine(path, hw, func() (string, error) { return fg, nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// 1. Disabled: never sends RapooOptical.Set=true even if stored in profile.
	c1 := e.Snapshot().Config
	c1.Profiles[0].EditDevice(vt3s).RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 2}
	if err := e.Update(c1); err != nil {
		t.Fatal(err)
	}
	e.Tick()
	if hw.applyCalls != 1 || hw.lastNext.RapooOptical.Set {
		t.Fatalf("disabled optical mod leaked to Apply: calls=%d opt=%+v", hw.applyCalls, hw.lastNext.RapooOptical)
	}
	activateWindow(e)
	e.RefreshDevices()
	e.step(false)
	if len(hw.includeOpticalReads) != 1 || hw.includeOpticalReads[0] {
		t.Fatalf("disabled optical mod requested optical readback: %+v", hw.includeOpticalReads)
	}

	// 2. Flip OFF -> ON: invalidates cache -> calls Apply (prev==nil) with optical enabled.
	c2 := e.Snapshot().Config
	c2.Profiles[0].EditDevice(vt3s).RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: false}
	c2.Profiles[1].EditDevice(vt3s).RapooOptical = rapoo.OpticalSettings{} // unset -> default 8000Hz + floor off
	c2.DeviceOpticalMod[vt3s.ID] = true
	if err := e.Update(c2); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	if hw.applyCalls != 2 || hw.lastPrev != nil {
		t.Fatalf("toggling optical mod ON did not invalidate cache for full Apply: apply=%d diff=%d prev=%v", hw.applyCalls, hw.diffCalls, hw.lastPrev)
	}
	wantDaily := rapoo.OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: false}
	if hw.lastNext.RapooOptical != wantDaily {
		t.Fatalf("got daily optical %+v, want %+v", hw.lastNext.RapooOptical, wantDaily)
	}

	// 3. Enabled switch daily -> game uses ApplyDiff and defaults unset game optical to 8000Hz/floor off.
	fg = "game.exe"
	e.step(false)
	if hw.diffCalls != 1 || hw.lastPrev == nil || hw.lastPrev.RapooOptical != wantDaily {
		t.Fatalf("switching daily->game did not use ApplyDiff with baseline: diff=%d prev=%+v", hw.diffCalls, hw.lastPrev)
	}
	wantGame := rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 0}
	if hw.lastNext.RapooOptical != wantGame {
		t.Fatalf("got game optical %+v, want %+v", hw.lastNext.RapooOptical, wantGame)
	}

	// 4. Refresh while enabled passes includeOptical=true.
	e.RefreshDevices()
	e.step(false)
	if len(hw.includeOpticalReads) != 2 || !hw.includeOpticalReads[1] {
		t.Fatalf("enabled optical mod did not request optical readback: %+v", hw.includeOpticalReads)
	}

	// 5. Flip ON -> OFF: invalidates cache -> calls Apply (prev==nil) with optical cleared.
	c3 := e.Snapshot().Config
	c3.DeviceOpticalMod[vt3s.ID] = false
	if err := e.Update(c3); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	if hw.applyCalls != 3 || hw.lastPrev != nil || hw.lastNext.RapooOptical.Set {
		t.Fatalf("toggling optical mod OFF failed: apply=%d prev=%v opt=%+v", hw.applyCalls, hw.lastPrev, hw.lastNext.RapooOptical)
	}
}

func TestVT3sOpticalDefaultsManualMatchAndSummary(t *testing.T) {
	vt3s := Device{ID: "vt3s-1", Brand: "rapoo", MousePID: rapoo.PID}
	obsOpt := rapoo.OpticalSettings{Set: true, KeyScanHz: 4000, DisableReleaseFloor: true, ReleaseDebounceMS: 4}
	obs := completeVT3sBase(300)
	obs.RapooOptical = obsOpt
	hw := &opticalTestHardware{
		rapooProfileTestHardware: rapooProfileTestHardware{actual: obs},
	}
	hw.devices = []Device{vt3s}

	path := filepath.Join(t.TempDir(), "config.json")
	c := DefaultConfig()
	c.DeviceOpticalMod = map[string]bool{vt3s.ID: true}
	c.AutoEnabled = false
	// Keep explicit daily optical setting; game stays unset to verify fillRapooProfile.
	c.Profiles[0].EditDevice(vt3s).RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: 2000, DisableReleaseFloor: false}
	if err := SaveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(path, hw, func() (string, error) { return "notepad.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	e.Tick()
	if err := e.ApplyManual(vt3s.ID, "game"); err != nil {
		t.Fatal(err)
	}
	if len(hw.optProfileReads) != 1 || !hw.optProfileReads[0] {
		t.Fatalf("expected ReadRapooProfileDefaultsOpt(true), got %+v", hw.optProfileReads)
	}
	persisted, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := persisted.Profiles[0].ForDevice(vt3s).RapooOptical; got.KeyScanHz != 2000 {
		t.Fatalf("explicit optical setting overwritten: %+v", got)
	}
	if got := persisted.Profiles[1].ForDevice(vt3s).RapooOptical; got != obsOpt {
		t.Fatalf("unset game optical setting not filled from observation: %+v", got)
	}
	if hw.lastNext.RapooOptical != obsOpt {
		t.Fatalf("ApplyManual did not pass optical settings: %+v", hw.lastNext.RapooOptical)
	}

	// matchesParameters ignores unset optical fields and detects drift in set fields.
	actual := Parameters{Sleep: 120, RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 4}}
	if !matchesParameters("rapoo", actual, Parameters{Sleep: 120}) {
		t.Error("unset optical settings reported as drift")
	}
	if !matchesParameters("rapoo", actual, Parameters{Sleep: 120, RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 0, DisableReleaseFloor: true, ReleaseDebounceMS: 0}}) {
		t.Error("preserved KeyScanHz/ReleaseDebounceMS reported as drift")
	}
	if matchesParameters("rapoo", actual, Parameters{Sleep: 120, RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 4000, DisableReleaseFloor: true}}) {
		t.Error("KeyScanHz drift ignored")
	}
	if matchesParameters("rapoo", actual, Parameters{Sleep: 120, RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 2}}) {
		t.Error("ReleaseDebounceMS drift ignored")
	}

	sum := settingsSummary("rapoo", Parameters{Poll: 1000, Sleep: 120, RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 8000}})
	if !strings.Contains(sum, "1000 Hz") || !strings.Contains(sum, "扫描 8000 Hz") || !strings.Contains(sum, "休眠 2 分钟") {
		t.Fatalf("unexpected settingsSummary: %q", sum)
	}

	// carryRapooDefaults carries missing RapooOptical without overwriting explicit values.
	current := Clone(persisted)
	draft := DefaultConfig()
	draft.Profiles[0].EditDevice(vt3s).RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: false}
	carryRapooDefaults(draft, current)
	if got := draft.Profiles[0].ForDevice(vt3s).RapooOptical; got.KeyScanHz != 1000 {
		t.Fatalf("carryRapooDefaults overwrote explicit optical setting: %+v", got)
	}
	if got := draft.Profiles[1].ForDevice(vt3s).RapooOptical; got != obsOpt {
		t.Fatalf("carryRapooDefaults failed to carry unset optical setting: %+v", got)
	}
}
