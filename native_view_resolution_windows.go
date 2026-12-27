package main

import (
	"slices"

	"mousehub/internal/hub"
)

type uiResolutionText struct {
	program, global, brand, device, final, reason string
	canChoose, listed                             bool
}

func (u *nativeUI) buildResolution(d hub.Device) {
	t := &u.text.resolution
	proc := hub.NormalizeProcess(u.state.Foreground)
	current := "当前窗口"
	if proc != "" && proc != "mousehub.exe" {
		current = proc + "（当前窗口）"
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
		u.registerDropdown("source:program", 788, 424, 440, 42, len(choices), index,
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
		return ""
	}
	t.global, t.brand, t.final = name(r.Global), name(r.Brand), name(r.ProfileID)
	t.reason = [...]string{"默认配置", "所有设备共用", brandSettings, deviceSettings}[r.Reason]
	// The winning scope is already named beside the preview result.
	switch r.Reason {
	case hub.SourceGlobal:
		t.global = ""
	case hub.SourceBrand:
		t.brand = ""
	}
	t.listed = seen[proc]
	if !t.listed {
		u.hit("source:manage", 788, 708, 440, 42, func() { u.navigate("profiles") })
		return
	}
	fallback := "使用默认配置"
	if r.Brand != "" {
		fallback = "跟随同品牌设置"
	} else if r.Global != "" {
		fallback = "跟随所有设备"
	}
	t.device = fallback
	if r.Device != "" {
		t.device = name(r.Device)
	}
	if !u.busy {
		profiles := u.config.Profiles
		active := 0
		for i, p := range profiles {
			if p.ID == r.Device {
				active = i + 1
			}
		}
		u.registerDropdown("source:device", 922, 708, 306, 42, len(profiles)+1, active,
			func(i int) string {
				if i == 0 {
					return fallback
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
	u.label("自动切换预览", 788, 334, 250, 34, 21, uiBold, uiText, 0)
	if !u.config.AutoEnabled {
		u.chip("已暂停", 1140, 337, 88, 28, uiAmber, uiAmberBG)
	}
	u.label("游戏或程序", 788, 390, 440, 26, 14, 500, uiMuted, 0)
	if t.canChoose {
		u.dropdown("source:program", t.program, 788, 424, 440, 42, true)
	} else {
		u.label(t.program, 788, 424, 440, 42, 16, 600, uiText, 0)
	}

	y := 490
	for _, row := range [...]struct{ scope, profile string }{
		{"所有设备", t.global}, {brandDisplayName(d.Brand), t.brand},
	} {
		if row.profile != "" {
			u.label(row.scope, 788, y, 160, 32, 14, 500, uiMuted, 0)
			u.label(row.profile, 956, y, 272, 32, 14, 600, uiText, dtRight)
			y += 40
		}
	}
	y = (y + 660 - 74) / 2
	u.round(788, y, 440, 74, 12, uiSub, uiBorder)
	u.label(t.reason, 804, y, 128, 74, 14, 500, uiMuted, 0)
	u.label(t.final, 936, y, 276, 74, 19, uiBold, uiAccentHover, dtRight)
	u.line(788, 676, 1228, 676, 1, uiDivider)
	if t.listed {
		u.label("此设备的配置", 788, 708, 128, 42, 14, 500, uiText, 0)
		u.dropdown("source:device", t.device, 922, 708, 306, 42, !u.busy)
	} else {
		u.button("source:manage", "管理程序绑定", "", 788, 708, 440, 42, uiNormal, true)
	}
}
