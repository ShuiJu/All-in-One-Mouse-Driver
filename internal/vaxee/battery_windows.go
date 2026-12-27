//go:build windows

package vaxee

import "time"

func vaxeeReadPage(dev VaxeeDeviceInfo, page byte, buf []byte) bool {
	clear(buf)
	copy(buf, []byte{0x0e, 0xa5, page, 1, 1})
	if err := sendFeatureReport(dev.Path, buf); err != nil {
		return false
	}
	time.Sleep(10 * time.Millisecond)
	if err := getFeature(dev.Path, 0x0e, buf); err != nil {
		return false
	}

	// 严格校验头：0e a5 page
	if buf[0] == 0x0e && buf[1] == 0xa5 && buf[2] == page {
		return true
	}
	return false
}

// 电量解析：优先按“byte5*5”的离散段规则；若不合理则 fallback 寻找 0..100 的候选
func parsePercentFromPage(buf []byte) int {
	if len(buf) < 6 {
		return -1
	}
	// 常见段值：0..20
	raw := int(buf[5])
	pct := raw * 5
	if pct >= 0 && pct <= 100 {
		return pct
	}
	// An invalid payload must not be mistaken for the report ID or command byte.
	return -1
}

func ReadBatteryVAXEE(dev VaxeeDeviceInfo) (percent int, charging bool, ok bool) {
	if dev.Path == "" {
		return 0, false, false
	}

	// page 0x0B：电量
	buf, err := dev.reportBuffer()
	if err != nil {
		return 0, false, false
	}
	var b0b []byte
	for i := 0; i < 6; i++ {
		if vaxeeReadPage(dev, 0x0b, buf) {
			b0b = buf
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if len(b0b) < 6 {
		return 0, false, false
	}
	pct := parsePercentFromPage(b0b)
	if pct < 0 {
		return 0, false, false
	}
	percent = pct

	// page 0x10：充电标志（尽量使用 byte5==1）
	var b10 []byte
	for i := 0; i < 6; i++ {
		if vaxeeReadPage(dev, 0x10, buf) {
			b10 = buf
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	charging = len(b10) >= 6 && b10[5] == 0x01

	return percent, charging, true
}
