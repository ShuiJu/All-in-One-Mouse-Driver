package main

import (
	"fmt"
	"strconv"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

var rapooRates = [...]int{125, 250, 500, 1000, 2000, 4000, 8000}
var rapooModes = [...]struct{ id, title string }{
	{rapoo.ModeOffice, "办公模式"},
	{rapoo.ModeBalanced, "均衡模式"},
	{rapoo.ModeFire, "火力模式"},
	{rapoo.ModeTurbo, "超核模式"},
	{rapoo.ModeCompetitive, "竞技超核"},
	{rapoo.ModeFrenzy, "狂暴竞技"},
}
var rapooLODOptions = [...]int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
var rapooSleepPresets = [...]tuningPreset{{"rapooSleep:0", "关闭", "0", 0}, {"rapooSleep:2", "2 分钟", "2", 120}, {"rapooSleep:10", "10 分钟", "10", 600}}

func (u *nativeUI) rapooChoice(id, label string, x, y, w int, selected, enabled bool, change func(*hub.Parameters)) {
	enabled = enabled && !u.busy
	if u.building && enabled {
		u.hit(id, x, y, w, 46, func() { u.change(func() { change(u.parameters()) }) })
	}
	u.button(id, label, "", x, y, w, 46, tuningStyle(selected), enabled)
}

func (u *nativeUI) viewRapooPerformance(p hub.Parameters) {
	u.tuningCard("回报率", "切换配置时应用此处选定的回报率。", 256, 88, 996, 182)
	for i, hz := range rapooRates {
		u.rapooChoice(fmt.Sprintf("poll:%d", hz), fmt.Sprintf("%d Hz", hz), 280+i*136, 190, 128, p.Poll == hz, true, func(p *hub.Parameters) {
			p.Poll = hz
			if !rapoo.SupportsMode(hz, p.Mode) {
				p.Mode = rapoo.DefaultMode(hz)
			}
		})
	}
	u.tuningCard("性能模式", "不同回报率可选的模式不同；当前模式不兼容时会改选最低适用档。", 256, 290, 996, 182)
	for i, mode := range rapooModes {
		u.rapooChoice("mode:"+mode.id, mode.title, 280+i*158, 392, 150, p.Mode == mode.id,
			rapoo.SupportsMode(p.Poll, mode.id), func(p *hub.Parameters) { p.Mode = mode.id })
	}

	u.tuningCard("无线射频策略", "智能调节按需调整功率；满格射频保持高功率。", 256, 492, 488, 182)
	for i, option := range [...]struct{ id, label string }{
		{rapoo.RFPowerAdaptive, "智能调节"}, {rapoo.RFPowerFull, "满格射频"},
	} {
		u.rapooChoice("rfPower:"+option.id, option.label, 280+i*224, 594, 216, p.RFPower == option.id, true,
			func(p *hub.Parameters) { p.RFPower = option.id })
	}
	u.tuningCard("通讯协议设置", "选择鼠标与 2.4 GHz 接收器的通讯协议。", 764, 492, 488, 182)
	for i, option := range [...]struct{ id, label string }{
		{rapoo.RadioProtocolTurbo, "高效协议 Turbo"}, {rapoo.RadioProtocolInitial, "初始协议"},
	} {
		u.rapooChoice("radioProtocol:"+option.id, option.label, 788+i*224, 594, 216, p.RadioProtocol == option.id, true,
			func(p *hub.Parameters) { p.RadioProtocol = option.id })
	}
}

func (u *nativeUI) viewRapooParameters(p hub.Parameters) {
	u.tuningCard("移动同步", "按配置启用或关闭传感器移动同步。", 256, 88, 488, 220)
	u.rapooChoice("motionSync:off", "关闭", 280, 194, 216, p.MotionSyncSet && !p.MotionSync, true, func(p *hub.Parameters) {
		p.MotionSyncSet, p.MotionSync = true, false
	})
	u.rapooChoice("motionSync:on", "开启", 504, 194, 216, p.MotionSyncSet && p.MotionSync, true, func(p *hub.Parameters) {
		p.MotionSyncSet, p.MotionSync = true, true
	})
	minLOD := rapoo.MinLOD(u.selectedDevice().MousePID)
	start := minLOD - rapooLODOptions[0]
	values := rapooLODOptions[start : start+11]
	if u.building {
		u.text.lodTrigger = fmt.Sprintf("%s–%s mm，步进 0.1 mm。", lodLabels[minLOD].tick, lodLabels[minLOD+10].tick)
	}
	u.tuningCard("抬起静默高度 (LOD)", u.text.lodTrigger, 764, 88, 488, 220)
	u.tuningLODRuler(788, 188, 440, values, p.LOD-minLOD)

	const key = "rapooSleep"
	u.tuningCard("无线休眠", "鼠标静止达到设定时长后自动进入休眠。该时长随配置切换。", 256, 330, 996, 310)
	u.label("快捷时长", 280, 424, 440, 26, 14, 600, uiText, 0)
	u.tuningPresets(key, 280, 458, rapooSleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, seconds int) { p.Sleep = seconds })
	u.tuningCustomDuration(key, "分钟", 0, p.Sleep/60, 280, 530, 44, !u.busy)
	u.label("输入 0 关闭休眠，或输入 2–120 整分钟。", 280, 590, 700, 24, 13, 400, uiMuted, 0)
}

