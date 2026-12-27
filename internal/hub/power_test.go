package hub

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"mousehub/internal/rapoo"
)

func TestResolveExplainDeviceBrandGlobalDefault(t *testing.T) {
	c := DefaultConfig()
	d := Device{Brand: "vaxee", ID: "a"}
	peer := Device{Brand: "vaxee", ID: "b"}
	if c.BindScoped("game.exe", "", "game") != nil || c.BindScoped("game.exe", "vaxee", "daily") != nil {
		t.Fatal("cannot set up legacy bindings")
	}
	raw, err := json.Marshal(c)
	if err != nil || bytes.Contains(raw, []byte("deviceID")) || bytes.Contains(raw, []byte("rapooInherit")) {
		t.Fatalf("changed V2 encoding: %s %v", raw, err)
	}
	c, err = DecodeConfig(raw)
	if err != nil || c.Version != 2 {
		t.Fatalf("V2 decode: %v", err)
	}
	if err := c.BindDevice("game.exe", d, "game"); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	r := c.ResolveExplain(d, `C:\Games\GAME.EXE`)
	if r != (Resolution{Process: "game.exe", Global: "game", Brand: "daily", Device: "game", ProfileID: "game", Reason: SourceDevice}) {
		t.Fatalf("chain: %+v", r)
	}
	if _, id := c.Resolve(d, "game.exe"); id != r.ProfileID {
		t.Fatalf("runtime chose %q", id)
	}
	if r := c.ResolveExplain(peer, "game.exe"); r.Reason != SourceBrand || r.ProfileID != "daily" {
		t.Fatal(r)
	}
	if r := c.ResolveExplain(Device{Brand: "lamzu", ID: "a"}, "game.exe"); r.Reason != SourceGlobal {
		t.Fatal(r)
	}
	if err := c.BindDevice("game.exe", d, ""); err != nil {
		t.Fatal(err)
	}
	if r := c.ResolveExplain(d, "game.exe"); r.Reason != SourceBrand {
		t.Fatal(r)
	}
	if err := c.BindDevice("game.exe", d, "game"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveProfile("game"); err != nil {
		t.Fatal(err)
	}
	if r := c.ResolveExplain(d, "game.exe"); r.Device != "" || r.Global != "" || r.Reason != SourceBrand {
		t.Fatal(r)
	}
	if err := c.BindScoped("game.exe", "vaxee", ""); err != nil {
		t.Fatal(err)
	}
	if r := c.ResolveExplain(d, "game.exe"); r.Reason != SourceDefault || r.ProfileID != c.Active {
		t.Fatal(r)
	}
}

func TestCompatiblePlanAndExplicitRapooInheritance(t *testing.T) {
	c := DefaultConfig()
	src := Device{Brand: "rapoo", ID: "rt", MousePID: rapoo.PIDVT2RT}
	dst := Device{Brand: "rapoo", ID: "vt", MousePID: rapoo.PID}
	p := &c.Profiles[0]
	*p.EditDevice(src) = Parameters{Sleep: 600, Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 7, RapooRT: rapoo.RTSettings{
		Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 1, RTLevelLeft: 1, RTLevelRight: 1,
		BeepPressLeft: 1, BeepReleaseLeft: 1, BeepPressRight: 1, BeepReleaseRight: 1}}
	*p.EditDevice(dst) = Parameters{Sleep: 120, Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 15, MotionSyncSet: true, MotionSync: true}
	plan, err := p.CopyPlan(src, dst)
	if err != nil || !slices.Equal(plan.Fields, []SettingField{SleepField}) || plan.Values.LOD != 15 || plan.Values.RapooRT.Set || !plan.Values.MotionSync {
		t.Fatalf("incompatible transfer: %+v %v", plan, err)
	}
	if _, err := p.CopyPlan(src, Device{Brand: "lamzu", ID: "other"}); err == nil {
		t.Fatal("cross-brand copy")
	}
	opt := dst
	opt.ID = "modified"
	c.DeviceOpticalMod = map[string]bool{opt.ID: true}
	p.EditDevice(opt).RapooOptical = rapoo.OpticalSettings{Set: true, KeyScanHz: 8000}
	if plan, err := p.CopyPlan(opt, dst); err != nil || plan.Values.RapooOptical.Set || c.OpticalModEnabled(dst) {
		t.Fatalf("copied optical mod: %+v %v", plan, err)
	}
	dst.Applied = &Parameters{Sleep: 600}
	if err := c.AdoptObserved(p, dst); err != nil {
		t.Fatal(err)
	}
	if got := p.ForDevice(dst); got.Poll != 1000 || got.LOD != 15 || !got.MotionSync || got.Sleep != 600 {
		t.Fatal(got)
	}
	// A subsequent defaults pass must not recreate an explicitly reset override.
	for i := range c.Profiles {
		c.Profiles[i].ResetDevice(dst)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := DecodeConfig(raw)
	if err != nil || reloaded.needsRapooDefaults(dst) || reloaded.Profiles[0].Overrides(dst) {
		t.Fatalf("lost inheritance: %v", err)
	}
}

type progressiveReader struct {
	*fakeHardware
	read func(Device) Parameters
}

func (h progressiveReader) ReadSettings(d Device) (Parameters, error) { return h.read(d), nil }

func TestSelectedRefreshPublishesBeforeSecondaryAndYields(t *testing.T) {
	for _, event := range []string{"deactivate", "switch"} {
		t.Run(event, func(t *testing.T) {
			e, hw, fg, _ := setup(t)
			e.step(false)
			c := e.Snapshot().Config
			e.SetSelectedDevice("v2")
			activateWindow(e)
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var reads []string
			e.hw = progressiveReader{hw, func(d Device) Parameters {
				reads = append(reads, d.ID)
				if d.ID == "l1" {
					close(started)
					<-release
				}
				p := c.Current().ForDevice(d)
				p.MotionSync = true
				return p
			}}
			go func() { defer close(done); e.step(false) }()
			awaitEngineTestValue(t, started, "secondary observation")
			s := e.Snapshot()
			if s.RefreshingID != "l1" || s.Devices[2].ID != "v2" || !s.Devices[2].Applied.MotionSync || s.Devices[0].Applied.MotionSync {
				t.Errorf("missing progressive snapshot: pending=%q devices=%+v", s.RefreshingID, s.Devices)
			}
			if event == "deactivate" {
				e.SetForeground(false)
			} else {
				*fg = "cs2.exe"
				e.Wake()
			}
			close(release)
			awaitEngineTestValue(t, done, "preempted refresh")
			if !slices.Equal(reads, []string{"v2", "l1"}) || e.Snapshot().RefreshingID != "" || len(hw.writes) != 3 {
				t.Fatalf("reads=%v writes=%v", reads, hw.writes)
			}
			if event == "switch" {
				e.step(false)
				if len(hw.writes) != 6 || e.Snapshot().Devices[2].Profile != "game" {
					t.Fatal("lost profile switch")
				}
			}
		})
	}
}

func TestReapplyUsesResolvedDeviceOnly(t *testing.T) {
	e, hw, _, conflict := setup(t)
	c := e.Snapshot().Config
	if err := c.BindDevice("notepad.exe", hw.devices[1], "game"); err != nil {
		t.Fatal(err)
	}
	if err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	activateWindow(e)
	e.step(false)
	actual := *e.Snapshot().Devices[1].Applied
	actual.MotionSync = true
	e.hw = &stateRefreshHardware{fakeHardware: hw, settings: map[string]Parameters{"v1": actual}}
	e.RefreshDevices()
	e.step(false)
	if err := e.Reapply("v1"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hw.writes[3:], []string{"v1"}) || hw.values[3].Mode != "competitive" || hw.values[3].MotionSync || !e.Snapshot().Config.AutoEnabled {
		t.Fatal("reapply changed siblings, target, or switching policy")
	}
	*conflict = true
	if err := e.Reapply("v1"); err == nil {
		t.Fatal("ignored conflict")
	}
	*conflict = false
	e.SetForeground(false)
	if err := e.Reapply("v1"); err == nil || len(hw.writes) != 4 {
		t.Fatal("background reapply")
	}
}
