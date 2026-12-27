package main

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"

	"mousehub/internal/hub"
)

var winOpenDataDirectory = shell32.NewProc("ShellExecuteW")

func (u *nativeUI) viewProfiles() {
	// A configuration import can remove the edited profile. Resolve the display
	// selection without changing configuration or retained UI state while painting.
	current, found := u.config.Find(u.editingProfile)
	if !found {
		current, found = u.config.Find(u.config.Active)
	}
	u.profileCards(current, found)
	u.programBindings(current.ID, found && !u.busy)
}

func (u *nativeUI) profileCards(current hub.Profile, found bool) {
	const pageSize = 5
	profileCount := len(u.config.Profiles)

	u.card(256, 82, 996, 322, 16)
	u.label("我的配置", 276, 99, 130, 36, 24, 700, uiText, 0)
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
	profilePage := u.profilePager("profiles-page-prev", "profiles-page-next", &u.profilePage, &u.text.profilePages, profileCount, pageSize, 922, 101)
	canAdd := !u.busy && profileCount < 100
	if u.building && canAdd {
		u.hit("profiles-new", 1049, 101, 69, 32, func() { u.newProfile(false) })
	}
	if u.building && !u.busy {
		u.hit("profiles-import", 1125, 101, 50, 32, u.importConfig)
		u.hit("profiles-export", 1182, 101, 50, 32, u.exportConfig)
	}
	u.button("profiles-new", "＋ 新建", "", 1049, 101, 69, 32, uiPrimary, canAdd)
	u.button("profiles-import", "导入", "", 1125, 101, 50, 32, uiNormal, !u.busy)
	u.button("profiles-export", "导出", "", 1182, 101, 50, 32, uiNormal, !u.busy)
	for i := profilePage * pageSize; i < min(profileCount, (profilePage+1)*pageSize); i++ {
		p := &u.config.Profiles[i]
		id := p.ID
		j := i % pageSize
		text := &u.text.profiles[j]
		if u.building {
			bound := 0
			for _, b := range u.config.Bindings {
				if b.ProfileID == id {
					bound++
				}
			}
			boundLabel := "未关联程序"
			if bound != 0 {
				boundLabel = fmt.Sprintf("已关联 %d 个程序", bound)
			}
			*text = uiProfileText{"profile-card:" + id, boundLabel, u.profileDirty(*p)}
		}
		x, y := 279+j*192, 142
		selected := id == current.ID
		fill, border := u.surface(text.id, selected, !u.busy)
		u.round(x, y, 182, 138, 12, fill, border)
		u.icon("grip", x+12, y+12, 16, uiDim)
		if id == u.config.Active {
			u.chip("默认", x+37, y+10, 48, 22, uiGreen, uiGreenBG)
		}
		if text.dirty {
			u.chip("未保存", x+110, y+10, 60, 22, uiAmber, uiAmberBG)
		} else if selected {
			u.chip("编辑中", x+110, y+10, 60, 22, uiAccentHover, 0x233E68)
		}
		u.label(p.Name, x+13, y+43, 156, 38, 19, 650, uiText, dtCenter)
		u.label(text.bound, x+13, y+94, 156, 24, 12, 500, uiMuted, dtCenter)
		if u.building && !u.busy {
			u.hit(text.id, x, y, 182, 138, func() {
				if !u.busy && id != u.editingProfile && u.validEdits() {
					u.editingProfile = id
					u.layout()
				}
			}).profile = id
		}
	}

	u.label("配置名称", 276, 302, 64, 44, 12, 500, uiMuted, 0)
	u.input("name", current.Name, 345, 302, 338, 44, found)
	u.profileActions(current.ID, found, profileCount)
}

