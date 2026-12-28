package hub

import (
	"path/filepath"
	"slices"
	"testing"

	"mousehub/internal/platform"
)

func TestLamzuLODConfigAndDrift(t *testing.T) {
	c := DefaultConfig()
	p := c.Current().Settings["lamzu"]
	for _, profile := range c.Profiles {
		if profile.Settings["lamzu"].LOD != 0 {
			t.Fatal("new profile would overwrite the mouse LOD")
		}
	}
	for _, n := range []int{-1, 1, 2, 8, 11, 17, 0x87} {
		p.LOD = n
		if c.Validate() == nil {
			t.Fatalf("accepted %d", n)
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	for _, n := range []int{0, 7, 10, 20} {
		p.LOD = n
		if err := SaveConfig(path, c); err != nil {
			t.Fatal(err)
		}
		got, err := LoadConfig(path)
		if err != nil || got.Current().Settings["lamzu"].LOD != n {
			t.Fatalf("LOD %d failed round trip: %v", n, err)
		}
	}
	actual := *p
	actual.LOD = 7
	d := Device{ID: "inca", Brand: "lamzu", MousePID: 9, IdentityStatus: IdentityCurrent, Applied: &actual}
	if sameParameters(d.Brand, actual, *p) || platform.HIDKind(verifyReadback(d.Brand, actual, *p)) != platform.HIDVerification ||
		!slices.Equal(c.ObservedPlan(d, *p).Fields, []SettingField{LODField}) {
		t.Fatal("managed LOD mismatch was ignored")
	}
	profile := c.Current()
	if err := c.AdoptObserved(&profile, d); err != nil || profile.ForDevice(d).LOD != 7 {
		t.Fatalf("adopt LOD: %v", err)
	}
	other := d
	other.ID = "other"
	plan, err := profile.CopyPlan(d, other)
	if err != nil || plan.Values.LOD != 7 || !slices.Equal(plan.Fields, []SettingField{LODField}) {
		t.Fatalf("copy LOD: %+v, %v", plan, err)
	}
	p.LOD = 0
	if sameParameters(d.Brand, actual, *p) || !matchesParameters(d.Brand, actual, *p) || len(c.ObservedPlan(d, *p).Fields) != 0 {
		t.Fatal("legacy LOD must be distinct in configuration but ignored for drift")
	}
}

type lamzuReadbackHardware struct{ *fakeHardware }

func (h lamzuReadbackHardware) applyLamzu(d Device, want Parameters) (Parameters, error) {
	if err := h.Apply(d, want); err != nil {
		return Parameters{}, err
	}
	actual := want
	actual.LOD = 7
	return actual, verifyReadback(d.Brand, actual, want)
}

func TestLamzuApplyRetainsObservedLOD(t *testing.T) {
	e, base, _, _ := setup(t)
	base.devices = base.devices[:1]
	base.devices[0].MousePID = 9
	e.hw = lamzuReadbackHardware{base}
	e.step(false)
	e.step(false)
	d := e.Snapshot().Devices[0]
	if len(base.values) != 1 || base.values[0].LOD != 0 || d.Applied == nil || d.Applied.LOD != 7 || e.last[d.ID].want.LOD != 0 {
		t.Fatalf("unmanaged LOD lost or written: %+v, writes %v", d.Applied, base.values)
	}
	c := e.Snapshot().Config
	c.Current().Settings["lamzu"].LOD = 10
	if err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	if len(base.values) != 2 || base.values[1].LOD != 10 || e.Snapshot().Devices[0].Applied != nil {
		t.Fatal("failed LOD verification left a confirmed profile")
	}
}
