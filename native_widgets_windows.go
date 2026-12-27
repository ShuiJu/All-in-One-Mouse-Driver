package main

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// Obsidian Precision palette; values are RGB, not Win32 COLORREFs.
const (
	uiBG             uint32 = 0x0B0E14
	uiSide           uint32 = 0x0E121A
	uiTop            uint32 = 0x0D1118
	uiDivider        uint32 = 0x1B2333
	uiCard           uint32 = 0x141A24
	uiBorder         uint32 = 0x222C3E
	uiSub            uint32 = 0x18202D
	uiControl        uint32 = 0x1B2332
	uiHover          uint32 = 0x242F44
	uiPress          uint32 = 0x161D2A
	uiControlBorder  uint32 = 0x283449
	uiHoverBorder    uint32 = 0x3B4C6D
	uiInputBG        uint32 = 0x0F141E
	uiInputBorder    uint32 = 0x263147
	uiAccent         uint32 = 0x3B82F6
	uiAccentHover    uint32 = 0x5294FF
	uiAccentTop      uint32 = 0x468BFF
	uiAccentBottom   uint32 = 0x2563EB
	uiSelectedBG     uint32 = 0x15243E
	uiSelectedBorder uint32 = 0x4C8DFF
	uiGreen          uint32 = 0x22C55E
	uiGreenBG        uint32 = 0x12291F
	uiAmber          uint32 = 0xF59E0B
	uiAmberBG        uint32 = 0x2A2011
	uiRed            uint32 = 0xEF4444
	uiRedBG          uint32 = 0x2C1519
	uiText           uint32 = 0xF1F5FD
	uiMuted          uint32 = 0x94A3B8
	uiDim            uint32 = 0x606F86

	uiWidth        = 1280
	uiHeight       = 800
	uiBody         = 14
	uiSmall        = 12
	uiNormalWeight = 400
	uiBold         = 700
	uiDragSlop     = 6

	uiMenuTop    = 72
	uiMenuBottom = 784
	uiMenuRow    = 31
	uiMenuPad    = 6
	uiMenuMax    = 7
	uiEditCount  = 2 // Shared by the tuning and profile pages.
)

const (
	dtCenter = 0x0001
	dtRight  = 0x0002

	emSetSel       = 0x00B1
	emSetLimitText = 0x00C5
	emSetReadOnly  = 0x00CF
	emSetMargins   = 0x00D3
	enSetFocus     = 0x0100
	enKillFocus    = 0x0200
	enChange       = 0x0300
	esAutoHScroll  = 0x0080
	ecLeftMargin   = 0x0001
	ecRightMargin  = 0x0002
	vkControl      = 0x11
	vkEscape       = 0x1B
	vkUp           = 0x26
	vkDown         = 0x28
	vkReturn       = 0x0D
	keyDownMask    = 0x8000
	tmeLeave       = 0x00000002
)

type uiStyle uint8

const (
	uiNormal uiStyle = iota
	uiPrimary
	uiSelected
	uiDanger
)

func rgb(v int) uintptr           { return uintptr((v&255)<<16 | v&0xff00 | (v>>16)&255) }
func (u *nativeUI) x(v int) int32 { return int32(v * u.width / uiWidth) }
func (u *nativeUI) y(v int) int32 { return int32(v * u.height / uiHeight) }
func (u *nativeUI) box(x, y, w, h int) rect {
	return rect{u.x(x), u.y(y), u.x(x + w), u.y(y + h)}
}
func (u *nativeUI) unit(n int) int { return max(1, min(int(u.x(n)), int(u.y(n)))) }
func (u *nativeUI) logical(p point) (x, y int) {
	return int(p.X) * uiWidth / max(1, u.width), int(p.Y) * uiHeight / max(1, u.height)
}
func contains(r rect, p point) bool { return p.X >= r.L && p.X < r.R && p.Y >= r.T && p.Y < r.B }
func intersects(a, b rect) bool     { return a.L < b.R && b.L < a.R && a.T < b.B && b.T < a.B }
func messagePoint(lp uintptr) point { return point{int32(int16(lp)), int32(int16(lp >> 16))} }

// Pixel bounds and actions are retained until the model/layout changes. Siblings
// paint back-to-front, so the hit tree is walked in reverse paint order.
type uiHit struct {
	id, profile, process, brand string
	area                        rect
	click                       func()
	row                         int // one-based absolute dropdown option, 0 for ordinary controls
}