func (u *nativeUI) profileActions(id string, found bool, profileCount int) {
	edit := found && u.selectedDevice() != nil
	mutable := found && !u.busy
	canCopy, nonDefault := mutable && profileCount < 100, mutable && id != u.config.Active
	if u.building {
		if edit {
			u.hit("profiles-edit", 695, 302, 130, 44, func() { u.navigate("performance") })
		}
		if nonDefault {
			u.hit("profiles-default", 833, 302, 106, 44, func() {
				u.commitProfileEdit(func() { u.config.Active = id })
			})
			u.hit("profiles-delete", 1035, 302, 80, 44, func() { u.deleteProfile(id) })
		}
		if canCopy {
			u.hit("profiles-copy", 947, 302, 80, 44, func() { u.newProfile(true) })
		}
		if mutable {
			u.hit("profiles-save", 1123, 302, 109, 44, u.save)
		}
	}
	u.button("profiles-edit", "编辑参数", "arrow-up-right", 695, 302, 130, 44, uiNormal, edit)
	u.button("profiles-default", "设为默认", "check", 833, 302, 106, 44, uiNormal, nonDefault)
	u.button("profiles-copy", "复制", "copy", 947, 302, 80, 44, uiNormal, canCopy)
	u.button("profiles-delete", "删除", "trash", 1035, 302, 80, 44, uiDanger, nonDefault)
	u.button("profiles-save", "保存", "check", 1123, 302, 109, 44, uiPrimary, mutable)
}

func (u *nativeUI) programBindings(profileID string, mutable bool) {
	const pageSize = 8
	var bindings []hub.Binding
	if u.building {
		bindings = u.config.Bindings
		if q := strings.ToLower(strings.TrimSpace(u.programFilter)); q != "" {
			bindings = nil
			for _, b := range u.config.Bindings {
				if strings.Contains(strings.ToLower(b.Process), q) {
					bindings = append(bindings, b)
				}
			}
		}
		u.text.programMatches = len(bindings)
	}
	programCount := u.text.programMatches

	u.card(256, 422, 996, 354, 16)
	u.label("游戏与应用程序", 276, 440, 174, 32, 21, 700, uiText, 0)
	if u.building {
		u.text.programCount = fmt.Sprintf("%d 条关联", programCount)
	}
	u.chip(u.text.programCount, 452, 445, 82, 22, uiMuted, uiSub)
	programPage := u.profilePager("programs-page-prev", "programs-page-next", &u.programPage, &u.text.programPages, programCount, pageSize, 996, 440)
	captureLabel := "5 秒后捕获并绑定"
	if u.state.CaptureUntil > 0 {
		captureLabel = "取消捕获"
	}
	u.label("程序筛选", 548, 440, 66, 34, 13, 500, uiMuted, 0)
	u.input("programFilter", u.programFilter, 614, 440, 196, 34, true)
	if u.building && mutable {
		u.hit("programs-capture", 822, 440, 166, 34, func() { u.captureProgram(profileID) })
	}
	if u.building && !u.busy {
		u.hit("programs-add", 1120, 440, 112, 34, u.addProgram)
	}
	u.button("programs-capture", captureLabel, "target", 822, 440, 166, 34, uiNormal, mutable)
	u.button("programs-add", "添加程序", "plus", 1120, 440, 112, 34, uiPrimary, !u.busy)
	u.label("点击程序绑定到当前配置，或将配置卡片拖到程序上", 276, 478, 830, 22, 12, 500, uiMuted, 0)
	if programCount == 0 {
		u.round(276, 510, 956, 224, 12, uiSub, uiBorder)
		if len(u.config.Bindings) != 0 {
			u.label("没有匹配的程序", 276, 600, 956, 30, 17, 600, uiText, dtCenter)
		} else {
			u.label("尚未添加程序", 276, 586, 956, 30, 17, 600, uiText, dtCenter)
			u.label("选择 .exe 文件，或捕获前台程序", 276, 622, 956, 26, 13, 500, uiMuted, dtCenter)
		}
	}
	for i := programPage * pageSize; i < min(programCount, (programPage+1)*pageSize); i++ {
		j := i % pageSize
		x, y := 280+(j%4)*240, 514+(j/4)*116
		text := &u.text.programs[j]
		b := text.binding
		if u.building {
			b = bindings[i]
			scope := b.Scope()
			key := "program-card:" + b.Process + ":" + scope
			initial, _ := utf8.DecodeRuneInString(b.Process)
			*text = uiProgramText{binding: b, id: key, deleteID: "delete:" + key, initial: string(initial), brand: brandDisplayName(b.Brand), scope: scope}
			if b.DeviceID != "" {
				text.brand = u.config.DeviceNames[b.DeviceID]
				if text.brand == "" {
					text.brand = brandDisplayName(b.Brand) + " · " + strings.ToUpper(b.DeviceID[max(0, len(b.DeviceID)-4):])
				}
			}
		}
		target := u.dragging && u.dropProcess == b.Process && u.dropBrand == text.scope
		fill, border := u.surface(text.id, target, mutable)
		u.round(x, y, 228, 104, 12, fill, border)
		if target {
			u.stroke(x, y, 228, 104, 12, 2, uiAccent)
		}
		u.round(x+12, y+15, 36, 36, 9, uiSelectedBG, 0)
		u.label(text.initial, x+12, y+15, 36, 36, 18, 700, uiAccentHover, dtCenter)
		if text.brand != "" {
			_, color := deviceBrandVisual(b.Brand)
			u.label(b.Process, x+57, y+12, 128, 22, 15, 650, uiText, 0)
			u.label(text.brand, x+57, y+34, 128, 18, 12, 600, color, 0)
		} else {
			u.label(b.Process, x+57, y+13, 128, 39, 15, 650, uiText, 0)
		}
		switch {
		case target:
			u.chip("松开绑定", x+57, y+60, 149, 25, uiText, uiAccentBottom)
		default:
			if p, ok := u.config.Find(b.ProfileID); ok {
				u.chip(p.Name, x+57, y+60, 149, 25, uiAccentHover, uiSelectedBG)
			} else {
				u.chip("未绑定", x+57, y+60, 149, 25, uiMuted, uiSub)
			}
		}
		if u.building && mutable {
			scope := text.scope
			h := u.hit(text.id, x, y, 228, 104, func() { u.bindProgram(b.Process, scope, profileID) })
			h.process, h.brand = b.Process, scope
			// The overlapping delete control is registered last for hit precedence.
			u.hit(text.deleteID, x+188, y+9, 30, 29, func() { u.deleteProgramBinding(b.Process, scope) })
		}
		fg := uiDim
		if mutable && u.hot(text.deleteID) {
			u.round(x+188, y+9, 30, 29, 8, uiRedBG, 0)
			fg = 0xF87171
			if u.down(text.deleteID) {
				fg = uiRed
			}
		}
		u.icon("close", x+195, y+15, 16, fg)
	}
}

