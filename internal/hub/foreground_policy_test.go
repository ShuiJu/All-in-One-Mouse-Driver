package hub

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mousehub/internal/rapoo"
)

type policyTestHardware struct {
	mu             sync.Mutex
	devices        []Device
	discovers      atomic.Int64
	batteryQueries atomic.Int64
	settingsReads  atomic.Int64
	mouseBattery   atomic.Int64
	mouseReads     atomic.Int64
	headsetRefresh atomic.Int64
	watchStarts    chan testBatteryStream
}

func (h *policyTestHardware) Discover(blocked map[string]bool) ([]Device, error) {
	h.discovers.Add(1)
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Device(nil), h.devices...), nil
}

func (h *policyTestHardware) Apply(Device, Parameters) error { return nil }

func (h *policyTestHardware) Battery(d Device) (*int, *bool) {
	h.batteryQueries.Add(1)
	if d.Brand != "moondrop" {
		h.mouseBattery.Add(1)
	}
	v, ch := 80, false
	return &v, &ch
}

func (h *policyTestHardware) ReadSettings(d Device) (Parameters, error) {
	h.settingsReads.Add(1)
	if d.Brand != "moondrop" {
		h.mouseReads.Add(1)
	}
	return Parameters{}, nil
}

func (h *policyTestHardware) RefreshIdentity(d Device) Device {
	if d.Brand == "moondrop" {
		h.headsetRefresh.Add(1)
		d = testHeadset(d.ID, IdentityCurrent)
		b := 77
		d.Battery = &b
		p := Parameters{MicGainEnabled: true, MicGain: 15}
		d.Applied = &p
	}
	return d
}

func (h *policyTestHardware) watchBattery(ctx context.Context, d rapoo.DeviceInfo, report func(int, *bool)) error {
	s := testBatteryStream{path: d.ReportPath, report: report, stopped: make(chan struct{})}
	defer close(s.stopped)
	select {
	case h.watchStarts <- s:
		<-ctx.Done()
	case <-ctx.Done():
	}
	return ctx.Err()
}

func TestVisibleButBackgroundedDisablesPollingTimerAndWatchBattery(t *testing.T) {
	hw := &policyTestHardware{
		devices: []Device{
			testHeadset("headset", IdentityCurrent),
			{ID: "op1", Brand: "endgame", Name: "OP1w 4K v2", path: "op1", IdentityStatus: IdentityCurrent},
			{ID: "vt2", Brand: "rapoo", Name: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, path: "vt2",
				IdentityStatus: IdentityCurrent, hid: deviceHandles{r: rapoo.DeviceInfo{PID: rapoo.PIDVT2RT, ReportPath: "vt2-col08"}}},
		},
		watchStarts: make(chan testBatteryStream, 8),
	}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return "notepad.exe", nil },
		func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	// Make VT2 RT profile complete so initial step won't stall waiting for defaults.
	cfg := e.Snapshot().Config
	for i := range cfg.Profiles {
		*cfg.Profiles[i].EditDevice(hw.devices[2]) = Parameters{
			Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true, Sleep: 120,
			RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo,
			RapooRT: rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 1,
				RTLevelLeft: 1, RTLevelRight: 1, BeepPressLeft: 1, BeepReleaseLeft: 1, BeepPressRight: 1, BeepReleaseRight: 1},
		}
	}
	if err := e.Update(cfg); err != nil {
		t.Fatal(err)
	}
	select {
	case <-e.wake:
	default:
	}

	// Visible on second monitor / covered by borderless fullscreen game, NOT foreground!
	e.SetVisible(true)
	e.SetForeground(false)
	select {
	case <-e.wake:
	default:
	}

	notified := make(chan struct{}, 16)
	e.SetNotify(func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	const interval = 30 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.run(ctx, interval) }()
	t.Cleanup(func() { cancel(); awaitEngineTestValue(t, done, "engine exit") })

	awaitEngineTestValue(t, notified, "startup step")

	// Rule 1: DevicesChanged and NotifyMouseActivity must NEVER poll battery when backgrounded.
	e.DevicesChanged()
	awaitEngineTestValue(t, notified, "background device change")
	e.io.Lock()
	e.mu.Lock()
	e.recoveryTargets["op1"] = true
	e.recoveryPending.Store(true)
	e.mu.Unlock()
	queued := e.NotifyMouseActivity("op1", "")
	e.io.Unlock()
	if !queued {
		t.Fatal("expected activity to be queued")
	}
	awaitEngineTestValue(t, notified, "background activity")
	if got := hw.batteryQueries.Load(); got != 0 {
		t.Fatalf("backgrounded engine queried battery %d times", got)
	}

	// Rule 2 & 3: No periodic headset refresh and no WatchBattery listener while backgrounded.
	<-time.After(4 * interval)
	if got := hw.headsetRefresh.Load(); got != 0 {
		t.Fatalf("backgrounded engine ran periodic headset refresh %d times", got)
	}
	select {
	case s := <-hw.watchStarts:
		t.Fatalf("WatchBattery started while backgrounded: %s", s.path)
	default:
	}

	// Bringing Mouse Hub to the foreground starts WatchBattery and polls battery once on refresh.
	e.SetForeground(true)
	e.RefreshDevices()
	stream := awaitEngineTestValue(t, hw.watchStarts, "foreground WatchBattery start")
	awaitEngineTestValue(t, notified, "foreground refresh")
	if hw.mouseBattery.Load() == 0 {
		t.Fatal("foreground refresh did not query mouse battery")
	}

	// Switching back to a game (visible stays true, foreground becomes false) cancels WatchBattery immediately.
	e.SetForeground(false)
	awaitEngineTestValue(t, stream.stopped, "background WatchBattery shutdown")
	beforeRefresh := hw.headsetRefresh.Load()
	<-time.After(4 * interval)
	if hw.headsetRefresh.Load() != beforeRefresh {
		t.Fatalf("periodic timer kept firing after losing foreground: %d -> %d", beforeRefresh, hw.headsetRefresh.Load())
	}
}

