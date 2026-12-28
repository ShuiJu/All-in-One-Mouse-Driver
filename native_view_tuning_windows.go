package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"mousehub/internal/hub"
	"mousehub/internal/lamzu"
)

func (u *nativeUI) tuningParameters() hub.Parameters {
	if d := u.selectedDevice(); d != nil {
		return u.profile().ForDevice(*d)
	}
	return u.profile().ForDevice(hub.Device{Brand: u.brand})
}

func (u *nativeUI) tuningCard(title string, x, y, w, h int) {
	u.card(x, y, w, h, 16)
	u.label(title, x+24, y+24, w-48, 32, 21, uiBold, uiText, 0)
}

func tuningStyle(selected bool) uiStyle {
	if selected {
		return uiSelected
	}
	return uiNormal
}

type tuningMode struct{ id, hitID, title string }

var (
	endgameModes = [...]tuningMode{
		{"standard", "mode:standard", "日常模式"},
		{"competitive", "mode:competitive", "竞技模式"},
	}
	lamzuModes = [...]tuningMode{
		{"office", "mode:office", "办公模式"},
		{"speed", "mode:speed", "高速模式"},
		{"20000fps", "mode:20000fps", "20,000 FPS"},
	}
	vaxeeModes = [...]tuningMode{
		{"standard", "mode:standard", "标准模式"},
		{"competitive", "mode:competitive", "竞技模式"},
	}
	lamzuTrajectories = [...]tuningMode{
		{"smooth", "trajectory:smooth", "顺滑轨迹"},
		{"stable", "trajectory:stable", "稳定轨迹"},
	}
	vaxeeTrajectories = [...]tuningMode{
		{"smooth", "trajectory:smooth", "顺滑灵敏"},
		{"stable", "trajectory:stable", "稳定易控"},
	}
	pollOptions = [...]struct {
		rate   int
		id, hz string
	}{
		{125, "poll:125", "125 Hz"},
		{1000, "poll:1000", "1000 Hz"},
		{2000, "poll:2000", "2000 Hz"},
		{4000, "poll:4000", "4000 Hz"},
		{8000, "poll:8000", "8000 Hz"},
	}
)

func tuningModes(brand string) []tuningMode {
	switch brand {
	case "endgame":
		return endgameModes[:]
	case "vaxee":
		return vaxeeModes[:]
	default:
		return lamzuModes[:]
	}
}

type lodText struct{ id, tick, label string }

var lodLabels = func() [21]lodText {
	var text [21]lodText
	for _, values := range [][]int{endgameStandardLODOptions, endgameGlassLODOptions, rapooLODOptions[:]} {
		for _, n := range values {
			tick := strconv.FormatFloat(float64(n)/10, 'f', 1, 64)
			text[n] = lodText{fmt.Sprintf("lod:tick:%d", n), tick, fmt.Sprintf("%s mm", tick)}
		}
	}
	return text
}()

