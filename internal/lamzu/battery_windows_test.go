package lamzu

import (
	"bytes"
	"testing"
)

func TestBatteryRequestFrame(t *testing.T) {
	for _, tc := range []struct {
		name   string
		length int
		header []byte
	}{
		{"payload only", 64, []byte{0x00, 0x00, 0x02, 0x02, 0x00, 0x83}},
		{"with report ID", 65, []byte{0x00, 0x00, 0x00, 0x02, 0x02, 0x00, 0x83}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]byte, tc.length)
			copy(want, tc.header)
			if got := buildBatteryRequest(tc.length); !bytes.Equal(got, want) {
				t.Fatalf("battery request = %x; want %x", got, want)
			}
		})
	}
}
