package rapoo

import (
	"reflect"
	"testing"
)

type opticalSim struct {
	mem     [0x3000]byte
	writes  []writeOp
	reads   []int
	onWrite func(offset int, value byte)
}

type writeOp struct {
	offset int
	value  byte
}

func newOpticalSim(profile byte) *opticalSim {
	s := &opticalSim{}
	s.mem[0x10c] = profile
	copy(s.mem[0x58:0x5c], []byte{1, 0, 0, 0})
	copy(s.mem[0x60:0x64], []byte{0, 0x25, 0x16, 0x7d})
	base := 0x600 + int(profile)*0x400
	copy(s.mem[base+0x280:base+0x288], []byte{0x01, 3, 0x4a, 0x9c, 1, 0, 0xff, 0x3e})
	copy(s.mem[base+0x284:base+0x288], []byte{1, 0, 0xff, 0x3e})
	copy(s.mem[base+0x2c0:base+0x2c6], []byte{7, 8, 0x78, 3, 0x71, 0x88})
	copy(s.mem[base+0x2d8:base+0x2e4], []byte{0, 1, 0, 0xff, 0, 1, 2, 4, 4, 5, 4, 0xb9})
	return s
}

func (s *opticalSim) command(req [reportSize]byte) (reply [reportSize]byte, err error) {
	offset := int(req[4]) | int(req[5])<<8
	size := int(req[3])
	if req[2] == 0xa5 {
		for i := 0; i < size; i++ {
			s.writes = append(s.writes, writeOp{offset: offset + i, value: req[8+i]})
			s.mem[offset+i] = req[8+i]
			if s.onWrite != nil {
				s.onWrite(offset+i, req[8+i])
			}
		}
		reply[4] = 0xaa // ACK payload is not status
	} else {
		s.reads = append(s.reads, offset)
		copy(reply[4:], s.mem[offset:offset+size])
	}
	return reply, nil
}

func (s *opticalSim) resetLog() {
	s.reads, s.writes = nil, nil
}

func TestOpticalRejectsBadHardwareID(t *testing.T) {
	sim := newOpticalSim(1)
	copy(sim.mem[0x58:0x5c], []byte{2, 0, 0, 0})
	before := sim.mem
	l, err := layoutFor(modelFor(PID), sim.command)
	if err != nil {
		t.Fatal(err)
	}
	err = applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, nil, OpticalSettings{
		Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 2,
	})
	if err == nil {
		t.Fatal("expected error for non-standard hardware ID")
	}
	if len(sim.writes) != 0 || sim.mem != before {
		t.Fatalf("hardware ID mismatch still wrote bytes: %+v", sim.writes)
	}
	if _, err := readOptical("雷柏 VT3s", l.optical, sim.command); err == nil {
		t.Fatal("expected readOptical error for non-standard hardware ID")
	}
}

func TestOpticalAbortsOnMidWriteProfileSwitch(t *testing.T) {
	sim := newOpticalSim(0)
	base := 0x600
	sim.mem[base+0x281] = 6 // trigger 3 -> 6 toggle (two writes)
	sim.onWrite = func(offset int, value byte) {
		if offset == base+0x281 && value == 3 {
			sim.mem[0x10c] = 2 // user switched profile mid-sequence
		}
	}
	l, err := layoutFor(modelFor(PID), sim.command)
	if err != nil {
		t.Fatal(err)
	}
	err = applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, nil, OpticalSettings{
		Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 2,
	})
	if err == nil {
		t.Fatal("expected error when active profile changed mid-write")
	}
	if len(sim.writes) != 1 || sim.writes[0] != (writeOp{offset: base + 0x281, value: 3}) {
		t.Fatalf("unexpected writes after mid-write profile change: %+v", sim.writes)
	}
}