func (u *nativeUI) viewPerformance() {
	p := u.tuningParameters()
	if u.brand == "moondrop" {
		u.viewHeadsetPerformance(p)
		return
	}
	if u.brand == "rapoo" {
		u.viewRapooPerformance(p)
		return
	}
	modes := tuningModes(u.brand)
	rates := pollOptions[1:]
	switch u.brand {
	case "endgame":
		rates = pollOptions[:4]
	case "vaxee":
		rates = pollOptions[1:4]
	}

	const modeY, modeOptionY, modeOptionH = 88, 164, 144
	u.card(256, modeY, 996, 248, 16)
	u.label("性能模式", 280, modeY+18, 275, 32, 21, uiBold, uiText, 0)
	w := (948 - 16*(len(modes)-1)) / len(modes)
	for i, m := range modes {
		x := 280 + i*(w+16)
		id := m.hitID
		selected := p.Mode == m.id
		if u.building && !u.busy {
			u.hit(id, x, modeOptionY, w, modeOptionH, func() {
				u.change(func() {
					p := u.parameters()
					if u.brand == "endgame" {
						applyEndgamePreset(p, m.id)
						return
					}
					p.Mode = m.id
					if u.brand == "vaxee" && m.id == "standard" && p.Poll > 1000 {
						p.Poll = 1000
					}
				})
			})
		}
		u.tuningLargeChoice(m, x, modeOptionY, w, modeOptionH, selected, !u.busy)
	}

	const pollY, pollOptionY, pollOptionH = 360, 440, 136
	u.card(256, pollY, 996, 248, 16)
	u.label("回报率", 280, pollY+18, 250, 32, 21, uiBold, uiText, 0)
	standardVaxee := u.brand == "vaxee" && p.Mode == "standard"
	if standardVaxee {
		u.chip("高于 1000 Hz 需竞技模式", 1032, pollY+20, 196, 28, uiAmber, uiAmberBG)
	}
	w = 948 / len(rates)
	u.round(280, pollOptionY-4, 948, pollOptionH+8, 14, uiInputBG, uiInputBorder)
	for i, option := range rates {
		x := 280 + i*w
		id, rate := option.id, option.rate
		selected := p.Poll == rate
		enabled := !u.busy && !(standardVaxee && rate > 1000)
		if u.building && enabled {
			u.hit(id, x+4, pollOptionY, w-8, pollOptionH, func() {
				if u.brand == "vaxee" && u.tuningParameters().Mode == "standard" && rate > 1000 {
					return
				}
				u.change(func() {
					p := u.parameters()
					if u.brand == "endgame" {
						setEndgamePoll(p, rate)
					} else {
						p.Poll = rate
					}
				})
			})
		}
		if u.building {
			continue
		}
		col := uiText
		switch {
		case selected && enabled && !u.down(id):
			top := uiAccentTop
			if u.hot(id) {
				top = uiAccentHover
			}
			u.grad(x+4, pollOptionY, w-8, pollOptionH, 12, top, uiAccentBottom)
			u.round(x+w/2-27, pollOptionY+pollOptionH-7, 54, 2, 1, 0x98C4FF, 0)
		case enabled:
			fill, border := u.surface(id, selected, true)
			u.round(x+4, pollOptionY, w-8, pollOptionH, 12, fill, border)
		default:
			col = uiDim
		}
		u.mono(option.hz, x+4, pollOptionY, w-8, pollOptionH, 21, uiBold, col, dtCenter)
	}

	u.tuningSummary(p)
}

func (u *nativeUI) tuningLargeChoice(choice tuningMode, x, y, w, h int, selected, enabled bool) {
	u.tuningChoiceSurface(choice.hitID, x, y, w, h, selected, enabled)
	color := uiText
	if !enabled {
		color = uiDim
	}
	u.label(choice.title, x+32, y, w-64, h, 20, uiBold, color, dtCenter)
}

func (u *nativeUI) tuningChoiceSurface(id string, x, y, w, h int, selected, enabled bool) {
	if u.building {
		return
	}
	fill, border := u.surface(id, selected, enabled)
	if selected && enabled && !u.down(id) {
		u.grad(x, y, w, h, 14, fill, uiSelectedBG)
		u.stroke(x, y, w, h, 14, 1, border)
	} else {
		u.round(x, y, w, h, 14, fill, border)
	}
	if selected {
		mark := uiAccent
		if !enabled {
			mark = uiDim
		}
		u.dot(x+w-27, y+27, 11, mark)
		u.icon("check", x+w-34, y+20, 14, uiText)
	}
}

func (u *nativeUI) tuningSummary(p hub.Parameters) {
	if u.building {
		if u.brand == "lamzu" {
			p.LOD = u.lamzuLOD(p.LOD)
		}
		items := tuningSummaryText(u.brand, p)
		if d := u.selectedDevice(); d != nil && u.config.OpticalModEnabled(*d) {
			opt := hub.EffectiveOptical(p.RapooOptical)
			if opt.KeyScanHz > 0 {
				items = append(items, fmt.Sprintf("按键扫描率 %d Hz", opt.KeyScanHz))
			}
		}
		u.text.tuningSummary = items
	}
}

