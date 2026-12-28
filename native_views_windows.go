package main

import (
	"unsafe"

	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
)

type uiPage struct{ id, hitID, title, icon string }

func (p uiPage) titleForBrand(brand string) string {
	if p.id == "performance" && brand == "moondrop" {
		return "麦克风设置"
	}
	return p.title
}

var uiPages = [...]uiPage{
	{"home", "nav:home", "设备总览", "home"},
	{"performance", "nav:performance", "性能调校", "perf"},
	{"parameters", "nav:parameters", "高级参数", "tune"},
	{"profiles", "nav:profiles", "配置与联动", "profiles"},
	{"overview", "nav:overview", "设备信息", "info"},
	{"settings", "nav:settings", "系统设置", "settings"},
	{"rt", "nav:rt", "按键触发", "bolt"},
}

// Text derived from the model is refreshed with the hit tree. Pointer-only
// repaints reuse it, while hover, popup scroll and EDIT feedback stay live.
type uiSceneText struct {
	profileTrigger                string
	profileLabels                 []string
	activeProfile, conflictNotice string
	headerNotice                  string
	headerFG, headerBG            uint32
	deviceTitle                   string
	uiDeviceSceneText
	draft                                     uiDraftSummary
	diagnosticName                            string
	headset                                   uiHeadsetSceneText
	rapoo                                     uiRapooSceneText
	lodTrigger                                string
	lamzuLODStatus                            string
	programCount                              string
	programMatches                            int
	profilePages, programPages, activityPages string
	profiles                                  [5]uiProfileText
	programs                                  [8]uiProgramText
	tuningSummary                             []string
	inputs                                    [uiEditCount]string
	upd                                       uiUpdateSceneText
}

type uiProfileText struct {
	id, bound string
	dirty     bool
}
type uiProgramText struct {
	id, deleteID, initial, brand, scope string
	binding                             hub.Binding
}

func isDeviceView(view string) bool {
	return view == "performance" || view == "parameters" || view == "rt" || view == "overview"
}

func (u *nativeUI) navEnabled(view string) bool {
	if view == "rt" {
		d := u.selectedDevice()
		return d != nil && d.Brand == "rapoo" && (rapoo.SupportsRT(d.MousePID) || u.config.OpticalModEnabled(*d))
	}
	return !isDeviceView(view) || u.selectedDevice() != nil
}

// Retain actionable geometry, not HWNDs. Paint can replay a scene without
// replacing callbacks, focus, capture, or the native text input slots.
func (u *nativeUI) layout() {
	if (u.hwnd != 0 && !u.visible) || u.building {
		return
	}
	oldSelection := u.selected
	if oldSelection != "" && u.selectedDevice() == nil {
		u.note, u.noteError = "之前选择的设备已断开", true
	}
	if _, ok := u.config.Find(u.editingProfile); !ok {
		u.editingProfile = u.config.Active
	}
	if d := u.selectedDevice(); d != nil {
		u.brand = d.Brand
	} else if len(u.state.Devices) > 0 {
		i, _, _ := devicePageBounds(len(u.state.Devices), u.devicePage)
		u.selected, u.brand = u.state.Devices[i].ID, u.state.Devices[i].Brand
	} else {
		u.selected, u.brand = "", ""
		if isDeviceView(u.view) {
			u.view = "home"
			u.menuID = ""
		}
	}
	if u.view == "home" {
		u.selectHomeDevice()
	}
	if u.pressID != "" && !u.pressCurrent() {
		u.cancelDrag()
	}
	if oldSelection != u.selected {
		u.menuID = ""
	}
	if u.prompt != nil && u.prompt.target != u.editContext("") {
		u.prompt = nil
	}
	if !isDeviceView(u.view) || u.view == "overview" || oldSelection != u.selected {
		u.copyTarget = ""
	}
	if u.view != "overview" {
		u.diffPage, u.previewProgram = 0, ""
	}
	if u.visible && u.engine != nil {
		u.engine.SetSelectedDevice(u.selected)
	}
	if u.view == "rt" && !u.navEnabled("rt") {
		if u.selectedDevice() != nil {
			u.view = "parameters"
		} else {
			u.view = "home"
		}
		u.menuID = ""
	}
	if !u.reuseLayout() {
		u.buildScene()
	}
	if u.menuID != "" && u.activeDropdown() == nil {
		u.menuID = ""
	}
	u.buildPopup()
	u.syncEdits()
	if u.pointerInside {
		u.moveHover(u.pointer)
	}
	if u.dragging {
		u.dropProcess, u.dropBrand = u.dropAt(u.pointer)
	}
	u.updateWindowTitle(u.state)
	u.sceneDirty = true
	u.repaint()
}

