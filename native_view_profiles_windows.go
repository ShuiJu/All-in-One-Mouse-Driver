package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"mousehub/internal/hub"
)

func (u *nativeUI) viewProfiles() {
	// A configuration import can remove the edited profile. Resolve the display
	// selection without changing configuration or retained UI state while painting.
	current, found := u.config.Find(u.editingProfile)
	if !found {
		current, found = u.config.Find(u.config.Active)
	}
	profileCount := len(u.config.Profiles)
	programCount := len(u.config.Bindings)

	u.card(256, 82, 996, 322, 16)
	u.label("我的配置", 276, 99, 130, 36, 24, 700, uiText, 0)
	u.chip(fmt.Sprintf("%d 份配置", profileCount), 406, 107, 82, 22, uiMuted, uiSub)
	const autoID = "profiles-auto"
	const autoX, autoY, autoW, autoH = 692, 99, 222, 36
	const switchW, switchH, switchGap = 38, 20, 10
	autoOn, autoEnabled := u.config.AutoEnabled, !u.busy
	if u.building {
		if autoEnabled {
			u.hit(autoID, autoX, autoY, autoW, autoH, func() {
				u.commitProfileEdit(func() { u.config.AutoEnabled = !u.config.AutoEnabled })
			})
		}
	} else {
		autoLabel, fg := "自动切换：已暂停", uiMuted
		if autoOn {
			autoLabel, fg = "自动切换：已开启", uiGreen
		}
		if !autoEnabled {
			fg = uiDim
		}
		textW := min(autoW-switchW-switchGap-24, u.labelWidth(autoLabel, uiBody, 600)+2)
		x := autoX + (autoW-switchW-switchGap-textW)/2
		u.round(autoX, autoY, autoW, autoH, 12, uiSub, uiBorder)
		u.switchTrack(autoID, x, autoY+(autoH-switchH)/2, switchW, switchH, autoOn, autoEnabled)
		u.label(autoLabel, x+switchW+switchGap, autoY, textW, autoH, uiBody, 600, fg, 0)
	}
	// Clamp locally so a deletion or import cannot leave an empty page.
	profilePage := u.profilePager("profiles-page", u.profilePage, profileCount, 5, 922, 101, func(page int) {
		u.profilePage = page
		u.layout()
	})
	u.button("profiles-new", "＋ 新建", "", 1049, 101, 69, 32, uiPrimary, !u.busy && profileCount < 100, func() {
		u.newProfile(false)
	})
	u.button("profiles-import", "导入", "", 1125, 101, 50, 32, uiNormal, !u.busy, func() {
		if u.collectProfileEdit() {
			u.importConfig()
		}
	})
	u.button("profiles-export", "导出", "", 1182, 101, 50, 32, uiNormal, !u.busy, func() {
		if u.collectProfileEdit() {
			u.exportConfig()
		}
	})
	for i := profilePage * 5; i < min(profileCount, (profilePage+1)*5); i++ {
		p := &u.config.Profiles[i]
		id := p.ID
		key := "profile-card:" + id
		x, y := 279+(i%5)*192, 142
		selected := id == current.ID
		fill, border := u.surface(key, selected, !u.busy)
		u.round(x, y, 182, 138, 12, fill, border)
		u.icon("grip", x+12, y+12, 16, uiDim)
		if id == u.config.Active {
			u.chip("默认", x+37, y+10, 48, 22, uiGreen, uiGreenBG)
		}
		if selected {
			u.chip("编辑中", x+110, y+10, 60, 22, uiAccentHover, 0x233E68)
		}
		u.label(p.Name, x+13, y+43, 156, 38, 19, 650, uiText, 1)
		bound := 0
		for _, b := range u.config.Bindings {
			if b.ProfileID == id {
				bound++
			}
		}
		u.label(fmt.Sprintf("%d 个程序", bound), x+13, y+89, 156, 22, 12, 500, uiMuted, 1)
		u.label("拖动以绑定", x+13, y+112, 156, 17, 11, 400, uiDim, 1)
		if u.building && !u.busy {
			if hit := u.hit(key, x, y, 182, 138, func() {
				if id != u.editingProfile && u.collectProfileEdit() {
					u.editingProfile = id
					u.layout()
				}
			}); hit != nil {
				hit.profile = id
			}
		}
	}

	u.label("配置名称", 276, 302, 64, 44, 12, 500, uiMuted, 0)
	u.input("name", current.Name, 345, 302, 338, 44, found)
	mutable := found && !u.busy
	nonDefault := current.ID != u.config.Active
	u.button("profiles-edit", "编辑参数", "arrow-up-right", 695, 302, 130, 44, uiNormal, found && u.selectedDevice() != nil, func() {
		u.navigate("performance")
	})
	u.button("profiles-default", "设为默认", "check", 833, 302, 106, 44, uiNormal, mutable && nonDefault, func() {
		u.commitProfileEdit(func() { u.config.Active = current.ID })
	})
	u.button("profiles-copy", "复制", "copy", 947, 302, 80, 44, uiNormal, mutable && profileCount < 100, func() {
		u.newProfile(true)
	})
	u.button("profiles-delete", "删除", "trash", 1035, 302, 80, 44, uiDanger, mutable && nonDefault, func() {
		if !u.collectProfileEdit() {
			return
		}
		if err := u.config.RemoveProfile(current.ID); err != nil {
			u.fail(err)
			return
		}
		u.editingProfile = u.config.Active
		u.saveCollected()
	})
	u.button("profiles-save", "保存", "check", 1123, 302, 109, 44, uiPrimary, mutable, u.save)

	u.card(256, 422, 996, 354, 16)
	u.label("游戏与应用程序", 276, 440, 174, 32, 21, 700, uiText, 0)
	u.chip(fmt.Sprintf("%d 个程序", programCount), 452, 445, 82, 22, uiMuted, uiSub)
	programPage := u.profilePager("programs-page", u.programPage, programCount, 8, 996, 440, func(page int) {
		u.programPage = page
		u.layout()
	})
	captureLabel := "5 秒后捕获并绑定"
	if u.state.CaptureUntil > 0 {
		captureLabel = "取消捕获"
		u.chip("正在等待捕获前台程序…", 553, 445, 185, 22, uiAmber, uiAmberBG)
	}
	u.button("programs-capture", captureLabel, "target", 822, 440, 166, 34, uiNormal, mutable, func() {
		u.captureProgram(current.ID)
	})
	u.button("programs-add", "添加程序", "plus", 1120, 440, 112, 34, uiPrimary, !u.busy, u.addProgram)
	u.label("点击程序绑定到当前配置，或将配置卡片拖到程序上", 276, 478, 830, 22, 12, 500, uiMuted, 0)
	if programCount == 0 {
		u.round(276, 510, 956, 224, 12, uiSub, uiBorder)
		u.label("尚未添加程序", 276, 586, 956, 30, 17, 600, uiText, 1)
		u.label("选择 .exe 文件，或捕获前台程序", 276, 622, 956, 26, 13, 500, uiMuted, 1)
	}
	for i := programPage * 8; i < min(programCount, (programPage+1)*8); i++ {
		b := u.config.Bindings[i]
		j := i % 8
		x, y := 280+(j%4)*240, 514+(j/4)*116
		key := "program-card:" + b.Process + ":" + b.Brand
		target := u.dragging && u.dropProcess == b.Process
		fill, border := u.surface(key, target, mutable)
		u.round(x, y, 228, 104, 12, fill, border)
		if target {
			u.stroke(x, y, 228, 104, 12, 2, uiAccent)
		}
		initial, _ := utf8.DecodeRuneInString(b.Process)
		u.round(x+12, y+15, 36, 36, 9, uiSelectedBG, 0)
		u.label(string(initial), x+12, y+15, 36, 36, 18, 700, uiAccentHover, 1)
		u.label(b.Process, x+57, y+13, 128, 39, 15, 650, uiText, 0)
		switch {
		case target:
			u.chip("松开绑定", x+57, y+60, 100, 25, uiText, uiAccentBottom)
		default:
			if p, ok := u.config.Find(b.ProfileID); ok {
				u.chip(p.Name, x+57, y+60, 149, 25, uiAccentHover, uiSelectedBG)
			} else {
				u.chip("未绑定", x+57, y+60, 70, 25, uiMuted, uiSub)
			}
		}
		if u.building && mutable {
			if hit := u.hit(key, x, y, 228, 104, func() {
				u.bindProgram(b.Process, current.ID)
			}); hit != nil {
				hit.process = b.Process
			}
		}
		// The overlapping delete control is registered last for hit precedence.
		deleteID := "delete:" + key
		if u.building && mutable {
			u.hit(deleteID, x+188, y+9, 30, 29, func() {
				u.commitProfileEdit(func() {
					u.config.Bindings = slices.DeleteFunc(u.config.Bindings, func(binding hub.Binding) bool { return binding.Process == b.Process })
				})
			})
		}
		fg := uiDim
		if mutable && u.hot(deleteID) {
			u.round(x+188, y+9, 30, 29, 8, uiRedBG, 0)
			fg = 0xF87171
			if u.down(deleteID) {
				fg = uiRed
			}
		}
		u.icon("close", x+195, y+15, 16, fg)
	}
}