func TestOpticalDynamicSlotsAndZeroInterferenceWhenUnset(t *testing.T) {
	for _, profile := range []byte{0, 3} {
		sim := newOpticalSim(profile)
		base := 0x600 + int(profile)*0x400
		sim.mem[base+0x281] = 5 // 4000 Hz
		sim.mem[base+0x2c0] = 6 // press debounce must stay 6
		sim.mem[base+0x2c1] = 4
		sim.mem[base+0x2da] = 1

		m := modelFor(PID)
		l, err := layoutFor(m, sim.command)
		if err != nil {
			t.Fatalf("slot %d layoutFor: %v", profile, err)
		}
		if l.optical == nil || l.optical.profile != profile || l.optical.scanByte.offset != uint16(base+0x281) {
			t.Fatalf("slot %d unexpected optical layout: %+v", profile, l.optical)
		}

		// includeOptical=false must never touch optical registers.
		sim.resetLog()
		s, err := readSettings(m, l, sim.command, nil)
		if err != nil {
			t.Fatalf("slot %d readSettings: %v", profile, err)
		}
		if s.Optical.Set {
			t.Fatalf("slot %d readSettings populated Optical when disabled", profile)
		}
		for _, off := range sim.reads {
			if off == 0x58 || off == base+0x2c0 || off == base+0x2da {
				t.Fatalf("slot %d readSettings touched optical register 0x%x", profile, off)
			}
		}

		// applySettingsDiff with Optical.Set=false must never touch optical registers.
		sim.resetLog()
		if err := applySettingsDiff(m, l, sim.command, nil, Settings{Sleep: 120}); err != nil {
			t.Fatalf("slot %d applySettingsDiff: %v", profile, err)
		}
		for _, off := range sim.reads {
			if off == 0x58 || off == base+0x2c0 || off == base+0x2da {
				t.Fatalf("slot %d applySettingsDiff read optical register 0x%x", profile, off)
			}
		}
		for _, w := range sim.writes {
			if w.offset == base+0x281 || w.offset == base+0x2c1 || w.offset == base+0x2da {
				t.Fatalf("slot %d applySettingsDiff wrote optical register 0x%x", profile, w.offset)
			}
		}

		// includeOptical=true reads the active slot accurately.
		sOpt, err := readSettingsOpt(m, l, sim.command, nil, true)
		if err != nil {
			t.Fatalf("slot %d readSettingsOpt: %v", profile, err)
		}
		wantOpt := OpticalSettings{Set: true, KeyScanHz: 4000, DisableReleaseFloor: true, ReleaseDebounceMS: 4}
		if sOpt.Optical != wantOpt {
			t.Fatalf("slot %d got optical %+v, want %+v", profile, sOpt.Optical, wantOpt)
		}

		// Release delay outside {1,2,4,8} but <=32 reports ReleaseDebounceMS=0 without error.
		sim.mem[base+0x2c1] = 10
		sOpt, err = readSettingsOpt(m, l, sim.command, nil, true)
		if err != nil {
			t.Fatalf("slot %d readSettingsOpt with 10ms release failed: %v", profile, err)
		}
		if sOpt.Optical.ReleaseDebounceMS != 0 {
			t.Fatalf("slot %d expected ReleaseDebounceMS=0 for 10ms, got %d", profile, sOpt.Optical.ReleaseDebounceMS)
		}
	}
}

func TestOpticalScanToggleAndDiffSkip(t *testing.T) {
	sim := newOpticalSim(1)
	base := 0xa00
	origScan := [8]byte{0x81, 6, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66}
	copy(sim.mem[base+0x280:base+0x288], origScan[:])
	sim.mem[base+0x2c0] = 5 // press debounce
	sim.mem[base+0x2c1] = 4 // release debounce
	sim.mem[base+0x2da] = 1 // floor disabled

	l, err := layoutFor(modelFor(PID), sim.command)
	if err != nil {
		t.Fatal(err)
	}
	target := OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 0}
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, nil, target); err != nil {
		t.Fatal(err)
	}
	wantWrites := []writeOp{
		{offset: base + 0x281, value: 3},
		{offset: base + 0x281, value: 6},
	}
	if !reflect.DeepEqual(sim.writes, wantWrites) {
		t.Fatalf("writes=%+v, want %+v", sim.writes, wantWrites)
	}
	var gotScan [8]byte
	copy(gotScan[:], sim.mem[base+0x280:base+0x288])
	if gotScan != origScan {
		t.Fatalf("scan block corrupted: got %x, want %x", gotScan, origScan)
	}
	if sim.mem[base+0x2c0] != 5 || sim.mem[base+0x2c1] != 4 {
		t.Fatalf("delays altered unexpectedly: %x", sim.mem[base+0x2c0:base+0x2c2])
	}

	// Same-session diff with identical optical settings must do zero I/O.
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, &target, target); err != nil {
		t.Fatal(err)
	}
	if len(sim.reads) != 0 || len(sim.writes) != 0 {
		t.Fatalf("identical optical diff performed I/O: reads=%d writes=%d", len(sim.reads), len(sim.writes))
	}

	// Changing only scan rate from 8000 -> 4000 writes single byte directly.
	next := target
	next.KeyScanHz = 4000
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, &target, next); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sim.writes, []writeOp{{offset: base + 0x281, value: 5}}) {
		t.Fatalf("expected single scan write to 5, got %+v", sim.writes)
	}
}

