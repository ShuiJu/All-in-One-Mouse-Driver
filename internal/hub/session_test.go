package hub

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"mousehub/internal/lamzu"
	"mousehub/internal/platform"
)

func TestBlockedApplyKeepsUIResponsiveAndPreservesArrivals(t *testing.T) {
	e, hw, fg, _ := setup(t)
	hw.devices[1].IdentityStatus = IdentityUnavailable
	activateWindow(e)
	e.step(false)
	if err := e.Capture("daily"); err != nil {
		t.Fatal(err)
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	hw.beforeApply = func(d Device, _ Parameters) {
		if d.ID == "l1" {
			close(started)
			<-release
		}
	}
	*fg = "cs2.exe"
	go func() { e.step(false); close(done) }()
	awaitEngineTestValue(t, started, "blocked apply")
	c := e.Snapshot().Config
	c.DeviceNames["v1"] = "new name"
	saved := make(chan error, 1)
	go func() { saved <- e.Update(c) }()
	callbacks := make(chan bool, 1)
	go func() {
		e.SetForeground(false)
		e.SetVisible(false)
		e.DeviceRemoved(hw.devices[0].path, "")
		queued := e.NotifyMouseActivity(hw.devices[1].path, "")
		e.CancelCapture()
		callbacks <- queued
	}()
	select {
	case queued := <-callbacks:
		if !queued {
			t.Fatal("activity rejected during apply")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("UI callbacks waited on HID")
	}
	unblock()
	awaitEngineTestValue(t, done, "apply return")
	if err := awaitEngineTestValue(t, saved, "serialized update"); err != nil {
		t.Fatal(err)
	}
	s := e.Snapshot()
	if _, stale := e.last["l1"]; stale || len(s.Devices) != 2 || s.CaptureUntil != 0 || s.Config.DeviceNames["v1"] != "new name" ||
		!e.scanRequested.Load() || !e.recoveryRequested["v1"] || e.eligible(e.activation.Load()) {
		t.Fatalf("lost arrival or stale commit: %+v, retries=%v", s, e.recoveryRequested)
	}
	hw.beforeApply = nil
	hw.devices[1].IdentityStatus = IdentityCurrent
	before := e.Counters()
	e.step(false)
	if after := e.Counters(); after.DeviceScans != before.DeviceScans+1 || after.BatteryQueries != before.BatteryQueries ||
		e.NeedsRecovery() || !slices.Equal(hw.writes[before.Writes:], []string{"l1", "v1"}) {
		t.Fatalf("queued work after release: counters=%+v writes=%v", after, hw.writes)
	}
}

func TestRemovalDuringEmptyScanCannotRestoreConfirmation(t *testing.T) {
	e, hw, _, _ := setup(t)
	e.step(false)
	path := hw.devices[0].path
	hw.beforeDiscover = func() { e.DeviceRemoved(path, "") }
	hw.devices = hw.devices[1:]
	e.Tick()
	if _, confirmed := e.last["l1"]; confirmed || !e.scanRequested.Load() {
		t.Fatal("empty result restored a retired baseline or consumed the removal")
	}
}

func TestManualApplyCannotConfirmRetiredSession(t *testing.T) {
	e, hw, _, _ := setup(t)
	c := e.Snapshot().Config
	c.AutoEnabled = false
	if err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	e.step(false)
	hw.beforeApply = func(d Device, _ Parameters) { e.DeviceRemoved(d.path, "") }
	done := make(chan error, 1)
	go func() { done <- e.ApplyManual("l1", "game") }()
	if err := awaitEngineTestValue(t, done, "manual apply"); !errors.Is(err, errSessionChanged) {
		t.Fatalf("removed receiver reported manual success: %v", err)
	}
	if _, ok := e.last["l1"]; ok {
		t.Fatal("manual confirmation survived removal")
	}
}

func TestRecheckSurvivesPausedOrUnknownForeground(t *testing.T) {
	for _, paused := range []bool{true, false} {
		e, base, _, _ := setup(t)
		e.step(false)
		hw := &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{}}
		e.hw = hw
		old := e.sessions["l1"].generation
		c := e.Snapshot().Config
		if paused {
			c.AutoEnabled = false
			if err := e.Update(c); err != nil {
				t.Fatal(err)
			}
		} else {
			e.foreground = func() (string, error) { return "", errors.New("no process") }
		}
		e.DeviceRemoved(base.devices[0].path, "")
		if _, ok := e.last["l1"]; ok || e.sessions["l1"].generation <= old {
			t.Fatal("removal retained the old session")
		}
		e.step(false)
		if len(hw.reads) != 0 || len(hw.writes) != 3 || e.Snapshot().Devices[0].Applied != nil {
			t.Fatal("ineligible reconnect performed I/O or reused confirmation")
		}
		c.AutoEnabled = true
		if err := e.Update(c); err != nil {
			t.Fatal(err)
		}
		e.foreground = func() (string, error) { return "notepad.exe", nil }
		e.step(false)
		if !slices.Equal(hw.reads, []string{"l1"}) || !slices.Equal(hw.writes[3:], []string{"l1"}) {
			t.Fatalf("paused=%v reads=%v writes=%v", paused, hw.reads, hw.writes)
		}
	}
}

func TestResumeCoalescesAndRechecksWithoutBackgroundPolling(t *testing.T) {
	e, base, _, _ := setup(t)
	e.step(false)
	hw := &stateRefreshHardware{fakeHardware: base, settings: map[string]Parameters{}}
	for _, d := range e.Snapshot().Devices {
		hw.settings[d.ID] = *d.Applied
	}
	e.hw = hw
	e.Resume()
	e.Resume()
	if len(e.last) != 0 {
		t.Fatal("pre-sleep confirmations survived resume")
	}
	e.step(false)
	e.step(false)
	if e.Counters().DeviceScans != 2 || len(hw.reads) != 3 || len(hw.writes) != 3 || hw.batteries != 0 {
		t.Fatalf("resume counters=%+v rechecks=%v", e.Counters(), hw.reads)
	}
}

func TestRefreshBelongsToOneVisibleActivation(t *testing.T) {
	e, base, _, _ := setup(t)
	hw := &stateRefreshHardware{fakeHardware: base}
	e.hw = hw
	e.step(false)
	e.SetForeground(true) // hidden tray menu
	e.RefreshDevices()
	e.SetVisible(true)
	e.step(false)
	if e.Counters().DeviceScans != 1 || hw.batteries != 0 {
		t.Fatal("hidden activation queued status work")
	}
	e.SetForeground(true)
	e.RefreshDevices()
	base.beforeDiscover = sync.OnceFunc(func() {
		e.SetForeground(false)
		e.SetForeground(true)
	})
	e.step(false)
	if len(hw.reads) != 0 || hw.batteries != 0 {
		t.Fatal("expired generation probed devices")
	}
	e.step(false)
	e.SetForeground(true)
	e.step(false)
	if e.Counters().DeviceScans != 3 || len(hw.reads) != 3 || hw.batteries != 3 {
		t.Fatalf("fresh activation duplicated or lost: %+v, reads=%v", e.Counters(), hw.reads)
	}
}

func TestCancelDueCaptureDuringDiscovery(t *testing.T) {
	e, hw, fg, _ := setup(t)
	*fg = "never-bind.exe"
	if err := e.Capture("game"); err != nil {
		t.Fatal(err)
	}
	e.state.CaptureUntil = 1
	hw.beforeDiscover = e.CancelCapture
	e.step(false)
	onDisk, err := LoadConfig(e.path)
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Bindings) != 1 || e.Snapshot().CaptureUntil != 0 {
		t.Fatal("cancelled capture persisted")
	}
}

