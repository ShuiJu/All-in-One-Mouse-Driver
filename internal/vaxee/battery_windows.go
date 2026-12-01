//go:build windows

package vaxee

import "time"

// 查询页：0e a5 page 01 01 00 ...（抓包显示这种“01 01 00”结构会触发 GET_REPORT 返回）[1](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/config.txt)
func buildQueryPageReportSized(total int, page byte) []byte {
	if total < 6 {
		total = 64
	}
	buf := make([]byte, total)
	buf[0] = 0x0e
	buf[1] = 0xa5
	buf[2] = page
	buf[3] = 0x01
	buf[4] = 0x01
	buf[5] = 0x00
	return buf
}

func vaxeeReadPage(dev VaxeeDeviceInfo, page byte) ([]byte, bool) {
	flen := int(dev.FeatureLen)
	if flen <= 0 {
		flen = 64
	}

	// SET_REPORT（Feature）
	if err := sendFeatureReport(dev.Path, buildQueryPageReportSized(flen, page)); err != nil {
		return nil, false
	}
	time.Sleep(10 * time.Millisecond)

	// GET_REPORT（Feature）
	buf, err := getFeature(dev.Path, 0x0e, flen)
	if err != nil || len(buf) < 6 {
		return nil, false
	}

	// 严格校验头：0e a5 page
	if buf[0] == 0x0e && buf[1] == 0xa5 && buf[2] == page {
		return buf, true
	}
	return nil, false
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
	var b0b []byte
	for i := 0; i < 6; i++ {
		if buf, ok := vaxeeReadPage(dev, 0x0b); ok {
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
		if buf, ok := vaxeeReadPage(dev, 0x10); ok {
			b10 = buf
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	charging = len(b10) >= 6 && b10[5] == 0x01

	return percent, charging, true
}
