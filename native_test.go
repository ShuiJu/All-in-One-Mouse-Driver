package main

import (
	"encoding/binary"
	"mousehub/internal/hub"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestRawInputUINTFailed(t *testing.T) {
	for _, tc := range []struct {
		result uintptr
		failed bool
	}{
		// Win64 zero-extends the UINT error. Zero is a successful size query.
		{0x00000000FFFFFFFF, true},
		{^uintptr(0), true},
		{0, false},
		{24, false},
		{0x00000000FFFFFFFE, false},
	} {
		if got := rawInputUINTFailed(tc.result); got != tc.failed {
			t.Errorf("rawInputUINTFailed(%#x) = %t, want %t", tc.result, got, tc.failed)
		}
	}
}

func TestDeviceRemovalNotificationCarriesOnlyItsInterfacePath(t *testing.T) {
	path := `\\?\hid#vid_3367&pid_1970&mi_02#receiver-a`
	encoded, err := syscall.UTF16FromString(path)
	if err != nil {
		t.Fatal(err)
	}
	const (
		nameOffset = 28 // DEV_BROADCAST_DEVICEINTERFACE_W.dbcc_name
		oversized  = 65538
	)
	// Back even the oversized case with readable memory, so a missing size
	// check would fail the assertion without reading past the fixture.
	buf := make([]byte, nameOffset, oversized)
	for _, c := range encoded {
		buf = binary.LittleEndian.AppendUint16(buf, c)
	}
	nameEnd := uint32(len(buf))
	buf = binary.LittleEndian.AppendUint16(buf, 'x') // Ignore data after NUL.
	size := uint32(len(buf))
	buf = buf[:oversized]
	// The native copy takes a numeric address, so pin the Go fixture across it.
	var pinned runtime.Pinner
	pinned.Pin(&buf[0])
	defer pinned.Unpin()
	for _, tc := range []struct {
		name             string
		size, deviceType uint32
		want             string
	}{
		{"interface", size, 5, path},
		{"non-interface", size, 2, ""},
		{"short", nameOffset + 1, 5, ""},
		{"oversized", oversized, 5, ""},
		{"NUL outside advertised size", nameEnd - 2, 5, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary.LittleEndian.PutUint32(buf, tc.size)
			binary.LittleEndian.PutUint32(buf[4:], tc.deviceType)
			if got := deviceNotificationPath(uintptr(unsafe.Pointer(&buf[0]))); got != tc.want {
				t.Errorf("notification path = %q, want %q", got, tc.want)
			}
		})
	}
	for _, addr := range []uintptr{0, 1} { // Absent and unreadable payloads.
		if got := deviceNotificationPath(addr); got != "" {
			t.Errorf("notification at %#x returned path %q", addr, got)
		}
	}
}

