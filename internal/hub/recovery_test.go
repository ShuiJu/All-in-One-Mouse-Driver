package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSleepingReceiversSkipHIDAndKeepBattery(t *testing.T) {
	for _, brand := range []string{"lamzu", "vaxee", "endgame"} {
		t.Run(brand, func(t *testing.T) {
			e, base, _, _ := setup(t)
			activateWindow(e)
			base.devices = []Device{{ID: "receiver", Brand: brand, MouseModel: "known", IdentityStatus: IdentityCurrent}}
			hw := &recoveryHardware{fakeHardware: base}
			e.hw = hw
			e.step(false)
			base.devices[0].MouseModel = ""
			base.devices[0].IdentityStatus = IdentityUnavailable
			before := e.Counters()
			e.RefreshDevices()
			e.step(false)
			d := e.Snapshot().Devices[0]
			if d.Status != "离线" || d.IdentityStatus != IdentityCached || d.Applied != nil || d.Battery == nil || *d.Battery != 75 || !d.IsCharging() || !e.NeedsRecovery() {
				t.Fatalf("sleeping device lost battery/identity or was not queued: %+v", d)
			}
			if after := e.Counters(); after.Writes != before.Writes || after.BatteryQueries != before.BatteryQueries || hw.reads != 0 {
				t.Fatalf("sleeping device received HID commands: before=%+v after=%+v reads=%d", before, after, hw.reads)
			}
		})
	}
}

type recoveryHardware struct {
	*fakeHardware
	batteryFails bool
	reads        int
	readErr      error
	refreshes    int
	refresh      func(Device) Device
	want         Parameters
}

func (h *recoveryHardware) Battery(Device) (*int, *bool) {
	if h.batteryFails {
		return nil, nil
	}
	v, charging := 75, true
	return &v, &charging
}

func (h *recoveryHardware) ReadSettings(Device) (Parameters, error) {
	h.reads++
	return h.want, h.readErr
}

func (h *recoveryHardware) RefreshIdentity(d Device) Device {
	h.refreshes++
	if h.refresh != nil {
		return h.refresh(d)
	}
	return h.fakeHardware.RefreshIdentity(d)
}

func TestStatusRefreshFailureQueuesReceiverRecovery(t *testing.T) {
	for _, brand := range []string{"lamzu", "vaxee", "endgame"} {
		t.Run(brand, func(t *testing.T) {
			e, base, _, _ := setup(t)
			activateWindow(e)
			d := Device{ID: "receiver", Brand: brand, path: "test-path", MouseModel: "known", IdentityStatus: IdentityCurrent}
			base.devices = []Device{d}
			hw := &recoveryHardware{fakeHardware: base}
			hw.want, _ = e.Snapshot().Config.Resolve(d, "notepad.exe")
			e.hw = hw
			e.step(false)
			hw.batteryFails = true
			if err := e.PrepareRefresh("")(); err != nil {
				t.Fatal(err)
			}
			if got := e.Snapshot().Devices[0]; got.Battery == nil || *got.Battery != 75 || !got.IsCharging() {
				t.Fatalf("failed battery query during manual refresh lost same-session data: %+v", got)
			}
			hw.readErr = errors.New("mouse sleeping")
			e.RefreshDevices()
			e.step(false)
			got := e.Snapshot().Devices[0]
			if got.Status != "离线" || got.IdentityStatus != IdentityCached || got.Applied != nil || !e.NeedsRecovery() || got.Battery == nil || *got.Battery != 75 || !got.IsCharging() {
				t.Fatalf("failed refresh lost cached battery or failed to queue: %+v", got)
			}
			before := e.Counters()
			e.step(false)
			if after := e.Counters(); after.Writes != before.Writes || after.BatteryQueries != before.BatteryQueries {
				t.Fatal("an idle wake retried the failed refresh")
			}
			if !e.NotifyMouseActivity(d.path, "") {
				t.Fatal("receiver activity was not accepted")
			}
			e.step(false)
			got = e.Snapshot().Devices[0]
			if after := e.Counters(); after.DeviceScans != before.DeviceScans || after.Writes != before.Writes+1 || got.Status != "已应用" || got.IdentityStatus != IdentityCurrent || e.NeedsRecovery() || hw.refreshes != 1 {
				t.Fatalf("activity did not recover receiver in place: %+v counters=%+v", got, after)
			}
		})
	}
}

