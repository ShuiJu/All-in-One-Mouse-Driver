package main

import (
	"testing"

	"mousehub/internal/hub"
)

func TestHomeDeviceTitleHierarchy(t *testing.T) {
	const endgame = "OP1w 4K v2"
	const vaxee = "VAXEE E1"
	for _, tc := range []struct {
		name, brand, model, identityStatus string
		defaultName, alias                 string
		wantTitle, wantSubtitle, wantCard  string
		wantConnected                      string
	}{
		{
			name: "empty", wantTitle: "连接鼠标",
			wantSubtitle: "请接入受支持的无线接收器或有线鼠标", wantConnected: "0",
		},
		{
			name: "Endgame default", brand: "endgame", model: endgame, defaultName: endgame,
			wantTitle: endgame, wantSubtitle: "当前生效 · 游戏配置", wantCard: "Endgame Gear", wantConnected: "1",
		},
		{
			name: "VAXEE default", brand: "vaxee", model: vaxee, defaultName: vaxee,
			wantTitle: vaxee, wantSubtitle: "当前生效 · 游戏配置", wantCard: "VAXEE", wantConnected: "1",
		},
		{
			name: "custom name", brand: "endgame", model: endgame, defaultName: endgame, alias: "我的鼠标",
			wantTitle: "我的鼠标", wantSubtitle: "硬件型号 · " + endgame, wantCard: endgame, wantConnected: "1",
		},
		{
			name: "online receiver prefers mouse model", brand: "lamzu", model: "LAMZU INCA", defaultName: "LAMZU 8K Receiver",
			wantTitle: "LAMZU INCA", wantSubtitle: "当前生效 · 游戏配置", wantCard: "LAMZU", wantConnected: "1",
		},
		{
			name: "alias contains model", brand: "endgame", model: endgame, defaultName: endgame, alias: "我的 op1w 4k V2",
			wantTitle: "我的 op1w 4k V2", wantSubtitle: "当前生效 · 游戏配置", wantCard: "Endgame Gear", wantConnected: "1",
		},
		{
			name: "QA name contains model", brand: "endgame", model: endgame, defaultName: "Endgame Gear " + endgame,
			wantTitle: endgame, wantSubtitle: "当前生效 · 游戏配置", wantCard: "Endgame Gear", wantConnected: "1",
		},
		{
			name: "sleeping with cached model", brand: "vaxee", model: vaxee, defaultName: vaxee, identityStatus: hub.IdentityCached,
			wantTitle: vaxee, wantSubtitle: "接收器在线 · 唤醒鼠标后自动同步配置", wantCard: "VAXEE", wantConnected: "0",
		},
		{
			name: "sleeping without cached model", brand: "lamzu", defaultName: "LAMZU 8K Receiver", identityStatus: hub.IdentityUnavailable,
			wantTitle: "LAMZU 8K Receiver", wantSubtitle: "接收器在线 · 唤醒鼠标后自动同步配置", wantCard: "LAMZU", wantConnected: "0",
		},
		{
			name: "brand matches both title and model", brand: "vaxee", model: "VAXEE", defaultName: "VAXEE",
			wantTitle: "VAXEE", wantSubtitle: "当前生效 · 游戏配置", wantConnected: "1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := uiFixture("home", "endgame")
			u.state.Devices = nil
			if tc.brand != "" {
				const id = "test-mouse"
				identity := tc.identityStatus
				if identity == "" {
					identity = hub.IdentityCurrent
				}
				u.state.Devices = []hub.Device{{ID: id, Brand: tc.brand, Name: tc.defaultName, MouseModel: tc.model, IdentityStatus: identity, Profile: "game"}}
				if tc.alias != "" {
					u.config.DeviceNames[id] = tc.alias
				}
			}
			u.layout()
			if title, sub := u.text.deviceTitle, u.text.homeSubtitle; title != tc.wantTitle || sub != tc.wantSubtitle {
				t.Errorf("hero title/subtitle = %q / %q; want %q / %q", title, sub, tc.wantTitle, tc.wantSubtitle)
			}
			if tc.brand != "" {
				if card := u.text.devices[0]; card.name != tc.wantTitle || card.subtitle != tc.wantCard {
					t.Errorf("device card lines = %q / %q; want %q / %q", card.name, card.subtitle, tc.wantTitle, tc.wantCard)
				}
			}
			if n := u.text.deviceCount; n != tc.wantConnected {
				t.Errorf("connected device count = %q; want %q", n, tc.wantConnected)
			}
		})
	}
}