func TestOpticalDebounceSafeWriteOrderAndPreservesPressDelay(t *testing.T) {
	sim := newOpticalSim(1)
	base := 0xa00
	sim.mem[base+0x2c0] = 9 // press debounce must NEVER change
	sim.mem[base+0x2c1] = 8
	sim.mem[base+0x2da] = 0 // 8ms floor enabled

	l, err := layoutFor(modelFor(PID), sim.command)
	if err != nil {
		t.Fatal(err)
	}

	// Disable 8ms floor + set release 2ms: MUST write base+0x2C1 BEFORE base+0x2DA=1.
	prev := OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: false, ReleaseDebounceMS: 8}
	nextOff := OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: true, ReleaseDebounceMS: 2}
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, &prev, nextOff); err != nil {
		t.Fatal(err)
	}
	wantOff := []writeOp{
		{offset: base + 0x2c1, value: 2},
		{offset: base + 0x2da, value: 1},
	}
	if !reflect.DeepEqual(sim.writes, wantOff) {
		t.Fatalf("disable floor order wrong: got %+v, want %+v", sim.writes, wantOff)
	}
	if sim.mem[base+0x2c0] != 9 {
		t.Fatalf("press debounce modified: %d", sim.mem[base+0x2c0])
	}

	// Enable 8ms floor + set release 8ms: MUST write base+0x2DA=0 BEFORE base+0x2C1.
	nextOn := OpticalSettings{Set: true, KeyScanHz: 1000, DisableReleaseFloor: false, ReleaseDebounceMS: 8}
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, &nextOff, nextOn); err != nil {
		t.Fatal(err)
	}
	wantOn := []writeOp{
		{offset: base + 0x2da, value: 0},
		{offset: base + 0x2c1, value: 8},
	}
	if !reflect.DeepEqual(sim.writes, wantOn) {
		t.Fatalf("enable floor order wrong: got %+v, want %+v", sim.writes, wantOn)
	}
	if sim.mem[base+0x2c0] != 9 {
		t.Fatalf("press debounce modified: %d", sim.mem[base+0x2c0])
	}

	// Enable floor with ReleaseDebounceMS=0 only flips lowDC without touching releaseByte.
	sim.mem[base+0x2da] = 1
	sim.mem[base+0x2c1] = 2
	sim.resetLog()
	if err := applyOpticalDiff("雷柏 VT3s", l.optical, sim.command, nil, OpticalSettings{
		Set: true, KeyScanHz: 0, DisableReleaseFloor: false, ReleaseDebounceMS: 0,
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sim.writes, []writeOp{{offset: base + 0x2da, value: 0}}) {
		t.Fatalf("expected only lowDC write, got %+v", sim.writes)
	}
	if sim.mem[base+0x2c0] != 9 || sim.mem[base+0x2c1] != 2 {
		t.Fatalf("delays altered unexpectedly: %x", sim.mem[base+0x2c0:base+0x2c2])
	}
}

