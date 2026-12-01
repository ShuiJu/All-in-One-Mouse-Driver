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
	percent := 100
	d.Battery, d.Charging = &percent, true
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
	d.Applied.MotionSync, d.Charging = false, false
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
