package hub

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"mousehub/internal/rapoo"
)

type countedReports struct {
	*stateRefreshHardware
	reports uint64
}

func (h *countedReports) HIDTransactions() uint64 { return h.reports }
func (h *countedReports) Apply(d Device, p Parameters) error {
	h.reports += 2
	return h.fakeHardware.Apply(d, p)
}

func TestForegroundObservationAndApplyAccounting(t *testing.T) {
	e, base, _, blocked := setup(t)
	h := &countedReports{stateRefreshHardware: &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{}}}
	e.hw = h
	activateWindow(e)
	e.step(false)
	c := e.Counters()
	if c.ApplyAttempts != 3 || c.ApplySuccesses != 3 || c.HIDTransactions != 6 || c.Writes != 3 {
		t.Fatal(c)
	}
	base.fail = true
	if err := e.Reapply("v1"); err == nil {
		t.Fatal("expected failed write")
	}
	c = e.Counters()
	if c.ApplyAttempts != 4 || c.ApplySuccesses != 3 || c.HIDTransactions != 8 || !e.Snapshot().Devices[1].CanRetry() {
		t.Fatal(c)
	}
	h.readErr = errors.New("bad report")
	if err := e.PrepareRefresh("v1")(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.reads, []string{"v1"}) || e.Counters().DeviceScans != c.DeviceScans || !e.Snapshot().Devices[1].CanRetry() {
		t.Fatal(h.reads)
	}
	h.readErr = nil
	if err := e.PrepareRefresh("v1")(); err != nil || e.Snapshot().Devices[1].CanRetry() {
		t.Fatal(err)
	}
	next := e.Snapshot().Config
	next.Profiles[0].Settings["lamzu"].Sleep++
	if err := e.Update(next); err != nil {
		t.Fatal(err)
	}
	h.reads = nil
	e.SetSelectedDevice("v2")
	if err := e.PrepareRefresh("")(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.reads, []string{"v2", "l1", "v1"}) || len(base.writes) != 4 || e.Counters().ApplyAttempts != 4 || !e.configChanged {
		t.Fatalf("observation consumed automatic work or applied settings: %v %v", h.reads, base.writes)
	}
	*blocked = true
	before := h.batteries
	if err := e.PrepareRefresh("l1")(); err != nil {
		t.Fatal(err)
	}
	stale := e.PrepareRefresh("")
	e.SetForeground(false)
	if err := stale(); err == nil || h.batteries != before || len(h.reads) != 3 {
		t.Fatal("blocked or inactive request performed I/O")
	}
}

func TestDiagnosticSummaryOnlyIncludesSafeDeviceFacts(t *testing.T) {
	t.Setenv("USERNAME", "private-user")
	e, _, _, _ := setup(t)
	const secret = `\\?\hid#vid_1111#private-user C:\Users\private-user\game.exe`
	s := e.Snapshot()
	s.Foreground = secret
	s.Devices = []Device{{ID: "headset", Brand: "moondrop", Name: secret, MouseModel: "MOONDROP GM01", IdentityStatus: IdentityCurrent, IdentitySource: secret, IdentityCode: secret,
		path: secret, Firmware: "1.5.8", MicGainSupported: true, Status: secret, lastResult: "应用失败：设备设置与配置不同", recovering: true}}
	s.Conflicts["moondrop"] = true
	for range 90 {
		e.recordEvent("headset", "读取失败", secret)
	}
	e.recordEvent("other", "手动应用成功", secret)
	e.event("private.exe")
	s.Events = e.state.Events
	summary := s.Diagnostics("headset", "V1.0", Counters{}).Summary()
	for _, word := range []string{"V1.0", "MOONDROP GM01", "接收器在线回复", "1.5.8", "麦克风增益", "设备设置与配置不同", "暂停通信", "等待设备响应", "主动收发报告"} {
		if !strings.Contains(summary, word) {
			t.Fatalf("missing %q: %s", word, summary)
		}
	}
	if strings.ContainsAny(summary, "\\#") || strings.Contains(summary, "private") || strings.Contains(summary, ".exe") || strings.Contains(summary, "手动") || len(s.Events) != 80 || strings.Count(summary, "读取失败") != 6 {
		t.Fatal(summary)
	}
}

