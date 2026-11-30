package main

import (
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
	u.label(title, x+24, y+18, w-48, 32, 21, 600, uiText, 0)
	u.label(description, x+24, y+55, w-48, 24, 13, 400, uiMuted, 0)
}

func tuningStyle(selected bool) uiStyle {
	if selected {
		return uiSelected
	}
	return uiNormal
}

type pollOption struct {
	rate            int
	id, hz, latency string
}

var (
	poll125  = pollOption{125, "poll:125", "125 Hz", "8.0 ms"}
	poll1000 = pollOption{1000, "poll:1000", "1000 Hz", "1.0 ms"}
	poll2000 = pollOption{2000, "poll:2000", "2000 Hz", "0.5 ms"}
	poll4000 = pollOption{4000, "poll:4000", "4000 Hz", "0.25 ms"}
	poll8000 = pollOption{8000, "poll:8000", "8000 Hz", "0.125 ms"}
)

type lodText struct{ id, tick, label string }

var endgameLODText = func() [21]lodText {
	var text [21]lodText
	for _, values := range [][]int{endgameStandardLODOptions, endgameGlassLODOptions} {
		for _, n := range values {
			tick := strconv.FormatFloat(float64(n)/10, 'f', 1, 64)
			text[n] = lodText{"lod:tick:" + strconv.Itoa(n), tick, tick + " mm"}
		}
	}
	return text
}()

func (u *nativeUI) viewPerformance() {
	p := u.tuningParameters()
	type modeOption struct{ id, hitID, title, description string }
	modes := []modeOption{
		{"office", "mode:office", "办公模式", "适合日常使用"},
		{"speed", "mode:speed", "高速模式", "优先响应速度"},
		{"20000fps", "mode:20000fps", "20,000 FPS", "高帧率追踪"},
	}
	rates := []pollOption{poll1000, poll2000, poll4000, poll8000}
	switch u.brand {
	case "endgame":
		modes = []modeOption{
			{"standard", "mode:standard", "日常模式", "1000 Hz · 省电 1 分钟 · 深度休眠 2 分钟"},
			{"competitive", "mode:competitive", "竞技模式", "4000 Hz · 强制传感器最高帧数 · 深度休眠 3 分钟"},
		}
		rates = []pollOption{poll125, poll1000, poll2000, poll4000}
	case "vaxee":
		modes = []modeOption{
			{"standard", "mode:standard", "标准模式", "最高 1000 Hz"},
			{"competitive", "mode:competitive", "竞技模式", "支持最高 4000 Hz"},
		}
		rates = []pollOption{poll1000, poll2000, poll4000}
	}

	const modeY, modeOptionY, modeOptionH = 88, 164, 156
	u.card(256, modeY, 996, 258, 16)
	u.label("性能模式", 280, modeY+18, 275, 32, 21, 700, uiText, 0)
	modeHint := "选择与使用场景匹配的模式"
	if u.brand == "endgame" {
		modeHint = "竞技预设将同时调整传感器帧数、回报率和休眠"
	}
	u.label(modeHint, 585, modeY+18, 643, 32, 13, 400, uiMuted, dtRight)
	modeName := "未指定"
	w := (948 - 16*(len(modes)-1)) / len(modes)
	for i, m := range modes {
		x := 280 + i*(w+16)
		id := m.hitID
		selected := p.Mode == m.id
		if selected {
			modeName = m.title
		}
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
		fill, border := u.surface(id, selected, !u.busy)
		if selected && !u.down(id) && !u.busy {
			u.grad(x, modeOptionY, w, modeOptionH, 14, fill, uiSelectedBG)
			u.stroke(x, modeOptionY, w, modeOptionH, 14, 1, border)
		} else {
			u.round(x, modeOptionY, w, modeOptionH, 14, fill, border)
		}
		if selected {
			u.dot(x+w-27, 190, 11, uiAccent)
			u.icon("check", x+w-34, 183, 14, uiText)
		}
		u.label(m.title, x+18, 198, w-54, 36, 19, 600, uiText, 0)
		u.label(m.description, x+18, 250, w-36, 26, 13, 400, uiMuted, 0)
	}

	pollHint := "回报率越高，报告间隔越短；下方为理论报告间隔。"
	if u.brand == "vaxee" && p.Mode == "standard" {
		pollHint = "标准模式最高 1000 Hz；切换至竞技模式可使用更高回报率。"
	}
	const pollY, pollOptionY, pollOptionH = 370, 448, 124
	u.card(256, pollY, 996, 236, 16)
	u.label("回报率", 280, pollY+18, 250, 32, 21, 700, uiText, 0)
	u.label(pollHint, 542, pollY+18, 686, 32, 13, 400, uiMuted, dtRight)
	w = 948 / len(rates)
	u.round(280, pollOptionY-4, 948, pollOptionH+8, 14, uiInputBG, uiInputBorder)
	for i, option := range rates {
		x := 280 + i*w
		id, rate := option.id, option.rate
		selected := p.Poll == rate
		enabled := !u.busy && !(u.brand == "vaxee" && p.Mode == "standard" && rate > 1000)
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
		col := uiMuted
		switch {
		case selected && enabled && !u.down(id):
			top := uiAccentTop
			if u.hot(id) {
				top = uiAccentHover
			}
			u.grad(x+4, pollOptionY, w-8, pollOptionH, 12, top, uiAccentBottom)
			u.round(x+w/2-27, pollOptionY+pollOptionH-7, 54, 2, 1, 0x98C4FF, 0)
			col = uiText
		case enabled:
			fill, border := u.surface(id, selected, true)
			u.round(x+4, pollOptionY, w-8, pollOptionH, 12, fill, border)
		default:
			col = uiDim
		}
		u.mono(option.hz, x, pollOptionY+24, w, 31, 20, 700, col, dtCenter)
		u.mono(option.latency, x, pollOptionY+60, w, 35, 13, 400, col, dtCenter)
	}

	u.tuningSummary(p, modeName, 630)
}

