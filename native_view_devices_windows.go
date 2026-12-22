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
	overviewDetails               [4]uiDeviceDetail
}

type uiDeviceText struct{ id, name, subtitle, battery string }
type uiDeviceDetail struct{ label, value string }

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
		return "RAPOO", 0x38bdf8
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
	case hub.IdentityCached, hub.IdentityUnavailable, hub.IdentityDisconnected:
		return false
	}
	return true
}

func deviceConnectionText(d *hub.Device) (string, uint32, uint32) {
	if d == nil {
		return "未连接", uiMuted, uiSub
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
		summary = [3]string{"2.4G 无线", "休眠 —"}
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
	if rapoo {
		if d.Applied != nil {
			summary[1] = "休眠 " + rapooSleepText(d.Applied.Sleep)
			if d.Applied.Poll != 0 {
				summary[0] = fmt.Sprintf("%d Hz", d.Applied.Poll)
			}
			if d.Applied.Mode != "" {
				summary[2] = deviceModeText(d.Brand, d.Applied.Mode)
			}
		}
		return summary
	}
	p := d.Applied
	c := u.state.Config
	if p == nil && len(c.Profiles) > 0 {
		configured := c.Current().ForDevice(*d)
		if c.AutoEnabled {
			configured, _ = c.Resolve(*d, u.state.Foreground)
		}
		p = &configured
	}
	if p == nil {
		return summary
	}
	if headset {
		summary[0], summary[1] = "原声拾音", "数字增益 关"
		if p.MicENC {
			summary[0] = "双麦降噪 开"
		}
		if p.MicGainEnabled {
			summary[1] = fmt.Sprintf("数字增益 +%d dB", p.MicGain)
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

func homeDeviceSubtitle(d *hub.Device, title, activeProfile string) string {
	switch {
	case d == nil:
		return "请接入受支持的无线接收器或有线鼠标"
	case !deviceOnline(d) && d.Brand == "moondrop":
		return "接收器在线 · 开启耳机电源后自动同步"
	case !deviceOnline(d):
		return "接收器在线 · 唤醒鼠标后自动同步配置"
	}
	if model := mouseIdentityText(d); model != "" && !containsModel(title, model) {
		return "硬件型号 · " + model
	}
	return "当前生效 · " + activeProfile
}

func homeDeviceCaption(d *hub.Device, title string) string {
	if deviceOnline(d) {
		if model := mouseIdentityText(d); model != "" && !containsModel(title, model) {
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
	for _, text := range u.text.homeSummary {
		if text == "" {
			continue
		}
		w := max(56, u.labelWidth(text, uiSmall, 600)+24)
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
		u.text.deviceTitle = "连接鼠标"
		u.text.homePrimary = "进入性能调校"
		if brand == "moondrop" {
			u.text.homePrimary = "麦克风设置"
		}
		if d != nil {
			u.text.deviceTitle = u.displayName(*d)
		}
		u.text.homeSubtitle = homeDeviceSubtitle(d, u.text.deviceTitle, u.text.activeProfile)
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
	u.label(u.text.homeSubtitle, 294, 232, titleWidth, 28, 13, uiNormalWeight, uiMuted, 0)
	u.batteryCard(d, 294, 283)
	u.label("当前配置速览", 294, 355, titleWidth, 24, 12, 600, uiMuted, 0)
	summaryColor := uiMuted
	if connection == "已连接" {
		summaryColor = uiAccentHover
	}
	u.homeSummaryChips(294, 383, summaryColor)
	u.button("home.performance", u.text.homePrimary, "arrow-up-right", 294, 452, 170, 44, uiPrimary, d != nil)
	u.button("home.advanced", "高级参数", "", 476, 452, 140, 44, uiNormal, d != nil)
	if u.building && d != nil {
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
	u.card(256, 88, 996, 566, 20)
	d := u.selectedDevice()
	brand := ""
	if d != nil {
		brand = d.Brand
		if u.building {
			u.text.storedDeviceName = u.config.DeviceNames[d.ID]
		}
	}
	brandName, color := deviceBrandVisual(brand)
	connection, fg, bg := deviceConnectionText(d)
	u.grad(278, 110, 952, 190, 14, uiSub, uiCard)
	u.deviceVisual(d, 790, 110, 428, 190)
	u.chip(brandName, 304, 128, 138, 26, color, uiInputBG)
	u.connectionChip(connection, 452, 128, fg, bg)
	u.label(u.text.deviceTitle, 304, 163, 478, 45, 28, uiBold, uiText, 0)
	u.batteryCard(d, 304, 220)

	u.label("自定义名称", 294, 322, 136, 42, uiBody, 600, uiText, 0)
	u.input("deviceName", u.text.storedDeviceName, 444, 322, 770, 42, d != nil)
	u.label("留空则显示设备默认型号名称", 444, 368, 770, 26, uiSmall, uiNormalWeight, uiMuted, 0)
	if u.building {
		id, status := "—", connection
		if d != nil {
			if d.IdentityCode != "" {
				id = d.IdentityCode
			} else if d.ID != "" {
				id = d.ID // Already a short hash-derived key, not the HID path.
			}
			if d.Status != "" {
				status = d.Status
			}
		}
		model := mouseIdentityText(d)
		if brand == "moondrop" {
			model = d.MouseModel
			if model == "" {
				model = d.Name
			}
			if d.Firmware != "" {
				model += " · 固件 v" + d.Firmware
			}
		}
		u.text.overviewDetails = [4]uiDeviceDetail{
			{"硬件型号", model},
			{"硬件标识", id},
			{"生效配置", u.text.activeProfile},
			{"运行状态", status},
		}
	}
	for i, row := range u.text.overviewDetails {
		const rowHeight = 54
		y := 414 + i*rowHeight
		u.line(294, y, 1214, y, 1, uiDivider)
		u.label(row.label, 294, y+1, 136, rowHeight-1, uiBody, uiNormalWeight, uiMuted, 0)
		if i == 1 {
			u.mono(row.value, 444, y+1, 770, rowHeight-1, uiBody, 600, uiText, 0)
		} else {
			u.label(row.value, 444, y+1, 770, rowHeight-1, uiBody, 600, uiText, 0)
		}
	}
}