func hitAt(hits []uiHit, p point) *uiHit {
	for i := len(hits) - 1; i >= 0; i-- {
		if contains(hits[i].area, p) {
			return &hits[i]
		}
	}
	return nil
}

func (u *nativeUI) hit(id string, x, y, w, h int, fn func()) *uiHit {
	if !u.building {
		return nil
	}
	u.hits = append(u.hits, uiHit{id: id, area: u.box(x, y, w, h), click: fn})
	return &u.hits[len(u.hits)-1]
}

func (u *nativeUI) hot(id string) bool  { return u.hoverID == id }
func (u *nativeUI) down(id string) bool { return u.pressID == id && u.hot(id) }

func (u *nativeUI) surface(id string, selected, enabled bool) (fill, border uint32) {
	switch {
	case !enabled:
		return uiInputBG, uiDivider
	case u.down(id):
		if selected {
			return 0x122038, uiSelectedBorder
		}
		return uiPress, uiHoverBorder
	case selected:
		if u.hot(id) {
			return 0x1A3156, uiAccentHover
		}
		return uiSelectedBG, uiSelectedBorder
	case u.hot(id):
		return uiHover, uiHoverBorder
	default:
		return uiControl, uiControlBorder
	}
}

func (u *nativeUI) round(x, y, w, h, radius int, fill, border uint32) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	if border == 0 {
		u.canvas.fillRoundRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), float32(u.unit(radius)), fill, 255)
	} else {
		u.canvas.fillStrokeRoundRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), float32(u.unit(radius)), fill, border)
	}
}

func (u *nativeUI) rectFill(x, y, w, h int, color uint32) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	u.canvas.fillRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), color, 255)
}

func (u *nativeUI) grad(x, y, w, h, radius int, top, bottom uint32) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	u.canvas.fillGradRoundRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), float32(u.unit(radius)), top, bottom, 255)
}

func (u *nativeUI) stroke(x, y, w, h, radius, thickness int, col uint32) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	u.canvas.strokeRoundRect(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), float32(u.unit(radius)), float32(u.unit(thickness)), col, 255)
}

func (u *nativeUI) card(x, y, w, h, radius int) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	xp, yp, wp, hp := int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T)
	rp := float32(u.unit(radius))
	u.canvas.drawSoftShadow(xp, yp, wp, hp, rp, float32(u.unit(9)), u.unit(4), 86)
	u.canvas.fillStrokeRoundRect(xp, yp, wp, hp, rp, uiCard, uiBorder)
	u.canvas.drawTopHighlight(xp, yp, wp, rp, 0x3E4E6E, 42)
}

func (u *nativeUI) drawLabel(s string, x, y, w, h, size, weight int, col uint32, flags uintptr, mono bool) {
	if u.building {
		return
	}
	r := u.box(x, y, w, h)
	u.canvas.drawText(&u.fonts, s, int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), u.unit(size), weight, col, flags|dtEndEllipsis|dtSingleLine|dtVCenter, mono)
}
func (u *nativeUI) label(s string, x, y, w, h, size, weight int, col uint32, flags uintptr) {
	u.drawLabel(s, x, y, w, h, size, weight, col, flags, false)
}

func (u *nativeUI) labelWidth(s string, size, weight int) int {
	if u.building || u.canvas.dc == 0 || u.width <= 0 {
		return 0
	}
	width := drawNativeText(u.canvas.dc, u.fonts.get(u.unit(size), weight, false), s, rect{}, 0, dtCalcRect|dtSingleLine)
	return (width*uiWidth + u.width - 1) / u.width
}

func (u *nativeUI) mono(s string, x, y, w, h, size, weight int, col uint32, flags uintptr) {
	u.drawLabel(s, x, y, w, h, size, weight, col, flags, true)
}
func (u *nativeUI) icon(name string, x, y, size int, c uint32) {
	if !u.building {
		u.canvas.drawVectorIcon(name, int(u.x(x)), int(u.y(y)), u.unit(size), c, 255)
	}
}
func (u *nativeUI) dot(x, y, r int, c uint32) {
	if !u.building {
		u.canvas.fillCircle(float32(u.x(x)), float32(u.y(y)), float32(u.unit(r)), c, 255)
	}
}
func (u *nativeUI) line(x1, y1, x2, y2, width int, c uint32) {
	if !u.building {
		u.canvas.drawLineAA(float32(u.x(x1)), float32(u.y(y1)), float32(u.x(x2)), float32(u.y(y2)), float32(u.unit(width)), c, 255)
	}
}
func (u *nativeUI) chip(s string, x, y, w, h int, fg, bg uint32) {
	u.round(x, y, w, h, h/2, bg, 0)
	u.label(s, x+8, y, w-16, h, uiSmall, 600, fg, dtCenter)
}

