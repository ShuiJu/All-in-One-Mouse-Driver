package hub

import (
	"context"
	"testing"

	"mousehub/internal/rapoo"
)

type testBatteryStream struct {
	path    string
	report  func(int, *bool)
	stopped chan struct{}
}

type reportingHardware struct {
	*fakeHardware
	started chan testBatteryStream
}

func (h *reportingHardware) watchBattery(ctx context.Context, d rapoo.DeviceInfo, report func(int, *bool)) error {
	s := testBatteryStream{d.ReportPath, report, make(chan struct{})}
	defer close(s.stopped)
	select {
	case h.started <- s:
		<-ctx.Done()
	case <-ctx.Done():
	}
	return ctx.Err()
}

func TestBatteryReportsAreReceiverScopedAndPassive(t *testing.T) {
	e, hw, _, conflict := setup(t)
	hw.devices = []Device{
		{ID: "a", Brand: "rapoo", hid: deviceHandles{r: rapoo.DeviceInfo{PID: rapoo.PID, ReportPath: "input-a"}}},
		{ID: "b", Brand: "rapoo", hid: deviceHandles{r: rapoo.DeviceInfo{PID: rapoo.PIDVT2RT, ReportPath: "input-b"}}},
	}
	started := make(chan testBatteryStream, 8)
	e.hw = &reportingHardware{hw, started}
	e.conflicts = func() map[string]bool { return map[string]bool{"rapoo": *conflict} }
	steps := 0
	e.foreground = func() (string, error) { steps++; return "notepad.exe", nil }
	notified := make(chan State, 16)
	e.SetNotify(func() { notified <- e.Snapshot() })
	e.SetVisible(true)
	e.SetForeground(true)
	select {
	case <-e.wake: // setup's config update and SetVisible/SetForeground
	default:
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.Run(ctx) }()
	t.Cleanup(func() { cancel(); awaitEngineTestValue(t, done, "engine exit") })
	initial := awaitEngineTestValue(t, notified, "initial battery query")
	before := e.Counters()
	if before.BatteryQueries != 2 || *initial.Devices[1].Battery != 75 {
		t.Fatalf("startup read lost: %+v", initial.Devices)
	}
	streams := map[string]testBatteryStream{}
	for range 2 {
		s := awaitEngineTestValue(t, started, "battery listener")
		streams[s.path] = s
	}
	a, b := streams["input-a"], streams["input-b"]
	if a.report == nil || b.report == nil {
		t.Fatalf("wrong report interfaces: %v", streams)
	}
	off, on := false, true
	b.report(75, &off) // duplicate of the startup query
	b.report(75, &on)
	changed := awaitEngineTestValue(t, notified, "charging without percentage change")
	if changed.Devices[0].IsCharging() || !changed.Devices[1].IsCharging() {
		t.Fatalf("duplicate or wrong receiver notification: %+v", changed.Devices)
	}
	*changed.Devices[1].Charging = false
	if !e.Snapshot().Devices[1].IsCharging() {
		t.Fatal("snapshot mutation changed published charging state")
	}
	b.report(75, nil)
	if s := awaitEngineTestValue(t, notified, "unknown charging state"); s.Devices[1].Charging != nil {
		t.Fatal("unknown status retained the old charging flag")
	}
	a.report(0, &off)
	s := awaitEngineTestValue(t, notified, "empty battery")
	if *s.Devices[0].Battery != 0 || *s.Devices[1].Battery != 75 || e.Counters() != before || steps != 1 {
		t.Fatalf("reports caused a step or crossed receivers: %+v, %+v, steps=%d", s.Devices, e.Counters(), steps)
	}

	// A coalesced removal/arrival may leave the same ID and report path.
	e.DeviceRemoved("input-b", "")
	awaitEngineTestValue(t, b.stopped, "retired input handle")
	awaitEngineTestValue(t, notified, "reconnect")
	replacement := awaitEngineTestValue(t, started, "reopened listener")
	b.report(99, &on)
	replacement.report(52, &off)
	if s := awaitEngineTestValue(t, notified, "new receiver report"); *s.Devices[1].Battery != 52 {
		t.Fatalf("retired reader overwrote the new receiver: %+v", s.Devices)
	}
	*conflict = true
	e.Wake()
	awaitEngineTestValue(t, notified, "conflict")
	awaitEngineTestValue(t, a.stopped, "VT3s conflict shutdown")
	awaitEngineTestValue(t, replacement.stopped, "VT2 conflict shutdown")
	*conflict = false
	e.Wake()
	awaitEngineTestValue(t, notified, "conflict resolved")
	for range 2 {
		stream := awaitEngineTestValue(t, started, "resumed input")
		streams[stream.path] = stream
	}
	hw.devices = hw.devices[:1]
	e.DevicesChanged()
	awaitEngineTestValue(t, notified, "device removal")
	awaitEngineTestValue(t, streams["input-b"].stopped, "removed receiver shutdown")
	cancel()
	awaitEngineTestValue(t, done, "Run shutdown")
	select {
	case <-streams["input-a"].stopped:
	default:
		t.Fatal("Run returned before closing the remaining reader")
	}
}