func tuningSummaryText(brand string, p hub.Parameters) []string {
	if brand == "moondrop" {
		text := headsetSummary(p)
		return text[:]
	}
	if brand == "endgame" {
		return strings.Split(endgameSummary(p), " · ")
	}
	if brand == "rapoo" {
		modeName := deviceModeText(brand, p.Mode)
		hz := "—"
		for _, r := range rapooRates {
			if r.hz == p.Poll {
				hz = r.label
				break
			}
		}
		items := []string{modeName, hz}
		if p.MotionSyncSet {
			sync := "移动同步 关"
			if p.MotionSync {
				sync = "移动同步 开"
			}
			items = append(items, sync)
		}
		return append(items, "休眠 "+rapooSleepShortText(p.Sleep))
	}
	modeName := "未指定"
	for _, option := range tuningModes(brand) {
		if p.Mode == option.id {
			modeName = option.title
			break
		}
	}
	sync := "移动同步 关"
	if p.MotionSync {
		sync = "移动同步 开"
	}
	text := []string{modeName, fmt.Sprintf("%d Hz", p.Poll), sync}
	switch p.Trajectory {
	case "smooth":
		text = append(text, "轨迹 顺滑")
	case "stable":
		text = append(text, "轨迹 稳定")
	}
	if brand == "lamzu" {
		if p.LOD != 0 {
			text = append(text, "抬升高度 "+lodLabels[p.LOD].label)
		}
		if p.Sleep == 0 {
			text = append(text, "休眠 关闭")
		} else {
			text = append(text, fmt.Sprintf("休眠 %d 秒", p.Sleep))
		}
	}
	return text
}

func (u *nativeUI) viewParameters() {
	p := u.tuningParameters()
	if u.brand == "moondrop" {
		u.viewHeadsetParameters(p)
		return
	}
	if u.brand == "rapoo" {
		u.viewRapooParameters(p)
		return
	}
	u.tuningMotionSync(p.MotionSync)

	switch u.brand {
	case "endgame":
		u.viewEndgameParameters(p)
	case "lamzu":
		u.viewLamzuParameters(p)
		if u.building {
			// Preview valid input only if the EDIT still represents this model.
			e := &u.edits[0]
			if raw, ok := u.editValue("sleep"); ok && e.model == u.text.inputs[0] {
				if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 65535 {
					p.Sleep = n
				}
			}
		}
	case "vaxee":
		u.viewVaxeeParameters(p)
	}
	u.tuningSummary(p)
}

func (u *nativeUI) tuningMotionSync(on bool) {
	const id = "motionSync"
	const y = 88
	w, trackX := 488, 674
	if u.brand == "vaxee" {
		w, trackX = 996, 1182
	}
	u.card(256, y, w, 132, 16)
	u.label("移动同步", 280, y, 140, 132, 21, uiBold, uiText, 0)
	if u.building {
		if !u.busy {
			u.hit(id, trackX-8, y+44, 62, 44, func() {
				u.change(func() {
					p := u.parameters()
					if u.brand == "rapoo" {
						p.MotionSyncSet = true
					}
					p.MotionSync = !p.MotionSync
				})
			})
		}
		return
	}
	u.switchTrack(id, trackX, y+54, 46, 24, on, !u.busy)
}

// The value in the card header opens the keyboard-accessible menu.
const valueX, valueY, valueW, valueH = 596, 260, 124, 40

func (u *nativeUI) liftOffCard(values []int, lod int) {
	u.tuningCard("抬升高度", 256, 240, 488, 368)
	index := slices.Index(values, lod)
	if u.building {
		u.text.lodTrigger = "沿用鼠标设置"
		if index >= 0 {
			u.text.lodTrigger = lodLabels[lod].label
		}
		if !u.busy {
			u.registerDropdown("lod", valueX, valueY, valueW, valueH, len(values), max(index, 0),
				func(i int) string { return lodLabels[values[i]].label },
				func(i int) { u.setLOD(values[i]) })
		}
	}
	if d := u.selectedDevice(); d != nil && d.GlassMode {
		u.chip("玻璃模式", 502, 266, 82, 28, uiMuted, uiSub)
	}
	u.dropdown("lod", u.text.lodTrigger, valueX, valueY, valueW, valueH, !u.busy)
	u.tuningLODRuler(280, 408, 440, values, index)
}