// Actions are registered separately, only on the build pass; accepting a
// callback here would make its closure escape even on a paint-only pass.
func (u *nativeUI) button(id, label, icon string, x, y, w, h int, style uiStyle, enabled bool) {
	if u.building {
		return
	}
	fill, border := u.surface(id, style == uiSelected, enabled)
	fg := uiText
	switch {
	case !enabled:
		fg = uiDim
	case style == uiPrimary && !u.down(id):
		top := uiAccentTop
		if u.hot(id) {
			top = uiAccentHover
		}
		u.grad(x, y, w, h, 10, top, uiAccentBottom)
		u.stroke(x, y, w, h, 10, 1, uiSelectedBorder)
		border = 0
	case style == uiDanger:
		if u.hot(id) || u.down(id) {
			fill, border, fg = uiRedBG, 0x59303C, 0xF87171
		} else {
			fg = uiMuted
		}
	}
	if border != 0 {
		u.round(x, y, w, h, 10, fill, border)
	}
	switch {
	case icon == "":
		u.label(label, x+9, y, w-18, h, uiBody, 600, fg, dtCenter)
	case label == "":
		u.icon(icon, x+(w-17)/2, y+(h-17)/2, 17, fg)
	default:
		u.icon(icon, x+12, y+(h-17)/2, 17, fg)
		u.label(label, x+36, y, w-44, h, uiBody, 600, fg, 0)
	}
}

func (u *nativeUI) switchTrack(id string, x, y, w, h int, on, enabled bool) {
	if !u.building {
		r := u.box(x, y, w, h)
		u.canvas.drawToggleSwitch(int(r.L), int(r.T), int(r.R-r.L), int(r.B-r.T), on, u.hot(id), enabled)
	}
}

// A popup is modal only to canvas clicks. Native inputs underneath it are
// hidden (not destroyed) so they cannot punch a hole through the overlay.
type uiDropdown struct {
	id             string
	x, y, w, h     int
	count, current int
	label          func(int) string
	choose         func(int)
}

func (d *uiDropdown) visibleRows() int { return min(d.count, uiMenuMax) }
func (d *uiDropdown) maxScroll() int   { return d.count - d.visibleRows() }

func (d *uiDropdown) panel() (x, y, w, h int) {
	w, h = max(d.w, 164), d.visibleRows()*uiMenuRow+2*uiMenuPad
	x, y = min(d.x, uiWidth-w-14), d.y+d.h+6
	if y+h > uiMenuBottom {
		y = d.y - h - 6
	}
	return x, min(max(y, uiMenuTop), uiMenuBottom-h), w, h
}

func (d *uiDropdown) rowWidth(w int) int {
	w -= 2 * uiMenuPad
	if d.maxScroll() > 0 {
		w -= 10
	}
	return w
}

func (u *nativeUI) registerDropdown(id string, x, y, w, h, count, current int, onLabel func(int) string, onChoose func(int)) {
	if count > 0 {
		u.dropdowns = append(u.dropdowns, uiDropdown{id, x, y, w, h, count, current, onLabel, onChoose})
		u.hit(id, x, y, w, h, func() { u.toggleDropdown(id) })
	}
}

func (u *nativeUI) dropdown(id, label string, x, y, w, h int, enabled bool) {
	if u.building {
		return
	}
	fill, border := u.surface(id, u.menuID == id, enabled)
	u.round(x, y, w, h, 10, fill, border)
	u.label(label, x+13, y, w-44, h, uiBody, 600, uiText, 0)
	u.icon("chevron-down", x+w-27, y+(h-16)/2, 16, uiMuted)
}

func (u *nativeUI) activeDropdown() *uiDropdown {
	if u.menuID != "" {
		for i := range u.dropdowns {
			if u.dropdowns[i].id == u.menuID {
				return &u.dropdowns[i]
			}
		}
	}
	return nil
}

