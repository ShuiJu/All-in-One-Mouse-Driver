package main

import (
	"errors"
	"strconv"
	"strings"

	"mousehub/internal/hub"
	"mousehub/internal/moondrop"
)

const maxMicGain = moondrop.MaxMicGain

var errMicGainRange = errors.New("麦克风数字增益需在 0–15 dB 之间")

var headsetModes = [...]tuningMode{
	{hitID: "micENC:off", title: "原声拾音"},
	{hitID: "micENC:on", title: "双麦降噪"},
}

var headsetGainPresets = [...]int{0, 5, 10, 15}

type headsetGainText struct{ input, label, presetID, tickID, custom, summary string }

var headsetGains = func() [maxMicGain + 1]headsetGainText {
	var values [maxMicGain + 1]headsetGainText
	for n := range values {
		input := strconv.Itoa(n)
		label := input + " dB"
		if n != 0 {
			label = "+" + label
		}
		values[n].input, values[n].label = input, label
		values[n].presetID, values[n].tickID = "micGain:"+input, "micGain:tick:"+input
		values[n].custom, values[n].summary = "自定义 "+label, "数字增益 "+label
	}
	return values
}()

type uiHeadsetSceneText struct {
	firmware, observed string
	gainChanged        bool
	gain               int
	gainOn, invalid    bool
}

type headsetProtocol struct {
	online, enc, gain bool
	encHint, gainHint string
}

func headsetCapabilities(d *hub.Device) headsetProtocol {
	c := headsetProtocol{encHint: "需固件 1.5.0+", gainHint: "需固件 1.5.0+"}
	if !deviceOnline(d) {
		return c
	}
	if d.Firmware == "" {
		c.encHint, c.gainHint = "请刷新设备", "请刷新设备"
	} else if d.MousePID == moondrop.GM01ProPID || strings.HasSuffix(d.Name, "GM01 Pro") || strings.HasSuffix(d.MouseModel, "GM01 Pro") {
		c.encHint, c.gainHint = "需固件 1.5.3+", "需固件 1.5.8+"
	}
	c.online, c.enc, c.gain = true, d.MicENCSupported, d.MicGainSupported
	return c
}

func (c headsetProtocol) canSetENC() bool  { return !c.online || c.enc }
func (c headsetProtocol) canSetGain() bool { return !c.online || c.gain }

func headsetSummary(p hub.Parameters) [2]string {
	enc := headsetModes[0].title
	if p.MicENC {
		enc = headsetModes[1].title
	}
	gain := "数字增益 关闭"
	if p.MicGainEnabled {
		gain = headsetGains[p.MicGain].summary
	}
	return [2]string{enc, gain}
}

func (u *nativeUI) viewHeadsetPerformance(p hub.Parameters) {
	c := headsetCapabilities(u.selectedDevice())
	u.card(256, 88, 996, 248, 16)
	u.label("拾音模式", 280, 106, 420, 32, 21, uiBold, uiText, 0)
	if !c.canSetENC() {
		u.chip(c.encHint, 1068, 108, 160, 28, uiAmber, uiAmberBG)
	}
	for i, m := range headsetModes {
		const y, w, h = 164, 466, 144
		x := 280 + i*482
		enc := i != 0
		enabled := c.canSetENC() && !u.busy
		if u.building && enabled {
			u.hit(m.hitID, x, y, w, h, func() {
				u.change(func() { u.parameters().MicENC = enc })
			})
		}
		u.tuningLargeChoice(m, x, y, w, h, p.MicENC == enc, enabled)
	}

	u.card(256, 360, 996, 248, 16)
	u.label("麦克风增益", 280, 378, 420, 32, 21, uiBold, uiText, 0)
	if !c.canSetGain() {
		u.chip(c.gainHint, 1068, 380, 160, 28, uiAmber, uiAmberBG)
	} else if p.MicGainEnabled && !isHeadsetGainPreset(p.MicGain) {
		u.chip(headsetGains[p.MicGain].custom, 1068, 380, 160, 28, uiAccentHover, uiSelectedBG)
	}
	const slotX, slotW, y, h = 280, 948, 440, 136
	const cellW = slotW / (1 + len(headsetGainPresets))
	const x, w = slotX + 4, cellW - 8
	u.round(slotX, y-4, slotW, h+8, 14, uiInputBG, uiInputBorder)
	enabled := c.canSetGain() && !u.busy
	const off = "micGain:off"
	if u.building && enabled {
		u.hit(off, x, y, w, h, func() {
			u.change(func() { u.parameters().MicGainEnabled = false })
		})
	}
	u.headsetGainOption(off, "关闭", x, y, w, h, !p.MicGainEnabled, enabled)
	for i, n := range headsetGainPresets {
		item := headsetGains[n]
		optionX := x + (i+1)*cellW
		if u.building && enabled {
			u.hit(item.presetID, optionX, y, w, h, func() { u.setHeadsetGain(n, true) })
		}
		u.headsetGainOption(item.presetID, item.label, optionX, y, w, h, p.MicGainEnabled && p.MicGain == n, enabled)
	}
	u.tuningSummary(p)
}

