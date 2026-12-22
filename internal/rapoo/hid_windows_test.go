package rapoo

import "testing"

func TestEnumerateInterfacesPairsReportCollection(t *testing.T) {
	const guid = `#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	paths := []string{
		`\\?\HID#VID_24AE&PID_1B20&MI_01&Col05#9&3b6778e7&0&0004` + guid,
		`\\?\HID#VID_24AE&PID_1B20&MI_01&Col08#9&3b6778e7&0&0007` + guid,
		`\\?\HID#VID_24AE&PID_1B20&MI_01&Col09#9&3b6778e7&0&0008` + guid,
		`\\?\HID#VID_24AE&PID_1B20&MI_00#9&12fccb1e&0&0000` + guid,
		`\\?\HID#VID_24AE&PID_1411&MI_01&Col05#9&38452661&0&0004` + guid,
		`\\?\HID#VID_24AE&PID_1411&MI_01&Col08#9&38452661&0&0007` + guid,
		`\\?\HID#VID_24AE&PID_1411&MI_01&Col09#9&38452661&0&0008` + guid,
		`\\?\HID#VID_24AE&PID_1B20&MI_01&Col05#9&deadbeef&0&0004` + guid,
	}
	got := enumerateInterfaces(paths)
	if len(got) != 3 {
		t.Fatalf("got %d devices: %+v", len(got), got)
	}
	byPath := map[string]DeviceInfo{}
	for _, d := range got {
		byPath[d.Path] = d
	}
	if rt := byPath[paths[0]]; rt.ReportPath != paths[1] || rt.PID != PIDVT2RT {
		t.Errorf("VT2 RT paired %+v", rt)
	}
	if vt3s := byPath[paths[4]]; vt3s.ReportPath != paths[6] || vt3s.PID != PID {
		t.Errorf("VT3s paired %+v", vt3s)
	}
	if lone := byPath[paths[7]]; lone.ReportPath != "" {
		t.Errorf("standalone control paired another receiver: %+v", lone)
	}
}
