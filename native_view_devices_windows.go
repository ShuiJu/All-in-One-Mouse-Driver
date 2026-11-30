package main

import (
	"fmt"
	"mousehub/internal/hub"
)

func deviceBrandVisual(brand string) (string, uint32) {
	switch brand {
	case "lamzu":
		return "LAMZU", 0x38bdf8
	case "vaxee":
		return "VAXEE", 0x6366f1
	case "endgame":
		return "ENDGAME GEAR", 0x2dd4bf
	default:
		return "MOUSE HUB", uiAccent
	}
}

func deviceBatteryText(d *hub.Device) string {
	if d == nil {
		return "—"
	}
	label := "未知"
	if d.Battery != nil {
		label = fmt.Sprintf("%d%%", *d.Battery)
	}
	if d.Charging {
		label += " · 充电中"
	}
	return label
}

func deviceModeText(brand, mode string) string {
	switch mode {
	case "office":
		return "办公模式"
	case "speed":
		return "高速模式"
	case "20000fps":
		return "20,000 FPS"
	case "standard":
		if brand == "endgame" {
			return "日常模式"
		}
		return "标准模式"
	case "competitive":
		return "竞技模式"
	default:
		return "—"
	}
}

func deviceConnectionText(d *hub.Device) (string, uint32, uint32) {
	if d == nil {
		return "未连接", uiMuted, uiSub
	}
	switch d.IdentityStatus {
	case hub.IdentityCached, hub.IdentityDisconnected:
		return "离线", uiMuted, uiSub
	}
	if d.Status == "离线" {
		return "离线", uiMuted, uiSub
	}
	return "已连接", uiGreen, uiGreenBG
}

// deviceVisual composites the brand glow before the premultiplied photo so
// transparent pixels reveal the already-painted scene, not a flat matte.
func (u *nativeUI) deviceVisual(d *hub.Device, x, y, w, h int) {
	if u.building {
		return
	}
	brand := ""
	if d != nil {
		brand = d.Brand
	}
	_, color := deviceBrandVisual(brand)
	box := u.box(x, y, w, h)
	bw, bh := int(box.R-box.L), int(box.B-box.T)
	u.canvas.flushGDI()
	u.canvas.drawRadialGlow(float32(box.L)+float32(bw)/2, float32(box.T)+float32(bh)/2, float32(bw)/2, float32(bh)/2, color, 58)
	photo := u.box(x+w/8, y+12, w*3/4, h-24)
	pw, ph := int(photo.R-photo.L), int(photo.B-photo.T)
	if iw, ih, pixels, ok := scaledMouseBitmap(mouseAssetKey(d), pw, ph); ok {
		u.canvas.blitPremulBGRA(int(photo.L)+(pw-iw)/2, int(photo.T)+(ph-ih)/2, iw, ih, pixels, 255)
		return
	}

	// Generic silhouette, deliberately not associated with any cached model.
	mh := h * 2 / 3
	mw := mh * 53 / 100
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	u.round(mx, my, mw, mh, mw/2, uiSub, uiControlBorder)
	u.line(mx+mw/2, my+3, mx+mw/2, my+mh*43/100, 1, uiControlBorder)
	u.line(mx+4, my+mh*43/100, mx+mw-4, my+mh*43/100, 1, uiControlBorder)
	u.round(mx+mw/2-4, my+mh/7, 8, mh/6, 4, uiControl, uiControlBorder)
}

