package hub

import "testing"

func TestSameParametersUsesOnlyBrandFields(t *testing.T) {
	for _, tc := range []struct {
		brand string
		want  Parameters
		other Parameters
	}{
		{"lamzu", Parameters{Mode: "office", Poll: 1000, Sleep: 30, Trajectory: "stable", LOD: 20}, Parameters{Mode: "office", Poll: 1000, Sleep: 30, Trajectory: "stable", LOD: 20, PowerSaving: 1, DeepSleep: 2}},
		{"vaxee", Parameters{Mode: "standard", Poll: 1000, Trajectory: "stable"}, Parameters{Mode: "standard", Poll: 1000, Trajectory: "stable", Sleep: 30, LOD: 20, PowerSaving: 1, DeepSleep: 2}},
		{"endgame", Parameters{Mode: "standard", Poll: 1000, LOD: 10, PowerSaving: 1, DeepSleep: 2}, Parameters{Mode: "standard", Poll: 1000, LOD: 10, PowerSaving: 1, DeepSleep: 2, Sleep: 30, Trajectory: "stable"}},
	} {
		t.Run(tc.brand, func(t *testing.T) {
			if !sameParameters(tc.brand, tc.other, tc.want) {
				t.Fatal("foreign fields affected the comparison")
			}
			changes := []func(*Parameters){func(p *Parameters) { p.Mode = "different" }, func(p *Parameters) { p.Poll = 4000 }, func(p *Parameters) { p.MotionSync = !p.MotionSync }}
			if tc.brand != "endgame" {
				changes = append(changes, func(p *Parameters) { p.Trajectory = "smooth" })
			}
			if tc.brand == "lamzu" {
				changes = append(changes, func(p *Parameters) { p.Sleep++ }, func(p *Parameters) { p.LOD = 7 })
			}
			if tc.brand == "endgame" {
				changes = append(changes, func(p *Parameters) { p.LOD++ }, func(p *Parameters) { p.PowerSaving++ }, func(p *Parameters) { p.DeepSleep++ })
			}
			for i, change := range changes {
				actual := tc.other
				change(&actual)
				if sameParameters(tc.brand, actual, tc.want) {
					t.Errorf("supported change %d ignored: %+v", i, actual)
				}
			}
		})
	}
}

func TestLamzuReconnectWithUnspecifiedTrajectoryAndLODSkipsWrite(t *testing.T) {
	e, base, _, _ := setup(t)
	base.devices = base.devices[:1]
	e.step(false)
	actual := *e.Snapshot().Devices[0].Applied
	actual.Trajectory, actual.LOD = "stable", 7
	e.hw = &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{"l1": actual}}
	e.DeviceRemoved(base.devices[0].path, "")
	e.step(false)
	if len(base.writes) != 1 || *e.Snapshot().Devices[0].Applied != actual {
		t.Fatal("reconnect rewrote unspecified settings or discarded observed values")
	}
}

func TestStatusRefreshDriftReappliesOnProfileChangeOrUpdate(t *testing.T) {
	for _, trigger := range []string{"equal profile", "config update"} {
		t.Run(trigger, func(t *testing.T) {
			e, base, fg, _ := setup(t)
			base.devices = base.devices[:1]
			c := e.Snapshot().Config
			c.Profiles[0].Settings["lamzu"].Trajectory = "smooth"
			same := *c.Profiles[0].Settings["lamzu"]
			c.Profiles[1].Settings["lamzu"] = &same
			if err := e.Update(c); err != nil {
				t.Fatal(err)
			}
			e.step(false)
			actual := same
			actual.Trajectory = "stable"
			e.hw = &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{"l1": actual}}
			activateWindow(e)
			e.RefreshDevices()
			e.step(false)
			*fg = "another-unbound.exe"
			e.step(false)
			if len(base.writes) != 1 || *e.Snapshot().Devices[0].Applied != actual {
				t.Fatal("refresh or same-profile foreground event overwrote observed settings")
			}
			if trigger == "equal profile" {
				*fg = "cs2.exe"
			} else if err := e.Update(c); err != nil {
				t.Fatal(err)
			}
			// WM_ACTIVATE's readback request can share the wake with either
			// the foreground notification or the configuration edit.
			e.RefreshDevices()
			e.step(false)
			e.step(false)
			if len(base.writes) != 2 || base.values[1] != same || *e.Snapshot().Devices[0].Applied != same {
				t.Fatalf("drift was not corrected exactly once: writes=%v", base.values)
			}
		})
	}
}