func (u *nativeUI) toggleDropdown(id string) {
	if u.menuID == id {
		u.closeDropdown()
		return
	}
	u.menuID = id
	u.wheelDelta = 0
	if d := u.activeDropdown(); d != nil {
		u.menuCursor = d.current
		if u.focusEdit != "" {
			u.rememberEditFocus()
			if u.hwnd != 0 {
				winSetFocus.Call(u.hwnd)
			}
		}
		u.menuScroll = max(0, min(d.current-d.visibleRows()/2, d.maxScroll()))
	} else {
		u.menuID = ""
	}
	u.refreshPopup()
}

func (u *nativeUI) rememberEditFocus() {
	u.menuFocus = uiEditKey{}
	if e := u.findEdit(u.focusEdit); e != nil && e.visible {
		u.menuFocus = uiEditKey{e.key, e.context}
	}
}

func (u *nativeUI) closeDropdown() bool {
	if u.menuID == "" {
		return false
	}
	u.menuID = ""
	u.refreshPopup()
	focus := u.menuFocus
	u.menuFocus = uiEditKey{}
	if focus.key != "" && u.visible {
		if e := u.findEdit(focus.key); e != nil && e.visible && e.context == focus.uiEditContext && e.hwnd != 0 {
			winSetFocus.Call(e.hwnd)
		}
	}
	return true
}

var uiMenuIDs = [uiMenuMax]string{"popup:0", "popup:1", "popup:2", "popup:3", "popup:4", "popup:5", "popup:6"}

func (u *nativeUI) buildPopup() {
	u.popupHits = u.popupHits[:0]
	d := u.activeDropdown()
	if d == nil {
		return
	}
	x, y, w, _ := d.panel()
	u.menuScroll = max(0, min(u.menuScroll, d.maxScroll()))
	for i := range d.visibleRows() {
		u.popupHits = append(u.popupHits, uiHit{id: uiMenuIDs[i], area: u.box(x+uiMenuPad, y+uiMenuPad+i*uiMenuRow, d.rowWidth(w), uiMenuRow), row: u.menuScroll + i + 1})
	}
}

func (u *nativeUI) refreshPopup() {
	u.buildPopup()
	u.syncEdits()
	if u.pointerInside {
		u.moveHover(u.pointer)
	}
	u.repaint()
}

func (u *nativeUI) scrollPopup(delta int) bool {
	d := u.activeDropdown()
	if d == nil {
		return false
	}
	if delta == 0 {
		return true
	}
	if u.pressID != "" {
		return true
	} // Don't replace the option under a captured press.
	u.wheelDelta += delta
	steps := u.wheelDelta / 120
	u.wheelDelta %= 120
	next := max(0, min(u.menuScroll-steps*3, d.maxScroll()))
	if next != u.menuScroll {
		u.menuScroll = next
		u.menuCursor = -1
		u.refreshPopup()
	}
	return true
}

func (u *nativeUI) hitAt(p point) *uiHit {
	if u.menuID == "" {
		return hitAt(u.hits, p)
	}
	if h := hitAt(u.popupHits, p); h != nil {
		return h
	}
	if h := hitAt(u.hits, p); h != nil && h.id == u.menuID {
		return h
	}
	return nil
}

func (u *nativeUI) moveHover(p point) bool {
	u.pointer = p
	id := ""
	if h := u.hitAt(p); h != nil {
		id = h.id
	}
	return u.setHover(id)
}

func (u *nativeUI) setHover(id string) bool {
	if id == u.hoverID {
		return false
	}
	u.hoverID = id
	return true
}

func (u *nativeUI) setPress(id string) bool {
	if id == u.pressID {
		return false
	}
	u.pressID = id
	return true
}

func (u *nativeUI) pressAt(p point) bool {
	if u.pressID != "" {
		return false
	}
	u.moveHover(p)
	if h := u.hitAt(p); h != nil {
		u.pressTarget = u.editContext("")
		u.dragStart = p
		u.dragProfile = h.profile
		return u.setPress(h.id)
	}
	u.closeDropdown()
	return false
}

func (u *nativeUI) dragTo(p point) bool {
	if u.dragProfile == "" {
		return false
	}
	if !u.dragging {
		dx, dy := int64(p.X)-int64(u.dragStart.X), int64(p.Y)-int64(u.dragStart.Y)
		slop := int64(u.unit(uiDragSlop))
		if dx*dx+dy*dy <= slop*slop {
			return false
		}
		u.dragging = true
		u.syncEdits()
	}
	u.dropProcess, u.dropBrand = u.dropAt(p)
	return true
}