func (u *nativeUI) viewHome() {
	devices := u.state.Devices
	start, end, lastPage := devicePageBounds(len(devices), u.devicePage)
	if u.building {
		u.devicePage = start / devicesPerPage
		visible := false
		for i := start; i < end; i++ {
			if devices[i].ID == u.selected {
				visible = true
				break
			}
		}
		if !visible && start < end {
			u.selected, u.brand = devices[start].ID, devices[start].Brand
		}
	}
	d := u.selectedDevice()
	u.card(256, 86, 996, 496, 20)

	brand := ""
	name := "连接鼠标"
	poll, mode, sync := "—", "—", "—"
	if d != nil {
		brand, name = d.Brand, u.displayName(*d)
		if connection, _, _ := deviceConnectionText(d); connection == "已连接" {
			p := d.Applied
			if p == nil && len(u.state.Config.Profiles) > 0 {
				c := u.state.Config
				configured := c.Current().ForDevice(*d)
				if c.AutoEnabled {
					configured, _ = c.Resolve(*d, u.state.Foreground)
				}
				p = &configured
			}
			if p == nil {
				p = &hub.Parameters{}
			}
			if p.Poll > 0 {
				poll = fmt.Sprintf("%d Hz", p.Poll)
			}
			mode = deviceModeText(brand, p.Mode)
			sync = "关闭"
			if p.MotionSync {
				sync = "开启"
			}
		}
	}
	brandName, color := deviceBrandVisual(brand)
	connection, fg, bg := deviceConnectionText(d)
	u.chip(brandName, 294, 138, 142, 26, color, uiSub)
	u.round(446, 138, 86, 26, 13, bg, 0)
	u.dot(459, 151, 3, fg)
	u.label(connection, 468, 138, 56, 26, 12, 600, fg, 1)
	const titleWidth = 380
	titleSize := 25
	if !u.building {
		for titleSize > 22 && u.labelWidth(name, titleSize, 700)+2 > titleWidth {
			titleSize--
		}
	}
	u.label(name, 294, 185, titleWidth, 46, titleSize, 700, uiText, 0)
	u.label("鼠标型号："+mouseIdentityText(d), 294, 239, titleWidth, 28, 14, 400, uiMuted, 0)
	u.batteryCard(d, 294, 283)
	u.label("当前配置速览", 294, 355, titleWidth, 24, 12, 600, uiMuted, 0)
	for i, s := range [...]string{mode, poll, "同步 " + sync} {
		u.chip(s, 294+i*108, 383, 102, 30, uiMuted, uiSub)
	}
	openPerf := func() { u.navigate("performance") }
	u.button("home.performance", "进入性能调校", "arrow-up-right", 294, 452, 170, 44, uiPrimary, d != nil, openPerf)
	u.button("home.advanced", "高级参数", "", 476, 452, 140, 44, uiNormal, d != nil, func() { u.navigate("parameters") })
	const stageX, stageY, stageW, stageH = 660, 108, 588, 452
	if d != nil {
		u.hit("home.photo", stageX, stageY, stageW, stageH, openPerf)
	}
	u.deviceVisual(d, stageX, stageY, stageW, stageH)
	if d != nil {
		color := uiMuted
		if u.hot("home.photo") {
			color = uiAccentHover
		}
		u.icon("arrow-up-right", stageX+stageW-44, 514, 22, color)
	}
	u.label("已连接设备", 256, 602, 132, 34, 18, 700, uiText, 0)
	connected := 0
	for i := range devices {
		if s, _, _ := deviceConnectionText(&devices[i]); s == "已连接" {
			connected++
		}
	}
	u.chip(fmt.Sprintf("%d", connected), 389, 608, 40, 22, uiMuted, uiSub)
	if lastPage > 0 {
		u.label(fmt.Sprintf("%d / %d", u.devicePage+1, lastPage+1), 1100, 602, 70, 32, 13, 400, uiMuted, 1)
		u.button("home.prev", "", "chevron-left", 1176, 602, 34, 32, uiNormal, u.devicePage > 0, func() { u.devicePage--; u.layout() })
		u.button("home.next", "", "chevron-right", 1218, 602, 34, 32, uiNormal, u.devicePage < lastPage, func() { u.devicePage++; u.layout() })
	}
	if start == end {
		u.label("未检测到设备", 256, 656, 996, 70, 14, 400, uiMuted, 1)
	}
	for i := start; i < end; i++ {
		device := &devices[i]
		deviceID, brand := device.ID, device.Brand
		x := 256 + (i-start)*(238+14)
		id := "home.device." + deviceID
		if u.building {
			u.hit(id, x, 650, 238, 108, func() { u.selected, u.brand = deviceID, brand; u.layout() })
		}
		selected := u.selected == deviceID
		fill, border := u.surface(id, selected, true)
		u.round(x, 650, 238, 108, 12, fill, border)
		_, color := deviceBrandVisual(brand)
		u.round(x+10, 662, 30, 34, 8, uiSub, 0)
		u.icon("mouse", x+16, 670, 18, color)
		u.label(u.displayName(*device), x+46, 659, 184, 24, 13, 600, uiText, 0)
		u.label(mouseIdentityText(device), x+46, 685, 184, 19, 12, 400, uiMuted, 0)
		status, fg, _ := deviceConnectionText(device)
		u.dot(x+18, 729, 3, fg)
		u.label(status, x+27, 716, 73, 26, 12, 400, fg, 0)
		u.batteryIcon(device, x+139, 722)
		u.mono(deviceBatteryText(device), x+165, 716, 60, 26, 12, 500, uiMuted, 2)
	}
}

