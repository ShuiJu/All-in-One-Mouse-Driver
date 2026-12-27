package main

import (
	"fmt"
	"strings"

	"mousehub/internal/hub"
)

type uiDeviceSceneText struct {
	homePrimary                   string
	homeSubtitle                  string
	batteryPercent, batteryCharge string
	deviceCount, devicePages      string
	storedDeviceName              string
	homeSummary                   [3]string
	devices                       [devicesPerPage]uiDeviceText
	hardware                      uiHardwareText
	resolution                    uiResolutionText
	model                         string
}

type uiDeviceText struct{ id, name, subtitle, battery string }

func deviceBrandVisual(brand string) (string, uint32) {
	switch brand {
	case "lamzu":
		return "LAMZU", 0x38bdf8
	case "vaxee":
		return "VAXEE", 0x6366f1
	case "endgame":
		return "ENDGAME GEAR", 0x2dd4bf
	case "moondrop":
		return "MOONDROP", 0xf43f5e
	case "rapoo":
		return "RAPOO", 0xA855F7
	default:
		return "MOUSE HUB", uiAccent
	}
}

func deviceBatteryText(d *hub.Device) string {
	label := "未知"
	if d.Battery != nil {
		label = fmt.Sprintf("%d%%", *d.Battery)
	}
	if d.IsCharging() {
		label += " · 充电中"
	}
	return label
}