func (u *nativeUI) dropAt(p point) (process, brand string) {
	for i := len(u.hits) - 1; i >= 0; i-- {
		h := &u.hits[i]
		if h.process != "" && contains(h.area, p) {
			return h.process, h.brand
		}
	}
	return "", ""
}

// Snapshot the action before clearing capture: ReleaseCapture sends
// WM_CAPTURECHANGED synchronously, and click callbacks can rebuild the tree.
func (u *nativeUI) releaseAt(p point) (click func(), process, brand, profile string) {
	if u.pressID == "" || !u.pressCurrent() {
		return nil, "", "", ""
	}
	u.moveHover(p)
	if u.dragging {
		process, brand = u.dropAt(p)
		return nil, process, brand, u.dragProfile
	}
	h := u.hitAt(p)
	if h == nil || h.id != u.pressID {
		return nil, "", "", ""
	}
	if h.row > 0 {
		d := u.activeDropdown()
		if d == nil {
			return nil, "", "", ""
		}
		choose, row := d.choose, h.row-1
		return func() { u.closeDropdown(); choose(row) }, "", "", ""
	}
	return h.click, "", "", ""
}

func (u *nativeUI) pressCurrent() bool {
	if u.pressTarget != u.editContext("") || (u.selected != "" && u.selectedDevice() == nil) {
		return false
	}
	if u.dragProfile != "" {
		_, ok := u.config.Find(u.dragProfile)
		return ok
	}
	return true
}

func (u *nativeUI) clearPress() bool {
	changed, dragged := u.pressID != "" || u.dragging, u.dragging
	u.setPress("")
	u.dragProfile, u.dropProcess, u.dropBrand, u.dragging = "", "", "", false
	if dragged {
		u.syncEdits()
	}
	return changed
}

func (u *nativeUI) cancelDrag() bool {
	if !u.clearPress() {
		return false
	}
	if u.hwnd != 0 {
		winReleaseCapture.Call()
	}
	u.repaint()
	return true
}

var (
	winSetCapture     = user32.NewProc("SetCapture")
	winReleaseCapture = user32.NewProc("ReleaseCapture")
	winGetCapture     = user32.NewProc("GetCapture")
	winTrackMouse     = user32.NewProc("TrackMouseEvent")
	winSetCursor      = user32.NewProc("SetCursor")
	winGetCursorPos   = user32.NewProc("GetCursorPos")
	winScreenToClient = user32.NewProc("ScreenToClient")
	winSetFocus       = user32.NewProc("SetFocus")
	winGetKeyState    = user32.NewProc("GetKeyState")
	winDestroy        = user32.NewProc("DestroyWindow")
	winInvalidate     = user32.NewProc("InvalidateRect")
	winGetTextLength  = user32.NewProc("GetWindowTextLengthW")
	winGetText        = user32.NewProc("GetWindowTextW")
	winGetDC          = user32.NewProc("GetDC")
	winReleaseDC      = user32.NewProc("ReleaseDC")
	gdiGetTextMetrics = gdi.NewProc("GetTextMetricsW")
)

type uiMouseTrack struct {
	size, flags uint32
	window      uintptr
	_           uint32 // TRACKMOUSEEVENT.dwHoverTime; unused for TME_LEAVE.
}

func (u *nativeUI) mouseMove(p point) {
	inside := contains(rect{R: int32(u.width), B: int32(u.height)}, p)
	if inside && !u.pointerInside {
		u.pointerInside = true
		t := uiMouseTrack{flags: tmeLeave, window: u.hwnd}
		t.size = uint32(unsafe.Sizeof(t))
		winTrackMouse.Call(uintptr(unsafe.Pointer(&t)))
	}
	hovered := false
	if inside {
		hovered = u.moveHover(p)
	} else {
		u.pointer = p
		hovered = u.setHover("")
	}
	if u.dragTo(p) || hovered {
		u.repaint()
	}
}

func (u *nativeUI) mouseDown(p point) {
	if u.menuID == "" {
		u.rememberEditFocus()
	}
	winSetFocus.Call(u.hwnd)
	if u.pressAt(p) {
		winSetCapture.Call(u.hwnd)
		u.repaint()
	}
}

