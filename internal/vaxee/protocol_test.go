package vaxee

import (
	"bytes"
	"testing"
	"time"

	"mousehub/internal/platform"
)

func TestBatteryRejectsInvalidPayload(t *testing.T) {
	if got := parsePercentFromPage([]byte{14, 165, 11, 1, 1, 255}); got != -1 {
		t.Fatalf("invalid battery became %d%%", got)
	}
	if got := parsePercentFromPage([]byte{14, 165, 11, 1, 1, 15}); got != 75 {
		t.Fatal(got)
	}
}

func TestVaxeeReports(t *testing.T) {
	r := make([]byte, 64)
	buildWriteReport(r, 0x08, byte(PerfCompetitiveMSOn))
	if len(r) != 64 || r[0] != 0x0e || r[1] != 0xa5 || r[2] != 0x08 || r[3] != 2 || r[4] != 1 || r[5] != 3 {
		t.Fatalf("bad perf report %x", r)
	}
	buildWriteReport(r, 0x13, trajectoryValue(TrajSmoothSensitive))
	if r[2] != 0x13 || r[3] != 2 || r[5] != 0 {
		t.Fatal("wrong trajectory")
	}
	buildWriteReport(r, 0x13, trajectoryValue(TrajStableControl))
	if r[3] != 2 || r[5] != 1 {
		t.Fatal("stable trajectory must use WRITE opcode and value 1")
	}
	if _, err := pollingToYY(8000); err == nil {
		t.Fatal("8k unexpectedly accepted")
	}
}

type settingWire struct {
	t       *testing.T
	cmd     byte
	reply   []byte
	queries int
}

func (w *settingWire) Set(b []byte) error {
	w.queries++
	if !bytes.Equal(b[:6], []byte{0x0e, 0xa5, w.cmd, 1, 1, 0}) || b[63] != 0 {
		w.t.Fatalf("unexpected request: %x", b)
	}
	return nil
}

func (w *settingWire) Get(b []byte) error {
	if b[0] != 0x0e || b[1] != 0 || b[5] != 0 {
		w.t.Fatalf("stale query bytes: %x", b)
	}
	copy(b, w.reply)
	b[63] = 0xfe
	return nil
}

func TestPreliminaryQueryRequiresValidRead(t *testing.T) {
	for _, tc := range []struct {
		report []byte
		valid  bool
	}{
		{[]byte{0x0e, 0xa5, 8, 1, 1, 4}, true},
		{[]byte{0x0e, 0xa5, 0x13, 1, 1, 0}, true},
		{[]byte{0x0e, 0xa5, 7, 1, 1, 1}, true},
		{[]byte{0x0f, 0xa5, 8, 1, 1, 1}, false},
		{[]byte{0x0e, 0xa5, 8, 2, 1, 2}, false},
		{[]byte{0x0e, 0xa5, 8, 1, 2, 2}, false},
		{[]byte{0x0e, 0xa5, 8, 1, 1, 0}, false},
		{[]byte{0x0e, 0xa5, 0x13, 1, 1, 2}, false},
	} {
		w := &settingWire{t: t, cmd: tc.report[2], reply: tc.report}
		err := querySetting(w, w.cmd, make([]byte, 64), func(d time.Duration) {
			if d != 100*time.Millisecond {
				t.Fatalf("delay %v", d)
			}
		})
		if tc.valid && (err != nil || w.queries != 1) || !tc.valid && (platform.HIDKind(err) != platform.HIDProtocol || w.queries != 5) {
			t.Fatalf("reply %x: queries=%d err=%v", tc.report, w.queries, err)
		}
	}
}