func TestActivityCompletesIdentityAndCapabilitiesAfterSleepingStartup(t *testing.T) {
	for _, tc := range []struct{ brand, model, identity string }{
		{"lamzu", "INCA", IdentityCurrent},
		{"vaxee", "VAXEE E1", IdentityCurrent},
		{"vaxee", "", IdentityUnknown},
		{"endgame", "OP1w 4K v2", IdentityCurrent},
	} {
		t.Run(tc.brand+"/"+tc.identity, func(t *testing.T) {
			e, base, _, _ := setup(t)
			d := Device{ID: "receiver", Brand: tc.brand, path: "test-path", Name: "receiver", IdentityStatus: IdentityUnavailable}
			base.devices = []Device{d}
			if tc.brand == "lamzu" {
				c := e.Snapshot().Config
				c.Profiles[0].Settings["lamzu"].Trajectory = "smooth"
				if err := e.Update(c); err != nil {
					t.Fatal(err)
				}
			}
			hw := &recoveryHardware{fakeHardware: base, refresh: func(d Device) Device {
				setMouseIdentity(&d, 0x1234, tc.model, "mouse reply")
				d.Name = tc.model
				d.TrajectorySupported = tc.brand == "lamzu" || tc.brand == "vaxee"
				d.GlassMode = tc.brand == "endgame"
				return d
			}}
			base.beforeApply = func(d Device, p Parameters) {
				if tc.brand == "lamzu" && p.Trajectory != "smooth" {
					t.Fatalf("wake did not apply the configured TR/v1 trajectory: %+v", p)
				}
				if d.MouseModel != tc.model || d.IdentityStatus != tc.identity || (tc.brand == "lamzu" && !d.TrajectorySupported) || (tc.brand == "endgame" && !d.GlassMode) {
					t.Fatalf("Apply did not receive refreshed identity/capabilities: %+v", d)
				}
			}
			e.hw = hw
			e.step(false)
			if e.Counters().Writes != 0 || !e.NotifyMouseActivity(d.path, "") {
				t.Fatal("sleeping startup was not queued without writing")
			}
			e.step(false)
			e.step(false)
			got := e.Snapshot().Devices[0]
			if e.Counters().DeviceScans != 1 || e.Counters().Writes != 1 || hw.refreshes != 1 || got.Status != "已应用" || got.IdentityStatus != tc.identity || got.MouseModel != tc.model || got.Name != tc.model || e.NeedsRecovery() {
				t.Fatalf("recovered identity did not persist across ordinary wakes: %+v, counters=%+v", got, e.Counters())
			}
		})
	}
}

func TestActivityReadbackConfirmsOnlineWithoutForeground(t *testing.T) {
	e, base, _, _ := setup(t)
	d := Device{ID: "receiver", Brand: "lamzu", path: "test-path", IdentityStatus: IdentityUnavailable, MousePID: 0x1234}
	base.devices = []Device{d}
	e.foreground = func() (string, error) { return "", errors.New("no foreground") }
	hw := &recoveryHardware{fakeHardware: base, want: Parameters{Mode: "office", Poll: 1000}, refresh: func(d Device) Device {
		setMouseIdentity(&d, 0x1234, "", "valid unknown PID")
		return d
	}}
	e.hw = hw
	e.step(false)
	if !e.NotifyMouseActivity(d.path, "") {
		t.Fatal("no recovery target")
	}
	activateWindow(e)
	e.RefreshDevices() // Coalesces with activity; readback confirms responsiveness.
	e.step(false)
	got := e.Snapshot().Devices[0]
	if got.IdentityStatus != IdentityUnknown || got.Applied == nil || got.Status == "离线" || e.NeedsRecovery() || e.Counters().Writes != 0 {
		t.Fatalf("readback did not confirm the unknown mouse: %+v", got)
	}
}

func TestSleepApplyFailuresAreDeduplicatedAcrossRetries(t *testing.T) {
	e, hw, _, _ := setup(t)
	d := Device{ID: "receiver", Brand: "lamzu", path: "test-path", IdentityStatus: IdentityUnavailable}
	hw.devices = []Device{d}
	hw.fail = true
	e.step(false)
	hw.devices[0].IdentityStatus = IdentityCurrent // awake again, but the write still fails
	for i := range 3 {
		if i > 0 {
			// Simulate elapsed cooldown on this single-threaded engine.
			delete(e.recoveryLastNano, d.ID)
		}
		if !e.NotifyMouseActivity(d.path, "") {
			t.Fatal("retry was not queued")
		}
		e.step(false)
		if got := e.Snapshot().Devices[0]; !strings.HasPrefix(got.Status, "应用失败：") || got.Applied != nil || !e.NeedsRecovery() {
			t.Fatalf("failed retry did not remain pending: %+v", got)
		}
	}
	failures := 0
	for _, event := range e.Snapshot().Events {
		if strings.Contains(event.Message, "应用失败：") {
			failures++
		}
	}
	if len(hw.writes) != 3 || failures != 1 {
		t.Fatalf("writes=%v; failure events=%d", hw.writes, failures)
	}
}

// Hardware methods run serially; atomics model physical state changing from
// outside the engine while the event loop and API clients run concurrently.
type concurrentRecoveryHardware struct{ awake atomic.Bool }

const concurrentRecoveryPath = `\\?\hid#vid_37b0&pid_0010&mi_02#concurrent`