func TestForegroundPeriodicRefreshTouchesOnlyHeadset(t *testing.T) {
	hw := &policyTestHardware{
		devices: []Device{
			testHeadset("headset", IdentityCurrent),
			{ID: "op1", Brand: "endgame", Name: "OP1w 4K v2", path: "op1", IdentityStatus: IdentityCurrent},
			{ID: "vt2", Brand: "rapoo", Name: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, path: "vt2",
				IdentityStatus: IdentityCurrent, hid: deviceHandles{r: rapoo.DeviceInfo{PID: rapoo.PIDVT2RT}}},
		},
		watchStarts: make(chan testBatteryStream, 8),
	}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return "notepad.exe", nil },
		func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	cfg := e.Snapshot().Config
	for i := range cfg.Profiles {
		*cfg.Profiles[i].EditDevice(hw.devices[2]) = Parameters{
			Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true, Sleep: 120,
			RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo,
			RapooRT: rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 1,
				RTLevelLeft: 1, RTLevelRight: 1, BeepPressLeft: 1, BeepReleaseLeft: 1, BeepPressRight: 1, BeepReleaseRight: 1},
		}
	}
	if err := e.Update(cfg); err != nil {
		t.Fatal(err)
	}

	e.SetVisible(true)
	e.SetForeground(true)
	e.step(false)

	// Reset counters after initial startup scan.
	hw.discovers.Store(0)
	hw.mouseBattery.Store(0)
	hw.mouseReads.Store(0)
	hw.headsetRefresh.Store(0)

	if !e.stepWithRefresh(false, true) {
		t.Fatal("periodic headset refresh did not run in foreground")
	}
	if hw.headsetRefresh.Load() != 1 {
		t.Fatalf("headset refresh count = %d, want 1", hw.headsetRefresh.Load())
	}
	if hw.discovers.Load() != 0 || hw.mouseBattery.Load() != 0 || hw.mouseReads.Load() != 0 {
		t.Fatalf("periodic refresh touched mice: discovers=%d mouseBattery=%d mouseReads=%d",
			hw.discovers.Load(), hw.mouseBattery.Load(), hw.mouseReads.Load())
	}
	if got := e.Snapshot().Devices[0].Battery; got == nil || *got != 77 {
		t.Fatalf("headset battery was not updated by periodic refresh: %v", got)
	}

	// SetVisible(false) automatically drops foregroundActive.
	e.SetVisible(false)
	if e.stepWithRefresh(false, true) {
		t.Fatal("periodic refresh ran after SetVisible(false)")
	}
}

func TestForegroundBackgroundToggleWatchBatteryConcurrency(t *testing.T) {
	var started, exited atomic.Int64
	hw := &policyTestHardware{
		devices: []Device{
			{ID: "vt2", Brand: "rapoo", Name: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, path: "vt2",
				IdentityStatus: IdentityCurrent, hid: deviceHandles{r: rapoo.DeviceInfo{PID: rapoo.PIDVT2RT, ReportPath: "vt2-col08"}}},
		},
		watchStarts: make(chan testBatteryStream, 256),
	}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return "notepad.exe", nil },
		func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.Run(ctx) }()

	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for {
			select {
			case s := <-hw.watchStarts:
				started.Add(1)
				go func(st testBatteryStream) {
					<-st.stopped
					exited.Add(1)
				}(s)
			case <-done:
				for {
					select {
					case s := <-hw.watchStarts:
						started.Add(1)
						<-s.stopped
						exited.Add(1)
					default:
						return
					}
				}
			}
		}
	}()

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				e.SetVisible(i%5 != 0)
				e.SetForeground(i%2 == 0)
				e.RefreshDevices()
			}
		}()
	}
	wg.Wait()
	cancel()
	awaitEngineTestValue(t, done, "engine exit")
	awaitEngineTestValue(t, drainDone, "drain exit")
	deadline := time.Now().Add(2 * time.Second)
	for exited.Load() < started.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if exited.Load() != started.Load() {
		t.Fatalf("WatchBattery goroutine leak: started=%d exited=%d", started.Load(), exited.Load())
	}
}