func TestNativeWin64ABI(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("Win64 layout")
	}
	var o openFileName
	var ri rawInputDevice
	var rh rawInputHeader
	var p paintStruct
	var w winClass
	var b bitmapInfoHeader
	var n notifyIcon
	for _, tc := range []struct {
		field     string
		got, want uintptr
	}{
		{"OPENFILENAMEW size", unsafe.Sizeof(o), 152},
		{"OPENFILENAMEW.lpstrFile", unsafe.Offsetof(o.File), 48},
		{"OPENFILENAMEW.Flags", unsafe.Offsetof(o.Flags), 96},
		{"OPENFILENAMEW.lpfnHook", unsafe.Offsetof(o.Hook), 120},
		{"RAWINPUTDEVICE size", unsafe.Sizeof(ri), 16},
		{"RAWINPUTDEVICE.hwndTarget", unsafe.Offsetof(ri.Target), 8},
		{"RAWINPUTHEADER size", unsafe.Sizeof(rh), 24},
		{"RAWINPUTHEADER.hDevice", unsafe.Offsetof(rh.Device), 8},
		{"RAWINPUTHEADER.wParam", unsafe.Offsetof(rh.WParam), 16},
		{"PAINTSTRUCT size", unsafe.Sizeof(p), 72},
		{"PAINTSTRUCT.rcPaint", unsafe.Offsetof(p.Area), 12},
		{"PAINTSTRUCT.rgbReserved", unsafe.Offsetof(p.Reserved), 36},
		{"WNDCLASSEXW size", unsafe.Sizeof(w), 80},
		{"WNDCLASSEXW.lpfnWndProc", unsafe.Offsetof(w.Proc), 8},
		{"WNDCLASSEXW.hInstance", unsafe.Offsetof(w.Instance), 24},
		{"WNDCLASSEXW.lpszClassName", unsafe.Offsetof(w.Name), 64},
		{"WNDCLASSEXW.hIconSm", unsafe.Offsetof(w.IconSmall), 72},
		{"BITMAPINFOHEADER size", unsafe.Sizeof(b), 40},
		{"BITMAPINFOHEADER.biHeight", unsafe.Offsetof(b.Height), 8},
		{"BITMAPINFOHEADER.biBitCount", unsafe.Offsetof(b.BitCount), 14},
		{"BITMAPINFOHEADER.biCompression", unsafe.Offsetof(b.Compression), 16},
		{"BITMAPINFOHEADER.biClrImportant", unsafe.Offsetof(b.ClrImportant), 36},
		{"NOTIFYICONDATAW size", unsafe.Sizeof(n), 976},
		{"NOTIFYICONDATAW.hWnd", unsafe.Offsetof(n.Window), 8},
		{"NOTIFYICONDATAW.szTip", unsafe.Offsetof(n.Tip), 40},
		{"NOTIFYICONDATAW.szInfo", unsafe.Offsetof(n.Info), 304},
		{"NOTIFYICONDATAW.guidItem", unsafe.Offsetof(n.GUID), 952},
		{"NOTIFYICONDATAW.hBalloonIcon", unsafe.Offsetof(n.BalloonIcon), 968},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: %d, want %d", tc.field, tc.got, tc.want)
		}
	}
}
func TestNativeBrandSceneIsolation(t *testing.T) {
	u := &nativeUI{config: hub.DefaultConfig(), brand: "lamzu", editingProfile: "game"}
	u.parameters().Poll = 8000
	u.brand = "vaxee"
	if u.parameters().Poll == 8000 {
		t.Fatal("brand parameters leaked")
	}
	u.editingProfile = "daily"
	u.parameters().Trajectory = "smooth"
	u.brand = "lamzu"
	if u.parameters().Poll != 1000 {
		t.Fatal("game parameters leaked into daily")
	}
}
func TestEndgamePresetsKeepLODAndSetAllControls(t *testing.T) {
	p := hub.Parameters{LOD: 20, MotionSync: true, Poll: 2000, PowerSaving: 120, DeepSleep: 120}
	applyEndgamePreset(&p, "standard")
	if p.Mode != "standard" || p.Poll != 1000 || p.MotionSync || p.PowerSaving != 1 || p.DeepSleep != 2 || p.LOD != 20 {
		t.Fatalf("standard preset = %+v", p)
	}
	applyEndgamePreset(&p, "competitive")
	if p.Mode != "competitive" || p.Poll != 4000 || p.MotionSync || p.PowerSaving != 0 || p.DeepSleep != 3 || p.LOD != 20 {
		t.Fatalf("competitive preset = %+v", p)
	}
}
func TestEndgameSummaryIncludesAllControls(t *testing.T) {
	s := endgameSummary(hub.Parameters{LOD: 10, Mode: "competitive", Poll: 4000, MotionSync: false, PowerSaving: 0, DeepSleep: 3})
	for _, want := range []string{"LOD 1.0 mm", "4000 Hz", "最高帧数 开启", "移动同步 关", "省电 关闭", "深度休眠 3 分钟"} {
		if !strings.Contains(s, want) {
			t.Fatalf("summary %q missing %q", s, want)
		}
	}
}
func TestEndgameHighPollingDisablesPowerSaving(t *testing.T) {
	p := hub.Parameters{Poll: 1000, PowerSaving: 30}
	setEndgamePoll(&p, 4000)
	if p.Poll != 4000 || p.PowerSaving != 0 {
		t.Fatalf("high polling parameters = %+v", p)
	}
	p.PowerSaving = 30
	setEndgamePoll(&p, 125)
	if p.Poll != 125 || p.PowerSaving != 0 {
		t.Fatalf("125 Hz parameters = %+v", p)
	}
}
func TestEndgameLODOptionsFollowGlassMode(t *testing.T) {
	u := &nativeUI{selected: "op1", state: hub.State{Devices: []hub.Device{{ID: "op1", Brand: "endgame"}}}}
	if got := u.endgameLODOptions(); len(got) != 11 || got[0] != 7 || got[len(got)-1] != 17 {
		t.Fatalf("standard LOD options = %v", got)
	}
	u.state.Devices[0].GlassMode = true
	if got := u.endgameLODOptions(); len(got) != 2 || got[0] != 10 || got[1] != 20 {
		t.Fatalf("glass LOD options = %v", got)
	}
}
func TestBrandDisplayName(t *testing.T) {
	if got := brandDisplayName("endgame"); got != "Endgame Gear" {
		t.Fatalf("endgame display name = %q", got)
	}
}
func TestQAEndgameFixtureIsReadOnlyOP1w4KV2(t *testing.T) {
	devices, err := (readOnlyHardware{}).Discover(nil)
	if err != nil || len(devices) != 1 {
		t.Fatalf("qa devices = %#v, %v", devices, err)
	}
	d := devices[0]
	if d.Brand != "endgame" || d.MouseModel != "OP1w 4K v2" || d.Name != "Endgame Gear OP1w 4K v2" {
		t.Fatalf("qa device = %+v", d)
	}
	if err := (readOnlyHardware{}).Apply(d, hub.Parameters{}); err == nil {
		t.Fatal("qa hardware accepted a device write")
	}
}
func TestQAAllBrandsIncludesReadOnlyHeadset(t *testing.T) {
	h := readOnlyHardware{allBrands: true}
	e, err := hub.NewEngine(t.TempDir()+"/config.json", h, func() (string, error) { return "qa.exe", nil }, func() map[string]bool { return map[string]bool{} })
	if err != nil {
		t.Fatal(err)
	}
	// PrintWindow can capture a visible window that never received focus.
	e.SetVisible(true)
	for _, active := range []bool{false, true} {
		e.SetForeground(active)
		e.Tick()
		s := e.Snapshot()
		if len(s.Devices) != 6 || e.Counters().ApplyAttempts != 0 || len(s.Events) != len(s.Devices) {
			t.Fatalf("foreground=%v devices=%d counters=%+v events=%v", active, len(s.Devices), e.Counters(), s.Events)
		}
		for _, d := range s.Devices {
			if !d.HasObservation() || d.Battery == nil || *d.Battery != 82 || d.IsCharging() != (d.Brand == "rapoo") {
				t.Fatalf("foreground=%v missing QA observation: %+v", active, d)
			}
		}
		d := s.Devices[3]
		if d.Brand != "moondrop" || !deviceOnline(&d) || d.Firmware != "1.5.0" || !d.MicENCSupported || !d.MicGainSupported || d.Applied.MicGain != 15 {
			t.Fatalf("headset fixture = %+v", d)
		}
	}
	if err := h.Apply(e.Snapshot().Devices[3], hub.Parameters{MicENC: true}); err == nil {
		t.Fatal("QA accepted a headset write")
	}
}