func rapooSleepText(seconds int) string {
	if seconds == 0 {
		return "已关闭"
	}
	return fmt.Sprintf("%d 分钟", seconds/60)
}

func parseRapooSleep(raw string) (int, error) {
	minutes, err := strconv.Atoi(raw)
	if err != nil || minutes < 0 || minutes > 120 {
		return 0, fmt.Errorf("无线休眠须为关闭（0）或 2–120 整分钟")
	}
	seconds := minutes * 60
	return seconds, rapoo.ValidateSleep(seconds)
}

var rapooRTTabs = [...]struct{ id, label string }{
	{"travel", "按键触发行程"},
	{"rapid", "按键 RT 行程"},
	{"vibration", "点击触感与反馈"},
	{"sound", "点击音效与音量"},
}
var rapooRTLevels = [...]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
var rapooRTVibrationLevels = [...]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

func (u *nativeUI) rtChip(text string, x, y, w int) {
	u.chip(text, x, y, w, 28, uiAccentHover, uiSelectedBG)
}

func (u *nativeUI) rtGrid(prefix string, x, y int, values []int, current int, enabled bool, set func(*hub.Parameters, int)) {
	const w, h, gapX, gapY = 80, 46, 8, 8
	for i, value := range values {
		col, row := i%5, i/5
		u.rapooChoice(prefix+":"+strconv.Itoa(value), strconv.Itoa(value),
			x+col*(w+gapX), y+row*(h+gapY), w, current == value, enabled, func(p *hub.Parameters) { set(p, value) })
	}
}

func (u *nativeUI) viewRapooRT() {
	d := u.selectedDevice()
	if d == nil || d.Brand != "rapoo" || !rapoo.SupportsRT(d.MousePID) {
		u.tuningCard("按键触发", "仅雷柏 VT2 RT 支持按键触发行程、RT 行程、点击触感与音效设置。", 256, 88, 996, 180)
		return
	}
	p := u.tuningParameters()
	tab := u.rapooRTTab
	found := false
	for _, option := range rapooRTTabs {
		if option.id == tab {
			found = true
		}
	}
	if !found {
		tab = rapooRTTabs[0].id
	}
	for i, option := range rapooRTTabs {
		const y, w, h = 88, 240, 44
		left := 256 + i*252
		enabled := !u.busy
		if u.building && enabled {
			u.hit("rtTab:"+option.id, left, y, w, h, func() {
				if u.busy || !u.validEdits() {
					return
				}
				u.menuID = ""
				u.rapooRTTab = option.id
				u.layout()
			})
		}
		u.button("rtTab:"+option.id, option.label, "", left, y, w, h, tuningStyle(tab == option.id), enabled)
	}
	if !p.RapooRT.Set {
		u.tuningCard("正在读取按键触发设置", "鼠标连接并完成读取后，可在此调整左右键行程、触感、音效与音量。", 256, 152, 996, 140)
		return
	}
	switch tab {
	case "rapid":
		u.viewRapooRTRapid(p)
	case "vibration":
		u.viewRapooRTVibration(p)
	case "sound":
		u.viewRapooRTSound(p)
	default:
		u.viewRapooRTTravel(p)
	}
}

func (u *nativeUI) viewRapooRTTravel(p hub.Parameters) {
	for _, side := range [...]struct {
		title, prefix string
		x, chipX      int
		value         int
		set           func(*hub.Parameters, int)
	}{
		{"左键触发行程", "rt:travelLeft", 256, 644, p.RapooRT.TriggerTravelLeft, func(p *hub.Parameters, n int) { p.RapooRT.TriggerTravelLeft = n }},
		{"右键触发行程", "rt:travelRight", 764, 1152, p.RapooRT.TriggerTravelRight, func(p *hub.Parameters, n int) { p.RapooRT.TriggerTravelRight = n }},
	} {
		u.tuningCard(side.title, "按键从按下到触发所需行程，1 最短、10 最长。", side.x, 152, 488, 240)
		u.rtChip(strconv.Itoa(side.value), side.chipX, 170, 76)
		u.rtGrid(side.prefix, side.x+24, 238, rapooRTLevels[:], side.value, !u.busy, side.set)
	}
	u.tuningCard("触发行程", "左右键可独立设置。较短的行程触发更快，也更容易因轻微触碰而误触发。", 256, 414, 996, 150)
}