func (u *nativeUI) viewEndgameParameters(p hub.Parameters) {
	u.liftOffCard(u.endgameLODOptions(), p.LOD)
	powerEnabled := p.Poll == 1000
	u.tuningCard("省电模式", 764, 88, 488, 224)
	if !powerEnabled {
		u.chip("需 1000 Hz 回报率", 1096, 108, 132, 28, uiAmber, uiAmberBG)
	}
	u.tuningPresets("powerSaving", 788, 178, powerSavingPresets[:], p.PowerSaving, powerEnabled && !u.busy, func(p *hub.Parameters, n int) {
		p.PowerSaving = n
	})
	// This field must overlap the open header profile popup; deepSleep must not.
	u.tuningCustomDuration("powerSaving", "分钟", 0, p.PowerSaving, 788, 244, 44, powerEnabled)

	u.tuningCard("深度休眠", 764, 332, 488, 276)
	u.tuningPresets("deepSleep", 788, 436, deepSleepPresets[:], p.DeepSleep, !u.busy, func(p *hub.Parameters, n int) { p.DeepSleep = n })
	u.tuningCustomDuration("deepSleep", "分钟", 1, p.DeepSleep, 788, 522, 44, true)
}

func (u *nativeUI) setLOD(value int) {
	u.change(func() { u.parameters().LOD = value })
}

func (u *nativeUI) tuningInput(slot, value int) string {
	if u.building {
		u.text.inputs[slot] = strconv.Itoa(value)
	}
	return u.text.inputs[slot]
}

func (u *nativeUI) tuningCustomDuration(key, unit string, slot, value, x, y, h int, enabled bool) {
	col := uiMuted
	if !enabled {
		col = uiDim
	}
	u.label("自定义时长", x, y, 122, h, 13, 600, col, 0)
	u.input(key, u.tuningInput(slot, value), x+136, y, 220, h, enabled)
	u.label(unit, x+370, y, 70, h, 13, 400, col, 0)
}

func (u *nativeUI) tuningLODRuler(x, y, w int, values []int, selected int) {
	const inset = 30
	tickX := func(i int) int { return x + inset + i*(w-2*inset)/(len(values)-1) }
	railY := y + 36
	u.round(x, y, w, 96, 12, uiInputBG, uiInputBorder)
	u.rectFill(tickX(0), railY, tickX(len(values)-1)-tickX(0), 2, uiControlBorder)
	left := x
	for i, value := range values {
		at := tickX(i)
		text := lodLabels[value]
		if u.building {
			if !u.busy {
				// Adjacent hit cells meet halfway between ticks, so the
				// nearest displayed value owns every point on the ruler.
				right := x + w
				if i+1 < len(values) {
					right = (at + tickX(i+1) + 1) / 2
				}
				u.hit(text.id, left, y+12, right-left, 72, func() { u.setLOD(value) })
				left = right
			}
			continue
		}
		col := uiMuted
		switch {
		case !u.busy && u.hot(text.id):
			col = uiAccentHover
			u.dot(at, railY+1, 11, uiSelectedBG)
			u.dot(at, railY+1, 6, col)
		case i == selected:
			col = uiAccent
			if u.busy {
				col = uiDim
			}
			u.dot(at, railY+1, 6, col)
		default:
			u.rectFill(at, railY-4, 1, 10, uiDim)
		}
		u.mono(text.tick, at-19, y+50, 38, 22, 11, 400, col, dtCenter)
	}
}

func (u *nativeUI) lamzuLODAvailable() bool {
	d := u.selectedDevice()
	return deviceOnline(d) && d.Brand == "lamzu" && d.IdentityStatus == hub.IdentityCurrent &&
		lamzu.SupportsLOD(d.MousePID) && !u.state.Conflicts[d.Brand]
}

func (u *nativeUI) lamzuLOD(configured int) int {
	if configured != 0 {
		return configured
	}
	if u.lamzuLODAvailable() {
		if actual := u.selectedDevice().Applied; actual != nil {
			return actual.LOD
		}
	}
	return 0
}