func (u *nativeUI) mouseUp(p point) {
	click, process, brand, profile := u.releaseAt(p)
	if !u.clearPress() {
		return
	}
	if u.hwnd != 0 {
		winReleaseCapture.Call()
	}
	if u.pointerInside {
		u.moveHover(p)
	} else {
		u.setHover("")
	}
	switch {
	case process != "":
		u.bindProgram(process, brand, profile)
	case click != nil:
		click()
	}
	u.repaint()
}

func (u *nativeUI) keyDown(key uintptr) bool {
	if u.prompt != nil {
		if key == vkEscape {
			u.dismissPrompt()
		}
		return true
	}
	if d := u.activeDropdown(); d != nil {
		if key == vkEscape {
			u.cancelDrag()
			return u.closeDropdown()
		}
		if u.pressID != "" {
			return true
		}
		switch key {
		case vkUp, vkDown:
			step := 1
			if key == vkUp {
				step = -1
			}
			if u.menuCursor < 0 {
				u.menuCursor = u.menuScroll
			} else {
				u.menuCursor = max(0, min(d.count-1, u.menuCursor+step))
			}
			u.menuScroll = max(u.menuCursor-d.visibleRows()+1, min(u.menuScroll, u.menuCursor))
			u.refreshPopup()
			u.setHover("")
		case vkReturn:
			if row := u.menuCursor; row >= 0 && row < d.count {
				choose := d.choose
				u.closeDropdown()
				choose(row)
			}
		}
		return true
	}
	if u.importing != nil {
		if key == vkEscape && !u.busy {
			u.cancelImport()
		}
		return true
	}
	if key == vkEscape {
		return u.cancelDrag()
	}
	if key != 'A' && key != 'S' {
		return false
	}
	ctrl, _, _ := winGetKeyState.Call(vkControl)
	if ctrl&keyDownMask == 0 {
		return false
	}
	if key == 'A' && u.focusEdit != "" {
		if e := u.findEdit(u.focusEdit); e != nil && e.hwnd != 0 {
			winSend.Call(e.hwnd, emSetSel, 0, ^uintptr(0))
			return true
		}
	}
	if key == 'S' && u.savable() {
		u.save()
		return true
	}
	return false
}

// EDITs are pooled by slot, not by page. Field identities keep raw text and
// caret stable on hover, state notifications, and page-local layout changes.
type uiEditSpec struct {
	key, value string
	x, y, w, h int
	enabled    bool
}

type uiEditContext struct{ device, profile string }

type uiEditKey struct {
	key string
	uiEditContext
}

type uiEdit struct {
	hwnd              uintptr
	key, model, text  string
	context           uiEditContext
	area              rect
	visible, readonly bool
	font              uintptr
	lineHeight        int32
}

func (u *nativeUI) input(key, value string, x, y, w, h int, enabled bool) {
	if u.building {
		u.editSpecs = append(u.editSpecs, uiEditSpec{key, value, x, y, w, h, enabled})
		if enabled {
			u.hit("edit:"+key, x, y, w, h, func() {
				if h := u.editHandle(key); h != 0 {
					winSetFocus.Call(h)
				}
			})
		}
		return
	}
	border := uiInputBorder
	if u.focusEdit == key {
		border = uiAccent
	}
	u.round(x, y, w, h, 10, uiInputBG, border)
	if !enabled || u.hwnd == 0 || u.editHandle(key) == 0 {
		col := uiText
		if !enabled {
			col = uiDim
		}
		if e := u.findEdit(key); enabled && e != nil && e.context == u.editContext(key) {
			value = e.text
		}
		u.label(value, x+12, y, w-24, h, uiBody, uiNormalWeight, col, 0)
	}
}

func (u *nativeUI) editContext(key string) uiEditContext {
	switch key {
	case "programFilter":
		return uiEditContext{}
	case "name":
		return uiEditContext{profile: u.editingProfile}
	case "deviceName":
		return uiEditContext{device: u.selected}
	default:
		return uiEditContext{device: u.selected, profile: u.editingProfile}
	}
}

func (u *nativeUI) findEdit(key string) *uiEdit {
	for i := range u.edits {
		if u.edits[i].key == key {
			return &u.edits[i]
		}
	}
	return nil
}

func (u *nativeUI) editHandle(key string) uintptr {
	if e := u.findEdit(key); e != nil && e.visible {
		return e.hwnd
	}
	return 0
}