func (u *nativeUI) tuningSummary(p hub.Parameters, modeName string, y int) {
	if u.building {
		u.text.tuningSummary = tuningSummaryText(u.brand, p, modeName)
		return
	}
	u.card(256, y, 996, 132, 16)
	u.label("当前配置", 280, y+18, 948, 32, 21, 600, uiText, 0)
	x := 280
	for _, text := range u.text.tuningSummary {
		w := u.labelWidth(text, uiSmall, 600) + 28
		u.chip(text, x, y+70, w, 32, uiText, uiSub)
		x += w + 10
	}
}

func tuningSummaryText(brand string, p hub.Parameters, modeName string) []string {
	if brand == "endgame" {
		return strings.Split(endgameSummary(p), " · ")
	}
	trajectory := "未指定"
	switch p.Trajectory {
	case "smooth":
		trajectory = "顺滑"
	case "stable":
		trajectory = "稳定"
	}
	text := []string{modeName, strconv.Itoa(p.Poll) + " Hz", "Motion Sync " + onOff(p.MotionSync), "轨迹 " + trajectory}
	if brand == "lamzu" {
		text = append(text, "休眠 "+strconv.Itoa(p.Sleep)+" 秒")
	}
	return text
}

func (u *nativeUI) viewParameters() {
	p := u.tuningParameters()
	u.tuningMotionSync(p.MotionSync)

	switch u.brand {
	case "endgame":
		u.viewEndgameParameters(p)
	case "lamzu":
		u.viewLamzuParameters(p)
	case "vaxee":
		u.card(764, 88, 488, 132, 16)
		u.label("追踪轨迹", 788, 101, 440, 32, 21, 600, uiText, 0)
		u.label("选择鼠标移动时的追踪表现。", 788, 134, 440, 24, 13, 400, uiMuted, 0)
		u.tuningTrajectory(p.Trajectory, "顺滑灵敏", "稳定易控", 788, 168, 34, true)
	}
}

