package main

import (
	"fmt"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

type uiPrompt struct {
	title, accept  string
	lines          []string
	page           int
	pages          string
	target         uiEditContext
	action         func()
	restoreOptical bool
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
	if p.restoreOptical {
		const id = "optical:restore"
		if u.building {
			u.hit(id, 310, 501, 180, 42, func() {
				u.prompt = nil
				u.change(func() {
					o := &u.parameters().RapooOptical
					*o = hub.EffectiveOptical(*o)
					o.KeyScanHz, o.DisableReleaseFloor = 1000, false
				})
			})
		}
		u.button(id, "恢复原厂默认", "", 310, 501, 180, 42, uiNormal, true)
	}
	u.button("prompt:cancel", "取消", "", 696, 501, 108, 42, uiNormal, true)
	u.button("prompt:accept", p.accept, "", 816, 501, 154, 42, uiPrimary, true)
}

func opticalValues(o rapoo.OpticalSettings) (scan, delay string) {
	scan, delay = "沿用鼠标设置", "沿用鼠标设置"
	if o.KeyScanHz != 0 {
		scan = fmt.Sprintf("%d Hz", o.KeyScanHz)
	}
	if o.ReleaseDebounceMS != 0 {
		delay = fmt.Sprintf("%d ms", o.ReleaseDebounceMS)
	}
	return scan, delay
}

func opticalDescription(o rapoo.OpticalSettings) string {
	o = hub.EffectiveOptical(o)
	scan, delay := opticalValues(o)
	return "按键扫描率 " + scan + "　　松开延迟 " + delay + "　　允许低于 8 ms：" + onOff(o.DisableReleaseFloor)
}

const opticalRetention = "关闭后，鼠标仍会保留已应用的光微动设置。"
const opticalRestore = "如需还原，请先恢复原厂默认，保存并应用后再关闭。"

func (u *nativeUI) confirmOptical() {
	if u.busy || !u.validEdits() {
		return
	}
	d := u.tuningDevice()
	if d.ID == "" || d.Brand != "rapoo" || !rapoo.SupportsOpticalMod(d.MousePID) {
		return
	}
	if u.config.OpticalModEnabled(d) {
		u.prompt = &uiPrompt{
			title: "关闭光微动改装设置？", accept: "直接关闭",
			lines: []string{opticalRetention, opticalRestore}, target: u.editContext(""),
			restoreOptical: true,
			action:         func() { u.change(func() { delete(u.config.DeviceOpticalMod, d.ID) }) },
		}
		u.layout()
		return
	}
	p := u.profile()
	opt := hub.EffectiveOptical(p.ForDevice(d).RapooOptical)
	lines := []string{"仅限已换装光微动小板的鼠标。此开关对这台鼠标的所有配置生效。", "正在编辑：" + p.Name, opticalDescription(opt)}
	if u.config.AutoEnabled {
		_, id := u.config.Target(d, u.state.Foreground)
		if target, ok := u.config.Find(id); ok && id != p.ID {
			lines = append(lines, "自动切换将使用："+target.Name, opticalDescription(target.ForDevice(d).RapooOptical))
		}
	}
	u.ask("启用光微动改装设置？", "确认启用", lines, func() {
		u.change(func() {
			if u.config.DeviceOpticalMod == nil {
				u.config.DeviceOpticalMod = map[string]bool{}
			}
			u.config.DeviceOpticalMod[d.ID] = true
			u.parameters().RapooOptical = opt
		})
	})
}
