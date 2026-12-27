package main

import (
	"slices"

	"mousehub/internal/hub"
)

type uiResolutionText struct {
	program, global, brand, device, final, reason, hint string
	preview, canChoose, canBind                         bool
}

func (u *nativeUI) buildResolution(d hub.Device) {
	t := &u.text.resolution
	proc := hub.NormalizeProcess(u.state.Foreground)
	current := "当前程序 · " + proc
	if proc == "" {
		current = "未识别当前程序"
	}
	choices := []string{current}
	seen := map[string]bool{}
	index := 0
	for _, b := range u.config.Bindings {
		if seen[b.Process] {
			continue
		}
		seen[b.Process] = true
		if b.Process == u.previewProgram {
			index = len(choices)
		}
		choices = append(choices, b.Process)
	}
	if index > 0 {
		proc = choices[index]
	} else {
		u.previewProgram = ""
	}
	t.program, t.canChoose = choices[index], len(choices) > 1
	if t.canChoose {
		u.registerDropdown("source:program", 788, 392, 440, 40, len(choices), index,
			func(i int) string { return choices[i] }, func(i int) {
				u.previewProgram = ""
				if i > 0 {
					u.previewProgram = choices[i]
				}
				u.layout()
			})
	}
	r := u.config.ResolveExplain(d, proc)
	name := func(id string) string {
		if p, ok := u.config.Find(id); ok {
			return p.Name
		}
		return "未绑定"
	}
	t.global, t.brand, t.final = name(r.Global), name(r.Brand), name(r.ProfileID)
	t.reason = [...]string{"默认配置", "全局绑定", "品牌覆盖", "设备覆盖"}[r.Reason]
	t.preview = index > 0 || !u.config.AutoEnabled || u.dirty
	t.hint = "切换预览程序不会更改设备设置"
	if !u.config.AutoEnabled {
		t.hint = "自动切换已暂停，仅预览匹配结果"
	} else if u.dirty {
		t.hint = "正在预览草稿，保存后生效"
	}
	t.device = "沿用上级设置"
	t.canBind = seen[proc] && !u.busy
	if !seen[proc] {
		t.device = "请先添加程序"
	} else if r.Device != "" {
		t.device = name(r.Device)
	}
	if t.canBind {
		profiles := u.config.Profiles
		active := 0
		for i, p := range profiles {
			if p.ID == r.Device {
				active = i + 1
			}
		}
		u.registerDropdown("source:device", 922, 553, 306, 40, len(profiles)+1, active,
			func(i int) string {
				if i == 0 {
					return "沿用上级设置"
				}
				return profiles[i-1].Name
			}, func(i int) {
				if u.busy || !u.validEdits() {
					return
				}
				if i == 0 {
					u.config.Bindings = slices.DeleteFunc(u.config.Bindings, func(b hub.Binding) bool {
						return b.Process == proc && b.Brand == d.Brand && b.DeviceID == d.ID
					})
				} else if err := u.config.BindDevice(proc, d, profiles[i-1].ID); err != nil {
					u.fail(err)
					return
				}
				u.dirty = len(u.parkedEdits) > 0 || !equalDraft(u.config, u.state.Config)
				u.note, u.noteError = "", false
				u.layout()
			})
	}
}

func (u *nativeUI) resolutionCard(d *hub.Device) {
	if u.building {
		u.buildResolution(*d)
		return
	}
	t := &u.text.resolution
	u.card(764, 314, 488, 462, 16)
	u.label("生效来源", 788, 334, 250, 34, 21, uiBold, uiText, 0)
	if t.preview {
		u.chip("预览", 1156, 337, 72, 28, uiAccentHover, uiSelectedBG)
	}
	u.dropdown("source:program", t.program, 788, 392, 440, 40, t.canChoose)
	u.label("全局绑定", 788, 451, 120, 36, 14, 500, uiMuted, 0)
	u.label(t.global, 922, 451, 306, 36, 14, 600, uiText, dtRight)
	u.label("品牌覆盖", 788, 499, 120, 36, 14, 500, uiMuted, 0)
	u.label(t.brand, 922, 499, 306, 36, 14, 600, uiText, dtRight)
	u.label("设备覆盖", 788, 555, 120, 36, 14, 500, uiMuted, 0)
	u.dropdown("source:device", t.device, 922, 553, 306, 40, t.canBind)
	u.line(788, 620, 1228, 620, 1, uiDivider)
	u.label("最终匹配", 788, 638, 128, 26, 13, 500, uiMuted, 0)
	u.label(t.final, 788, 668, 318, 34, 19, uiBold, uiText, 0)
	u.chip(t.reason, 1116, 671, 112, 28, uiAccentHover, uiSelectedBG)
	u.label(t.hint, 788, 718, 440, 26, 13, 500, uiMuted, 0)
}