func (u *nativeUI) viewLamzuParameters(p hub.Parameters) {
	supported := u.incaTrajectorySupported()
	u.tuningCard("追踪轨迹", 256, 240, 488, 174)
	if status, fg, bg := lamzuTrajectoryStatus(u.selectedDevice(), supported); status != "" && !u.state.Conflicts["lamzu"] {
		u.chip(status, 590, 260, 130, 28, fg, bg)
	}
	for i, option := range lamzuTrajectories {
		const y, w, h = 308, 214, 82
		x := 280 + i*226
		enabled := supported && !u.busy
		u.registerTrajectory(option.hitID, option.id, x, y, w, h, enabled)
		u.tuningLargeChoice(option, x, y, w, h, p.Trajectory == option.id, enabled)
	}
	u.tuningCard("抬升高度", 256, 434, 488, 174)
	if u.building {
		if actual := u.lamzuLOD(0); actual != 0 {
			u.text.lamzuLODStatus = "当前：" + lodLabels[actual].label
		}
	}
	if u.text.lamzuLODStatus != "" {
		u.chip(u.text.lamzuLODStatus, 590, 454, 130, 28, uiGreen, uiGreenBG)
	}
	selected := u.lamzuLOD(p.LOD)
	enabled := !u.busy && u.lamzuLODAvailable()
	for i, lod := range [...]int{7, 10, 20} {
		const y, w, h = 502, 138, 82
		x, label := 280+i*151, lodLabels[lod]
		if u.building && enabled {
			u.hit(label.id, x, y, w, h, func() { u.setLOD(lod) })
		}
		u.button(label.id, label.label, "", x, y, w, h, tuningStyle(selected == lod), enabled)
	}

	u.tuningCard("休眠时间", 764, 88, 488, 520)
	u.label("快捷时长", 788, 228, 440, 28, 14, 600, uiText, 0)
	u.tuningPresets("sleep", 788, 270, sleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, n int) { p.Sleep = n })
	u.line(788, 378, 1228, 378, 1, uiDivider)
	u.tuningCustomDuration("sleep", "秒", 0, p.Sleep, 788, 454, 48, true)
}

func lamzuTrajectoryStatus(d *hub.Device, supported bool) (string, uint32, uint32) {
	switch {
	case !deviceOnline(d):
		return "离线", uiMuted, uiSub
	case !supported:
		return "需定制固件", uiAmber, uiAmberBG
	case d.Applied != nil:
		switch d.Applied.Trajectory {
		case "smooth":
			return "当前：顺滑", uiGreen, uiGreenBG
		case "stable":
			return "当前：稳定", uiGreen, uiGreenBG
		}
	}
	return "", 0, 0
}

func (u *nativeUI) viewVaxeeParameters(p hub.Parameters) {
	u.tuningCard("追踪轨迹", 256, 240, 996, 368)
	for i, option := range vaxeeTrajectories {
		const y, w, h = 320, 466, 252
		x := 280 + i*(w+16)
		u.registerTrajectory(option.hitID, option.id, x, y, w, h, !u.busy)
		u.tuningLargeChoice(option, x, y, w, h, p.Trajectory == option.id, !u.busy)
	}
}

func (u *nativeUI) registerTrajectory(id, value string, x, y, w, h int, enabled bool) {
	if u.building && enabled {
		u.hit(id, x, y, w, h, func() {
			if u.brand != "lamzu" || u.incaTrajectorySupported() {
				u.change(func() { u.parameters().Trajectory = value })
			}
		})
	}
}

type tuningPreset struct {
	id, label, text string
	value           int
}

var (
	powerSavingPresets = [...]tuningPreset{{"powerSaving:0", "关闭", "0", 0}, {"powerSaving:1", "1 分钟", "1", 1}}
	deepSleepPresets   = [...]tuningPreset{{"deepSleep:0", "关闭", "0", 0}, {"deepSleep:2", "2 分钟", "2", 2}, {"deepSleep:3", "3 分钟", "3", 3}}
	sleepPresets       = [...]tuningPreset{{"sleep:0", "关闭", "0", 0}, {"sleep:30", "30 秒", "30", 30}, {"sleep:60", "1 分钟", "60", 60}, {"sleep:300", "5 分钟", "300", 300}, {"sleep:600", "10 分钟", "600", 600}}
)

func (u *nativeUI) tuningPresets(key string, x, y int, choices []tuningPreset, current int, enabled bool, set func(*hub.Parameters, int)) {
	w := (440 - 12*(len(choices)-1)) / len(choices)
	for i, option := range choices {
		left := x + i*(w+12)
		if u.building && enabled {
			u.hit(option.id, left, y, w, 46, func() {
				if u.busy || (key == "powerSaving" && u.tuningParameters().Poll != 1000) {
					return
				}
				// Validate the other fields before committing this preset.
				u.setInput(key, option.text)
				u.change(func() { set(u.parameters(), option.value) })
			})
		}
		u.button(option.id, option.label, "", left, y, w, 46, tuningStyle(current == option.value), enabled)
	}
}
