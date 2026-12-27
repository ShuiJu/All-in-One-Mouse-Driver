package hub

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLegacyImportsPreserveSourcesAndBrands(t *testing.T) {
	e, _, _, _ := setup(t)
	dir := t.TempDir()
	l := filepath.Join(dir, "lamzu.conf")
	v := filepath.Join(dir, "vaxee.conf")
	lc := "auto_switch=true\ndefault_mode=office\ndefault_poll=1000\ndefault_sleep_seconds=30\nhit_mode=20000fps\nhit_poll=8000\nhit_motion_sync=on\nhit_sleep_seconds=600\nCS2.EXE\n"
	vc := "auto_switch=true\ndefault_mode=standard_ms_off\ndefault_poll=1000\ndefault_traj=stable_control\nhit_mode=competitive_ms_on\nhit_poll=4000\nhit_traj=smooth_sensitive\nvalorant.exe\n"
	os.WriteFile(l, []byte(lc), 0600)
	os.WriteFile(v, []byte(vc), 0600)
	base := e.Snapshot()
	receiver := Device{Brand: "lamzu", ID: "l1"}
	base.Config.Profiles[0].EditDevice(receiver).Sleep = 999
	if err := e.Update(base.Config); err != nil {
		t.Fatal(err)
	}
	base = e.Snapshot()
	if err := e.ImportLegacy("lamzu", l); err != nil {
		t.Fatal(err)
	}
	backup, err := LoadConfig(e.path + ".bak")
	if err != nil || !reflect.DeepEqual(backup, base.Config) {
		t.Fatalf("legacy backup: %v", err)
	}
	draft := Clone(base.Config)
	draft.DeviceNames["l1"] = "INCA"
	if err := e.UpdateIfRevision(base, draft); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.Snapshot().Config.Resolve(receiver, ""); p.Sleep != 30 {
		t.Fatalf("override shadowed imported daily: %+v", p)
	}
	first, _ := e.Snapshot().Config.Resolve(receiver, "cs2.exe")
	if first.Poll != 8000 || !first.MotionSync || first.Sleep != 600 || first.Trajectory != "" {
		t.Fatal(first)
	}
	if err := e.ImportLegacy("vaxee", v); err != nil {
		t.Fatal(err)
	}
	c := e.Snapshot().Config
	p, _ := c.Resolve(Device{Brand: "lamzu"}, "cs2.exe")
	if p != first {
		t.Fatal("VAXEE import changed LAMZU binding")
	}
	p, _ = c.Resolve(Device{Brand: "vaxee"}, "valorant.exe")
	if p.Mode != "competitive" || !p.MotionSync || p.Trajectory != "smooth" {
		t.Fatal(p)
	}
	lb, _ := os.ReadFile(l)
	vb, _ := os.ReadFile(v)
	if string(lb) != lc || string(vb) != vc {
		t.Fatal("source changed")
	}
	out := filepath.Join(dir, "export.json")
	if err := SaveConfig(out, c); err != nil {
		t.Fatal(err)
	}
	round, err := LoadConfig(out)
	if err != nil || !reflect.DeepEqual(round, c) {
		t.Fatalf("round trip: %v", err)
	}
}

func TestRepeatedLegacyImportsHaveUniqueProfiles(t *testing.T) {
	e, _, _, _ := setup(t)
	path := filepath.Join(t.TempDir(), "lamzu.conf")
	if err := os.WriteFile(path, []byte("cs2.exe\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := len(e.Snapshot().Config.Profiles)
	for i := range 4 {
		if err := e.ImportLegacy("lamzu", path); err != nil {
			t.Fatalf("import %d: %v", i, err)
		}
	}
	c := e.Snapshot().Config
	if got := len(c.Profiles) - before; got != 8 {
		t.Fatalf("appended %d profiles, want 8", got)
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range c.Profiles[before:] {
		if ids[p.ID] || names[p.Name] {
			t.Fatalf("duplicate profile: %q (%s)", p.Name, p.ID)
		}
		ids[p.ID], names[p.Name] = true, true
	}
}