type diffCall struct {
	bank byte
	id   string
	prev *Parameters
	next Parameters
}

type diffSpyHardware struct {
	fakeHardware
	diffCalls []diffCall
}

func (h *diffSpyHardware) ApplyRapoo(d Device, prev *rapoo.Baseline, next Parameters) (byte, error) {
	if prev == nil {
		return 3, h.Apply(d, next)
	}
	p := rapooParameters(prev.Settings)
	h.diffCalls = append(h.diffCalls, diffCall{id: d.ID, prev: &p, next: next, bank: prev.ActiveBank})
	return 3, nil
}

func TestEngineUsesApplyDiffOnlyWithCleanConfirmedBaseline(t *testing.T) {
	d := Device{ID: "vt2", Brand: "rapoo", Name: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, path: "vt2", IdentityStatus: IdentityCurrent}
	rt := rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3,
		RTLeft: true, RTRight: true, RTLevelLeft: 2, RTLevelRight: 2,
		BeepPressLeft: 1, BeepReleaseLeft: 1, BeepPressRight: 1, BeepReleaseRight: 1}
	daily := Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true, Sleep: 120,
		RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo, RapooRT: rt}
	game := daily
	game.Poll, game.Mode, game.Sleep = 4000, rapoo.ModeFrenzy, 600

	fg := "notepad.exe"
	hw := &diffSpyHardware{fakeHardware: fakeHardware{devices: []Device{d}}}
	e, err := NewEngine(filepath.Join(t.TempDir(), "config.json"), hw,
		func() (string, error) { return fg, nil },
		func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	cfg := e.Snapshot().Config
	*cfg.Profiles[0].EditDevice(d) = daily
	*cfg.Profiles[1].EditDevice(d) = game
	if err := cfg.Bind("cs2.exe", "game"); err != nil {
		t.Fatal(err)
	}
	if err := e.Update(cfg); err != nil {
		t.Fatal(err)
	}

	// First apply has no confirmed baseline -> must use full Apply.
	e.step(false)
	if len(hw.writes) != 1 || len(hw.diffCalls) != 0 {
		t.Fatalf("first apply: writes=%d diffCalls=%d", len(hw.writes), len(hw.diffCalls))
	}

	// Switch daily -> game with clean baseline -> must use ApplyDiff with prev=daily.
	fg = "cs2.exe"
	e.step(false)
	if len(hw.diffCalls) != 1 || hw.diffCalls[0].bank != 3 || hw.diffCalls[0].prev == nil || *hw.diffCalls[0].prev != daily || hw.diffCalls[0].next != game {
		t.Fatalf("profile switch did not use expected diff baseline: %+v", hw.diffCalls)
	}

	// Simulated drift clears clean baseline -> switching back must use full Apply.
	e.mu.Lock()
	cached := e.last[d.ID]
	cached.driftProfile = "game"
	e.last[d.ID] = cached
	e.mu.Unlock()
	fg = "notepad.exe"
	e.step(false)
	if len(hw.writes) != 2 || len(hw.diffCalls) != 1 {
		t.Fatalf("drifted apply did not fall back to full Apply: writes=%d diffCalls=%d", len(hw.writes), len(hw.diffCalls))
	}

	// Reconnect invalidates cache -> must use full Apply.
	e.DeviceRemoved(d.path, "")
	fg = "cs2.exe"
	e.step(false)
	if len(hw.writes) != 3 || len(hw.diffCalls) != 1 {
		t.Fatalf("reconnect apply did not fall back to full Apply: writes=%d diffCalls=%d", len(hw.writes), len(hw.diffCalls))
	}

	// Manual apply always uses full Apply.
	cfg = e.Snapshot().Config
	cfg.AutoEnabled = false
	if err := e.Update(cfg); err != nil {
		t.Fatal(err)
	}
	if err := e.ApplyManual(d.ID, "daily"); err != nil {
		t.Fatal(err)
	}
	if len(hw.writes) != 4 || len(hw.diffCalls) != 1 {
		t.Fatalf("manual apply did not use full Apply: writes=%d diffCalls=%d", len(hw.writes), len(hw.diffCalls))
	}
}
