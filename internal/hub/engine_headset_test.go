package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"mousehub/internal/moondrop"
)

type headsetEngineHardware struct {
	*fakeHardware
	refresh   func(Device) Device
	refreshes map[string]int
	reads     int
	readErr   error
	applyErr  error
}

func (h *headsetEngineHardware) RefreshIdentity(d Device) Device {
	h.refreshes[d.ID]++
	if h.refresh != nil {
		return h.refresh(d)
	}
	return d
}

func (h *headsetEngineHardware) Apply(d Device, p Parameters) error {
	if err := h.fakeHardware.Apply(d, p); err != nil {
		return err
	}
	return h.applyErr
}

func (h *headsetEngineHardware) ReadSettings(Device) (Parameters, error) {
	h.reads++
	return Parameters{}, h.readErr
}

func testHeadset(id string, status string) Device {
	d := Device{ID: id, Brand: "moondrop", Name: "MOONDROP GM01 Pro", path: id, IdentityStatus: status}
	if status == IdentityCurrent {
		d.MouseModel = d.Name
		d.Firmware = "1.5.0"
		d.MicENCSupported, d.MicGainSupported = true, true
	}
	return d
}

func TestHeadsetForegroundRecoveryIsRateLimitedPerDevice(t *testing.T) {
	e, base, fg, _ := setup(t)
	e.SetForeground(true)
	a := testHeadset("headset-a", IdentityUnavailable)
	b := testHeadset("headset-b", IdentityUnavailable)
	base.devices = []Device{a, b}
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}}
	e.hw = hw
	e.step(false)
	if e.NeedsRecovery() || e.NotifyMouseActivity(a.path, "") || len(base.writes) != 0 || base.batteries != 0 {
		t.Fatal("offline headsets registered mouse recovery or were queried for battery/settings")
	}

	// The scan just inspected both offline receivers. A foreground switch
	// during that first cooldown must not probe either one.
	*fg = "cs2.exe"
	e.step(false)
	if len(hw.refreshes) != 0 {
		t.Fatalf("immediately retried the scan: %v", hw.refreshes)
	}
	hw.refresh = func(d Device) Device {
		d = testHeadset(d.ID, IdentityCurrent)
		if d.ID == a.ID {
			battery := 93
			d.Battery = &battery
		}
		return d
	}
	e.headsetProbeAt[a.ID] = time.Now().Add(-headsetRecoveryCooldown)
	e.step(false)
	got := e.Snapshot()
	if hw.refreshes[a.ID] != 1 || hw.refreshes[b.ID] != 0 || hw.batteries != 0 || e.Counters().DeviceScans != 1 {
		t.Fatalf("wrong in-place recovery or duplicate battery query: probes=%v battery=%d scans=%d", hw.refreshes, hw.batteries, e.Counters().DeviceScans)
	}
	wantSettings := Parameters{MicGainEnabled: true, MicGain: 15}
	if d := got.Devices[0]; d.IdentityStatus != IdentityCurrent || d.Battery == nil || *d.Battery != 93 || d.Applied == nil || *d.Applied != wantSettings || d.Profile != "game" || d.Firmware != "1.5.0" || !d.MicENCSupported || !d.MicGainSupported {
		t.Fatalf("game profile was not applied to the recovered headset: %+v", d)
	}
	if want := a.Name + " → game · 降噪关 · 增益 +15 dB"; got.Events[0].Message != want || len(base.writes) != 1 {
		t.Fatalf("wrong headset apply event or write count: %v writes=%v", got.Events, base.writes)
	}

	*fg = "notepad.exe"
	e.headsetProbeAt[b.ID] = time.Now().Add(-headsetRecoveryCooldown)
	e.step(false)
	got = e.Snapshot()
	if d := got.Devices[1]; hw.refreshes[b.ID] != 1 || hw.batteries != 1 || d.Battery == nil || *d.Battery != 75 || d.Applied == nil || *d.Applied != wantSettings || d.Profile != "daily" {
		t.Fatalf("recovery without a battery observation did not read and apply: %+v battery calls=%d", d, hw.batteries)
	}
	if want := b.Name + " → daily · 降噪关 · 增益 +15 dB"; len(base.writes) != 2 || got.Events[0].Message != want {
		t.Fatalf("wrong daily event or write count: %v writes=%v", got.Events, base.writes)
	}
	if e.NeedsRecovery() {
		t.Fatal("recovered headset left mouse recovery enabled")
	}
}

