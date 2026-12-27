//go:build windows

package lamzu

import (
	"mousehub/internal/platform"
	"time"
)

func buildBatteryRequest(length int) []byte {
	report := make([]byte, length)
	off := 0
	if length == 65 {
		off = 1 // Zero ReportID before the 64-byte payload.
	}
	copy(report[off:], []byte{0x00, 0x00, 0x02, 0x02, 0x00, 0x83})
	return report
}

// ReadBattery reads battery percent + charging flag on the control path (mi_02).
// It does SetFeature(0x83) once then polls GetFeature on the same handle,
// skipping ACK frames (a0) until a data frame contains: a1 00 02 02 00 83 [chg] [pct].
func ReadBattery(dev LamzuDeviceInfo) (percent int, charging bool, ok bool) {
	flen, err := dev.reportLength()
	if err != nil {
		return 0, false, false
	}

	h, err := openHIDPath(dev.Path)
	if err != nil {
		return 0, false, false
	}
	defer closeHandle(h)

	io := platform.HIDFeatures(h)
	buf := buildBatteryRequest(flen)
	if err := io.Set(buf); err != nil {
		return 0, false, false
	}

	for attempt := 0; attempt < 25; attempt++ {
		clear(buf)
		if err := io.Get(buf); err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}

		// For reportID=0, Windows typically returns buf[0]=0; data starts at buf[1].
		data := buf
		if len(buf) >= 2 && buf[0] == 0x00 {
			data = buf[1:]
		}

		// Skip ACK / pending frames (a0)
		if len(data) > 0 && data[0] == 0xA0 {
			time.Sleep(10 * time.Millisecond)
			continue
		}

		// Find battery block: a1 00 02 02 00 83 [chg] [pct]
		for i := 0; i+8 <= len(data); i++ {
			if data[i] == 0xA1 && data[i+1] == 0x00 &&
				data[i+2] == 0x02 && data[i+3] == 0x02 &&
				data[i+4] == 0x00 && data[i+5] == 0x83 {
				chg := data[i+6]
				pct := data[i+7]
				// sanity
				if (chg == 0 || chg == 1) && pct <= 100 {
					return int(pct), chg == 1, true
				}
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	return 0, false, false
}
