package rapoo

import "testing"

func TestBatteryInputReports(t *testing.T) {
	for _, buf := range [][]byte{
		nil,
		{7, 0, 0, 0, 0, 0, 1, 42},     // truncated before BatPercent
		{12, 0, 0, 0, 0, 0, 0, 2, 42}, // different input collection
		{7, 0, 0, 0, 0, 0, 0, 2, 101},
	} {
		if _, _, ok := batteryReport(buf); ok {
			t.Fatalf("accepted invalid report %x", buf)
		}
	}
	buf := [19]byte{7, 0, 0, 0, 0, 0, 1, 3, 100, 42}
	if p, c, ok := batteryReport(buf[:]); !ok || p != 100 || c == nil || !*c {
		t.Fatalf("fast charging at 100%%: got %d, %v, %v", p, c, ok)
	}
	buf[7], buf[8] = 0xff, 0
	if p, c, ok := batteryReport(buf[:]); !ok || p != 0 || c != nil {
		t.Fatalf("unknown charging state at 0%%: got %d, %v, %v", p, c, ok)
	}
}