func (h *concurrentRecoveryHardware) Discover(blocked map[string]bool) ([]Device, error) {
	return []Device{h.RefreshIdentity(Device{ID: "receiver", Brand: "lamzu", path: concurrentRecoveryPath})}, nil
}
func (h *concurrentRecoveryHardware) RefreshIdentity(d Device) Device {
	if h.awake.Load() {
		setMouseIdentity(&d, 9, "INCA", "mouse reply")
	} else {
		d.IdentityStatus = IdentityUnavailable
	}
	return d
}
func (h *concurrentRecoveryHardware) Apply(Device, Parameters) error {
	if !h.awake.Load() {
		return errors.New("mouse sleeping")
	}
	return nil
}
func (h *concurrentRecoveryHardware) Battery(Device) (*int, *bool) {
	p, charging := 75, true
	return &p, &charging
}
func (h *concurrentRecoveryHardware) ReadSettings(Device) (Parameters, error) {
	if !h.awake.Load() {
		return Parameters{}, errors.New("mouse sleeping")
	}
	return Parameters{Mode: "office", Poll: 1000, Sleep: 30}, nil
}

func TestConcurrentActivityRefreshUpdateAndSnapshot(t *testing.T) {
	e, _, _, _ := setup(t)
	activateWindow(e)
	hw := &concurrentRecoveryHardware{}
	e.hw = hw
	e.step(false)
	if !e.NeedsRecovery() {
		t.Fatal("sleeping device was not queued at startup")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	notified := make(chan struct{}, 1)
	e.SetNotify(func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	runDone := make(chan struct{})
	go func() { e.Run(ctx); close(runDone) }()

	var wg sync.WaitGroup
	var accepted atomic.Int32
	start := make(chan struct{})
	worker := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn()
		}()
	}
	for i := range 4 {
		worker(func() {
			for range 100 {
				if e.NotifyMouseActivity(concurrentRecoveryPath, "") {
					accepted.Add(1)
				}
			}
		})
		worker(func() {
			for range 100 {
				e.RefreshDevices()
				if e.NotifyMouseActivity("unrelated", "") {
					t.Error("activity from another receiver was accepted")
				}
			}
		})
		worker(func() {
			for n := range 8 {
				c := e.Snapshot().Config
				c.DeviceNames["receiver"] = fmt.Sprintf("worker %d/%d", i, n)
				if err := e.Update(c); err != nil {
					t.Error(err)
					return
				}
				c.DeviceNames["receiver"] = "mutated"
			}
		})
		worker(func() {
			for range 200 {
				s := e.Snapshot()
				if len(s.Devices) != 1 || s.Devices[0].ID != "receiver" || s.Devices[0].Status != "离线" || s.Devices[0].Applied != nil || s.Config.DeviceNames["receiver"] == "mutated" {
					t.Errorf("inconsistent or aliased snapshot: %+v", s)
					return
				}
				s.Devices[0].ID = "mutated"
				s.Config.DeviceNames["receiver"] = "mutated"
			}
		})
	}
	workersDone := make(chan struct{})
	go func() { wg.Wait(); close(workersDone) }()
	close(start)
	awaitEngineTestValue(t, workersDone, "concurrent recovery API clients")
	if accepted.Load() < 1 {
		t.Fatal("no concurrent activity was queued")
	}

	hw.awake.Store(true)
	e.RefreshDevices()
	// Verify the event loop converges after the concurrent producers stop.
	for {
		d := e.Snapshot().Devices[0]
		if d.IdentityStatus == IdentityCurrent && d.Status == "已应用" && d.Applied != nil {
			if e.NeedsRecovery() || d.MouseModel != "INCA" || d.Battery == nil || *d.Battery != 75 || d.Applied.Poll != 1000 {
				t.Fatalf("inconsistent final recovery: %+v", d)
			}
			break
		}
		awaitEngineTestValue(t, notified, "online publication after stress")
	}
	cancel()
	awaitEngineTestValue(t, runDone, "engine shutdown after stress")
}

func TestFailedIdentityRecoveryCannotAuthorizeWrites(t *testing.T) {
	e, base, _, _ := setup(t)
	activateWindow(e)
	base.devices = []Device{{ID: "mouse", Brand: "lamzu", path: "mouse", MouseModel: "INCA", IdentityStatus: IdentityCached}}
	hw := &recoveryHardware{fakeHardware: base, refresh: func(d Device) Device {
		return Device{ID: d.ID, path: d.path, Brand: d.Brand, IdentityStatus: IdentityUnavailable}
	}}
	e.hw = hw
	e.step(false)
	if !e.NotifyMouseActivity("mouse", "") {
		t.Fatal("expected recovery activity")
	}
	e.RefreshDevices()
	e.step(false)
	if d := e.Snapshot().Devices[0]; hw.refreshes != 1 || d.IdentityStatus != IdentityCached || d.Applied != nil ||
		hw.reads != 0 || len(base.writes) != 0 || e.Counters().BatteryQueries != 0 || !e.NeedsRecovery() {
		t.Fatalf("failed identity refresh escaped the offline gate: %+v", d)
	}
	c := e.Snapshot().Config
	c.AutoEnabled = false
	if err := e.Update(c); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{IdentityCached, IdentityUnavailable, IdentityDisconnected} {
		e.state.Devices[0].IdentityStatus = status
		if err := e.ApplyManual("mouse", "daily"); err == nil || len(base.writes) != 0 {
			t.Fatalf("manual write allowed for %s", status)
		}
	}
}
