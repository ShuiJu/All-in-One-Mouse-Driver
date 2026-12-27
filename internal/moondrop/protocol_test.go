package moondrop

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

type wireStep struct {
	op, cmd byte
	payload []byte
	reply   []byte
	err     error
}

func response(cmd byte, payload ...byte) []byte {
	b := make([]byte, 64)
	copy(b, []byte{0x4b, 0x80, cmd, byte(len(payload))})
	copy(b[4:], payload)
	return b
}

func reply(cmd byte, v ...byte) wireStep {
	return wireStep{op: 0x80, cmd: cmd, reply: response(cmd, v...)}
}

func timeout(cmd byte) wireStep {
	return wireStep{op: 0x80, cmd: cmd, err: errTimeout}
}

func setting(cmd, value byte) wireStep {
	return wireStep{op: 0x01, cmd: cmd, payload: []byte{value}}
}

type scriptedWire struct {
	t       *testing.T
	steps   []wireStep
	pending *wireStep
	waits   []time.Duration
}

func script(t *testing.T, steps ...wireStep) (protocol, *scriptedWire) {
	t.Helper()
	w := &scriptedWire{t: t, steps: steps}
	t.Cleanup(func() {
		if len(w.steps) != 0 || w.pending != nil {
			t.Errorf("unconsumed HID exchanges: %v, pending=%v", w.steps, w.pending)
		}
	})
	return protocol{io: w, sleep: func(d time.Duration) { w.waits = append(w.waits, d) }, now: time.Now}, w
}

func (w *scriptedWire) write(got []byte, _ time.Duration) error {
	w.t.Helper()
	if len(w.steps) == 0 || w.pending != nil {
		w.t.Fatalf("unexpected HID write: %x", got)
	}
	step := w.steps[0]
	w.steps = w.steps[1:]
	want := response(step.cmd, step.payload...)
	want[1] = step.op
	if !slices.Equal(got, want) {
		w.t.Fatalf("HID frame = %x; want %x", got, want)
	}
	if step.op == opRead {
		w.pending = &step
	}
	return nil
}

func (w *scriptedWire) read(buf []byte, _ time.Duration) (int, error) {
	w.t.Helper()
	if w.pending == nil {
		w.t.Fatal("unexpected HID read (writes are fire-and-forget)")
	}
	step := w.pending
	w.pending = nil
	return copy(buf, step.reply), step.err
}

func TestControlCollection(t *testing.T) {
	for _, d := range []DeviceInfo{
		{VID: 0x35d8, PID: 0x012d, UsagePage: 0x0c, Usage: 1, InputLen: 64, OutputLen: 64},
		{VID: 0x35d8, PID: 0x0133, UsagePage: 0x0c, Usage: 1, InputLen: 65, OutputLen: 66},
	} {
		if !IsControlDevice(d) || d.Model() == "" {
			t.Errorf("valid control collection rejected: %+v", d)
		}
		for _, mutate := range []func(*DeviceInfo){
			func(d *DeviceInfo) { d.VID = 0 }, func(d *DeviceInfo) { d.PID = 0 },
			func(d *DeviceInfo) { d.UsagePage = 0xff02 }, func(d *DeviceInfo) { d.Usage = 2 },
			func(d *DeviceInfo) { d.InputLen = 3 }, func(d *DeviceInfo) { d.OutputLen = 0 },
		} {
			bad := d
			mutate(&bad)
			if IsControlDevice(bad) {
				t.Errorf("noncontrol collection accepted: %+v", bad)
			}
		}
	}
}

func TestInspectOfflineShortCircuit(t *testing.T) {
	for _, step := range []wireStep{reply(0x31, 0), timeout(0x31)} {
		p, _ := script(t, step)
		got, err := p.inspect()
		if err != ErrHeadsetOffline || got.Online || got.Battery != nil {
			t.Fatalf("inspect = %+v, %v", got, err)
		}
		p, _ = script(t, step)
		if err := p.apply(DeviceInfo{}, Settings{MicENC: true}); err != ErrHeadsetOffline {
			t.Fatalf("apply = %v; want offline", err)
		}
	}
}

func TestInspectDecodesBatteryAndProbesCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name          string
		valid         byte
		wantBattery   int
		enc, sw, gain wireStep
		encOK, gainOK bool
	}{
		{"both", 1, 70, reply(0x34, 1), reply(0x38, 1), reply(0x37, 50), true, true},
		{"switch timeout", 0, 0, reply(0x34, 1), timeout(0x38), reply(0x37, 50), true, false},
		{"gain timeout", 1, 70, timeout(0x34), reply(0x38, 1), timeout(0x37), false, false},
		{"old firmware", 1, 70, timeout(0x34), timeout(0x38), timeout(0x37), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := script(t, reply(0x31, 2), reply(0x0c, '1', '.', '4', '.', '3', 0), reply(0x27, 0, 0, 0, 0, tc.valid, 70), tc.enc, tc.sw, tc.gain)
			got, err := p.inspect()
			if err != nil || !got.Online || got.Firmware != "1.4.3" || got.Battery == nil || *got.Battery != tc.wantBattery || got.ENCSupported != tc.encOK || got.MicENC != tc.encOK || got.GainSupported != tc.gainOK {
				t.Fatalf("inspect = %+v, %v", got, err)
			}
			if tc.gainOK && (!got.MicGainEnabled || got.MicGain != 5) {
				t.Errorf("decoded gain = %+v", got.Settings)
			}
		})
	}
}

func TestDigitalGainReadbackRange(t *testing.T) {
	for _, tc := range []struct{ raw, want byte }{{0, 0}, {104, 10}, {105, 11}, {144, 14}, {145, 15}, {0x96, 15}, {0xff, 15}} {
		p, _ := script(t, reply(0x34, 0), reply(0x38, 1), reply(0x37, tc.raw))
		got, raw, err := p.settings()
		if err != nil || !got.GainSupported || !got.MicGainEnabled || got.MicGain != int(tc.want) || raw != tc.raw {
			t.Errorf("raw %d: settings=%+v raw=%d err=%v; want %d dB", tc.raw, got, raw, err, tc.want)
		}
	}
}

func TestBatteryAcceptsExtraBytesAndClamps(t *testing.T) {
	p, _ := script(t, reply(0x27, 0, 0, 0, 0, 1, 200, 0))
	level, err := p.battery()
	if err != nil || level == nil || *level != 100 {
		t.Fatalf("expected clamped reading, got %v, %v", level, err)
	}
}

func TestInspectPreservesOnlineAfterAncillaryError(t *testing.T) {
	p, _ := script(t, reply(0x31, 1), timeout(0x0c), reply(0x27, 1), reply(0x34, 1), timeout(0x38), timeout(0x37))
	got, err := p.inspect()
	if err == nil || errors.Is(err, ErrHeadsetOffline) || !got.Online || !got.ENCSupported || got.Battery != nil {
		t.Fatalf("inspect = %+v, %v", got, err)
	}
}

func TestApplyPreflightsAllOptions(t *testing.T) {
	p, _ := script(t, reply(0x31, 1), reply(0x34, 0), reply(0x38, 1), timeout(0x37))
	if err := p.apply(DeviceInfo{PID: 0x012d}, Settings{MicENC: true, MicGain: 4}); err == nil || !strings.Contains(err.Error(), "请升级耳机固件至 1.5.0+") {
		t.Fatalf("apply = %v; want Chinese upgrade error and no writes", err)
	}
	p, _ = script(t, reply(0x31, 1), timeout(0x34), timeout(0x38), timeout(0x37))
	if err := p.apply(DeviceInfo{}, Settings{ENCSupported: true, GainSupported: true}); err != nil {
		t.Fatalf("all-off unsupported settings should be skipped: %v", err)
	}
}

func TestApplyWriteOrderSettlingAndRawVerification(t *testing.T) {
	for _, tc := range []struct {
		db       int
		raw      byte
		readback byte
	}{{11, 110, 110}, {15, 0x96, 0x96}, {15, 0x96, 0x97}, {16, 0x96, 0x96}} {
		p, wire := script(t, reply(0x31, 1), reply(0x34, 0), reply(0x38, 0), reply(0x37, 99),
			setting(0x34, 1), reply(0x34, 1), setting(0x38, 1), setting(0x37, tc.raw), reply(0x38, 1), reply(0x37, tc.readback))
		err := p.apply(DeviceInfo{}, Settings{MicENC: true, MicGainEnabled: true, MicGain: tc.db})
		if (err == nil) != (tc.readback == tc.raw) {
			t.Errorf("apply %d dB, readback %d: %v", tc.db, tc.readback, err)
		}
		want := []time.Duration{50, 50, 50, 50, 80, 50, 60, 80, 50, 50}
		for i := range want {
			want[i] *= time.Millisecond
		}
		if !slices.Equal(wire.waits, want) {
			t.Errorf("waits = %v; want %v", wire.waits, want)
		}
	}
	p, _ := script(t, reply(0x31, 1), reply(0x34, 1), reply(0x38, 1), reply(0x37, 0x96))
	if err := p.apply(DeviceInfo{}, Settings{MicENC: true, MicGainEnabled: true, MicGain: 15}); err != nil {
		t.Errorf("unchanged settings: %v", err)
	}
}