func deviceModeText(brand, mode string) string {
	if brand == "rapoo" {
		for _, option := range rapooModes {
			if option.id == mode {
				return option.title
			}
		}
		return "—"
	}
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

func deviceOnline(d *hub.Device) bool {
	if d == nil || d.Status == "离线" {
		return false
	}
	switch d.IdentityStatus {
	case hub.IdentityCached, hub.IdentityUnavailable, hub.IdentityDisconnected, hub.IdentityInvalid:
		return false
	}
	return true
}

func deviceConnectionText(d *hub.Device) (string, uint32, uint32) {
	if d == nil {
		return "未连接", uiMuted, uiSub
	}
	if d.IdentityStatus == hub.IdentityInvalid {
		return "识别失败", uiMuted, uiSub
	}
	if !deviceOnline(d) {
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
	u.canvas.drawRadialGlow(float32(box.L)+float32(bw)/2, float32(box.T)+float32(bh)/2, float32(bw)/2, float32(bh)/2, color, 58)
	photo := u.box(x+w/8, y+12, w*3/4, h-24)
	pw, ph := int(photo.R-photo.L), int(photo.B-photo.T)
	if iw, ih, pixels, ok := scaledMouseBitmap(mouseAssetKey(d), pw, ph); ok {
		u.canvas.blitPremulBGRA(int(photo.L)+(pw-iw)/2, int(photo.T)+(ph-ih)/2, iw, ih, pixels, 255)
		return
	}

	if brand == "moondrop" {
		size := min(w, h) * 2 / 3
		u.icon("headset", x+(w-size)/2, y+(h-size)/2, size, color)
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

func (u *nativeUI) selectHomeDevice() {
	devices := u.state.Devices
	start, end, _ := devicePageBounds(len(devices), u.devicePage)
	u.devicePage = start / devicesPerPage
	for i := start; i < end; i++ {
		if devices[i].ID == u.selected {
			return
		}
	}
	if start < end {
		u.selected, u.brand = devices[start].ID, devices[start].Brand
	}
}

func (u *nativeUI) homeSummary(d *hub.Device) [3]string {
	summary := [3]string{"—", "—", "移动同步 —"}
	headset := d != nil && d.Brand == "moondrop"
	rapoo := d != nil && d.Brand == "rapoo"
	if headset {
		summary = [3]string{"双麦降噪 —", "数字增益 —", "待机离线"}
	} else if rapoo {
		summary = [3]string{"—", "—", "休眠 —"}
	}
	if !deviceOnline(d) {
		return summary
	}
	if headset {
		summary[2] = "2.4G 无线"
		if d.Firmware != "" {
			summary[2] = "固件 v" + d.Firmware
		}
	}
	p := d.Applied
	if p == nil || u.state.Conflicts[d.Brand] {
		return summary
	}
	if rapoo {
		summary[0] = deviceModeText(d.Brand, p.Mode)
		if p.Poll > 0 {
			summary[1] = fmt.Sprintf("%d Hz", p.Poll)
		}
		summary[2] = "休眠 " + rapooSleepShortText(p.Sleep)
		return summary
	}
	if headset {
		if d.MicENCSupported && p.MicENC {
			summary[0] = "双麦降噪 开"
		} else if d.MicENCSupported {
			summary[0] = "原声拾音"
		}
		if d.MicGainSupported && p.MicGainEnabled {
			summary[1] = fmt.Sprintf("数字增益 +%d dB", p.MicGain)
		} else if d.MicGainSupported {
			summary[1] = "数字增益 关"
		}
		return summary
	}
	summary[0] = deviceModeText(d.Brand, p.Mode)
	if p.Poll > 0 {
		summary[1] = fmt.Sprintf("%d Hz", p.Poll)
	}
	summary[2] = "移动同步 关"
	if p.MotionSync {
		summary[2] = "移动同步 开"
	}
	return summary
}

func homeDeviceSubtitle(d *hub.Device, title string) string {
	switch {
	case d == nil:
		return "请连接接收器或有线鼠标"
	case d.IdentityStatus == hub.IdentityInvalid:
		return "请重新连接设备"
	case !deviceOnline(d) && d.Brand == "moondrop":
		return "请打开耳机"
	case !deviceOnline(d):
		return "请唤醒鼠标"
	}
	if model := d.MouseModel; model != "" && !containsModel(title, model) {
		return model
	}
	return ""
}

func homeDeviceCaption(d *hub.Device, title string) string {
	if deviceOnline(d) {
		if model := d.MouseModel; model != "" && !containsModel(title, model) {
			return model
		}
	}
	if brand := brandDisplayName(d.Brand); !strings.EqualFold(title, brand) {
		return brand
	}
	return "" // A custom name can match the fallback brand as well.
}

func containsModel(title, model string) bool {
	return strings.Contains(strings.ToLower(title), strings.ToLower(model))
}

func (u *nativeUI) connectionChip(connection string, x, y int, fg, bg uint32) {
	u.round(x, y, 86, 26, 13, bg, 0)
	u.dot(x+15, y+13, 3, fg)
	u.label(connection, x+23, y, 54, 26, uiSmall, 600, fg, dtCenter)
}

func (u *nativeUI) homeSummaryChips(x, y int, color uint32) {
	if u.building {
		return
	}
	for i, text := range u.text.homeSummary {
		if text == "" {
			continue
		}
		w := [...]int{104, 126, 114}[i]
		u.chip(text, x, y, w, 30, color, uiSub)
		x += w + 8
	}
}

func (u *nativeUI) viewHome() {
	devices := u.state.Devices
	start, end, lastPage := devicePageBounds(len(devices), u.devicePage)
	d := u.selectedDevice()
	brand := ""
	if d != nil {
		brand = d.Brand
	}
	if u.building {
		u.text.deviceTitle = "未连接设备"
		u.text.homePrimary = "性能调校"
		if brand == "moondrop" {
			u.text.homePrimary = "麦克风设置"
		}
		if d != nil {
			u.text.deviceTitle = u.displayName(*d)
		}
		u.text.homeSubtitle = homeDeviceSubtitle(d, u.text.deviceTitle)
		u.text.homeSummary = u.homeSummary(d)
	}
	name := u.text.deviceTitle
	u.card(256, 86, 996, 496, 20)
	const stageX, stageY, stageW, stageH = 660, 108, 588, 452
	u.deviceVisual(d, stageX, stageY, stageW, stageH)
	brandName, color := deviceBrandVisual(brand)
	connection, fg, bg := deviceConnectionText(d)
	u.chip(brandName, 294, 138, 142, 26, color, uiSub)
	u.connectionChip(connection, 446, 138, fg, bg)
	const titleWidth = 380
	titleSize := 34
	if !u.building {
		for titleSize > 24 && u.labelWidth(name, titleSize, uiBold)+2 > titleWidth {
			titleSize--
		}
	}
	u.label(name, 294, 177, titleWidth, 52, titleSize, uiBold, uiText, 0)
	batteryY := 255
	if u.text.homeSubtitle != "" {
		u.label(u.text.homeSubtitle, 294, 232, titleWidth, 28, 13, uiNormalWeight, uiMuted, 0)
		batteryY = 275
	}
	u.batteryCard(d, 294, batteryY)
	hw := &u.text.hardware
	if deviceOnline(d) && hw.status != "" {
		u.label(hw.status, 294, 350, titleWidth, 26, 14, 600, hw.color, 0)
	}
	if hw.differences != "" {
		u.label(hw.differences, 294, 383, titleWidth, 30, 14, 500, uiText, 0)
	} else if hw.observed {
		y := 365
		if hw.status != "" {
			y = 383
		}
		u.homeSummaryChips(294, y, uiAccentHover)
	}
	u.button("home.performance", u.text.homePrimary, "arrow-up-right", 294, 452, 170, 44, uiPrimary, d != nil)
	u.button("home.advanced", "高级参数", "", 476, 452, 140, 44, uiNormal, d != nil)
	if d != nil {
		u.button("home.overview", "设备信息", "", 294, 508, 322, 38, uiNormal, true)
	}
	if u.building && d != nil {
		u.hit("home.overview", 294, 508, 322, 38, func() { u.navigate("overview") })
		openPerf := func() { u.navigate("performance") }
		u.hit("home.performance", 294, 452, 170, 44, openPerf)
		u.hit("home.advanced", 476, 452, 140, 44, func() { u.navigate("parameters") })
		u.hit("home.photo", stageX, stageY, stageW, stageH, openPerf)
	}
	u.label("已连接设备", 256, 602, 132, 34, 18, 700, uiText, 0)
	if u.building {
		connected := 0
		for i := range devices {
			if deviceOnline(&devices[i]) {
				connected++
			}
		}
		u.text.deviceCount = fmt.Sprint(connected)
		if lastPage > 0 {
			u.text.devicePages = fmt.Sprintf("%d / %d", u.devicePage+1, lastPage+1)
		}
	}
	u.chip(u.text.deviceCount, 389, 608, 40, 22, uiMuted, uiSub)
	if lastPage > 0 {
		prev, next := u.devicePage > 0, u.devicePage < lastPage
		if u.building && prev {
			u.hit("home.prev", 1176, 602, 34, 32, func() { u.devicePage--; u.layout() })
		}
		if u.building && next {
			u.hit("home.next", 1218, 602, 34, 32, func() { u.devicePage++; u.layout() })
		}
		u.label(u.text.devicePages, 1100, 602, 70, 32, 13, 400, uiMuted, dtCenter)
		u.button("home.prev", "", "chevron-left", 1176, 602, 34, 32, uiNormal, prev)
		u.button("home.next", "", "chevron-right", 1218, 602, 34, 32, uiNormal, next)
	}
	if start == end {
		u.label("未检测到设备", 256, 656, 996, 70, 14, 400, uiMuted, dtCenter)
	}
	for i := start; i < end; i++ {
		device := &devices[i]
		deviceID, brand := device.ID, device.Brand
		x := 256 + (i-start)*(238+14)
		text := &u.text.devices[i-start]
		if u.building {
			name := u.displayName(*device)
			if u.deviceDirty(*device) {
				name = "● " + name
			}
			*text = uiDeviceText{"home.device." + deviceID, name, homeDeviceCaption(device, name), deviceBatteryText(device)}
			u.hit(text.id, x, 650, 238, 108, func() { u.selected, u.brand = deviceID, brand; u.layout() })
		}
		selected := u.selected == deviceID
		fill, border := u.surface(text.id, selected, true)
		u.round(x, 650, 238, 108, 12, fill, border)
		_, color := deviceBrandVisual(brand)
		u.round(x+10, 662, 30, 34, 8, uiSub, 0)
		icon := "mouse"
		if brand == "moondrop" {
			icon = "headset"
		}
		u.icon(icon, x+16, 670, 18, color)
		nameY := 659
		if text.subtitle == "" {
			nameY = 667
		}
		u.label(text.name, x+46, nameY, 184, 24, 13, 650, uiText, 0)
		u.label(text.subtitle, x+46, 685, 184, 19, uiSmall, uiNormalWeight, uiMuted, 0)
		status, fg, _ := deviceConnectionText(device)
		if u.state.RefreshingID == device.ID && u.foregroundActive {
			status, fg = "正在刷新…", uiAccentHover
		}
		u.dot(x+18, 729, 3, fg)
		u.label(status, x+27, 716, 73, 26, uiSmall, 600, fg, 0)
		u.mono(text.battery, x+103, 716, 95, 26, uiSmall, 500, uiMuted, dtRight)
		u.batteryIcon(device, x+205, 722)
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
	u.canvas.drawBatteryIcon(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), pct, known, d != nil && d.IsCharging())
}

func (u *nativeUI) batteryCard(d *hub.Device, x, y int) {
	u.round(x, y, 236, 56, 12, uiSub, uiBorder)
	u.batteryIcon(d, x+14, y+22)
	if u.building {
		u.text.batteryPercent, u.text.batteryCharge = "电量未知", ""
		if d != nil && d.Battery != nil {
			u.text.batteryPercent = fmt.Sprintf("%d%%", *d.Battery)
			switch {
			case d.Charging == nil:
				u.text.batteryCharge = "2.4G 无线"
			case *d.Charging:
				u.text.batteryCharge = "充电中"
			default:
				u.text.batteryCharge = "未充电"
			}
		}
	}
	u.label(u.text.batteryPercent, x+46, y, 100, 56, 20, uiBold, uiText, 0)
	u.label(u.text.batteryCharge, x+150, y, 72, 56, uiSmall, uiNormalWeight, uiMuted, dtRight)
}

func (u *nativeUI) viewOverview() {
	d := u.selectedDevice()
	if d == nil {
		return
	}
	if u.building {
		u.text.storedDeviceName = u.config.DeviceNames[d.ID]
		u.text.model = d.MouseModel
		if containsModel(u.text.deviceTitle, u.text.model) {
			u.text.model = ""
		}
		if d.Brand == "moondrop" && d.Firmware != "" {
			if u.text.model != "" {
				u.text.model += " · "
			}
			u.text.model += "固件 v" + d.Firmware
		}
	}
	u.card(256, 86, 996, 208, 18)
	brand, color := deviceBrandVisual(d.Brand)
	connection, fg, bg := deviceConnectionText(d)
	u.deviceVisual(d, 888, 94, 340, 192)
	u.chip(brand, 280, 108, 138, 26, color, uiSub)
	u.connectionChip(connection, 428, 108, fg, bg)
	titleY := 150
	if u.text.model != "" {
		titleY = 139
		u.label(u.text.model, 280, 180, 592, 24, 13, 500, uiMuted, 0)
	}
	u.label(u.text.deviceTitle, 280, titleY, 340, 42, 25, uiBold, uiText, 0)
	u.batteryCard(d, 636, 113)
	u.label("自定义名称", 280, 222, 102, 42, uiBody, 600, uiText, 0)
	u.input("deviceName", u.text.storedDeviceName, 390, 222, 482, 42, !u.busy)
	u.hardwareCard(d)
	u.resolutionCard(d)
}