func TestHeadsetRecoveryRespectsConflictAndPause(t *testing.T) {
	e, base, _, _ := setup(t)
	e.SetForeground(true)
	d := testHeadset("headset", IdentityUnavailable)
	base.devices = []Device{d, {ID: "mouse", Brand: "lamzu", path: "mouse", IdentityStatus: IdentityUnavailable}}
	conflict := true
	e.conflicts = func() map[string]bool { return map[string]bool{"moondrop": conflict} }
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}, refresh: func(d Device) Device {
		actual := Parameters{MicENC: true}
		d = testHeadset(d.ID, IdentityCurrent)
		d.Applied = &actual
		return d
	}}
	e.hw = hw
	e.step(false)
	if !e.NeedsRecovery() || e.NotifyMouseActivity(d.path, "") || !e.NotifyMouseActivity("mouse", "") {
		t.Fatal("a pending mouse must enable mouse recovery for the mouse only")
	}
	// Clear the mouse activity queued above; this test targets the headset.
	e.recoveryRequested = nil
	e.headsetProbeAt[d.ID] = time.Now().Add(-headsetRecoveryCooldown)
	e.step(false)
	if len(hw.refreshes) != 0 || len(base.writes) != 0 || hw.batteries != 0 {
		t.Fatal("headset recovery communicated during a conflict")
	}

	cfg := e.Snapshot().Config
	cfg.AutoEnabled = false
	if err := e.Update(cfg); err != nil {
		t.Fatal(err)
	}
	conflict = false
	e.step(false)
	s := e.Snapshot()
	if got := s.Devices[0]; hw.refreshes[d.ID] != 1 || hw.batteries != 1 || hw.reads != 0 || len(base.writes) != 0 || got.Status != "自动切换已暂停" || got.IdentityStatus != IdentityCurrent || got.Applied == nil || !got.Applied.MicENC || got.Battery == nil {
		t.Fatalf("paused recovery did not observe without applying: %+v, probes=%v writes=%v battery=%d reads=%d", got, hw.refreshes, base.writes, hw.batteries, hw.reads)
	}
	if e.NeedsRecovery() {
		t.Fatal("paused mouse remained a recovery input target")
	}
}

func TestHeadsetRefreshUsesInspectionSnapshot(t *testing.T) {
	e, base, _, _ := setup(t)
	d := testHeadset("headset", IdentityCurrent)
	charge := 81
	d.Battery = &charge
	base.devices = []Device{d}
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}}
	e.hw = hw
	e.step(false)
	if got := e.Snapshot().Devices[0]; got.Battery == nil || *got.Battery != 81 || hw.batteries != 0 {
		t.Fatalf("startup lost the scanned battery reading or duplicated it: %+v", got)
	}

	actual := Parameters{MicENC: true, MicGainEnabled: true, MicGain: 7}
	base.devices[0].Battery = nil
	base.devices[0].Applied = &actual
	e.RefreshDevices()
	e.step(false)
	if got := e.Snapshot().Devices[0]; got.Battery != nil || got.Applied == nil || *got.Applied != actual || hw.reads != 0 || hw.batteries != 0 || len(base.writes) != 1 {
		t.Fatalf("fresh snapshot was overwritten or queried again: %+v reads=%d battery=%d writes=%v", got, hw.reads, hw.batteries, base.writes)
	}

	base.devices[0].Applied = nil
	hw.readErr = errors.New("unsupported settings reply")
	e.RefreshDevices()
	e.step(false)
	if got := e.Snapshot().Devices[0]; got.IdentityStatus != IdentityCurrent || got.Status == "离线" || got.Applied != nil {
		t.Fatalf("settings read error inaccurately reported an offline headset: %+v", got)
	}
}

func TestHeadsetOfflineApplyWaitsForAnotherEventAfterCooldown(t *testing.T) {
	e, base, _, _ := setup(t)
	d := testHeadset("headset", IdentityCurrent)
	battery := 81
	d.Battery = &battery
	base.devices = []Device{d}
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}, applyErr: fmt.Errorf("checking dongle: %w", moondrop.ErrHeadsetOffline)}
	e.hw = hw
	e.step(false)
	e.step(false)
	s := e.Snapshot()
	if got := s.Devices[0]; got.IdentityStatus != IdentityCached || got.Status != "离线" || got.Battery != nil || got.Applied != nil || e.NeedsRecovery() || len(hw.refreshes) != 0 {
		t.Fatalf("offline write failure retained live state or triggered an immediate retry: %+v", got)
	}
	if len(base.writes) != 1 || !strings.Contains(s.Events[0].Message, "应用失败") {
		t.Fatalf("write failure not logged exactly once: writes=%v events=%v", base.writes, s.Events)
	}
	hw.refresh = func(d Device) Device { return testHeadset(d.ID, IdentityUnavailable) }
	e.headsetProbeAt[d.ID] = time.Now().Add(-headsetRecoveryCooldown)
	e.step(false)
	e.step(false)
	if hw.refreshes[d.ID] != 1 || len(base.writes) != 1 || hw.batteries != 0 {
		t.Fatalf("a failed identity refresh did not renew the cooldown: probes=%v writes=%v battery=%d", hw.refreshes, base.writes, hw.batteries)
	}
}