type unsupportedHardware struct {
	*fakeHardware
	err error
}

func (h unsupportedHardware) Apply(Device, Parameters) error { return h.err }

func TestPermanentErrorsEndMouseRecovery(t *testing.T) {
	for _, err := range []error{lamzu.ErrTrajectoryUnsupported, platform.HIDConflict.Errorf("bank changed"),
		errors.Join(platform.HIDVerification.Errorf("readback mismatch")), platform.HIDProtocol.Errorf("malformed"), validateHardwareRequest(Device{Brand: "rapoo"}, Parameters{LOD: 7})} {
		if err == nil {
			t.Fatal("invalid test settings")
		}
		e, base, _, _ := setup(t)
		base.devices = base.devices[:1]
		base.devices[0].IdentityStatus = IdentityUnavailable
		e.hw = unsupportedHardware{base, err}
		e.step(false)
		if !e.NotifyMouseActivity(base.devices[0].path, "") {
			t.Fatal("activity not queued")
		}
		base.devices[0].IdentityStatus = IdentityCurrent
		e.step(false)
		if e.NeedsRecovery() || e.Snapshot().Devices[0].Applied != nil {
			t.Fatalf("non-retryable failure kept recovery: %v", err)
		}
	}
}

func TestMalformedReadDoesNotDeclareDeviceOffline(t *testing.T) {
	e, base, _, _ := setup(t)
	base.devices = base.devices[:1]
	base.devices[0].IdentityStatus = IdentityCurrent
	hw := &stateRefreshHardware{fakeHardware: base, readErr: platform.HIDProtocol.Errorf("invalid mode")}
	e.hw = hw
	e.step(false)
	activateWindow(e)
	e.step(false)
	if d := e.Snapshot().Devices[0]; e.NeedsRecovery() || d.Status == "离线" || d.IdentityStatus != IdentityCurrent || d.Applied != nil {
		t.Fatalf("malformed read entered recovery: %+v", d)
	}
	base.devices[0] = identityFailure(base.devices[0], platform.HIDInvalid.Errorf("invalid descriptor"))
	e.DevicesChanged()
	e.step(false)
	if d := e.Snapshot().Devices[0]; e.NeedsRecovery() || d.Status == "离线" || len(base.writes) != 1 || d.IdentityStatus != IdentityInvalid {
		t.Fatalf("invalid descriptor authorized write or recovery: %+v", d)
	}
}
