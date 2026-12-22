package rapoo

import "testing"

func TestSleepRoundTripPreservesReceiverBlock(t *testing.T) {
	block := [4]byte{0xff, 3, 0x7d, 0x81}
	writes := 0
	command := func(request [33]byte) (reply [33]byte, err error) {
		reply[0] = 1
		if request[0] != 6 || request[1] != 0xa5 || request[3] != 4 || request[4] != 0xc2 || request[5] != 0x0c {
			t.Fatalf("wrong HID report: %x", request)
		}
		switch request[2] {
		case 0xa4:
			copy(reply[4:8], block[:])
		case 0xa5:
			writes++
			if got := [3]byte(request[9:12]); got != [3]byte{3, 0x7d, 0x81} {
				t.Fatalf("write clobbered neighbouring bytes: %x", request)
			}
			block = [4]byte(request[8:12])
		default:
			t.Fatalf("wrong operation: %x", request)
		}
		return reply, nil
	}
	for _, tc := range []struct {
		seconds int
		wire    byte
	}{{120, 2}, {600, 10}, {7200, 120}, {0, 0xff}} {
		if err := applySleep("雷柏 VT3s", vt3sLayout.sleep, command, tc.seconds); err != nil || block[0] != tc.wire {
			t.Fatalf("sleep %d seconds: block=%x, err=%v", tc.seconds, block, err)
		}
	}
	if err := applySleep("雷柏 VT3s", vt3sLayout.sleep, command, 0); err != nil || writes != 4 {
		t.Fatalf("already disabled should not write: writes=%d, err=%v", writes, err)
	}
}

func TestSleepRejectsUnknownBaselineAndUnchangedReadback(t *testing.T) {
	for _, baseline := range []byte{1, 0xff} {
		writes := 0
		err := applySleep("雷柏 VT3s", vt3sLayout.sleep, func(request [33]byte) ([33]byte, error) {
			if request[2] == 0xa5 {
				writes++
				return [33]byte{1}, nil // ACK, but the firmware ignores the write.
			}
			return [33]byte{1, 0, 0, 0, baseline}, nil
		}, 120)
		wantWrites := 0
		if baseline == 0xff {
			wantWrites = 1
		}
		if err == nil || writes != wantWrites {
			t.Errorf("baseline 0x%02x: writes=%d, err=%v", baseline, writes, err)
		}
	}
}

func TestSleepValidationBounds(t *testing.T) {
	for _, seconds := range []int{0, 120, 600, 7200} {
		if err := ValidateSleep(seconds); err != nil {
			t.Errorf("valid %d seconds: %v", seconds, err)
		}
	}
	for _, seconds := range []int{-60, 60, 121, 7201, 7260} {
		if err := ValidateSleep(seconds); err == nil {
			t.Errorf("accepted %d seconds", seconds)
		}
	}
}
