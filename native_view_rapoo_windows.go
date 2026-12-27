package main

import (
	"fmt"
	"strconv"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

type uiRapooSceneText struct {
	rtSummary      [4]string
	rtLeftChip     string
	rtRightChip    string
	opticalSummary [2]string
}

var rapooRates = [...]struct {
	hz        int
	id, label string
}{
	{125, "poll:125", "125 Hz"},
	{250, "poll:250", "250 Hz"},
	{500, "poll:500", "500 Hz"},
	{1000, "poll:1000", "1000 Hz"},
	{2000, "poll:2000", "2000 Hz"},
	{4000, "poll:4000", "4000 Hz"},
	{8000, "poll:8000", "8000 Hz"},
}

var rapooModes = [...]struct{ id, hitID, title string }{
	{rapoo.ModeOffice, "mode:office", "办公模式"},
	{rapoo.ModeBalanced, "mode:balanced", "均衡模式"},
	{rapoo.ModeFire, "mode:fire", "火力模式"},
	{rapoo.ModeTurbo, "mode:turbo", "超核模式"},
	{rapoo.ModeCompetitive, "mode:competitive", "竞技超核"},
	{rapoo.ModeFrenzy, "mode:frenzy", "狂暴竞技"},
}

var rapooRFPowerOptions = [...]struct{ id, hitID, label string }{
	{rapoo.RFPowerAdaptive, "rfPower:adaptive", "智能调节"},
	{rapoo.RFPowerFull, "rfPower:full", "最大功率"},
}

var rapooProtocolOptions = [...]struct{ id, hitID, label string }{
	{rapoo.RadioProtocolTurbo, "radioProtocol:turbo", "Turbo 协议"},
	{rapoo.RadioProtocolInitial, "radioProtocol:initial", "默认协议"},
}

var rapooLODOptions = [...]int{7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
var rapooSleepPresets = [...]tuningPreset{
	{"rapooSleep:0", "关闭", "0", 0},
	{"rapooSleep:2", "2 分钟", "2", 120},
	{"rapooSleep:10", "10 分钟", "10", 600},
}

var rapooRTTabs = [...]struct{ id, hitID, label string }{
	{"travel", "rtTab:travel", "触发行程"},
	{"rapid", "rtTab:rapid", "快速触发行程"},
	{"vibration", "rtTab:vibration", "点击触感"},
	{"sound", "rtTab:sound", "点击音效"},
}

var rapooFeedbackOptions = [...]struct{ hitID, label string }{
	{"rt:feedback:0", "触感 1"},
	{"rt:feedback:1", "触感 2"},
	{"rt:feedback:2", "触感 3"},
}

var rapooRTLevels = [...]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
var rapooRTVibrationLevels = [...]int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

var rapooOpticalScans = [...]struct {
	hz           int
	hitID, label string
}{
	{1000, "optical:scan:1000", "1000 Hz"},
	{2000, "optical:scan:2000", "2000 Hz"},
	{4000, "optical:scan:4000", "4000 Hz"},
	{8000, "optical:scan:8000", "8000 Hz"},
}

var rapooOpticalReleases = [...]struct {
	ms           int
	hitID, label string
}{
	{1, "optical:release:1", "1 ms"},
	{2, "optical:release:2", "2 ms"},
	{4, "optical:release:4", "4 ms"},
	{8, "optical:release:8", "8 ms"},
}

var rapooNumText = [...]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}
var rapooLevelChipText = [...]string{"关闭", "1 档", "2 档", "3 档", "4 档", "5 档", "6 档", "7 档", "8 档", "9 档", "10 档"}

func buildRapooIDTable(prefix string) [11]string {
	var ids [11]string
	for n := range ids {
		ids[n] = prefix + ":" + rapooNumText[n]
	}
	return ids
}

var (
	rapooRTTravelLeftIDs  = buildRapooIDTable("rt:travelLeft")
	rapooRTTravelRightIDs = buildRapooIDTable("rt:travelRight")
	rapooRTRapidLeftIDs   = buildRapooIDTable("rt:leftRT:level")
	rapooRTRapidRightIDs  = buildRapooIDTable("rt:rightRT:level")
	rapooRTVibLeftIDs     = buildRapooIDTable("rt:vibLeft")
	rapooRTVibRightIDs    = buildRapooIDTable("rt:vibRight")
	rapooRTSoundLeftIDs   = buildRapooIDTable("rt:soundLeft")
	rapooRTSoundRightIDs  = buildRapooIDTable("rt:soundRight")
)

func rapooLevelChip(n int) string {
	if n < 0 || n >= len(rapooLevelChipText) {
		return "—"
	}
	return rapooLevelChipText[n]
}

func rapooSleepShortText(seconds int) string {
	if seconds == 0 {
		return "关闭"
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

func (u *nativeUI) rapooSegmentOption(id, label string, x, y, w, h, fontSize int, mono, selected, enabled bool) {
	if u.building {
		return
	}
	col := uiText
	switch {
	case !enabled:
		col = uiDim
	case selected && !u.down(id):
		top := uiAccentTop
		if u.hot(id) {
			top = uiAccentHover
		}
		u.grad(x, y, w, h, 12, top, uiAccentBottom)
		u.round(x+w/2-22, y+h-6, 44, 2, 1, 0x98C4FF, 0)
	case u.hot(id) || u.down(id):
		fill, border := u.surface(id, false, true)
		u.round(x, y, w, h, 12, fill, border)
	}
	if mono {
		u.mono(label, x, y, w, h, fontSize, uiBold, col, dtCenter)
		return
	}
	u.label(label, x, y, w, h, fontSize, uiBold, col, dtCenter)
}

func (u *nativeUI) viewRapooPerformance(p hub.Parameters) {
	// Top card: Polling rate in recessed trough with blue gradient selection.
	u.card(256, 88, 996, 154, 16)
	u.label("回报率", 280, 106, 250, 32, 21, uiBold, uiText, 0)
	const slotX, slotW, optionY, optionH = 280, 948, 156, 62
	u.round(slotX, optionY-4, slotW, optionH+8, 14, uiInputBG, uiInputBorder)
	const cellW = slotW / len(rapooRates)
	for i, r := range rapooRates {
		ox, ow := slotX+4+i*cellW, cellW-8
		hz := r.hz
		enabled := !u.busy
		if u.building && enabled {
			u.hit(r.id, ox, optionY, ow, optionH, func() {
				u.change(func() {
					p := u.parameters()
					p.Poll = hz
					if !rapoo.SupportsMode(hz, p.Mode) {
						p.Mode = rapoo.DefaultMode(hz)
					}
				})
			})
		}
		u.rapooSegmentOption(r.id, r.label, ox, optionY, ow, optionH, 17, true, p.Poll == hz, enabled)
	}

	// Middle card: 6 performance modes.
	u.card(256, 258, 996, 154, 16)
	u.label("性能模式", 280, 276, 250, 32, 21, uiBold, uiText, 0)
	for i, mode := range rapooModes {
		mx := 280 + i*158
		enabled := rapoo.SupportsMode(p.Poll, mode.id) && !u.busy
		if u.building && enabled {
			modeID := mode.id
			u.hit(mode.hitID, mx, 328, 150, 56, func() {
				u.change(func() { u.parameters().Mode = modeID })
			})
		}
		u.button(mode.hitID, mode.title, "", mx, 328, 150, 56, tuningStyle(p.Mode == mode.id), enabled)
	}

	// Row 3 dual cards: RF Power & Radio Protocol.
	u.tuningCard("无线发射功率", 256, 428, 488, 182)
	for i, option := range rapooRFPowerOptions {
		ox := 280 + i*226
		enabled := !u.busy
		if u.building && enabled {
			val := option.id
			u.hit(option.hitID, ox, 510, 214, 68, func() {
				u.change(func() { u.parameters().RFPower = val })
			})
		}
		u.button(option.hitID, option.label, "", ox, 510, 214, 68, tuningStyle(p.RFPower == option.id), enabled)
	}
	u.tuningCard("无线协议", 764, 428, 488, 182)
	for i, option := range rapooProtocolOptions {
		ox := 788 + i*226
		enabled := !u.busy
		if u.building && enabled {
			val := option.id
			u.hit(option.hitID, ox, 510, 214, 68, func() {
				u.change(func() { u.parameters().RadioProtocol = val })
			})
		}
		u.button(option.hitID, option.label, "", ox, 510, 214, 68, tuningStyle(p.RadioProtocol == option.id), enabled)
	}

	u.tuningSummary(p)
}

func (u *nativeUI) viewRapooParameters(p hub.Parameters) {
	u.tuningMotionSync(p.MotionSyncSet && p.MotionSync)
	minLOD := 10
	if d := u.selectedDevice(); d != nil {
		minLOD = rapoo.MinLOD(d.MousePID)
	}
	start := minLOD - rapooLODOptions[0]
	u.liftOffCard(rapooLODOptions[start:start+11], p.LOD)

	const key = "rapooSleep"
	d := u.selectedDevice()
	if d != nil && rapoo.SupportsOpticalMod(d.MousePID) {
		u.tuningCard("无线休眠", 764, 88, 488, 368)
		u.label("快捷时长", 788, 194, 440, 28, 14, 600, uiText, 0)
		u.tuningPresets(key, 788, 232, rapooSleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, seconds int) { p.Sleep = seconds })
		u.line(788, 314, 1228, 314, 1, uiDivider)
		u.tuningCustomDuration(key, "分钟", 0, p.Sleep/60, 788, 350, 48, !u.busy)

		const opticalID = "rapooOpticalMod"
		u.card(764, 476, 488, 132, 16)
		u.label("光微动改装", 788, 476, 220, 132, 21, uiBold, uiText, 0)
		enabled := u.config.OpticalModEnabled(*d)
		if u.building && !u.busy {
			u.hit(opticalID, 1174, 520, 62, 44, u.confirmOptical)
		}
		u.switchTrack(opticalID, 1182, 530, 46, 24, enabled, !u.busy)
	} else {
		u.tuningCard("无线休眠", 764, 88, 488, 520)
		u.label("快捷时长", 788, 228, 440, 28, 14, 600, uiText, 0)
		u.tuningPresets(key, 788, 270, rapooSleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, seconds int) { p.Sleep = seconds })
		u.line(788, 378, 1228, 378, 1, uiDivider)
		u.tuningCustomDuration(key, "分钟", 0, p.Sleep/60, 788, 454, 48, !u.busy)
	}

	if u.building {
		if raw, ok := u.editValue(key); ok && u.edits[0].model == u.text.inputs[0] {
			if sleep, err := parseRapooSleep(raw); err == nil {
				p.Sleep = sleep
			}
		}
	}
	u.tuningSummary(p)
}

func (u *nativeUI) rtChip(text string, x, y, w int, active bool) {
	fg, bg := uiAccentHover, uiSelectedBG
	if !active {
		fg, bg = uiMuted, uiSub
	}
	u.chip(text, x, y, w, 28, fg, bg)
}

func (u *nativeUI) drawRTLevelButton(id, label string, x, y, w, h int, selected, dimmed, enabled bool) {
	if u.building {
		return
	}
	if dimmed && enabled && !u.hot(id) && !u.down(id) {
		u.round(x, y, w, h, 10, uiInputBG, uiDivider)
		u.label(label, x+9, y, w-18, h, uiBody, 600, uiDim, dtCenter)
		return
	}
	u.button(id, label, "", x, y, w, h, tuningStyle(selected && !dimmed), enabled)
}

// Keep callback creation inside u.building so paint-only passes allocate zero bytes.
func (u *nativeUI) rtGrid(ids [11]string, x, y, w, h, gapX, gapY int, current int, dimmed bool, field uint8) {
	enabled := !u.busy
	for i, v := range rapooRTLevels {
		col, row := i%5, i/5
		bx, by := x+col*(w+gapX), y+row*(h+gapY)
		if u.building && enabled {
			val := v
			u.hit(ids[val], bx, by, w, h, func() {
				u.change(func() { setRapooRTField(&u.parameters().RapooRT, field, val) })
			})
			continue
		}
		u.drawRTLevelButton(ids[v], rapooNumText[v], bx, by, w, h, current == v, dimmed, enabled)
	}
}

const (
	rtFieldTravelLeft uint8 = iota
	rtFieldTravelRight
	rtFieldRapidLeft
	rtFieldRapidRight
	rtFieldVibLeft
	rtFieldVibRight
	rtFieldSoundLeft
	rtFieldSoundRight
)

func setRapooRTField(rt *rapoo.RTSettings, field uint8, n int) {
	switch field {
	case rtFieldTravelLeft:
		rt.TriggerTravelLeft = n
	case rtFieldTravelRight:
		rt.TriggerTravelRight = n
	case rtFieldRapidLeft:
		rt.RTLeft, rt.RTLevelLeft = true, n
	case rtFieldRapidRight:
		rt.RTRight, rt.RTLevelRight = true, n
	case rtFieldVibLeft:
		rt.VibrationPressLeft, rt.VibrationReleaseLeft = n, n
	case rtFieldVibRight:
		rt.VibrationPressRight, rt.VibrationReleaseRight = n, n
	case rtFieldSoundLeft:
		rt.BeepPressLeft, rt.BeepReleaseLeft = n, n
	case rtFieldSoundRight:
		rt.BeepPressRight, rt.BeepReleaseRight = n, n
	}
}

func (u *nativeUI) rtSummaryBar(rt rapoo.RTSettings) {
	if u.building {
		s := &u.text.rapoo.rtSummary
		s[0] = fmt.Sprintf("触发 左 %d  右 %d", rt.TriggerTravelLeft, rt.TriggerTravelRight)
		switch {
		case rt.RTLeft && rt.RTRight:
			s[1] = fmt.Sprintf("快速触发 左 %d  右 %d", rt.RTLevelLeft, rt.RTLevelRight)
		case rt.RTLeft:
			s[1] = fmt.Sprintf("快速触发 左 %d  右关", rt.RTLevelLeft)
		case rt.RTRight:
			s[1] = fmt.Sprintf("快速触发 左关  右 %d", rt.RTLevelRight)
		default:
			s[1] = "快速触发 关闭"
		}
		s[2] = fmt.Sprintf("触感 %d  左 %d  右 %d", rt.FeedbackType+1, rt.VibrationPressLeft, rt.VibrationPressRight)
		s[3] = fmt.Sprintf("音效 左 %d  右 %d", rt.BeepPressLeft, rt.BeepPressRight)
		u.text.tuningSummary = s[:]
	}
}

func (u *nativeUI) viewRapooRT() {
	d := u.selectedDevice()
	if d != nil && d.Brand == "rapoo" && rapoo.SupportsOpticalMod(d.MousePID) && u.config.OpticalModEnabled(*d) {
		u.viewRapooVT3sOptical(u.tuningParameters())
		return
	}
	if d == nil || d.Brand != "rapoo" || !rapoo.SupportsRT(d.MousePID) {
		u.tuningCard("此型号不支持按键触发设置", 256, 88, 996, 180)
		return
	}
	p := u.tuningParameters()
	tab := u.rapooRTTab
	found := false
	for _, option := range rapooRTTabs {
		if option.id == tab {
			found = true
			break
		}
	}
	if !found {
		tab = rapooRTTabs[0].id
	}

	// Top 4-segment tab bar inside recessed trough.
	const barX, barY, barW, barH = 256, 86, 996, 52
	u.round(barX, barY, barW, barH, 14, uiInputBG, uiInputBorder)
	const tabCellW = barW / len(rapooRTTabs)
	for i, option := range rapooRTTabs {
		tx, tw := barX+4+i*tabCellW, tabCellW-8
		tabID := option.id
		enabled := !u.busy
		if u.building && enabled {
			u.hit(option.hitID, tx, barY+4, tw, barH-8, func() {
				if u.busy || !u.validEdits() {
					return
				}
				u.menuID = ""
				u.rapooRTTab = tabID
				u.layout()
			})
		}
		u.rapooSegmentOption(option.hitID, option.label, tx, barY+4, tw, barH-8, uiBody, false, tab == tabID, enabled)
	}
	if !p.RapooRT.Set {
		u.tuningCard("沿用鼠标的按键设置", 256, 156, 996, 140)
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
	u.rtSummaryBar(p.RapooRT)
}

func (u *nativeUI) viewRapooRTTravel(p hub.Parameters) {
	if u.building {
		u.text.rapoo.rtLeftChip = rapooLevelChip(p.RapooRT.TriggerTravelLeft)
		u.text.rapoo.rtRightChip = rapooLevelChip(p.RapooRT.TriggerTravelRight)
	}
	u.tuningCard("左键触发行程", 256, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtLeftChip, 640, 182, 80, true)
	u.rtGrid(rapooRTTravelLeftIDs, 280, 290, 80, 64, 10, 14, p.RapooRT.TriggerTravelLeft, false, rtFieldTravelLeft)

	u.tuningCard("右键触发行程", 764, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtRightChip, 1148, 182, 80, true)
	u.rtGrid(rapooRTTravelRightIDs, 788, 290, 80, 64, 10, 14, p.RapooRT.TriggerTravelRight, false, rtFieldTravelRight)
}

func (u *nativeUI) viewRapooRTRapid(p hub.Parameters) {
	if u.building {
		if p.RapooRT.RTLeft {
			u.text.rapoo.rtLeftChip = rapooLevelChip(p.RapooRT.RTLevelLeft)
		} else {
			u.text.rapoo.rtLeftChip = "已关闭"
		}
		if p.RapooRT.RTRight {
			u.text.rapoo.rtRightChip = rapooLevelChip(p.RapooRT.RTLevelRight)
		} else {
			u.text.rapoo.rtRightChip = "已关闭"
		}
	}
	u.tuningCard("左键快速触发行程", 256, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtLeftChip, 570, 182, 84, p.RapooRT.RTLeft)
	if u.building && !u.busy {
		u.hit("rt:leftRT:toggle", 660, 174, 62, 44, func() {
			u.change(func() { rt := &u.parameters().RapooRT; rt.RTLeft = !rt.RTLeft })
		})
	}
	u.switchTrack("rt:leftRT:toggle", 668, 184, 46, 24, p.RapooRT.RTLeft, !u.busy)
	u.rtGrid(rapooRTRapidLeftIDs, 280, 290, 80, 64, 10, 14, p.RapooRT.RTLevelLeft, !p.RapooRT.RTLeft, rtFieldRapidLeft)

	u.tuningCard("右键快速触发行程", 764, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtRightChip, 1078, 182, 84, p.RapooRT.RTRight)
	if u.building && !u.busy {
		u.hit("rt:rightRT:toggle", 1168, 174, 62, 44, func() {
			u.change(func() { rt := &u.parameters().RapooRT; rt.RTRight = !rt.RTRight })
		})
	}
	u.switchTrack("rt:rightRT:toggle", 1176, 184, 46, 24, p.RapooRT.RTRight, !u.busy)
	u.rtGrid(rapooRTRapidRightIDs, 788, 290, 80, 64, 10, 14, p.RapooRT.RTLevelRight, !p.RapooRT.RTRight, rtFieldRapidRight)
}

func (u *nativeUI) rapooVibrationRuler(ids [11]string, x, y, w, selected int, field uint8) {
	const inset = 24
	const h = 96
	at := func(n int) int { return x + inset + n*(w-2*inset)/10 }
	rail := y + 36
	u.round(x, y, w, h, 12, uiInputBG, uiInputBorder)
	u.rectFill(at(0), rail, at(10)-at(0), 2, uiControlBorder)
	left := x
	for _, n := range rapooRTVibrationLevels {
		px := at(n)
		id := ids[n]
		if u.building {
			if !u.busy {
				right := x + w
				if n < 10 {
					right = (px + at(n+1) + 1) / 2
				}
				v := n
				u.hit(id, left, y+12, right-left, 72, func() {
					u.change(func() { setRapooRTField(&u.parameters().RapooRT, field, v) })
				})
				left = right
			}
			continue
		}
		col := uiMuted
		switch {
		case u.busy:
			col = uiDim
		case u.hot(id):
			col = uiAccentHover
			u.dot(px, rail+1, 11, uiSelectedBG)
			u.dot(px, rail+1, 6, col)
		case n == selected:
			col = uiAccent
			if selected == 0 {
				col = uiMuted
			}
			u.dot(px, rail+1, 6, col)
		default:
			u.rectFill(px, rail-4, 1, 10, uiDim)
		}
		u.mono(rapooNumText[n], px-13, y+50, 26, 22, 12, 400, col, dtCenter)
	}
}

func (u *nativeUI) viewRapooRTVibration(p hub.Parameters) {
	u.card(256, 156, 996, 144, 16)
	u.label("点击触感", 280, 174, 250, 32, 21, uiBold, uiText, 0)
	for i, option := range rapooFeedbackOptions {
		ox := 280 + i*324
		enabled := !u.busy
		if u.building && enabled {
			idx := i
			u.hit(option.hitID, ox, 228, 300, 48, func() {
				u.change(func() { u.parameters().RapooRT.FeedbackType = idx })
			})
		}
		u.button(option.hitID, option.label, "", ox, 228, 300, 48, tuningStyle(p.RapooRT.FeedbackType == i), enabled)
	}
	if u.building {
		u.text.rapoo.rtLeftChip = rapooLevelChip(p.RapooRT.VibrationPressLeft)
		u.text.rapoo.rtRightChip = rapooLevelChip(p.RapooRT.VibrationPressRight)
	}
	u.tuningCard("左键振动强度", 256, 320, 488, 288)
	u.rtChip(u.text.rapoo.rtLeftChip, 640, 346, 80, p.RapooRT.VibrationPressLeft > 0)
	u.rapooVibrationRuler(rapooRTVibLeftIDs, 280, 444, 440, p.RapooRT.VibrationPressLeft, rtFieldVibLeft)

	u.tuningCard("右键振动强度", 764, 320, 488, 288)
	u.rtChip(u.text.rapoo.rtRightChip, 1148, 346, 80, p.RapooRT.VibrationPressRight > 0)
	u.rapooVibrationRuler(rapooRTVibRightIDs, 788, 444, 440, p.RapooRT.VibrationPressRight, rtFieldVibRight)
}

func (u *nativeUI) viewRapooRTSound(p hub.Parameters) {
	if u.building {
		u.text.rapoo.rtLeftChip = rapooLevelChip(p.RapooRT.BeepPressLeft)
		u.text.rapoo.rtRightChip = rapooLevelChip(p.RapooRT.BeepPressRight)
	}
	u.tuningCard("左键音效", 256, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtLeftChip, 640, 182, 80, true)
	u.rtGrid(rapooRTSoundLeftIDs, 280, 268, 80, 58, 10, 12, p.RapooRT.BeepPressLeft, false, rtFieldSoundLeft)
	u.line(280, 442, 720, 442, 1, uiDivider)
	u.label("音量", 280, 486, 80, 46, 14, 600, uiText, 0)
	u.input("rapooVolumeLeft", u.tuningInput(0, p.RapooRT.BeepVolumeLeft), 368, 486, 220, 46, !u.busy)
	u.label("%", 602, 486, 40, 46, 14, 600, uiMuted, 0)

	u.tuningCard("右键音效", 764, 156, 488, 452)
	u.rtChip(u.text.rapoo.rtRightChip, 1148, 182, 80, true)
	u.rtGrid(rapooRTSoundRightIDs, 788, 268, 80, 58, 10, 12, p.RapooRT.BeepPressRight, false, rtFieldSoundRight)
	u.line(788, 442, 1228, 442, 1, uiDivider)
	u.label("音量", 788, 486, 80, 46, 14, 600, uiText, 0)
	u.input("rapooVolumeRight", u.tuningInput(1, p.RapooRT.BeepVolumeRight), 876, 486, 220, 46, !u.busy)
	u.label("%", 1110, 486, 40, 46, 14, 600, uiMuted, 0)
}

func (u *nativeUI) viewRapooVT3sOptical(p hub.Parameters) {
	opt := hub.EffectiveOptical(p.RapooOptical)
	if u.building {
		scan, delay := opticalValues(opt)
		if !opt.DisableReleaseFloor {
			delay = "至少 8 ms"
		}
		u.text.rapoo.opticalSummary = [2]string{"按键扫描率 " + scan, "松开延迟 " + delay}
	}

	// Row 1: Key scan rate in recessed segmented trough.
	u.card(256, 88, 996, 172, 16)
	u.label("按键扫描率", 280, 106, 120, 32, 21, uiBold, uiText, 0)
	const scanSlotX, scanSlotY, scanSlotW, scanSlotH = 280, 158, 948, 82
	u.round(scanSlotX, scanSlotY, scanSlotW, scanSlotH, 14, uiInputBG, uiInputBorder)
	const scanCellW = scanSlotW / len(rapooOpticalScans)
	for i, option := range rapooOpticalScans {
		ox, oy, ow, oh := scanSlotX+4+i*scanCellW, scanSlotY+4, scanCellW-8, scanSlotH-8
		enabled := !u.busy
		if u.building && enabled {
			hz := option.hz
			u.hit(option.hitID, ox, oy, ow, oh, func() {
				u.change(func() {
					o := &u.parameters().RapooOptical
					*o = hub.EffectiveOptical(*o)
					o.KeyScanHz = hz
				})
			})
		}
		u.rapooSegmentOption(option.hitID, option.label, ox, oy, ow, oh, 17, true, opt.KeyScanHz == option.hz, enabled)
	}

	u.tuningCard("松开延迟", 256, 280, 996, 328)
	u.label("允许低于 8 ms", 930, 304, 232, 32, 15, 600, uiText, dtRight)
	const lowDCID = "optical:lowDC"
	if u.building && !u.busy {
		u.hit(lowDCID, 1174, 298, 62, 44, func() {
			u.change(func() {
				o := &u.parameters().RapooOptical
				*o = hub.EffectiveOptical(*o)
				o.DisableReleaseFloor = !o.DisableReleaseFloor
			})
		})
	}
	u.switchTrack(lowDCID, 1182, 308, 46, 24, opt.DisableReleaseFloor, !u.busy)
	const y, w, h = 384, 225, 144
	for i, option := range rapooOpticalReleases {
		x := 280 + i*(w+16)
		enabled := !u.busy
		if u.building && enabled {
			ms := option.ms
			u.hit(option.hitID, x, y, w, h, func() {
				u.change(func() {
					o := &u.parameters().RapooOptical
					*o = hub.EffectiveOptical(*o)
					o.DisableReleaseFloor = true
					o.ReleaseDebounceMS = ms
				})
			})
			continue
		}
		u.drawRTLevelButton(option.hitID, option.label, x, y, w, h, opt.ReleaseDebounceMS == option.ms, !opt.DisableReleaseFloor, enabled)
	}

	if u.building {
		u.text.tuningSummary = u.text.rapoo.opticalSummary[:]
	}
}