func isHeadsetGainPreset(gain int) bool {
	for _, n := range headsetGainPresets {
		if n == gain {
			return true
		}
	}
	return false
}

func (u *nativeUI) setHeadsetGain(n int, enableZero bool) {
	// Explicit selections replace the active text, including an invalid value.
	u.setInput("micGain", headsetGains[n].input)
	u.change(func() {
		p := u.parameters()
		p.MicGain = n
		if n > 0 || enableZero {
			p.MicGainEnabled = true
		}
	})
}

func (u *nativeUI) headsetGainOption(id, label string, x, y, w, h int, selected, enabled bool) {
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
		u.round(x+w/2-27, y+h-7, 54, 2, 1, 0x98C4FF, 0)
	default:
		fill, border := u.surface(id, selected, true)
		u.round(x, y, w, h, 12, fill, border)
	}
	u.label(label, x, y, w, h, 21, uiBold, col, dtCenter)
}

func (u *nativeUI) headsetGainPreset(x, y, w, h, n int, selected, enabled bool) {
	item := headsetGains[n]
	if u.building && enabled {
		u.hit(item.presetID, x, y, w, h, func() { u.setHeadsetGain(n, true) })
	}
	u.button(item.presetID, item.label, "", x, y, w, h, tuningStyle(selected), enabled)
}

func applyMicGainEdit(p *hub.Parameters, raw string) bool {
	if strings.HasPrefix(raw, "+") {
		raw = raw[1:]
	}
	if raw == "" {
		return false
	}
	n := 0
	for i := range len(raw) {
		if raw[i] < '0' || raw[i] > '9' {
			return false
		}
		n = n*10 + int(raw[i]-'0')
		if n > maxMicGain {
			return false
		}
	}
	// An untouched value must not re-enable gain after an explicit switch-off.
	if n != p.MicGain {
		p.MicGain = n
		if n > 0 {
			p.MicGainEnabled = true
		}
	}
	return true
}

func (u *nativeUI) previewHeadsetGain(p hub.Parameters, enabled bool) {
	text := &u.text.headset
	text.invalid = false
	if enabled {
		key := uiEditKey{"micGain", u.editContext("micGain")}
		raw, ok := u.parkedEdits[key]
		if !ok {
			if e := u.findEdit(key.key); e != nil && e.context == key.uiEditContext && e.model == headsetGains[p.MicGain].input {
				raw, ok = e.text, true
			}
		}
		if ok {
			text.invalid = !applyMicGainEdit(&p, strings.TrimSpace(raw))
		}
	}
	text.gain, text.gainOn = p.MicGain, p.MicGainEnabled
	if u.building {
		d := u.tuningDevice()
		if d.HasObservation() && d.MicGainSupported && !u.state.Conflicts[d.Brand] {
			actual := "关闭"
			if d.Applied.MicGainEnabled && d.Applied.MicGain >= 0 && d.Applied.MicGain <= maxMicGain {
				actual = headsetGains[d.Applied.MicGain].label
			}
			text.observed = "耳机当前增益：" + actual
		}
	}
	base := u.tuningParameters()
	text.gainChanged = p.MicGain != base.MicGain || p.MicGainEnabled != base.MicGainEnabled
}

// A keystroke that does not change the dirty header only updates cached labels
// and selected values; it does not rebuild the hit tree or move the EDIT caret.
func (u *nativeUI) updateHeadsetGainPreview() {
	p := u.tuningParameters()
	u.previewHeadsetGain(p, headsetCapabilities(u.selectedDevice()).canSetGain())
	p.MicGain, p.MicGainEnabled = u.text.headset.gain, u.text.headset.gainOn
	for i := range u.dropdowns {
		if u.dropdowns[i].id == "micGain" {
			u.dropdowns[i].current = p.MicGain
			break
		}
	}
	summary := headsetSummary(p)
	copy(u.text.tuningSummary, summary[:])
}

