package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"mousehub/internal/hub"
)

func (u *nativeUI) tuningParameters() hub.Parameters {
	if d := u.selectedDevice(); d != nil {
		return u.profile().ForDevice(*d)
	}
	return u.profile().ForDevice(hub.Device{Brand: u.brand})
}

func (u *nativeUI) tuningCard(title, description string, x, y, w, h int) {
	u.card(x, y, w, h, 16)
	u.label(title, x+24, y+18, w-48, 32, 21, uiBold, uiText, 0)
	u.label(description, x+24, y+55, w-48, 24, 13, 400, uiMuted, 0)
}

func tuningStyle(selected bool) uiStyle {
	if selected {
		return uiSelected
	}
	return uiNormal
}

type tuningMode struct{ id, hitID, title, focus, description string }

var (
	endgameModes = [...]tuningMode{
		{"standard", "mode:standard", "日常模式", "动态传感器帧率", "按需调节扫描功耗，兼顾日常办公与无线续航"},
		{"competitive", "mode:competitive", "竞技模式", "强制最高传感器帧数", "锁定满帧追踪，降低运动延迟并稳定跟枪手感"},
	}
	lamzuModes = [...]tuningMode{
		{"office", "mode:office", "办公模式", "节能扫描策略", "轻度日常使用，显著延长无线续航"},
		{"speed", "mode:speed", "高速模式", "高频响应策略", "提升唤醒与追踪响应，平衡竞技与功耗"},
		{"20000fps", "mode:20000fps", "20,000 FPS", "满帧传感器扫描", "持续峰值帧率采样，释放极限竞技性能"},
	}
	vaxeeModes = [...]tuningMode{
		{"standard", "mode:standard", "标准模式", "均衡追踪 · 最高 1000 Hz", "稳定控枪反馈，适合日常与常规对局"},
		{"competitive", "mode:competitive", "竞技模式", "疾速扫描 · 支持 2K / 4K Hz", "提高传感器响应优先级，降低无线链路延迟"},
	}
	vaxeeTrajectories = [...]tuningMode{
		{"smooth", "trajectory:smooth", "顺滑灵敏", "低滤波 · 微动优先", "减少滤波介入，让急停与跟枪时的微调更直接"},
		{"stable", "trajectory:stable", "稳定易控", "强滤波 · 稳定优先", "抑制细微手抖，让压枪与定位时的轨迹更平稳"},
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

	const modeY, modeOptionY, modeOptionH = 88, 160, 202
	u.card(256, modeY, 996, 300, 16)
	u.label("性能模式", 280, modeY+18, 275, 32, 21, uiBold, uiText, 0)
	if u.brand == "endgame" {
		u.label("切换预设将同步载入推荐回报率与休眠时间", 585, modeY+18, 643, 32, 13, 400, uiMuted, dtRight)
	}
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

	const pollY, pollOptionY, pollOptionH = 410, 494, 84
	u.card(256, pollY, 996, 198, 16)
	u.label("回报率", 280, pollY+18, 250, 32, 21, uiBold, uiText, 0)
	standardVaxee := u.brand == "vaxee" && p.Mode == "standard"
	if standardVaxee {
		u.chip("切换至竞技模式可解锁 2000 / 4000 Hz", 964, pollY+20, 264, 28, uiAmber, uiAmberBG)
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
	textY := y + (h-118)/2
	title, focus, description := uiText, uiAccentHover, uiMuted
	if !enabled {
		title, focus, description = uiDim, uiDim, uiDim
	}
	u.label(choice.title, x+18, textY, w-58, 34, 20, uiBold, title, 0)
	u.label(choice.focus, x+18, textY+51, w-36, 24, 13, 600, focus, 0)
	u.label(choice.description, x+18, textY+84, w-36, 24, 13, 400, description, 0)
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
	const y = 630
	if u.building {
		items := tuningSummaryText(u.brand, p)
		if d := u.selectedDevice(); d != nil && u.config.OpticalModEnabled(*d) {
			opt := effectiveOpticalSettings(p.RapooOptical)
			if opt.KeyScanHz > 0 {
				items = append(items, fmt.Sprintf("扫描 %d Hz", opt.KeyScanHz))
			}
		}
		u.text.tuningSummary = items
		return
	}
	u.card(256, y, 996, 132, 16)
	u.label("当前配置", 280, y+18, 948, 32, 21, uiBold, uiText, 0)
	x := 280
	for _, text := range u.text.tuningSummary {
		w := u.labelWidth(text, uiSmall, 600) + 28
		u.chip(text, x, y+70, w, 32, uiText, uiSub)
		x += w + 10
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
		sync := "移动同步 关"
		if p.MotionSync {
			sync = "移动同步 开"
		}
		return []string{modeName, hz, sync, "休眠 " + rapooSleepShortText(p.Sleep)}
	}
	modeName := "未指定"
	for _, option := range tuningModes(brand) {
		if p.Mode == option.id {
			modeName = option.title
			break
		}
	}
	trajectory := "轨迹 保持设备设置"
	switch p.Trajectory {
	case "smooth":
		trajectory = "轨迹 顺滑"
	case "stable":
		trajectory = "轨迹 稳定"
	}
	sync := "移动同步 关"
	if p.MotionSync {
		sync = "移动同步 开"
	}
	text := []string{modeName, fmt.Sprintf("%d Hz", p.Poll), sync, trajectory}
	if brand == "lamzu" {
		text = append(text, fmt.Sprintf("休眠 %d 秒", p.Sleep))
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
			u.text.sleepDuration = "已关闭"
			if p.Sleep != 0 {
				u.text.sleepDuration = fmt.Sprintf("当前：%d 秒", p.Sleep)
			}
		}
		u.chip(u.text.sleepDuration, 1090, 108, 138, 28, uiAccentHover, uiSelectedBG)
	case "vaxee":
		u.viewVaxeeParameters(p)
	}
	u.tuningSummary(p)
}

func (u *nativeUI) tuningMotionSync(on bool) {
	const id = "motionSync"
	const y = 88
	w, h, trackX, descriptionW := 488, 132, 674, 364
	if u.brand == "vaxee" {
		w, h, trackX, descriptionW = 996, 136, 1182, 878
	}
	u.card(256, y, w, h, 16)
	u.label("移动同步", 280, y+18, 90, 32, 21, uiBold, uiText, 0)
	u.label("Motion Sync", 378, y+20, 132, 30, 13, 600, uiAccentHover, 0)
	u.label("对齐传感器采样与回报脉冲，提升微调与跟枪平滑度", 280, y+55, descriptionW, 24, 13, 400, uiMuted, 0)
	if u.building {
		if !u.busy {
			u.hit(id, trackX-8, y+44, 62, 44, func() {
				u.change(func() {
					p := u.parameters()
					p.MotionSync = !p.MotionSync
				})
			})
		}
		return
	}
	u.switchTrack(id, trackX, y+54, 46, 24, on, !u.busy)
}

func (u *nativeUI) viewEndgameParameters(p hub.Parameters) {
	lodValues := u.endgameLODOptions()
	u.tuningCard("静默高度", "鼠标抬起脱离桌面后停止追踪的响应高度", 256, 240, 488, 368)
	lodIndex := slices.Index(lodValues, p.LOD)
	if u.building {
		u.text.lodTrigger = endgameLODLabel(p.LOD)
		if !u.busy {
			u.registerDropdown("lod", 280, 336, 440, 48, len(lodValues), lodIndex,
				func(i int) string { return lodLabels[lodValues[i]].label },
				func(i int) { u.setLOD(lodValues[i]) })
		}
	}
	if !u.building {
		u.chip(u.text.lodTrigger, 648, 260, 72, 28, uiAccentHover, uiSelectedBG)
		if d := u.selectedDevice(); d != nil && d.GlassMode {
			u.chip("玻璃模式", 556, 260, 82, 28, uiMuted, uiSub)
		}
	}
	u.dropdown("lod", u.text.lodTrigger, 280, 336, 440, 48, !u.busy)
	u.tuningLODRuler(280, 408, 440, lodValues, lodIndex)

	powerEnabled := p.Poll == 1000
	u.tuningCard("省电模式", "静止达到设定时长后降低无线射频功耗", 764, 88, 488, 224)
	if powerEnabled {
		u.chip("仅 1000 Hz", 1110, 108, 118, 28, uiAccentHover, uiSelectedBG)
	} else {
		u.chip("需 1000 Hz 回报率", 1096, 108, 132, 28, uiAmber, uiAmberBG)
	}
	u.tuningPresets("powerSaving", 788, 178, powerSavingPresets[:], p.PowerSaving, powerEnabled && !u.busy, func(p *hub.Parameters, n int) {
		p.PowerSaving = n
	})
	// This field must overlap the open header profile popup; deepSleep must not.
	u.tuningCustomDuration("powerSaving", "分钟", 0, p.PowerSaving, 788, 244, 44, powerEnabled)

	u.tuningCard("深度休眠", "长时间闲置后关闭传感器进入深度待机", 764, 332, 488, 276)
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

func (u *nativeUI) viewLamzuParameters(p hub.Parameters) {
	supported := u.incaTrajectorySupported()
	u.tuningCard("追踪轨迹", "调整传感器高速移动与急停时的滤波风格", 256, 240, 488, 368)
	status, fg, bg := lamzuTrajectoryStatus(u.selectedDevice(), supported)
	u.chip(status, 590, 260, 130, 28, fg, bg)
	for i, option := range [...]struct{ id, value, title, first, second string }{
		{"trajectory:smooth", "smooth", "顺滑轨迹", "减少微动阻尼，", "急停与跟枪更轻快"},
		{"trajectory:stable", "stable", "稳定轨迹", "增强微幅滤波，", "压枪与定位更扎实"},
	} {
		const y, w, h = 336, 214, 128
		x := 280 + i*226
		enabled := supported && !u.busy
		u.registerTrajectory(option.id, option.value, x, y, w, h, enabled)
		u.tuningChoiceSurface(option.id, x, y, w, h, p.Trajectory == option.value, enabled)
		title, body := uiText, uiMuted
		if !enabled {
			title, body = uiDim, uiDim
		}
		u.label(option.title, x+16, y+24, w-56, 30, 18, uiBold, title, 0)
		u.label(option.first, x+16, y+61, w-32, 21, 13, 400, body, 0)
		u.label(option.second, x+16, y+82, w-32, 21, 13, 400, body, 0)
	}
	const keepID = "trajectory:keep"
	u.registerTrajectory(keepID, "", 280, 494, 440, 56, !u.busy)
	u.button(keepID, "保持设备设置", "", 280, 494, 440, 56, tuningStyle(p.Trajectory == ""), !u.busy)

	u.tuningCard("休眠时间", "鼠标静止达到设定时长后自动进入低功耗休眠", 764, 88, 488, 520)
	u.label("快捷时长", 788, 228, 440, 28, 14, 600, uiText, 0)
	u.tuningPresets("sleep", 788, 270, sleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, n int) { p.Sleep = n })
	u.line(788, 378, 1228, 378, 1, uiDivider)
	u.tuningCustomDuration("sleep", "秒", 0, p.Sleep, 788, 454, 48, true)
	u.label("输入 0 秒可关闭自动休眠", 788, 518, 440, 24, 13, 400, uiMuted, 0)
}

func lamzuTrajectoryStatus(d *hub.Device, supported bool) (string, uint32, uint32) {
	switch {
	case d == nil || d.Status == "离线" || d.IdentityStatus == hub.IdentityCached || d.IdentityStatus == hub.IdentityDisconnected:
		return "离线", uiMuted, uiSub
	case !supported:
		return "需定制固件", uiAmber, uiAmberBG
	case d.Applied != nil:
		switch d.Applied.Trajectory {
		case "smooth":
			return "已生效：顺滑", uiGreen, uiGreenBG
		case "stable":
			return "已生效：稳定", uiGreen, uiGreenBG
		}
	}
	return "尚未确认", uiMuted, uiSub
}

func (u *nativeUI) viewVaxeeParameters(p hub.Parameters) {
	u.tuningCard("追踪轨迹", "调节传感器微动滤波响应风格", 256, 244, 996, 364)
	for i, option := range vaxeeTrajectories {
		const y, w, h = 342, 466, 242
		x := 280 + i*(w+16)
		u.registerTrajectory(option.hitID, option.id, x, y, w, h, !u.busy)
		u.tuningLargeChoice(option, x, y, w, h, p.Trajectory == option.id, !u.busy)
	}
}

func (u *nativeUI) registerTrajectory(id, value string, x, y, w, h int, enabled bool) {
	if u.building && enabled {
		u.hit(id, x, y, w, h, func() {
			if value == "" || u.brand != "lamzu" || u.incaTrajectorySupported() {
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
	sleepPresets       = [...]tuningPreset{{"sleep:30", "30 秒", "30", 30}, {"sleep:60", "1 分钟", "60", 60}, {"sleep:300", "5 分钟", "300", 300}, {"sleep:600", "10 分钟", "600", 600}}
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