func (u *nativeUI) viewRapooRTRapid(p hub.Parameters) {
	for _, side := range [...]struct {
		title, prefix string
		x, chipX      int
		enabled       bool
		level         int
		setEnabled    func(*hub.Parameters, bool)
		setLevel      func(*hub.Parameters, int)
	}{
		{"左键 RT 行程", "rt:leftRT", 256, 644, p.RapooRT.RTLeft, p.RapooRT.RTLevelLeft,
			func(p *hub.Parameters, v bool) { p.RapooRT.RTLeft = v }, func(p *hub.Parameters, n int) { p.RapooRT.RTLevelLeft = n }},
		{"右键 RT 行程", "rt:rightRT", 764, 1152, p.RapooRT.RTRight, p.RapooRT.RTLevelRight,
			func(p *hub.Parameters, v bool) { p.RapooRT.RTRight = v }, func(p *hub.Parameters, n int) { p.RapooRT.RTLevelRight = n }},
	} {
		u.tuningCard(side.title, "启用 RT 后，按键抬起时快速复位触发。", side.x, 152, 488, 296)
		u.rtChip(strconv.Itoa(side.level), side.chipX, 170, 76)
		u.rapooChoice(side.prefix+":on", "启用 RT", side.x+24, 240, 212, side.enabled, true, func(p *hub.Parameters) { side.setEnabled(p, true) })
		u.rapooChoice(side.prefix+":off", "关闭", side.x+24+220, 240, 212, !side.enabled, true, func(p *hub.Parameters) { side.setEnabled(p, false) })
		u.label("RT 行程（1–10）", side.x+24, 300, 300, 24, 13, 600, uiMuted, 0)
		u.rtGrid(side.prefix+":level", side.x+24, 330, rapooRTLevels[:], side.level, !u.busy, side.setLevel)
	}
	u.tuningCard("RT 行程", "较低的 RT 行程可能增加自动触发风险；开关与行程随配置切换。", 256, 468, 996, 120)
}

func (u *nativeUI) viewRapooRTVibration(p hub.Parameters) {
	u.tuningCard("振动反馈类型", "点击反馈的触感样式；更强的触觉反馈可能增加功耗。", 256, 152, 996, 176)
	for i, label := range [...]string{"触感 1", "触感 2", "触感 3"} {
		u.rapooChoice("rt:feedback:"+strconv.Itoa(i), label, 280+i*316, 244, 300, p.RapooRT.FeedbackType == i, true,
			func(p *hub.Parameters) { p.RapooRT.FeedbackType = i })
	}
	for _, side := range [...]struct {
		title, prefix string
		x, chipX      int
		value         int
		set           func(*hub.Parameters, int)
	}{
		{"左键点击反馈", "rt:vibLeft", 256, 644, p.RapooRT.VibrationPressLeft,
			func(p *hub.Parameters, n int) { p.RapooRT.VibrationPressLeft, p.RapooRT.VibrationReleaseLeft = n, n }},
		{"右键点击反馈", "rt:vibRight", 764, 1152, p.RapooRT.VibrationPressRight,
			func(p *hub.Parameters, n int) { p.RapooRT.VibrationPressRight, p.RapooRT.VibrationReleaseRight = n, n }},
	} {
		u.tuningCard(side.title, "按下与抬起反馈档位，0 最轻、10 最强。", side.x, 346, 488, 270)
		u.rtChip(strconv.Itoa(side.value), side.chipX, 364, 76)
		u.rtGrid(side.prefix, side.x+24, 432, rapooRTVibrationLevels[:], side.value, !u.busy, side.set)
	}
}

func (u *nativeUI) viewRapooRTSound(p hub.Parameters) {
	for _, side := range [...]struct {
		title, prefix, key string
		x, inputX          int
		slot, sound, vol   int
		setSound           func(*hub.Parameters, int)
	}{
		{"左键音效", "rt:soundLeft", "rapooVolumeLeft", 256, 380, 0, p.RapooRT.BeepPressLeft, p.RapooRT.BeepVolumeLeft,
			func(p *hub.Parameters, n int) { p.RapooRT.BeepPressLeft, p.RapooRT.BeepReleaseLeft = n, n }},
		{"右键音效", "rt:soundRight", "rapooVolumeRight", 764, 888, 1, p.RapooRT.BeepPressRight, p.RapooRT.BeepVolumeRight,
			func(p *hub.Parameters, n int) { p.RapooRT.BeepPressRight, p.RapooRT.BeepReleaseRight = n, n }},
	} {
		u.tuningCard(side.title, "点击时播放的提示音效与音量。", side.x, 152, 488, 348)
		u.rtChip(strconv.Itoa(side.sound), side.x+388, 170, 76)
		u.label("音效档位（1–10）", side.x+24, 240, 300, 24, 13, 600, uiMuted, 0)
		u.rtGrid(side.prefix, side.x+24, 270, rapooRTLevels[:], side.sound, !u.busy, side.setSound)
		u.label("音量", side.x+24, 400, 90, 44, 14, 600, uiText, 0)
		u.input(side.key, u.tuningInput(side.slot, side.vol), side.inputX, 396, 180, 44, !u.busy)
		u.label("%", side.inputX+188, 400, 40, 44, 13, 400, uiMuted, 0)
		u.label("0–100", side.inputX+240, 400, 80, 44, 12, 400, uiMuted, 0)
	}
	u.tuningCard("点击音效", "左右键分别保存音效档位与音量；音量为 0–100 的整数。", 256, 520, 996, 100)
}