func (u *nativeUI) batteryIcon(d *hub.Device, x, y int) {
	if u.building {
		return
	}
	pct := 0
	known := d != nil && d.Battery != nil
	if known {
		pct = *d.Battery
	}
	r := u.box(x, y, 20, 13)
	u.canvas.drawBatteryIcon(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), pct, known, d != nil && d.Charging)
}

func (u *nativeUI) batteryCard(d *hub.Device, x, y int) {
	u.round(x, y, 236, 56, 12, uiSub, uiBorder)
	u.batteryIcon(d, x+14, y+22)
	charge := "未充电"
	if d == nil || d.Battery == nil {
		charge = "状态未知"
	}
	if d != nil && d.Charging {
		charge = "充电中"
	}
	percent := "电量未知"
	if d != nil && d.Battery != nil {
		percent = fmt.Sprintf("%d%%", *d.Battery)
	}
	u.label(percent, x+46, y, 100, 56, 17, 700, uiText, 0)
	u.label(charge, x+150, y, 72, 56, 12, 400, uiMuted, 2)
}

func (u *nativeUI) viewOverview() {
	u.card(256, 88, 996, 526, 20)
	d := u.selectedDevice()
	name, brand, storedName := "设备未连接", "", ""
	if d != nil {
		name, brand, storedName = u.displayName(*d), d.Brand, u.config.DeviceNames[d.ID]
	}
	brandName, color := deviceBrandVisual(brand)
	connection, fg, bg := deviceConnectionText(d)
	u.grad(278, 110, 952, 174, 14, uiSub, uiCard)
	u.label(name, 304, 159, 478, 42, 28, 700, uiText, 0)
	u.chip(brandName, 304, 128, 138, 24, color, uiInputBG)
	u.chip(connection, 304, 220, 72, 26, fg, bg)
	u.deviceVisual(d, 790, 110, 428, 174)
	u.batteryCard(d, 390, 208)

	u.label("设备名称", 294, 303, 136, 42, 14, 600, uiText, 0)
	u.input("deviceName", storedName, 444, 303, 770, 42, d != nil)
	u.label("留空则恢复默认设备名称", 444, 345, 770, 26, 12, 400, uiMuted, 0)
	id, source, status := "—", "—", connection
	if d != nil {
		id = d.ID
		if d.IdentitySource != "" {
			source = d.IdentitySource
		}
		if d.Status != "" {
			status = d.Status
		}
	}
	for i, row := range [...]struct{ label, value string }{
		{"鼠标型号", mouseIdentityText(d)},
		{"电池电量", deviceBatteryText(d)},
		{"设备标识", id},
		{"识别依据", source},
		{"设备状态", status},
	} {
		y := 376 + i*44
		u.line(294, y, 1214, y, 1, uiDivider)
		u.label(row.label, 294, y+1, 136, 42, 14, 400, uiMuted, 0)
		if i == 2 {
			u.mono(row.value, 444, y+1, 770, 42, 14, 400, uiText, 0)
		} else {
			u.label(row.value, 444, y+1, 770, 42, 14, 400, uiText, 0)
		}
	}
}
