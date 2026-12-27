package main

import (
	"fmt"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

type uiPrompt struct {
	title, accept string
	lines         []string
	page          int
	pages         string
	target        uiEditContext
	action        func()
}

func (u *nativeUI) ask(title, accept string, lines []string, action func()) {
	u.prompt = &uiPrompt{title: title, accept: accept, lines: lines, action: action, target: u.editContext("")}
	u.layout()
}

func (u *nativeUI) dismissPrompt() {
	u.prompt = nil
	u.layout()
}

func (u *nativeUI) paintPrompt() {
	p := u.prompt
	if u.building {
		// Keep the underlying edit models, but expose only the prompt actions.
		u.hits = u.hits[:0]
		u.dropdowns = u.dropdowns[:0]
		u.hit("prompt:cancel", 696, 501, 108, 42, u.dismissPrompt)
		u.hit("prompt:accept", 816, 501, 154, 42, func() {
			u.prompt = nil
			p.action()
		})
	}
	u.rectFill(0, 0, uiWidth, uiHeight, uiBG)
	u.card(278, 226, 724, 348, 18)
	u.label(p.title, 310, 250, 640, 38, 22, uiBold, uiText, 0)
	const size = 5
	page := u.profilePager("prompt:prev", "prompt:next", &p.page, &p.pages, len(p.lines), size, 310, 506)
	for i, line := range p.lines[page*size : min(len(p.lines), (page+1)*size)] {
		u.label(line, 310, 300+i*34, 660, 32, 14, 500, uiMuted, 0)
	}
	u.button("prompt:cancel", "取消", "", 696, 501, 108, 42, uiNormal, true)
	u.button("prompt:accept", p.accept, "", 816, 501, 154, 42, uiPrimary, true)
}

func opticalDescription(o rapoo.OpticalSettings) string {
	o = hub.EffectiveOptical(o)
	scan, delay := "沿用设备", "沿用设备"
	if o.KeyScanHz != 0 {
		scan = fmt.Sprintf("%d Hz", o.KeyScanHz)
	}
	if o.ReleaseDebounceMS != 0 {
		delay = fmt.Sprintf("%d ms", o.ReleaseDebounceMS)
	}
	return "按键扫描 " + scan + "　·　8 ms 释放下限" + onOff(!o.DisableReleaseFloor) + "　·　释放去抖 " + delay
}

const opticalRetention = "关闭管理后，已写入的固件设置仍会保留。"
const opticalRestore = "如需还原，请在“按键触发”中选择“恢复原厂默认”，保存并应用后再关闭。"

func (u *nativeUI) confirmOptical() {
	if u.busy || !u.validEdits() {
		return
	}
	d := u.tuningDevice()
	if d.ID == "" || d.Brand != "rapoo" || !rapoo.SupportsOpticalMod(d.MousePID) {
		return
	}
	if u.config.OpticalModEnabled(d) {
		u.ask("关闭光微动管理？", "确认关闭", []string{opticalRetention, opticalRestore}, func() {
			u.change(func() { delete(u.config.DeviceOpticalMod, d.ID) })
		})
		return
	}
	p := u.profile()
	opt := hub.EffectiveOptical(p.ForDevice(d).RapooOptical)
	lines := []string{"仅适用于已换装光微动小板的设备。保存后，本设备的所有配置均启用管理。", "编辑配置 · " + p.Name, opticalDescription(opt)}
	if u.config.AutoEnabled {
		_, id := u.config.Target(d, u.state.Foreground)
		if target, ok := u.config.Find(id); ok && id != p.ID {
			lines = append(lines, "当前自动切换目标 · "+target.Name, opticalDescription(target.ForDevice(d).RapooOptical))
		}
	}
	u.ask("启用光微动管理？", "确认启用", lines, func() {
		u.change(func() {
			if u.config.DeviceOpticalMod == nil {
				u.config.DeviceOpticalMod = map[string]bool{}
			}
			u.config.DeviceOpticalMod[d.ID] = true
			u.parameters().RapooOptical = opt
		})
	})
}