type reportStream struct {
	frames [][]byte
	waits  []time.Duration
	now    time.Time
}

func (s *reportStream) write([]byte, time.Duration) error { return nil }

func (s *reportStream) read(buf []byte, remaining time.Duration) (int, error) {
	s.waits = append(s.waits, remaining)
	s.now = s.now.Add(400 * time.Millisecond)
	n := copy(buf, s.frames[0])
	s.frames = s.frames[1:]
	return n, nil
}

func TestQueryFiltersReportsWithinOneDeadline(t *testing.T) {
	wrongID := response(0x31, 0)
	wrongID[0] = 0x54
	wrongOp := response(0x31, 0)
	wrongOp[1] = 0x01
	for _, count := range []int{2, 3} {
		frames := append([][]byte{wrongID, wrongOp, response(0x37, 0)}[:count:count], response(0x31, 1))
		stream := &reportStream{frames: frames}
		p := protocol{io: stream, sleep: func(time.Duration) {}, now: func() time.Time { return stream.now }}
		got, err := p.query(0x31, 1)
		if count == 2 && (err != nil || !slices.Equal(got, []byte{1})) || count == 3 && err != errTimeout {
			t.Errorf("query with %d unrelated reports = %v, %v", count, got, err)
		}
		if want := []time.Duration{1200 * time.Millisecond, 800 * time.Millisecond, 400 * time.Millisecond}; !slices.Equal(stream.waits, want) {
			t.Errorf("read timeouts = %v; want %v", stream.waits, want)
		}
	}
}

func TestQueryRejectsMalformedMatchingReports(t *testing.T) {
	oversized := response(0x31, 1)
	oversized[3] = 61
	for _, frame := range [][]byte{response(0x31, 1)[:5], response(0x31), response(0x31, 1, 2), oversized} {
		p, _ := script(t, wireStep{op: 0x80, cmd: 0x31, reply: frame})
		if err := p.online(); err == nil || errors.Is(err, ErrHeadsetOffline) || !strings.Contains(err.Error(), "响应长度错误") {
			t.Errorf("malformed status %x: %v", frame, err)
		}
	}
}

type writeTimeoutWire struct{}

func (writeTimeoutWire) write([]byte, time.Duration) error { return errTimeout }
func (writeTimeoutWire) read([]byte, time.Duration) (int, error) {
	panic("must not read after a failed write")
}

func TestWriteTimeoutIsNotOfflineOrUnsupported(t *testing.T) {
	p := protocol{io: writeTimeoutWire{}, sleep: func(time.Duration) {}, now: time.Now}
	if err := p.online(); !errors.Is(err, errWriteTimeout) || errors.Is(err, ErrHeadsetOffline) {
		t.Errorf("online after write timeout: %v", err)
	}
	if _, ok, err := p.probe(cmdENC); ok || !errors.Is(err, errWriteTimeout) {
		t.Errorf("probe after write timeout: supported=%v error=%v", ok, err)
	}
}

func TestObservationStopsAtForegroundBoundary(t *testing.T) {
	for _, loseAfterFirmware := range []bool{false, true} {
		steps := []wireStep{reply(cmdOnline, 1)}
		if loseAfterFirmware {
			steps = append(steps, reply(cmdFirmware, '1'))
		}
		p, wire := script(t, steps...)
		s, err := p.observe(func() bool { return len(wire.steps) != 0 })
		if err != nil || !s.Online || !s.LinkOnly || s.Battery != nil || s.Firmware != "" {
			t.Fatalf("optional commands after focus loss: %+v, %v", s, err)
		}
	}
}