func (u *nativeUI) viewHeadsetParameters(p hub.Parameters) {
	d := u.selectedDevice()
	c := headsetCapabilities(d)
	if u.building {
		u.previewHeadsetGain(p, c.canSetGain())
		u.text.headset.firmware = "未连接"
		if c.online {
			u.text.headset.firmware = "未知"
			if d.Firmware != "" {
				u.text.headset.firmware = "v" + d.Firmware
			}
		}
	}
	input := headsetGains[p.MicGain].input
	p.MicGain, p.MicGainEnabled = u.text.headset.gain, u.text.headset.gainOn
	enabled := c.canSetGain() && !u.busy
	u.headsetGainSwitch(p.MicGainEnabled, enabled)
	u.card(256, 240, 488, 368, 16)
	u.label("麦克风增益", 280, 264, 240, 32, 21, uiBold, uiText, 0)
	if u.building && enabled {
		u.registerDropdown("micGain", valueX, valueY, valueW, valueH, len(headsetGains), p.MicGain,
			func(n int) string { return headsetGains[n].label }, func(n int) { u.setHeadsetGain(n, true) })
	}
	u.dropdown("micGain", headsetGains[p.MicGain].label, valueX, valueY, valueW, valueH, enabled)
	u.headsetGainRuler(280, 408, 440, p.MicGain, p.MicGainEnabled, enabled)
	if u.text.headset.observed != "" && d != nil && d.Applied != nil && (p.MicGainEnabled != d.Applied.MicGainEnabled || p.MicGainEnabled && p.MicGain != d.Applied.MicGain) {
		u.label(u.text.headset.observed, 280, 522, 440, 28, 13, 500, uiMuted, dtCenter)
	}

	u.card(764, 88, 488, 210, 16)
	u.label("自定义增益", 788, 106, 148, 42, 21, uiBold, uiText, 0)
	u.input("micGain", input, 950, 106, 212, 42, c.canSetGain())
	u.label("dB", 1174, 106, 54, 42, 14, 600, uiMuted, 0)
	u.label("快捷档位", 788, 164, 440, 28, 14, 600, uiText, 0)
	for i, n := range headsetGainPresets {
		u.headsetGainPreset(788+i*113, 200, 101, 46, n, p.MicGainEnabled && p.MicGain == n, enabled)
	}
	if !c.canSetGain() {
		u.chip(c.gainHint, 788, 256, 160, 26, uiAmber, uiAmberBG)
	} else if u.text.headset.invalid {
		u.label(errMicGainRange.Error(), 788, 256, 440, 26, 13, 400, uiRed, 0)
	}

	u.headsetProtocolCard(c)
	u.tuningSummary(p)
}

func (u *nativeUI) headsetGainSwitch(on, enabled bool) {
	const id = "micGain:toggle"
	u.card(256, 88, 488, 132, 16)
	u.label("数字增益", 280, 88, 160, 132, 21, uiBold, uiText, 0)
	if u.building && enabled {
		u.hit(id, 666, 132, 62, 44, func() {
			u.change(func() {
				p := u.parameters()
				p.MicGainEnabled = !p.MicGainEnabled
			})
		})
	}
	u.switchTrack(id, 674, 142, 46, 24, on, enabled)
}

func (u *nativeUI) headsetGainRuler(x, y, w, selected int, on, enabled bool) {
	const inset = 24
	const h = 96
	at := func(n int) int { return x + inset + n*(w-2*inset)/maxMicGain }
	rail := y + 36
	u.round(x, y, w, h, 12, uiInputBG, uiInputBorder)
	u.rectFill(at(0), rail, at(maxMicGain)-at(0), 2, uiControlBorder)
	left := x
	for n, item := range headsetGains {
		px := at(n)
		if u.building {
			if enabled {
				right := x + w
				if n < maxMicGain {
					right = (px + at(n+1) + 1) / 2
				}
				u.hit(item.tickID, left, y+12, right-left, 72, func() { u.setHeadsetGain(n, false) })
				left = right
			}
			continue
		}
		col := uiMuted
		switch {
		case !enabled:
			col = uiDim
		case u.hot(item.tickID):
			col = uiAccentHover
		case n == selected && on:
			col = uiAccent
		}
		if enabled && u.hot(item.tickID) {
			u.dot(px, rail+1, 11, uiSelectedBG)
			u.dot(px, rail+1, 6, col)
		} else if n == selected {
			u.dot(px, rail+1, 6, col)
		} else {
			u.rectFill(px, rail-4, 1, 10, uiDim)
		}
		u.mono(item.input, px-13, y+50, 26, 22, 12, 400, col, dtCenter)
	}
}

func (u *nativeUI) headsetProtocolCard(c headsetProtocol) {
	u.card(764, 318, 488, 290, 16)
	u.label("耳机功能", 788, 336, 440, 32, 21, uiBold, uiText, 0)
	u.label("固件版本", 788, 390, 240, 32, 14, 600, uiText, 0)
	u.chip(u.text.headset.firmware, 1068, 390, 160, 32, uiMuted, uiSub)
	u.line(788, 436, 1228, 436, 1, uiDivider)
	u.headsetProtocolRow(452, "双麦降噪", c.online, c.enc, "支持", c.encHint)
	u.line(788, 502, 1228, 502, 1, uiDivider)
	u.headsetProtocolRow(518, "数字增益", c.online, c.gain, "0–15 dB", c.gainHint)
}

func (u *nativeUI) headsetProtocolRow(y int, title string, online, supported bool, supportText, hint string) {
	u.label(title, 788, y, 250, 32, 14, 600, uiText, 0)
	switch {
	case !online:
		u.chip("未连接", 1068, y, 160, 32, uiMuted, uiSub)
	case supported:
		u.chip(supportText, 1068, y, 160, 32, uiGreen, uiGreenBG)
	default:
		u.chip(hint, 1068, y, 160, 32, uiAmber, uiAmberBG)
	}
}