func (u *nativeUI) profilePager(id string, page, count, size, x, y int, show func(int)) int {
	last := max(0, (count-1)/size)
	page = min(max(0, page), last)
	u.button(id+"-prev", "", "chevron-left", x, y, 32, 32, uiNormal, page > 0, func() { show(page - 1) })
	u.mono(fmt.Sprintf("%d / %d", page+1, last+1), x+34, y, 52, 32, 12, 500, uiMuted, 1)
	u.button(id+"-next", "", "chevron-right", x+88, y, 32, 32, uiNormal, page < last, func() { show(page + 1) })
	return page
}

func (u *nativeUI) collectProfileEdit() bool {
	if u.busy {
		return false
	}
	if err := u.collect(); err != nil {
		u.fail(err)
		return false
	}
	return true
}

func (u *nativeUI) commitProfileEdit(fn func()) {
	if u.collectProfileEdit() {
		fn()
		u.saveCollected()
	}
}

func (u *nativeUI) captureProgram(id string) {
	if u.busy {
		return
	}
	if u.state.CaptureUntil > 0 {
		u.engine.CancelCapture()
		u.state.CaptureUntil = 0
		u.note, u.noteError = "已取消捕获", false
		u.layout()
		return
	}
	if !u.collectProfileEdit() {
		return
	}
	c := hub.Clone(u.config)
	u.work(func() error {
		if err := u.engine.Update(c); err != nil {
			return err
		}
		return u.engine.Capture(id)
	}, "请切换到目标程序")
}