func (u *nativeUI) buildScene() {
	u.text = uiSceneText{}
	u.text.activeProfile = u.activeProfileName()
	if d := u.selectedDevice(); d != nil && (isDeviceView(u.view) || u.view == "home") {
		u.buildHardwareText(*d)
	}
	u.text.conflictNotice = u.conflictNotice()
	header, fg, bg := u.headerNotice()
	u.text.headerNotice, u.text.headerFG, u.text.headerBG = boundedNativeText(header), fg, bg
	clear(u.hits)
	clear(u.dropdowns)
	clear(u.editSpecs)
	u.hits, u.dropdowns, u.editSpecs = u.hits[:0], u.dropdowns[:0], u.editSpecs[:0]
	u.building = true
	u.scene()
	u.building = false
}

func (u *nativeUI) paint(hwnd uintptr) {
	var ps paintStruct
	dc, _, _ := winBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer winEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if !u.visible || dc == 0 || u.width <= 0 || u.height <= 0 {
		return
	}
	ready := u.canvas.dc != 0 && u.canvas.w == u.width && u.canvas.h == u.height
	if !u.canvas.ensure(dc, u.width, u.height) {
		brush, _, _ := gdiStock.Call(dcBrush)
		gdiSetBrushColor.Call(dc, rgb(int(uiBG)))
		winFillRect.Call(dc, uintptr(unsafe.Pointer(&ps.Area)), brush)
		return
	}
	if !ready || u.sceneDirty {
		u.renderFrame()
	}
	u.canvas.blit(dc, 0, 0, u.width, u.height)
}

var winFillRect = user32.NewProc("FillRect")

func (u *nativeUI) renderFrame() {
	u.canvas.clear(uiBG)
	u.scene()
	u.paintPopup()
	u.paintDragGhost()
	u.sceneDirty = false
}

func (u *nativeUI) scene() {
	if u.prompt != nil && !u.building {
		u.paintPrompt()
		return
	}
	if u.importing != nil {
		u.viewImport()
	} else {
		u.page()
	}
	if u.prompt != nil {
		u.paintPrompt()
	}
}

func (u *nativeUI) page() {
	u.paintShell()
	switch u.view {
	case "performance":
		u.viewPerformance()
	case "parameters":
		u.viewParameters()
	case "rt":
		u.viewRapooRT()
	case "profiles":
		u.viewProfiles()
	case "overview":
		u.viewOverview()
	case "settings":
		u.viewSettings()
	default:
		u.viewHome()
	}
	if isDeviceView(u.view) && u.view != "overview" {
		u.draftSummary()
	}
}

func (u *nativeUI) paintShell() {
	u.rectFill(0, 0, 228, uiHeight, uiSide)
	u.rectFill(227, 0, 1, uiHeight, uiDivider)
	u.rectFill(228, 0, uiWidth-228, 64, uiTop)
	u.rectFill(228, 63, uiWidth-228, 1, uiDivider)
	u.grad(17, 22, 42, 42, 12, uiAccentTop, uiAccentBottom)
	u.icon("mouse", 26, 31, 24, uiText)
	u.label("Mouse Hub", 71, 22, 142, 42, 19, uiBold, uiText, 0)
	navY := 96
	for _, idx := range [...]int{0, 1, 2, 6, 3, 4} {
		page := uiPages[idx]
		if page.id == "rt" && !u.navEnabled("rt") {
			continue
		}
		u.navItem(page.id, page.hitID, page.titleForBrand(u.brand), page.icon, navY, 42)
		navY += 48
	}

	const activeID = "nav:active-profile"
	if u.building {
		u.hit(activeID, 14, 608, 200, 66, func() { u.navigate("profiles") })
	}
	fill, border := uiSub, uiBorder
	if u.hot(activeID) {
		fill, border = u.surface(activeID, false, true)
	}
	u.round(14, 608, 200, 66, 12, fill, border)
	status, color := "自动切换已开启", uiGreen
	if !u.state.Config.AutoEnabled {
		status, color = "自动切换已暂停", uiAmber
	}
	u.dot(30, 627, 4, color)
	u.label(status, 42, 615, 158, 23, 12, 600, color, 0)
	u.label(u.text.activeProfile, 26, 640, 175, 24, 14, 600, uiText, 0)
	u.rectFill(14, 688, 200, 1, uiDivider)
	page := uiPages[5]
	u.navItem(page.id, page.hitID, page.title, page.icon, 698, 40)
	if !u.building && u.updateAvailable() {
		u.dot(196, 698+20, 4, uiGreen)
	}
	if u.building && !u.busy {
		u.hit("nav:quit", 14, 746, 200, 38, u.quit)
	}
	color = uiMuted
	if u.hot("nav:quit") {
		u.round(14, 746, 200, 38, 10, uiRedBG, 0)
		color = 0xF87171
	}
	u.icon("power", 27, 756, 18, color)
	u.label("退出应用", 56, 746, 145, 38, 14, 600, color, 0)
	u.contextBar()
}