func TestOpticalValidationAndModelSupport(t *testing.T) {
	if !SupportsOpticalMod(PID) {
		t.Fatal("expected VT3s to support optical mod")
	}
	if SupportsOpticalMod(PIDVT2RT) || modelFor(0xffff).optical {
		t.Fatal("expected VT2 RT to not support optical mod")
	}
	for _, valid := range []OpticalSettings{
		{},
		{Set: false, KeyScanHz: 9999, ReleaseDebounceMS: 99},
		{Set: true, KeyScanHz: 0, ReleaseDebounceMS: 0},
		{Set: true, KeyScanHz: 1000, ReleaseDebounceMS: 1},
		{Set: true, KeyScanHz: 2000, ReleaseDebounceMS: 2},
		{Set: true, KeyScanHz: 4000, ReleaseDebounceMS: 4},
		{Set: true, KeyScanHz: 8000, ReleaseDebounceMS: 8, DisableReleaseFloor: true},
	} {
		if err := valid.Validate(); err != nil {
			t.Errorf("valid optical settings rejected %+v: %v", valid, err)
		}
	}
	for _, invalid := range []OpticalSettings{
		{Set: true, KeyScanHz: 500},
		{Set: true, KeyScanHz: 3000},
		{Set: true, KeyScanHz: 8000, ReleaseDebounceMS: 3},
		{Set: true, ReleaseDebounceMS: 10},
		{Set: true, ReleaseDebounceMS: -1},
	} {
		if err := invalid.Validate(); err == nil {
			t.Errorf("invalid optical settings accepted %+v", invalid)
		}
	}

	opt := OpticalSettings{Set: true, KeyScanHz: 8000, DisableReleaseFloor: true, ReleaseDebounceMS: 2}
	if err := (Settings{Optical: opt}).ValidateFor(PID); err != nil {
		t.Fatalf("VT3s rejected optical settings: %v", err)
	}
	if err := (Settings{Optical: opt}).ValidateFor(PIDVT2RT); err == nil {
		t.Fatal("VT2 RT accepted optical settings")
	}
	if err := (Settings{Optical: opt}).ValidateAny(); err != nil {
		t.Fatalf("ValidateAny rejected optical settings: %v", err)
	}
}

func TestParseLiveStatus(t *testing.T) {
	valid := make([]byte, 19)
	valid[0], valid[1] = 0x07, 0x10
	valid[10] = 6    // 8000 Hz scan
	valid[11] = 0x82 // 4000 Hz poll
	valid[12] = 3    // profile 3
	valid[13], valid[14], valid[15] = 0x11, 0x46, 0x21
	profile, pollHz, scanHz, ok := ParseLiveStatus(valid)
	if !ok || profile != 3 || pollHz != 4000 || scanHz != 8000 {
		t.Fatalf("got (%d, %d, %d, %v), want (3, 4000, 8000, true)", profile, pollHz, scanHz, ok)
	}

	badCases := map[string]func([]byte){
		"short":         func(b []byte) {},
		"wrong report":  func(b []byte) { b[0] = 0x06 },
		"wrong subtype": func(b []byte) { b[1] = 0x11 },
		"wrong model":   func(b []byte) { b[13] = 0x12 },
		"wrong hw flag": func(b []byte) { b[15] = 0x22 },
		"bad scan":      func(b []byte) { b[10] = 2 },
		"bad poll":      func(b []byte) { b[11] = 0x99 },
		"bad profile":   func(b []byte) { b[12] = 8 },
	}
	for name, mutate := range badCases {
		buf := append([]byte(nil), valid...)
		if name == "short" {
			buf = buf[:18]
		} else {
			mutate(buf)
		}
		if _, _, _, ok := ParseLiveStatus(buf); ok {
			t.Errorf("%s: expected ok=false", name)
		}
	}
}

func TestBankMismatchReconcilesEvenIdenticalTargets(t *testing.T) {
	sim := newOpticalSim(0)
	const scan = 0x600 + 0x281
	sim.mem[scan] = 6
	target := Settings{Sleep: 7200, Optical: OpticalSettings{Set: true, KeyScanHz: 8000}}
	prev := Baseline{ActiveBank: 1, Settings: target}
	slot, err := applyInBank(modelFor(PID), sim.command, &prev, target)
	if err != nil || slot != 0 || !reflect.DeepEqual(sim.writes, []writeOp{{scan, 3}, {scan, 6}}) {
		t.Fatalf("slot=%d writes=%v err=%v", slot, sim.writes, err)
	}
	sim.resetLog()
	prev.ActiveBank = slot
	if _, err := applyInBank(modelFor(PID), sim.command, &prev, target); err != nil || len(sim.writes) != 0 || !reflect.DeepEqual(sim.reads, []int{0x10c}) {
		t.Fatalf("same-bank reads=%v writes=%v err=%v", sim.reads, sim.writes, err)
	}
	sim.resetLog()
	target.Optical = OpticalSettings{}
	prev.ActiveBank, prev.Settings = 1, target
	if _, err := applyInBank(modelFor(PID), sim.command, &prev, target); err != nil || !reflect.DeepEqual(sim.reads, []int{0x10c, 0x8c2}) || len(sim.writes) != 0 {
		t.Fatalf("optical disabled reads=%v writes=%v err=%v", sim.reads, sim.writes, err)
	}
}