func (u *nativeUI) viewSettings() {
	u.card(256, 82, 416, 256, 16)
	u.label("导入原有配置", 276, 102, 376, 36, 23, 700, uiText, 0)
	u.label("读取前身工具的 .conf 文件，不修改源文件", 276, 144, 376, 24, 13, 500, uiMuted, 0)
	u.button("settings-import-lamzu", "导入 LAMZU", "download", 276, 187, 376, 49, uiNormal, !u.busy, func() {
		if !u.busy {
			u.importLegacy("lamzu")
		}
	})
	u.button("settings-import-vaxee", "导入 VAXEE", "download", 276, 250, 376, 49, uiNormal, !u.busy, func() {
		if !u.busy {
			u.importLegacy("vaxee")
		}
	})
	u.icon("chevron-right", 620, 203, 17, uiMuted)
	u.icon("chevron-right", 620, 266, 17, uiMuted)

	u.card(256, 358, 416, 244, 16)
	u.label("关于应用", 276, 378, 376, 36, 23, 700, uiText, 0)
	u.icon("mouse", 276, 429, 24, uiAccent)
	u.label("Mouse Hub", 312, 420, 340, 38, 21, 650, uiText, 0)
	for i, row := range [...]struct{ label, value string }{
		{"渲染引擎", "原生 Win32 单画布"},
		{"后台模式", "事件驱动 · 零空转轮询"},
		{"数据目录", u.data},
	} {
		y := 468 + i*34
		u.line(276, y, 652, y, 1, uiDivider)
		u.label(row.label, 276, y+1, 76, 32, 12, 500, uiMuted, 0)
		u.label(row.value, 352, y+1, 300, 32, 13, 500, uiText, 0)
	}

	u.card(692, 82, 560, 694, 16)
	u.label("活动记录", 712, 102, 520, 36, 23, 700, uiText, 0)
	u.label("最近 10 条事件", 712, 144, 520, 24, 13, 500, uiMuted, 0)
	count := min(10, len(u.state.Events))
	if count == 0 {
		u.label("暂无活动记录", 712, 434, 520, 50, 15, 500, uiDim, 1)
		return
	}
	if count > 1 {
		u.line(723, 206, 723, 206+(count-1)*55, 1, uiDivider)
	}
	for i, event := range u.state.Events[:count] {
		y := 192 + i*55
		color := uiAccent
		switch {
		case strings.Contains(event.Message, "失败") || strings.Contains(event.Message, "冲突"):
			color = uiRed
		case strings.Contains(event.Message, "暂停"):
			color = uiAmber
		case strings.Contains(event.Message, "成功") || strings.Contains(event.Message, "保存"):
			color = uiGreen
		}
		u.dot(723, y+14, 4, color)
		u.round(742, y+1, 78, 26, 7, uiSub, 0)
		u.mono(event.Time, 747, y+1, 68, 26, 11, 500, uiMuted, 1)
		u.label(event.Message, 834, y, 398, 28, 14, 500, uiText, 0)
	}
}