func (u *nativeUI) navItem(view, id, title, icon string, y, h int) {
	active := u.view == view
	enabled := u.navEnabled(view)
	color, iconColor, weight := uiMuted, uiMuted, 600
	if u.building && enabled {
		u.hit(id, 14, y, 200, h, func() { u.navigate(view) })
	}
	switch {
	case active:
		fill := uiSelectedBG
		if u.down(id) {
			fill = 0x122038
		} else if u.hot(id) {
			fill = 0x1A3156
		}
		u.round(14, y, 200, h, 10, fill, 0)
		u.round(16, y+9, 3, h-18, 2, uiAccent, 0)
		color, iconColor, weight = uiText, uiAccentHover, uiBold
	case !enabled:
		color, iconColor = uiDim, uiDim
	case u.hot(id):
		fill, _ := u.surface(id, false, true)
		u.round(14, y, 200, h, 10, fill, 0)
		color, iconColor = uiText, uiText
	}
	u.icon(icon, 27, y+(h-18)/2, 18, iconColor)
	u.label(title, 56, y, 145, h, 14, weight, color, 0)
}

func (u *nativeUI) activeProfileName() string {
	return u.committedProfileName(u.state)
}

// The sidebar and window title share the same committed state, even when
// the editing profile or the paused foreground binding is different.
func (u *nativeUI) committedProfileName(state hub.State) string {
	c := state.Config
	id := c.Active
	for _, d := range state.Devices {
		if d.ID != u.selected {
			continue
		}
		id = d.Profile
		if id == "" && c.AutoEnabled {
			id = d.ResolvedProfile
			if id == "" && len(c.Profiles) > 0 {
				_, id = c.Resolve(d, state.Foreground)
			}
		}
		if _, ok := c.Find(id); !ok && !c.AutoEnabled {
			return "未应用配置"
		}
		break
	}
	if p, ok := c.Find(id); ok {
		return p.Name
	}
	if p, ok := c.Find(c.Active); ok {
		return p.Name
	}
	return "默认配置"
}

func (u *nativeUI) conflictNotice() string {
	for _, brand := range [...]string{"lamzu", "vaxee", "endgame", "rapoo"} {
		if u.state.Conflicts[brand] {
			label := brandDisplayName(brand) + " 工具"
			if brand == "rapoo" {
				label = "雷柏 A HUB / RAPOO AHUB 2.0"
			}
			s := "请先退出 " + label
			if u.busy {
				s += " · " + u.note
			}
			return s
		}
	}
	return ""
}

func (u *nativeUI) headerNotice() (string, uint32, uint32) {
	if u.noteError {
		return u.note, uiRed, uiRedBG
	}
	if s := u.text.conflictNotice; s != "" {
		return s, uiRed, uiRedBG
	}
	if u.busy {
		return u.note, uiAmber, uiAmberBG
	}
	if u.state.Error != "" {
		return u.state.Error, uiAmber, uiAmberBG
	}
	if u.state.CaptureUntil > 0 && u.view == "profiles" {
		return "请切换到要添加的程序", uiAmber, uiAmberBG
	}
	if u.note != "" {
		return u.note, uiGreen, uiGreenBG
	}
	if u.dirty {
		return "未保存", uiAmber, uiAmberBG
	}
	return "", 0, 0
}

