package main

import (
	"mousehub/internal/hub"
	"path/filepath"
	"slices"
	"testing"
)

type recoverySpy struct {
	pending bool
	gen     uint64
	matches int
	queued  []string
}

func (s *recoverySpy) NeedsRecovery() bool        { return s.pending }
func (s *recoverySpy) RecoveryGeneration() uint64 { return s.gen }
func (s *recoverySpy) ResolveRecovery(path, container string) (string, bool) {
	s.matches++
	return container, path != "gaming"
}
func (s *recoverySpy) NotifyRecovery(id string, gen uint64) bool {
	s.queued = append(s.queued, id)
	return gen == s.gen
}

func TestRawInputCacheScopesLookupAndCooldownToReceiver(t *testing.T) {
	e := &recoverySpy{pending: true, gen: 1}
	var c recoveryInputCache
	lookups := 0
	resolve := func(handle uintptr) (string, string) {
		lookups++
		switch handle {
		case 1:
			return "gaming", "other"
		case 2, 3:
			return "sleeping A", "a"
		default:
			return "sleeping B", "b"
		}
	}
	for range 8000 {
		if c.activity(e, 1, resolve) {
			t.Fatal("unrelated mouse queued a retry")
		}
	}
	if lookups != 1 || e.matches != 1 || !c.handles[1].nonMatching {
		t.Fatalf("8 kHz unrelated input: lookups=%d matches=%d", lookups, e.matches)
	}
	for _, h := range []uintptr{2, 2, 3, 4, 4} {
		c.activity(e, h, resolve)
	}
	if !slices.Equal(e.queued, []string{"a", "b"}) || lookups != 4 || e.matches != 4 {
		t.Fatalf("receiver cooldown or peer suppression: queued=%v lookups=%d matches=%d", e.queued, lookups, e.matches)
	}
	e.gen++
	c.activity(e, 1, resolve)
	if lookups != 5 || len(c.handles) != 1 {
		t.Fatal("topology change retained stale handles")
	}
	e.pending = false
	c.activity(e, 1, resolve)
	if c.handles != nil || c.next != nil {
		t.Fatal("cache outlived recovery")
	}
}

func TestNativeHiddenActivationAndResumePair(t *testing.T) {
	e, err := hub.NewEngine(filepath.Join(t.TempDir(), "config.json"), readOnlyHardware{},
		func() (string, error) { return "game.exe", nil }, func() map[string]bool { return nil })
	if err != nil {
		t.Fatal(err)
	}
	prev, wasQA := nativeCurrent, qaMode
	defer func() { nativeCurrent, qaMode = prev, wasQA }()
	u := &nativeUI{uiAsync: uiAsync{engine: e}}
	nativeCurrent, qaMode = u, false
	nativeWndProc(0, wmActivateApp, 1, 0)
	e.Tick()
	if e.Counters().BatteryQueries != 0 {
		t.Fatal("hidden tray window gained foreground eligibility")
	}
	u.recoveryCache.handles = map[uintptr]rawMouseMatch{1: {}}
	nativeWndProc(0, wmInputDeviceChange, 2, 1)
	if u.recoveryCache.handles != nil {
		t.Fatal("raw device removal retained handle")
	}
	nativeWndProc(0, wmPowerBroadcast, pbtAPMResumeAutomatic, 0)
	if len(e.Snapshot().Devices) != 0 {
		t.Fatal("automatic resume retained pre-sleep session")
	}
	e.Tick() // The user-present broadcast may arrive after the scan.
	nativeWndProc(0, wmPowerBroadcast, pbtAPMResumeSuspend, 0)
	if len(e.Snapshot().Devices) == 0 {
		t.Fatal("paired resume invalidated a second session")
	}
	nativeWndProc(0, wmPowerBroadcast, pbtAPMSuspend, 0)
	nativeWndProc(0, wmPowerBroadcast, pbtAPMResumeSuspend, 0)
	if len(e.Snapshot().Devices) != 0 {
		t.Fatal("standalone resume did not invalidate")
	}
}