func (u *nativeUI) profilePager(prevID, nextID string, target *int, label *string, count, size, x, y int) int {
	last := max(0, (count-1)/size)
	if last == 0 {
		return 0
	}
	page := min(max(0, *target), last)
	if u.building {
		*label = fmt.Sprintf("%d / %d", page+1, last+1)
		if page > 0 {
			u.hit(prevID, x, y, 32, 32, func() { *target = page - 1; u.layout() })
		}
		if page < last {
			u.hit(nextID, x+88, y, 32, 32, func() { *target = page + 1; u.layout() })
		}
	}
	u.button(prevID, "", "chevron-left", x, y, 32, 32, uiNormal, page > 0)
	u.mono(*label, x+34, y, 52, 32, 12, 500, uiMuted, dtCenter)
	u.button(nextID, "", "chevron-right", x+88, y, 32, 32, uiNormal, page < last)
	return page
}

func (u *nativeUI) deleteProfile(id string) {
	if !u.readyToSave() {
		return
	}
	if err := u.config.RemoveProfile(id); err != nil {
		u.fail(err)
		return
	}
	u.editingProfile = u.config.Active
	u.saveCollected(configOnly)
}

func (u *nativeUI) bindProgram(process, scope, profileID string) {
	if !u.readyToSave() {
		return
	}
	var err error
	if brand, id, exact := strings.Cut(scope, ":"); exact {
		err = u.config.BindDevice(process, hub.Device{Brand: brand, ID: id}, profileID)
	} else {
		err = u.config.BindScoped(process, scope, profileID)
	}
	if err != nil {
		u.fail(err)
		return
	}
	u.saveCollected(configOnly)
}

func (u *nativeUI) deleteProgramBinding(process, scope string) {
	u.commitProfileEdit(func() {
		u.config.Bindings = slices.DeleteFunc(u.config.Bindings, func(b hub.Binding) bool {
			return b.Process == process && b.Scope() == scope
		})
	})
}