func (u *nativeUI) contextBar() {
	for _, page := range uiPages {
		if page.id == u.view {
			u.label(page.titleForBrand(u.brand), 256, 0, 130, 64, 18, uiBold, uiText, 0)
			break
		}
	}
	right := 1252
	d := u.selectedDevice()
	noticeLeft := 402
	if d != nil && isDeviceView(u.view) {
		name := "保存配置"
		if u.parameterSaveIntent() == saveAndApply {
			name = "保存并应用"
		}
		right -= 116
		if u.building && !u.busy {
			u.hit("header:save", right, 13, 116, 38, u.save)
		}
		u.button("header:save", name, "", right, 13, 116, 38, uiPrimary, !u.busy)
		if u.view != "overview" {
			right -= 194
			const id = "header:profile"
			if u.building {
				u.text.profileTrigger = u.profileLabel(*u.profile())
				if !u.busy {
					index := 0
					for i := range u.config.Profiles {
						u.text.profileLabels = append(u.text.profileLabels, u.profileLabel(u.config.Profiles[i]))
						if u.config.Profiles[i].ID == u.editingProfile {
							index = i
						}
					}
					u.registerDropdown(id, right, 13, 184, 38, len(u.config.Profiles), index,
						func(i int) string { return u.text.profileLabels[i] }, u.chooseEditingProfile)
				}
			}
			u.dropdown(id, u.text.profileTrigger, right, 13, 184, 38, !u.busy)
		}
		if u.building {
			u.text.deviceTitle = u.displayName(*d)
			if u.deviceDirty(*d) {
				u.text.deviceTitle = "● " + u.text.deviceTitle
			}
		} else {
			const x = 395
			device := u.text.deviceTitle
			w := min(260, max(72, u.labelWidth(device, uiSmall, 600)+24))
			u.chip(device, x, 18, w, 28, uiMuted, uiSub)
			noticeLeft = x + w + 12
		}
	}
	if u.dirty && !u.busy && (u.view == "profiles" || (d != nil && isDeviceView(u.view))) {
		const resetID = "header:reset"
		right -= 84
		if u.building {
			u.hit(resetID, right, 13, 74, 38, u.requestReset)
		}
		u.button(resetID, "重置", "", right, 13, 74, 38, uiNormal, true)
	}
	if u.building && u.view == "overview" && d == nil {
		u.text.deviceTitle = "设备未连接"
	}
	if !u.building {
		if note, fg, bg := u.text.headerNotice, u.text.headerFG, u.text.headerBG; note != "" {
			w := min(right-noticeLeft-10, max(78, u.labelWidth(note, uiSmall, 600)+24))
			u.chip(note, right-w-10, 18, w, 28, fg, bg)
		}
	}
}

func (u *nativeUI) profileLabel(p hub.Profile) string {
	if u.profileDirty(p) {
		return "● " + p.Name
	}
	return p.Name
}

func (u *nativeUI) chooseEditingProfile(i int) {
	if u.busy || !u.validEdits() || i < 0 || i >= len(u.config.Profiles) {
		return
	}
	u.editingProfile = u.config.Profiles[i].ID
	u.copyTarget = ""
	u.layout()
}

func (u *nativeUI) paintPopup() {
	d := u.activeDropdown()
	if d == nil {
		return
	}
	x, y, w, h := d.panel()
	rowW := d.rowWidth(w)
	box := u.box(x, y, w, h)
	u.canvas.drawSoftShadow(int(box.L), int(box.T), int(box.R-box.L), int(box.B-box.T), float32(u.unit(12)), float32(u.unit(12)), u.unit(5), 148)
	u.round(x, y, w, h, 12, uiInputBG, uiHoverBorder)
	for i, hit := range u.popupHits {
		index := hit.row - 1
		py := y + uiMenuPad + i*uiMenuRow
		selected := d.current == index
		color := uiMuted
		if selected || u.hot(hit.id) || u.menuCursor == index {
			fill, _ := u.surface(hit.id, selected, true)
			if u.menuCursor == index {
				fill = uiSelectedBG
			}
			u.round(x+uiMenuPad, py, rowW, uiMenuRow, 8, fill, 0)
			color = uiText
		}
		u.label(d.label(index), x+16, py, rowW-42, uiMenuRow, uiBody, 600, color, 0)
		if selected {
			u.icon("check", x+uiMenuPad+rowW-26, py+(uiMenuRow-16)/2, 16, uiAccentHover)
		}
	}
	if limit := d.maxScroll(); limit > 0 {
		track := h - 2*uiMenuPad
		thumb := max(16, track*d.visibleRows()/d.count)
		thumbY := y + uiMenuPad + (track-thumb)*u.menuScroll/limit
		u.round(x+w-10, y+uiMenuPad, 4, track, 2, uiDivider, 0)
		r := u.box(x+w-10, thumbY, 4, thumb)
		u.canvas.fillRoundRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), float32(u.unit(2)), uiMuted, 150)
	}
}

func (u *nativeUI) paintDragGhost() {
	if !u.dragging {
		return
	}
	p, ok := u.config.Find(u.dragProfile)
	if !ok {
		return
	}
	px, py := u.logical(u.pointer)
	x, y := min(max(0, px+14), uiWidth-194), min(max(0, py+14), uiHeight-48)
	r := u.box(x, y, 184, 38)
	l, t, w, h := int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T)
	radius := float32(u.unit(10))
	u.canvas.drawSoftShadow(l, t, w, h, radius, float32(u.unit(10)), u.unit(5), 148)
	u.canvas.fillGradRoundRect(l, t, w, h, radius, uiAccentTop, uiAccentBottom, 215)
	u.stroke(x, y, 184, 38, 10, 1, uiSelectedBorder)
	u.icon("grip", x+9, y+10, 18, uiText)
	u.label(p.Name, x+35, y, 138, 38, uiBody, uiBold, uiText, 0)
}
