package rapoo

import "testing"

func TestReadBattery(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name     string
		reply    [reportSize]byte
		percent  int
		charging *bool
	}{
		{"empty", [reportSize]byte{1, 1, 0}, 0, &off},
		{"unplugged", [reportSize]byte{1, 1, 100}, 100, &off},
		{"slow charge at 100%", [reportSize]byte{1, 2, 100}, 100, &on},
		{"fast charge", [reportSize]byte{1, 3, 42}, 42, &on},
		{"unknown status", [reportSize]byte{1, 0, 42}, 42, nil},
		{"reserved status", [reportSize]byte{1, 0xff, 42}, 42, nil},
		{"invalid percentage", [reportSize]byte{1, 2, 0xff}, -1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, charging, err := readBattery(func([reportSize]byte) ([reportSize]byte, error) {
				return tc.reply, nil
			})
			if tc.percent < 0 {
				if err == nil || charging != nil {
					t.Fatal("accepted invalid battery data")
				}
				return
			}
			if got != tc.percent || err != nil {
				t.Fatalf("battery = %d%%, %v; want %d%%", got, err, tc.percent)
			}
			if (charging == nil) != (tc.charging == nil) || charging != nil && *charging != *tc.charging {
				t.Fatalf("wrong charging state for status %#x", tc.reply[1])
			}
		})
	}
}