func (u *nativeUI) commitProfileEdit(fn func()) {
	if u.readyToSave() {
		fn()
		u.saveCollected(configOnly)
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
	if !u.readyToSave() {
		return
	}
	base, c := u.draftSave()
	u.work(func() error {
		if err := u.engine.UpdateIfRevision(base, c); err != nil {
			return err
		}
		return u.engine.Capture(id)
	}, "请切换到目标程序")
}

const (
	supportedBrandList = "LAMZU · VAXEE · Endgame · MOONDROP · RAPOO"
	settingsValueSize  = 12
)

func (u *nativeUI) viewSettings() {
	u.card(256, 82, 416, 256, 16)
	u.label("迁移旧版配置", 276, 102, 376, 36, 23, 700, uiText, 0)
	u.label("导入旧版 AutoSwitch 的 .conf 配置文件，不修改原文件", 276, 144, 376, 24, 13, 500, uiMuted, 0)
	if u.building && !u.busy {
		u.hit("settings-import-lamzu", 276, 187, 376, 49, func() { u.importLegacy("lamzu") })
		u.hit("settings-import-vaxee", 276, 250, 376, 49, func() { u.importLegacy("vaxee") })
	}
	u.button("settings-import-lamzu", "导入 LAMZU 配置", "download", 276, 187, 376, 49, uiNormal, !u.busy)
	u.button("settings-import-vaxee", "导入 VAXEE 配置", "download", 276, 250, 376, 49, uiNormal, !u.busy)
	u.icon("chevron-right", 620, 203, 17, uiMuted)
	u.icon("chevron-right", 620, 266, 17, uiMuted)

	if u.building {
		u.refreshUpdateSceneText()
	}
	u.card(256, 358, 416, 312, 16)
	u.label("关于应用", 276, 378, 220, 36, 23, 700, uiText, 0)
	if u.text.upd.hasUpdate {
		u.chip(u.text.upd.badgeText, 574, 384, 78, 24, uiGreen, uiGreenBG)
	}
	u.icon("mouse", 276, 429, 24, uiAccent)
	u.label("Mouse Hub", 312, 420, 152, 38, 21, 650, uiText, 0)
	u.chip(appVersion, 476, 427, 66, 24, uiAccentHover, uiSelectedBG)
	for i, row := range [...]struct{ label, value string }{
		{"支持品牌", supportedBrandList},
		{"数据目录", u.data},
		{"版本更新", u.text.upd.statusText},
	} {
		y := 468 + i*34
		u.line(276, y, 652, y, 1, uiDivider)
		u.label(row.label, 276, y+1, 76, 32, 12, 500, uiMuted, 0)
		valueColor := uiText
		if i == 2 && u.text.upd.hasUpdate {
			valueColor = uiGreen
		}
		u.label(row.value, 352, y+1, 300, 32, settingsValueSize, 500, valueColor, 0)
	}
	const directoryID = "settings-open-data"
	const updateID = "settings-update"
	if u.building {
		u.hit(directoryID, 276, 604, 156, 42, u.openDataDirectory)
		if u.text.upd.buttonOn {
			u.hit(updateID, 444, 604, 208, 42, u.onUpdateButton)
		}
	}
	u.button(directoryID, "打开数据目录", "arrow-up-right", 276, 604, 156, 42, uiNormal, true)
	u.button(updateID, u.text.upd.buttonText, "download", 444, 604, 208, 42, u.text.upd.buttonStyle, u.text.upd.buttonOn)

	u.diagnosticsPanel()
	u.card(692, 496, 560, 280, 16)
	u.label("活动记录", 712, 510, 520, 36, 21, 700, uiText, 0)
	total := min(10, len(u.state.Events))
	page := u.profilePager("activity:prev", "activity:next", &u.activityPage, &u.text.activityPages, total, 5, 1112, 512)
	count := min(5, total-page*5)
	if count == 0 {
		u.label("暂无活动记录", 712, 610, 520, 50, 15, 500, uiDim, dtCenter)
		return
	}
	if count > 1 {
		u.line(723, 572, 723, 572+(count-1)*42, 1, uiDivider)
	}
	for i, event := range u.state.Events[page*5 : page*5+count] {
		y := 558 + i*42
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
		u.mono(event.Time, 747, y+1, 68, 26, 11, 500, uiMuted, dtCenter)
		u.label(event.Message, 834, y, 398, 28, 14, 500, uiText, 0)
	}
}

func (u *nativeUI) openDataDirectory() {
	path, err := syscall.UTF16PtrFromString(u.data)
	if err != nil {
		u.fail(fmt.Errorf("无法打开数据目录：%w", err))
		return
	}
	verb, _ := syscall.UTF16PtrFromString("open")
	ret, _, _ := winOpenDataDirectory.Call(u.hwnd, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), 0, 0, 1)
	if ret <= 32 {
		u.fail(fmt.Errorf("无法打开数据目录（Windows Shell 错误 %d）", ret))
	}
}
