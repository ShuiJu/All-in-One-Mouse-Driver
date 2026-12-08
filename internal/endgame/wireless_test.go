package endgame

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
)

type commandStep struct {
	cmd, sub byte
	delayMS  int
	replies  [][]byte
}

func shortReply(status byte) []byte { return response(0xa1, 64, status) }

func radioStep(sub byte, statuses ...byte) commandStep {
	step := commandStep{cmd: 0x0f, sub: sub, delayMS: 300}
	for _, status := range statuses {
		step.replies = append(step.replies, shortReply(status))
	}
	return step
}

type protocolScript struct {
	*testing.T
	steps []commandStep
	delay []int
	sent  bool
}

func (s *protocolScript) Set(report []byte) error {
	s.Helper()
	if s.sent || len(s.steps) == 0 {
		s.Fatalf("unexpected Set: % x", report)
	}
	step := s.steps[0]
	if len(report) != 64 || !bytes.Equal(report[:3], []byte{0xa1, step.cmd, step.sub}) {
		s.Fatalf("Set = % x, want 64-byte A1 %02x %02x", report, step.cmd, step.sub)
	}
	if step.cmd != 0x14 && step.cmd != 0x15 && !bytes.Equal(report[3:], make([]byte, 61)) {
		s.Fatalf("unexpected request bytes: % x", report)
	}
	s.sent = true
	return nil
}

func (s *protocolScript) Get(id byte, n int) ([]byte, error) {
	s.Helper()
	if !s.sent || len(s.steps) == 0 {
		s.Fatal("unexpected Get")
	}
	step := &s.steps[0]
	wantID, wantLen := byte(0xa1), 64
	if step.cmd == 0x12 {
		wantID, wantLen = 0xa0, 0x411
	}
	if id != wantID || n != wantLen {
		s.Fatalf("Get = %02x/%x, want %02x/%x", id, n, wantID, wantLen)
	}
	b := step.replies[0]
	step.replies = step.replies[1:]
	if len(step.replies) == 0 {
		s.steps = s.steps[1:]
		s.sent = false
	}
	return b, nil
}

func runProtocol(t *testing.T, pid uint16, steps []commandStep, run func(protocol)) {
	t.Helper()
	var delays []int
	for i, step := range steps {
		// Reissuing 0F 0F after status 08 has a separate 100 ms delay.
		if i > 0 && step.cmd == 0x0f && step.sub == 0x0f && steps[i-1].cmd == 0x0f && steps[i-1].sub == 0x0f {
			delays = append(delays, 100)
		}
		delays = append(delays, step.delayMS)
		for i := 1; i < len(step.replies); i++ {
			delays = append(delays, i*200)
		}
	}
	s := &protocolScript{T: t, steps: steps}
	run(deviceProtocol(DeviceInfo{PID: pid}, s, func(d time.Duration) { s.delay = append(s.delay, int(d/time.Millisecond)) }))
	if len(s.steps) != 0 || !slices.Equal(s.delay, delays) {
		t.Fatalf("%d commands remaining; pauses %v ms, want %v ms", len(s.steps), s.delay, delays)
	}
}

func TestReadSettingsAndBatteryByTransport(t *testing.T) {
	for _, tc := range []struct {
		name               string
		pid                uint16
		setup              []commandStep
		shortMS, profileMS int
	}{
		{"wired", WiredPID, nil, 300, 350},
		{"wireless already ready", ReceiverPID, []commandStep{radioStep(1, 1)}, 350, 400},
		{"wireless locked", ReceiverPID, []commandStep{radioStep(1, 8), radioStep(15, 1)}, 350, 400},
		{"wireless busy then locked", ReceiverPID, []commandStep{radioStep(1, 3, 3, 3), radioStep(15, 3, 1)}, 350, 400},
		{"wireless busy then ready", ReceiverPID, []commandStep{radioStep(1, 3, 1)}, 350, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, battery := range []bool{false, true} {
				steps := append([]commandStep(nil), tc.setup...)
				steps = append(steps, commandStep{0x0e, 0, tc.shortMS, [][]byte{mouseResponse()}})
				steps = append(steps, tc.setup...)
				if battery {
					b := shortReply(1)
					b[0x10] = 80
					steps = append(steps, commandStep{0xb4, 0, tc.shortMS, [][]byte{b}})
				} else {
					steps = append(steps, commandStep{0x12, 0, tc.profileMS, [][]byte{profileResponse(fixtureProfile())}})
				}
				runProtocol(t, tc.pid, steps, func(p protocol) {
					if battery {
						got, err := p.readBattery()
						if err != nil || got != 80 {
							t.Fatalf("battery = %d, %v", got, err)
						}
					} else {
						got, err := p.readSettings()
						if want := (Settings{Poll: 1000, LOD: 10, PowerSaving: 1, DeepSleep: 2}); err != nil || got != want {
							t.Fatalf("settings = %+v, %v; want %+v", got, err, want)
						}
					}
				})
			}
		})
	}
}