func (u *nativeUI) tuningMotionSync(on bool) {
	const id = "motionSync"
	const y, h = 88, 132
	mid := y + h/2
	u.card(256, y, 488, h, 16)
	u.label("Motion Sync", 280, mid-31, 276, 32, 21, 600, uiText, 0)
	u.label("将传感器采样与报告时序同步。", 280, mid+7, 276, 24, 13, 400, uiMuted, 0)
	if u.building {
		if !u.busy {
			u.hit(id, 574, mid-22, 154, 44, func() {
				u.change(func() {
					p := u.parameters()
					p.MotionSync = !p.MotionSync
				})
			})
		}
		return
	}
	u.switchTrack(id, 582, mid-12, 46, 24, on, !u.busy)
	label, fg, bg := "已关闭", uiMuted, uiControl
	if on {
		label, fg, bg = "已开启", uiGreen, uiGreenBG
	}
	if u.busy {
		fg, bg = uiDim, uiInputBG
	}
	u.chip(label, 640, mid-13, 80, 26, fg, bg)
}

func (u *nativeUI) viewEndgameParameters(p hub.Parameters) {
	lodValues := u.endgameLODOptions()
	lodHint := "普通表面：可选 0.7–1.7 mm"
	if d := u.selectedDevice(); d != nil && d.GlassMode {
		lodHint = "Glass Mode：可选 1.0 / 2.0 mm"
	}
	u.tuningCard("LOD 静默高度", lodHint, 256, 240, 488, 320)
	lodIndex := slices.Index(lodValues, p.LOD)
	if u.building {
		u.text.lodTrigger = endgameLODLabel(p.LOD)
		if !u.busy {
			u.registerDropdown("lod", 280, 336, 440, 48, len(lodValues), lodIndex,
				func(i int) string { return endgameLODText[lodValues[i]].label },
				func(i int) { u.setLOD(lodValues[i]) })
		}
	}
	u.dropdown("lod", u.text.lodTrigger, 280, 336, 440, 48, !u.busy)
	u.tuningLODRuler(280, 408, 440, lodValues, lodIndex)

	powerEnabled := p.Poll == 1000
	powerHint := "仅 1000 Hz 可用 · 0–120 分钟，0 为关闭"
	hintColor, fieldColor := uiMuted, uiMuted
	if !powerEnabled {
		powerHint = "当前回报率非 1000 Hz，省电模式不可用"
		hintColor, fieldColor = uiAmber, uiDim
	}
	u.card(764, 88, 488, 224, 16)
	u.label("Power Saving 省电模式", 788, 106, 440, 32, 21, 600, uiText, 0)
	u.label(powerHint, 788, 143, 440, 24, 13, 400, hintColor, 0)
	u.tuningPresets("powerSaving", 788, 174, powerSavingPresets[:], p.PowerSaving, powerEnabled && !u.busy, func(p *hub.Parameters, n int) {
		p.PowerSaving = n
	})
	u.label("自定义（分钟）", 788, 220, 440, 22, 12, 400, fieldColor, 0)
	u.input("powerSaving", u.tuningInput(0, p.PowerSaving), 788, 244, 356, 44, powerEnabled)
	u.label("分钟", 1158, 244, 70, 44, 13, 400, fieldColor, 0)

	u.tuningCard("Deep Sleep 深度休眠", "0–120 分钟，0 为关闭", 764, 332, 488, 228)
	u.tuningPresets("deepSleep", 788, 420, deepSleepPresets[:], p.DeepSleep, !u.busy, func(p *hub.Parameters, n int) { p.DeepSleep = n })
	u.label("自定义（分钟）", 788, 467, 440, 22, 12, 400, uiMuted, 0)
	u.input("deepSleep", u.tuningInput(1, p.DeepSleep), 788, 492, 356, 44, true)
	u.label("分钟", 1158, 492, 70, 44, 13, 400, uiMuted, 0)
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

func (u *nativeUI) tuningLODRuler(x, y, w int, values []int, selected int) {
	const inset = 30
	tickX := func(i int) int { return x + inset + i*(w-2*inset)/(len(values)-1) }
	railY := y + 36
	u.round(x, y, w, 116, 12, uiInputBG, uiInputBorder)
	u.rectFill(tickX(0), railY, tickX(len(values)-1)-tickX(0), 2, uiControlBorder)
	left := x
	for i, value := range values {
		at := tickX(i)
		text := endgameLODText[value]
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
	u.label("点击刻度可直接切换", x+12, y+84, w-24, 24, 12, 400, uiMuted, dtCenter)
}

func (u *nativeUI) viewLamzuParameters(p hub.Parameters) {
	supported := u.incaTrajectorySupported()
	hint := "已确认 TR/v1 固件能力。"
	if !supported {
		hint = "需连接支持 TR/v1 轨迹切换的固件设备。"
	}
	u.tuningCard("追踪轨迹", hint, 256, 240, 488, 320)
	u.tuningTrajectory(p.Trajectory, "顺滑轨迹", "稳定轨迹", 280, 340, 50, supported)
	configured := "配置：未指定（保留设备当前设置）"
	switch p.Trajectory {
	case "smooth":
		configured = "配置：顺滑轨迹"
	case "stable":
		configured = "配置：稳定轨迹"
	}
	applied := "已应用：尚未确认"
	if d := u.selectedDevice(); d == nil || d.Status == "离线" || d.IdentityStatus == hub.IdentityCached || d.IdentityStatus == hub.IdentityDisconnected {
		applied = "已应用：离线"
	} else if supported && d.Applied != nil {
		switch d.Applied.Trajectory {
		case "smooth":
			applied = "已应用：顺滑轨迹"
		case "stable":
			applied = "已应用：稳定轨迹"
		}
	}
	u.line(280, 413, 720, 413, 1, uiDivider)
	u.label(configured, 280, 434, 440, 28, 13, 400, uiText, 0)
	u.label(applied, 280, 471, 440, 28, 13, 400, uiMuted, 0)

	u.tuningCard("休眠时间", "设置鼠标闲置多久后进入休眠。", 764, 88, 488, 472)
	u.label("休眠预设", 788, 189, 440, 28, 14, 600, uiText, 0)
	u.tuningPresets("sleep", 788, 229, sleepPresets[:], p.Sleep, !u.busy, func(p *hub.Parameters, n int) { p.Sleep = n })
	u.line(788, 309, 1228, 309, 1, uiDivider)
	u.label("自定义（秒）", 788, 337, 440, 28, 14, 600, uiText, 0)
	u.input("sleep", u.tuningInput(0, p.Sleep), 788, 381, 356, 48, true)
	u.label("秒", 1158, 381, 70, 48, 13, 400, uiMuted, 0)
	u.label("范围：0–65535 秒", 788, 448, 440, 26, 13, 400, uiMuted, 0)
}

func (u *nativeUI) tuningTrajectory(current, smoothLabel, stableLabel string, x, y, h int, enabled bool) {
	enabled = enabled && !u.busy
	for i, option := range [...]struct{ id, value, label string }{
		{"trajectory:smooth", "smooth", smoothLabel}, {"trajectory:stable", "stable", stableLabel},
	} {
		left := x + i*226
		if u.building && enabled {
			u.hit(option.id, left, y, 214, h, func() {
				if u.brand != "lamzu" || u.incaTrajectorySupported() {
					u.change(func() { u.parameters().Trajectory = option.value })
				}
			})
		}
		u.button(option.id, option.label, "", left, y, 214, h, tuningStyle(current == option.value), enabled)
	}
}

type tuningPreset struct {
	id, label, text string
	value           int
}

var (
	powerSavingPresets = [...]tuningPreset{{"powerSaving:0", "关闭", "0", 0}, {"powerSaving:1", "1 分钟", "1", 1}}
	deepSleepPresets   = [...]tuningPreset{{"deepSleep:0", "关闭", "0", 0}, {"deepSleep:2", "2 分钟", "2", 2}, {"deepSleep:3", "3 分钟", "3", 3}}
	sleepPresets       = [...]tuningPreset{{"sleep:30", "30 秒", "30", 30}, {"sleep:60", "60 秒", "60", 60}, {"sleep:300", "300 秒", "300", 300}, {"sleep:600", "600 秒", "600", 600}}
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