func TestHomeSameModelDevicesUseShortIDSuffix(t *testing.T) {
	u := uiFixture("home", "lamzu")
	u.state.Devices = []hub.Device{
		{ID: "lamzu-abcd", Brand: "lamzu", Name: "Receiver A", MouseModel: "LAMZU INCA"},
		{ID: "lamzu-9876", Brand: "lamzu", Name: "Receiver B", MouseModel: "LAMZU INCA"},
	}
	u.layout()
	if u.text.deviceTitle != "LAMZU INCA · ABCD" || u.text.devices[1].name != "LAMZU INCA · 9876" || u.text.devices[0].subtitle != "LAMZU" || u.text.devices[1].subtitle != "LAMZU" {
		t.Fatalf("same-model mice were not differentiated cleanly: %+v", u.text.devices[:2])
	}
}

func TestHomeDeviceSummaryUsesAppliedParameters(t *testing.T) {
	u := uiFixture("home", "lamzu")
	d := &u.state.Devices[0]
	percent, charging := 100, true
	d.Battery, d.Charging = &percent, &charging
	d.Applied = &hub.Parameters{Mode: "20000fps", Poll: 8000, MotionSync: true}
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"20,000 FPS", "8000 Hz", "移动同步 开"}); got != want {
		t.Fatalf("applied summary = %q; want %q", got, want)
	}
	if pct, charge := u.text.batteryPercent, u.text.batteryCharge; pct != "100%" || charge != "充电中" {
		t.Errorf("hero battery = %q / %q; want 100%% / 充电中", pct, charge)
	}
	if got := u.text.devices[0].battery; got != "100% · 充电中" {
		t.Errorf("mini card battery = %q; want charging status", got)
	}
	d.Applied.MotionSync, charging = false, false
	u.layout()
	if got := u.text.homeSummary[2]; got != "移动同步 关" {
		t.Errorf("Motion Sync toggle = %q; want 移动同步 关", got)
	}
	if got := u.text.batteryCharge; got != "未充电" {
		t.Errorf("hero battery charge = %q; want 未充电", got)
	}
	d.Status = "离线"
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"—", "—", "移动同步 —"}); got != want {
		t.Errorf("offline summary exposed old parameters: %q; want %q", got, want)
	}
}

func TestRapooChargingAtConstantBatteryLevel(t *testing.T) {
	u := uiFixture("home", "rapoo")
	d := &u.state.Devices[0]
	percent, on, off := 100, true, false
	d.Battery = &percent
	for _, tc := range []struct {
		charging   *bool
		card, mini string
	}{
		{&on, "充电中", "100% · 充电中"},
		{&off, "未充电", "100%"},
		{nil, "2.4G 无线", "100%"},
	} {
		d.Charging = tc.charging
		u.layout()
		if u.text.batteryPercent != "100%" || u.text.batteryCharge != tc.card || u.text.devices[0].battery != tc.mini {
			t.Fatalf("want %s, got %q / %q / %q", tc.card, u.text.batteryPercent, u.text.batteryCharge, u.text.devices[0].battery)
		}
	}
	if _, color := deviceBrandVisual("rapoo"); color != 0xA855F7 {
		t.Fatalf("rapoo brand color = %#x, want 0xA855F7", color)
	}
	d.Applied = &hub.Parameters{Mode: "balanced", Poll: 1000, Sleep: 120}
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"均衡模式", "1000 Hz", "休眠 2 分钟"}); got != want {
		t.Fatalf("rapoo summary = %q, want %q", got, want)
	}
	d.Applied.Sleep = 0
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"均衡模式", "1000 Hz", "休眠 关闭"}); got != want {
		t.Fatalf("rapoo off-sleep summary = %q, want %q", got, want)
	}
}

func TestOverviewDeviceDetailsAndRenameControl(t *testing.T) {
	u := uiFixture("overview", "endgame")
	d := &u.state.Devices[0]
	u.config.DeviceNames[d.ID] = "自定义鼠标"
	d.IdentityCode = "PID 0x1984"
	d.Profile = "game"
	d.Status = "已应用"
	u.layout()
	want := [4]uiDeviceDetail{
		{"硬件型号", "OP1w 4K v2"},
		{"硬件标识", "PID 0x1984"},
		{"生效配置", "游戏配置"},
		{"运行状态", "已应用"},
	}
	if got := u.text.overviewDetails; got != want {
		t.Errorf("overview details = %+v; want %+v", got, want)
	}
	if u.text.deviceTitle != "自定义鼠标" || len(u.editSpecs) != 1 || u.editSpecs[0].key != "deviceName" || u.editSpecs[0].value != "自定义鼠标" {
		t.Fatalf("overview did not present the existing custom name: title %q, inputs %+v", u.text.deviceTitle, u.editSpecs)
	}
	hitCenter(t, u, "edit:deviceName")
	hitCenter(t, u, "header:save")

	d.IdentityCode, d.Status = "", ""
	u.layout()
	want[1].value, want[3].value = d.ID, "已连接"
	if got := u.text.overviewDetails; got != want {
		t.Errorf("overview fallback details = %+v; want %+v", got, want)
	}
}