func TestHeadsetPeriodicRefreshRequiresVisibleWindowAndReceiver(t *testing.T) {
	e, base, _, _ := setup(t)
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}}
	hw.devices = []Device{testHeadset("headset", IdentityCurrent)}
	hw.refresh = func(d Device) Device { return testHeadset(d.ID, IdentityCurrent) }
	e.hw = hw
	e.SetVisible(true)
	e.SetForeground(true)
	select {
	case <-e.wake:
	default:
	}
	const interval = 40 * time.Millisecond
	notified := make(chan Counters, 16)
	e.SetNotify(func() {
		select {
		case notified <- e.Counters():
		default:
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); e.run(ctx, interval) }()
	t.Cleanup(func() { cancel(); awaitEngineTestValue(t, done, "engine exit") })
	_ = awaitEngineTestValue(t, notified, "initial scan")

	// Periodic refresh must call RefreshIdentity on the headset without re-running Discover.
	timeout := time.After(2 * time.Second)
	for {
		e.mu.Lock()
		refreshes := hw.refreshes["headset"]
		e.mu.Unlock()
		if refreshes >= 1 {
			break
		}
		select {
		case <-notified:
		case <-timeout:
			t.Fatal("foreground headset did not trigger a periodic refresh")
		}
	}
	if e.Counters().DeviceScans != 1 {
		t.Fatalf("periodic headset refresh triggered Discover: scans=%d", e.Counters().DeviceScans)
	}

	checkIdle := func(why string) {
		t.Helper()
		// Synchronize with the loop after the transition and any operation
		// already in progress, then check for several missed timer periods.
		e.Wake()
		_ = awaitEngineTestValue(t, notified, "visibility barrier")
		e.io.Lock()
		beforeScans := e.Counters().DeviceScans
		beforeRefreshes := hw.refreshes["headset"]
		e.io.Unlock()
		<-time.After(4 * interval)
		e.io.Lock()
		afterRefreshes := hw.refreshes["headset"]
		e.io.Unlock()
		if afterScans := e.Counters().DeviceScans; afterScans != beforeScans || afterRefreshes != beforeRefreshes {
			t.Fatalf("%s: scans %d→%d refreshes %d→%d", why, beforeScans, afterScans, beforeRefreshes, afterRefreshes)
		}
	}
	e.SetForeground(false)
	checkIdle("backgrounded visible headset triggered periodic refresh")
	e.SetVisible(false)
	checkIdle("hidden headset triggered periodic refresh")
	e.io.Lock()
	base.devices = nil
	e.io.Unlock()
	e.DevicesChanged()
	e.SetVisible(true)
	e.SetForeground(true)
	deadline := time.After(2 * time.Second)
	for len(e.Snapshot().Devices) > 0 {
		select {
		case <-notified:
		case <-deadline:
			t.Fatal("device removal was not observed")
		}
	}
	checkIdle("foreground window without a headset triggered periodic refresh")
}

func TestHeadsetPeriodicTickSkipsScanIfWindowHidesDuringForegroundRead(t *testing.T) {
	e, base, _, _ := setup(t)
	started, release := make(chan struct{}), make(chan struct{})
	hw := &headsetEngineHardware{fakeHardware: base, refreshes: map[string]int{}}
	hw.devices = []Device{testHeadset("headset", IdentityCurrent)}
	hw.refresh = func(d Device) Device {
		close(started)
		<-release
		return testHeadset(d.ID, IdentityCurrent)
	}
	e.hw = hw
	e.SetVisible(true)
	e.SetForeground(true)
	e.step(false)
	stepped := make(chan bool, 1)
	go func() { stepped <- e.stepWithRefresh(false, true) }()
	defer close(release)
	awaitEngineTestValue(t, started, "periodic headset refresh read")
	e.SetVisible(false)
	// Let the periodic step resume only after the hide notification.
	select {
	case release <- struct{}{}:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out releasing headset read")
	}
	if awaitEngineTestValue(t, stepped, "stale periodic refresh") || e.Counters().DeviceScans != 1 {
		t.Fatal("a pending periodic tick committed or scanned after hiding the window")
	}
}
