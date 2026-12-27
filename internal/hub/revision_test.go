package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mousehub/internal/rapoo"
)

func TestDraftSurvivesCaptureAfterDiscoveryAndIdleDeadline(t *testing.T) {
	e, hw, fg, _ := setup(t)
	base := e.Snapshot()
	draft := Clone(base.Config)
	draft.Profiles[0].Name = "Work"
	for _, profile := range []string{"game", "daily"} {
		if err := e.Capture(profile); err != nil {
			t.Fatal(err)
		}
		e.state.CaptureUntil = 1
		hw.beforeDiscover = func() { *fg = "late.exe" }
		e.step(false)
		if got := e.Snapshot(); got.CaptureUntil != 0 || got.Foreground != "late.exe" ||
			len(got.Config.Bindings) != 2 || got.Config.Bindings[1].ProfileID != profile {
			t.Fatalf("capture %s: %+v", profile, got)
		}
	}
	if err := e.UpdateIfRevision(base, draft); err != nil {
		t.Fatal(err)
	}
	s := e.Snapshot()
	if s.ConfigRevision != base.ConfigRevision+3 || s.Config.Profiles[0].Name != "Work" ||
		len(s.Config.Bindings) != 2 || s.Config.Bindings[1].Process != "late.exe" {
		t.Fatalf("draft lost committed binding: %+v", s)
	}
}

func TestDraftMergesFirstRapooRead(t *testing.T) {
	d := Device{ID: "vt3s", Brand: "rapoo", MousePID: rapoo.PID}
	h := &rapooProfileTestHardware{actual: completeVT3sBase(300)}
	h.devices = []Device{d}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), h, func() (string, error) { return "app.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	base := e.Snapshot()
	draft := Clone(base.Config)
	draft.Profiles[0].EditDevice(d).Sleep = 0
	e.Tick()
	if got := e.Snapshot(); got.ConfigRevision != base.ConfigRevision+1 || got.Config.Profiles[0].ForDevice(d) != completeVT3sBase(120) {
		t.Fatalf("unpublished Rapoo init: %+v", got)
	}
	if err := e.UpdateIfRevision(base, draft); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(e.path)
	if err != nil || got.Profiles[0].ForDevice(d) != completeVT3sBase(0) || got.Profiles[1].ForDevice(d) != completeVT3sBase(600) {
		t.Fatalf("lost initial settings or explicit sleep off: %+v, %v", got, err)
	}
}

func TestReplaceBackupAndConflictingDraft(t *testing.T) {
	e, _, _, _ := setup(t)
	base := e.Snapshot()
	original, err := os.ReadFile(e.path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := Clone(base.Config)
	replacement.Profiles[0].Settings["lamzu"].Sleep = 90
	replacement.DeviceNames["l1"] = "New"
	if err := e.ReplaceConfig(replacement); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(e.path + ".bak"); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("backup differs: %v", err)
	}
	draft := Clone(base.Config)
	draft.Profiles[0].Settings["lamzu"].Sleep = 60
	revision := e.Snapshot().ConfigRevision
	if err := e.UpdateIfRevision(base, draft); !errors.Is(err, ErrConfigConflict) {
		t.Fatalf("conflicting save: %v", err)
	}
	got, err := LoadConfig(e.path)
	if err != nil || got.Profiles[0].Settings["lamzu"].Sleep != 90 || revision != e.Snapshot().ConfigRevision {
		t.Fatal("conflict changed disk or revision")
	}
	draft.Profiles[0].Settings["lamzu"].Sleep = 30
	draft.Profiles[0].Settings["lamzu"].MotionSync = true
	if err := e.UpdateIfRevision(base, draft); err != nil {
		t.Fatal(err)
	}
	merged := e.Snapshot().Config
	if p := merged.Profiles[0].Settings["lamzu"]; p.Sleep != 90 || !p.MotionSync || merged.DeviceNames["l1"] != "New" {
		t.Fatal("independent change lost")
	}
}

func TestOpticalRevisionPreservesExplicitFloorAndRateEdits(t *testing.T) {
	b := Parameters{RapooOptical: rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true}}
	c, d := b, b
	c.RapooOptical.DisableReleaseFloor = false
	d.RapooOptical.KeyScanHz = 4000
	if !mergeParameters(b, c, &d) || d.RapooOptical.DisableReleaseFloor || d.RapooOptical.KeyScanHz != 4000 {
		t.Fatal("lost disjoint optical edits")
	}
}

func TestV2LegacyOmissionsAndExplicitZero(t *testing.T) {
	c := DefaultConfig()
	delete(c.Profiles[1].Settings, "rapoo")
	c.Profiles[0].Settings["rapoo"] = &Parameters{MotionSyncSet: true, RapooOptical: rapoo.OpticalSettings{Set: true}}
	c.DeviceOpticalMod = map[string]bool{"vt3s": false}
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeConfig(data)
	if err != nil {
		t.Fatal(err)
	}
	if enabled, ok := got.DeviceOpticalMod["vt3s"]; !ok || enabled || *got.Profiles[0].Settings["rapoo"] != *c.Profiles[0].Settings["rapoo"] ||
		*got.Profiles[1].Settings["rapoo"] != (Parameters{Sleep: 600}) {
		t.Fatal("omitted and explicit zero conflated")
	}
}

func TestImportedTextBoundaries(t *testing.T) {
	for _, invalid := range []string{"bad\u0085", strings.Repeat("界", 101)} {
		for _, modify := range []func(*Config){
			func(c *Config) { c.DeviceNames = map[string]string{"d": invalid} },
			func(c *Config) { c.DeviceOpticalMod = map[string]bool{invalid: true} },
			func(c *Config) { c.Profiles[0].Name = invalid },
			func(c *Config) { c.Profiles[1].ID = invalid },
			func(c *Config) { c.Profiles[0].Settings["rapoo:"+invalid] = &Parameters{} },
		} {
			c := DefaultConfig()
			modify(&c)
			if c.Validate() == nil {
				t.Fatalf("accepted imported text %q", invalid)
			}
		}
	}
}