func TestHomeHeadsetReadbackAndStandby(t *testing.T) {
	u := uiFixture("home", "moondrop")
	percent := 76
	u.state.Devices = []hub.Device{{
		ID: "headset", Brand: "moondrop", Name: "MOONDROP GM01", MouseModel: "MOONDROP GM01",
		IdentityStatus: hub.IdentityCurrent, Firmware: "1.5.0", Battery: &percent,
		Applied: &hub.Parameters{MicENC: true, MicGainEnabled: true, MicGain: 7},
	}}
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"双麦降噪 开", "数字增益 +7 dB", "固件 v1.5.0"}); got != want {
		t.Errorf("headset readback = %q; want %q", got, want)
	}
	if u.text.homePrimary != "麦克风设置" || u.text.batteryPercent != "76%" || u.text.batteryCharge != "2.4G 无线" {
		t.Errorf("headset controls/battery = %q / %q / %q", u.text.homePrimary, u.text.batteryPercent, u.text.batteryCharge)
	}
	hitCenter(t, u, "home.performance")
	hitCenter(t, u, "home.advanced")
	d := &u.state.Devices[0]
	d.Applied, d.Firmware, d.Battery = nil, "", nil
	u.state.Config = hub.DefaultConfig()
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"原声拾音", "数字增益 +15 dB", "2.4G 无线"}); got != want {
		t.Errorf("headset profile fallback = %q; want %q", got, want)
	}
	if u.text.batteryPercent != "电量未知" || u.text.batteryCharge != "" {
		t.Errorf("unknown headset battery = %q / %q", u.text.batteryPercent, u.text.batteryCharge)
	}
	d.IdentityStatus = hub.IdentityCached
	d.Firmware = "1.5.0"
	u.layout()
	if got, want := u.text.homeSummary, ([3]string{"双麦降噪 —", "数字增益 —", "待机离线"}); got != want {
		t.Errorf("standby summary = %q; want %q", got, want)
	}
	if u.text.homeSubtitle != "接收器在线 · 开启耳机电源后自动同步" || u.text.deviceCount != "0" {
		t.Errorf("standby subtitle/device count = %q / %q", u.text.homeSubtitle, u.text.deviceCount)
	}
}

func TestOverviewHeadsetFirmware(t *testing.T) {
	u := uiFixture("overview", "moondrop")
	u.state.Devices = []hub.Device{{ID: "headset", Brand: "moondrop", Name: "MOONDROP GM01", IdentityStatus: hub.IdentityUnavailable}}
	u.layout()
	if got := u.text.overviewDetails[0]; got != (uiDeviceDetail{"硬件型号", "MOONDROP GM01"}) {
		t.Errorf("headset without known firmware: %+v", got)
	}
	d := &u.state.Devices[0]
	d.IdentityStatus, d.MouseModel, d.Firmware = hub.IdentityCached, "MOONDROP GM01", "1.5.0"
	u.layout()
	if got := u.text.overviewDetails[0]; got != (uiDeviceDetail{"硬件型号", "MOONDROP GM01 · 固件 v1.5.0"}) {
		t.Errorf("headset with cached firmware: %+v", got)
	}
}

func TestOfflineHeadsetVisualUsesBrandSilhouette(t *testing.T) {
	u := uiFixture("home", "lamzu")
	u.width, u.height = uiWidth, uiHeight
	u.canvas = *newMemoryCanvas(240, 240)
	u.canvas.clear(0)
	u.deviceVisual(&hub.Device{Brand: "moondrop", IdentityStatus: hub.IdentityCached}, 0, 0, 240, 240)
	// The centered 160px silhouette has its headband here, above the earcups.
	requireRenderPixel(t, &u.canvas, 120, 60, renderPixel{0x5e, 0x3f, 0xf4, 255})
	if got := pixelAt(&u.canvas, 120, 120); got[2] >= 100 {
		t.Errorf("headset center should show only the brand glow, got %v", got)
	}
}