func textOf(h uintptr) string {
	n, _, _ := winGetTextLength.Call(h)
	var small [128]uint16
	buf := small[:]
	if n >= uintptr(len(buf)) {
		buf = make([]uint16, n+1)
	}
	winGetText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func (u *nativeUI) setInput(key, value string) {
	if u.busy {
		return
	}
	if e := u.findEdit(key); e != nil {
		u.setEditText(e, value)
	}
}

func (u *nativeUI) setEditText(e *uiEdit, value string) {
	if e.text == value {
		return
	}
	e.text = value
	if e.hwnd != 0 {
		was := u.syncingEdits
		u.syncingEdits = true
		winSend.Call(e.hwnd, wmSetText, 0, uintptr(unsafe.Pointer(utf(value))))
		u.syncingEdits = was
	}
}

func (u *nativeUI) syncEdits() {
	if !u.visible || u.hwnd == 0 || u.syncingEdits || u.building {
		return
	}
	u.syncingEdits = true
	defer func() { u.syncingEdits = false }()
	var popup rect
	if d := u.activeDropdown(); d != nil {
		x, y, w, h := d.panel()
		popup = u.box(x, y, w, h)
	}
	for i := range u.edits {
		e := &u.edits[i]
		if i >= len(u.editSpecs) {
			u.showEdit(e, false)
			continue
		}
		s := u.editSpecs[i]
		if !s.enabled {
			// An online capability probe can retire an offline headset input.
			if s.key == "micGain" && e.key == s.key && e.context == u.editContext(e.key) && e.text != e.model {
				u.parkEdit(e)
			}
			u.showEdit(e, false)
			continue
		}
		context := u.editContext(s.key)
		if e.key != s.key || e.context != context || e.model != s.value {
			e.key, e.context, e.model = s.key, context, s.value
			u.setEditText(e, s.value)
		}
		key := uiEditKey{s.key, context}
		if raw, ok := u.parkedEdits[key]; ok {
			u.setEditText(e, raw)
			delete(u.parkedEdits, key)
		}
		if u.prompt != nil || u.dragging || (popup != (rect{}) && intersects(popup, u.box(s.x, s.y, s.w, s.h))) {
			u.showEdit(e, false)
			continue
		}
		if e.hwnd == 0 {
			const editStyle = wsChild | wsTabStop | esAutoHScroll
			e.hwnd, _, _ = winCreate.Call(0, uintptr(unsafe.Pointer(utf("EDIT"))), uintptr(unsafe.Pointer(utf(e.text))), editStyle, 0, 0, 0, 0, u.hwnd, uintptr(100+i), u.instance, 0)
			if e.hwnd == 0 {
				continue
			}
			winSend.Call(e.hwnd, emSetLimitText, 120, 0)                      // 60 supplementary characters
			winSend.Call(e.hwnd, emSetMargins, ecLeftMargin|ecRightMargin, 0) // Container supplies padding.
		}
		font := u.fonts.get(u.unit(uiBody), uiNormalWeight, false)
		if font != e.font || e.lineHeight == 0 {
			winSend.Call(e.hwnd, wmSetFont, font, 1)
			e.font = font
			e.lineHeight = editLineHeight(e.hwnd, font, int32(u.unit(uiBody+3)))
		}
		if e.readonly != u.busy {
			var ro uintptr
			if u.busy {
				ro = 1
			}
			winSend.Call(e.hwnd, emSetReadOnly, ro, 0)
			e.readonly = u.busy
		}
		box := u.box(s.x+11, s.y, s.w-22, s.h)
		// Center the font line, not an arbitrary window height. The extra
		// pixel above and below the line leaves room for EDIT's formatting inset.
		h := min(box.B-box.T, e.lineHeight+2)
		y := box.T + (box.B-box.T-h)/2
		r := rect{box.L, y, box.R, y + h}
		if r != e.area {
			winSetWindowPos.Call(e.hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(max(1, r.R-r.L)), uintptr(max(1, r.B-r.T)), swpNoActivate|swpNoZOrder)
			e.area = r
		}
		u.showEdit(e, true)
	}
}

func editLineHeight(hwnd, font uintptr, fallback int32) int32 {
	dc, _, _ := winGetDC.Call(hwnd)
	if dc == 0 {
		return fallback
	}
	defer winReleaseDC.Call(hwnd, dc)
	if font != 0 {
		old, _, _ := gdiSelect.Call(dc, font)
		if old != 0 && old != ^uintptr(0) {
			defer gdiSelect.Call(dc, old)
		}
	}
	var metrics [15]int32 // TEXTMETRICW is 60 bytes; tmHeight is its first LONG.
	if ok, _, _ := gdiGetTextMetrics.Call(dc, uintptr(unsafe.Pointer(&metrics))); ok != 0 {
		return metrics[0]
	}
	return fallback
}

func (u *nativeUI) showEdit(e *uiEdit, visible bool) {
	if e.hwnd == 0 || e.visible == visible {
		return
	}
	e.visible = visible
	if visible {
		winShow.Call(e.hwnd, swShowNoActivate)
		return
	}
	if u.focusEdit == e.key {
		winSetFocus.Call(u.hwnd)
		u.focusEdit = ""
	}
	winShow.Call(e.hwnd, swHide)
}

func (u *nativeUI) editCommand(hwnd, code uintptr) bool {
	if hwnd == 0 {
		return false
	}
	for i := range u.edits {
		e := &u.edits[i]
		if e.hwnd != hwnd {
			continue
		}
		switch code {
		case enSetFocus:
			if e.visible && u.focusEdit != e.key {
				u.focusEdit = e.key
				u.repaint()
			}
		case enKillFocus:
			if u.focusEdit == e.key {
				u.focusEdit = ""
				u.repaint()
			}
		case enChange:
			if !u.syncingEdits && !u.busy {
				if v := textOf(hwnd); v != e.text {
					e.text = v
					if e.key == "programFilter" {
						u.programFilter, u.programPage = v, 0
						u.layout()
						return true
					}
					u.note = ""
					u.noteError = false
					wasDirty := u.dirty
					u.syncDirty()
					if wasDirty != u.dirty || e.key == "sleep" || e.key == "rapooSleep" || e.key == "name" || e.key == "deviceName" {
						u.layout()
					} else if e.key == "micGain" {
						u.updateHeadsetGainPreview()
						u.repaint()
					} else {
						u.repaint()
					}
				}
			}
		}
		return true
	}
	return false
}

func (u *nativeUI) editValue(key string) (string, bool) {
	for i, s := range u.editSpecs {
		if s.key == key && s.enabled && i < len(u.edits) {
			e := &u.edits[i]
			if e.key == key && e.context == u.editContext(key) {
				return strings.TrimSpace(e.text), true
			}
		}
	}
	return "", false
}

func (u *nativeUI) destroyEdits() {
	for i := range u.edits {
		e := &u.edits[i]
		if e.hwnd != 0 {
			winDestroy.Call(e.hwnd)
		}
		*e = uiEdit{}
	}
	u.focusEdit = ""
}

func (u *nativeUI) fail(err error) {
	u.note, u.noteError = err.Error(), true
	u.layout()
}

func (u *nativeUI) validEdits() bool {
	if err := u.collect(); err != nil {
		u.fail(err)
		return false
	}
	return true
}

func (u *nativeUI) change(fn func()) {
	if u.busy || !u.validEdits() {
		return
	}
	fn()
	u.pruneRestoredOverride(&u.config)
	// This mutation may supersede text collected from the active EDIT.
	u.dirty = len(u.parkedEdits) != 0 || !equalDraft(u.config, u.state.Config)
	u.note, u.noteError = "", false
	u.layout()
}

func (u *nativeUI) navigate(view string) {
	if u.view == view || !u.validEdits() {
		return
	}
	u.cancelDrag()
	u.menuID = ""
	u.view = view
	if !u.busy {
		u.note, u.noteError = "", false
	}
	u.layout()
}

func (u *nativeUI) savable() bool {
	return u.view == "profiles" || (u.selectedDevice() != nil && isDeviceView(u.view))
}

func (u *nativeUI) repaint() {
	u.sceneDirty = true
	if u.visible && u.hwnd != 0 {
		winInvalidate.Call(u.hwnd, 0, 0)
	}
}

func validateEditText(key, value string, required bool) error {
	if required && value == "" {
		return fmt.Errorf("%s须为 1–60 个字符", key)
	}
	if len([]rune(value)) > 60 {
		return fmt.Errorf("%s不能超过 60 个字符", key)
	}
	return nil
}