func TestApplyPollingRateAndReopenWirelessBridgeForReadback(t *testing.T) {
	daily := fixtureProfile()
	competitive := fixtureProfile()
	competitive[3], competitive[4], competitive[5], competitive[6], competitive[9] = 3, 0x81, 2, 0x63, 2
	for _, tc := range []struct {
		name     string
		from, to []byte
	}{
		{"1000 to 4000", daily, competitive},
		{"4000 to 1000", competitive, daily},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, err := decodeSettings(tc.to)
			if err != nil {
				t.Fatal(err)
			}
			for _, wireless := range []bool{false, true} {
				pid, shortMS, profileMS, writeMS := uint16(WiredPID), 300, 350, 500
				var steps []commandStep
				if wireless {
					pid, shortMS, profileMS, writeMS = ReceiverPID, 350, 400, 880
					steps = append(steps, radioStep(1, 8), radioStep(15, 1))
				}
				steps = append(steps, commandStep{0x0e, 0, shortMS, [][]byte{mouseResponse()}})
				if wireless {
					steps = append(steps, radioStep(1, 1))
				}
				steps = append(steps, commandStep{0x12, 0, profileMS, [][]byte{profileResponse(tc.from)}})
				for _, cmd := range []byte{0x14, 0x15} {
					if wireless {
						steps = append(steps, radioStep(1, 1))
					}
					steps = append(steps, commandStep{cmd, 15, writeMS, [][]byte{shortReply(1)}})
				}
				if wireless {
					// The rate write succeeded but the radio has to resynchronize.
					steps = append(steps, radioStep(1, 3, 3, 8), radioStep(15, 8), radioStep(15, 1))
				}
				steps = append(steps, commandStep{0x12, 0, profileMS, [][]byte{profileResponse(tc.to)}})
				runProtocol(t, pid, steps, func(p protocol) {
					if err := p.applySettings(want); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

func TestWirelessApplyDoesNotWriteWhenUnchangedOrBridgeOffline(t *testing.T) {
	raw := fixtureProfile()
	want, err := decodeSettings(raw)
	if err != nil {
		t.Fatal(err)
	}
	reads := []commandStep{radioStep(1, 1), {0x0e, 0, 350, [][]byte{mouseResponse()}}, radioStep(1, 1), {0x12, 0, 400, [][]byte{profileResponse(raw)}}}
	runProtocol(t, ReceiverPID, slices.Clone(reads), func(p protocol) {
		if err := p.applySettings(want); err != nil {
			t.Fatal(err)
		}
	})
	want.LOD, want.Poll, want.PowerSaving = 9, 4000, 0
	offline := []commandStep{radioStep(1, 0x11), radioStep(15, 8), radioStep(15, 8)}
	for _, steps := range [][]commandStep{offline, append(reads, offline...)} {
		runProtocol(t, ReceiverPID, steps, func(p protocol) {
			if err := p.applySettings(want); err == nil || !strings.Contains(err.Error(), "离线") || !strings.Contains(err.Error(), "状态 08") {
				t.Fatalf("expected offline status 08, got %v", err)
			}
		})
	}
}

func TestWirelessRejectsBadHandshakeAndFailedData(t *testing.T) {
	runProtocol(t, ReceiverPID, []commandStep{{0x0f, 1, 300, [][]byte{response(0xa0, 64, 1)}}}, func(p protocol) {
		if _, err := p.readSettings(); err == nil {
			t.Fatal("accepted malformed bridge response")
		}
	})
	b := shortReply(8)
	b[0x10] = 80 // Payload still looks like a valid battery value.
	steps := []commandStep{radioStep(1, 1), {0x0e, 0, 350, [][]byte{mouseResponse()}}, radioStep(1, 1), {0xb4, 0, 350, [][]byte{b}}}
	runProtocol(t, ReceiverPID, steps, func(p protocol) {
		if _, err := p.readBattery(); err == nil || !strings.Contains(err.Error(), "命令 b4 失败，状态 08") {
			t.Fatalf("expected failed battery command, got %v", err)
		}
	})
}