func TestImportPlansAndGuardedCommit(t *testing.T) {
	e, _, _, _ := setup(t)
	base := e.Snapshot()
	src := Clone(base.Config)
	src.Profiles = src.Profiles[:1]
	src.Profiles[0].Name = "办公"
	src.Profiles[0].EditDevice(Device{Brand: "lamzu", ID: "l1"}).Sleep = 90
	src.Profiles = append(src.Profiles, Profile{ID: "new", Name: "新增", Settings: DefaultConfig().Profiles[1].Settings})
	src.Active = "new"
	src.DeviceOpticalMod["vt"] = true
	src.Bindings = []Binding{{Process: "CS2.EXE", ProfileID: "daily"}, {Process: "cs2.exe", Brand: "lamzu", DeviceID: "l1", ProfileID: "daily"}, {Process: "new.exe", ProfileID: "new"}}
	plan := func(opt ImportOptions) ImportPlan {
		t.Helper()
		p, err := PlanImport(base, src, opt)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	selected := plan(ImportOptions{Mode: ImportProfiles, Selected: map[string]bool{"new": true}})
	if selected.Added != 1 || selected.Replaced != 0 || selected.NeedsConfirmation() || selected.result.Current().Name == "办公" || len(selected.result.Profiles) != 3 || !slices.Equal(selected.result.Bindings, base.Config.Bindings) {
		t.Fatal(selected)
	}
	bindings := plan(ImportOptions{Mode: ImportBindings})
	if bindings.BindingsAdded != 1 || bindings.Conflicts != 1 || bindings.Missing != 1 || bindings.result.Bindings[0].ProfileID != "game" || bindings.result.Bindings[1].DeviceID != "l1" || bindings.NeedsConfirmation() {
		t.Fatal(bindings)
	}
	full := plan(ImportOptions{Mode: ImportReplace})
	if full.Added != 1 || full.Replaced != 1 || full.Removed != 1 || full.Overrides != 1 || full.BindingsAdded != 2 || full.Conflicts != 1 || !full.DefaultChanged || full.NewDefault != "新增" || !full.NeedsConfirmation() {
		t.Fatal(full)
	}
	before, _ := os.ReadFile(e.path)
	if err := e.CommitImport(full, false); err == nil {
		t.Fatal("enabled imported optical settings silently")
	}
	data, _ := os.ReadFile(e.path)
	if _, err := os.Stat(e.path + ".bak"); !os.IsNotExist(err) || !slices.Equal(before, data) {
		t.Fatal("touched disk before confirmation")
	}
	if err := e.CommitImport(full, true); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(e.path + ".bak")
	if err != nil || !slices.Equal(backup, before) || !e.Snapshot().Config.DeviceOpticalMod["vt"] {
		t.Fatal("replacement or backup failed", err)
	}
	if err := e.CommitImport(selected, false); !errors.Is(err, ErrConfigConflict) {
		t.Fatal("stale preview accepted", err)
	}
}

func TestLegacySourcePreviewAndBindingTarget(t *testing.T) {
	e, _, _, _ := setup(t)
	base := e.Snapshot()
	path := t.TempDir() + "/legacy.conf"
	if err := os.WriteFile(path, []byte("other.exe\n"), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := LegacySource(base.Config, "lamzu", path)
	if err != nil {
		t.Fatal(err)
	}
	full, err := PlanImport(base, src, ImportOptions{Mode: ImportReplace})
	if err != nil || full.Added != 2 || full.BindingsAdded != 1 || !full.DefaultChanged {
		t.Fatal(full, err)
	}
	merge, err := PlanImport(base, src, ImportOptions{Mode: ImportBindings, MissingTarget: "game"})
	if err != nil || merge.BindingsAdded != 1 || merge.result.Bindings[1].ProfileID != "game" || merge.result.Bindings[1].Brand != "lamzu" || e.Snapshot().ConfigRevision != base.ConfigRevision {
		t.Fatal(merge, err)
	}
}

func TestImportValidatesCombinedLimitsBeforeBackup(t *testing.T) {
	e, _, _, _ := setup(t)
	base := e.Snapshot()
	src := DefaultConfig()
	for i := range 500 {
		src.Bindings = append(src.Bindings, Binding{Process: fmt.Sprintf("app%d.exe", i), ProfileID: "daily"})
	}
	if _, err := PlanImport(base, src, ImportOptions{Mode: ImportBindings}); err == nil {
		t.Fatal("accepted 501 bindings")
	}
	if _, err := os.Stat(e.path + ".bak"); !os.IsNotExist(err) {
		t.Fatal("invalid import overwrote backup")
	}
}

func TestConsequentialDefaults(t *testing.T) {
	c := DefaultConfig()
	d := Device{Brand: "rapoo", MousePID: rapoo.PID, ID: "vt"}
	c.DeviceOpticalMod = map[string]bool{"vt": true}
	for _, profile := range c.Profiles {
		if got := profile.ForDevice(Device{Brand: "moondrop"}); !got.MicGainEnabled || got.MicGain != 15 || got.MicENC {
			t.Fatal(got)
		}
		want := rapoo.OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true}
		if got := effectiveParameters(c, d, profile.ForDevice(d)).RapooOptical; got != want || got != EffectiveOptical(rapoo.OpticalSettings{}) {
			t.Fatal(got)
		}
	}
}