func TestQAAllBrandsRapooArtwork(t *testing.T) {
	devices, err := (readOnlyHardware{allBrands: true}).Discover(nil)
	if err != nil || len(devices) < 6 {
		t.Fatalf("missing Rapoo QA devices: %v, %v", devices, err)
	}
	for i, want := range []string{"rapoo-vt3s", "rapoo-vt2rt"} {
		d := &devices[4+i]
		if got := mouseAssetKey(d); got != want {
			t.Fatalf("%s selected %q, want %q", d.MouseModel, got, want)
		}
		if _, err := loadPNGAsset(want); err != nil {
			t.Fatalf("%s artwork: %v", d.MouseModel, err)
		}
	}
}
func TestQAModeIgnoresExternalLegacyProcessChecks(t *testing.T) {
	old := qaMode
	defer func() { qaMode = old }()
	qaMode = true
	if got := legacyProcesses(); len(got) != 0 {
		t.Fatalf("qa legacy processes = %v", got)
	}
}
func TestDevicePageBounds(t *testing.T) {
	tests := []struct {
		count, page, start, end, max int
	}{
		{0, 0, 0, 0, 0},
		{1, 0, 0, 1, 0},
		{4, 0, 0, 4, 0},
		{5, 0, 0, 4, 1},
		{5, 1, 4, 5, 1},
		{5, 9, 4, 5, 1},
	}
	for _, tt := range tests {
		start, end, max := devicePageBounds(tt.count, tt.page)
		if start != tt.start || end != tt.end || max != tt.max {
			t.Errorf("devicePageBounds(%d, %d) = %d, %d, %d; want %d, %d, %d", tt.count, tt.page, start, end, max, tt.start, tt.end, tt.max)
		}
	}
}
