package main

import (
	"syscall"
	"unsafe"

	"mousehub/internal/hub"
)

// CF_UNICODETEXT requires a movable, NUL-terminated allocation. Windows owns
// the handle only after SetClipboardData succeeds.
func copyUnicode(hwnd uintptr, text string) bool {
	const movable, unicodeText = 2, 13
	data, err := syscall.UTF16FromString(text)
	if err != nil || hwnd == 0 {
		return false
	}
	size := uintptr(len(data)) * 2
	h, _, _ := kernel32.NewProc("GlobalAlloc").Call(movable, size)
	if h == 0 {
		return false
	}
	defer func() {
		if h != 0 {
			kernel32.NewProc("GlobalFree").Call(h)
		}
	}()
	ptr, _, _ := kernel32.NewProc("GlobalLock").Call(h)
	if ptr == 0 {
		return false
	}
	kernel32.NewProc("RtlMoveMemory").Call(ptr, uintptr(unsafe.Pointer(&data[0])), size)
	kernel32.NewProc("GlobalUnlock").Call(h)
	if r, _, _ := user32.NewProc("OpenClipboard").Call(hwnd); r == 0 {
		return false
	}
	defer user32.NewProc("CloseClipboard").Call()
	if r, _, _ := user32.NewProc("EmptyClipboard").Call(); r == 0 {
		return false
	}
	if r, _, _ := user32.NewProc("SetClipboardData").Call(unicodeText, h); r == 0 {
		return false
	}
	h = 0
	return true
}

func (u *nativeUI) refreshDevice(id string) {
	if !u.visible || !u.foregroundActive || u.engine == nil || u.busy {
		return
	}
	read := u.engine.PrepareRefresh(id)
	u.runWork("正在刷新…", func() uiWorkResult {
		if err := read(); err != nil {
			return uiWorkResult{failed: true, note: err.Error()}
		}
		return uiWorkResult{}
	})
}

func (u *nativeUI) copyDiagnostics() {
	if !u.visible || !u.foregroundActive || u.busy {
		return
	}
	u.note, u.noteError = "诊断摘要已复制", false
	var counters hub.Counters
	if u.engine != nil {
		counters = u.engine.Counters()
	}
	if !copyUnicode(u.hwnd, u.state.Diagnostics(u.selected, appVersion, counters).Summary()) {
		u.note, u.noteError = "无法访问剪贴板，请重试", true
	}
	u.layout()
}

func (u *nativeUI) diagnosticsPanel() {
	u.card(692, 82, 560, 256, 16)
	u.label("设备诊断", 712, 102, 280, 36, 23, uiBold, uiText, 0)
	d := u.selectedDevice()
	name, status, fg, bg := "未连接设备", "", uiMuted, uiSub
	if d != nil {
		if u.building {
			u.text.diagnosticName = u.displayName(*d)
		}
		name = u.text.diagnosticName
		status, fg, bg = deviceConnectionText(d)
		switch {
		case u.state.Conflicts[d.Brand]:
			status, fg, bg = "请退出其他驱动软件", uiAmber, uiAmberBG
		case u.state.RefreshingID == d.ID && u.foregroundActive:
			status, fg, bg = "正在刷新…", uiAccentHover, uiSelectedBG
		case !deviceOnline(d):
			fg, bg = uiAmber, uiAmberBG
		case d.CanRetry():
			status, fg, bg = "请刷新重试", uiAmber, uiAmberBG
		}
	}
	u.round(712, 156, 520, 66, 12, uiSub, uiBorder)
	u.label(name, 730, 156, 320, 66, 16, 600, uiText, 0)
	if status != "" {
		u.chip(status, 1066, 175, 148, 28, fg, bg)
	}
	free := !u.busy && u.state.RefreshingID == ""
	single := free && d != nil && !u.state.Conflicts[d.Brand]
	const y, width = 254, 168
	if u.building {
		if single {
			u.hit("diag:current", 712, y, width, 42, func() { u.refreshDevice(u.selected) })
		}
		if free {
			u.hit("diag:all", 888, y, width, 42, func() { u.refreshDevice("") })
		}
		if !u.busy {
			u.hit("diag:copy", 1064, y, width, 42, u.copyDiagnostics)
		}
	}
	u.button("diag:current", "刷新当前设备", "", 712, y, width, 42, uiNormal, single)
	u.button("diag:all", "刷新全部设备", "", 888, y, width, 42, uiNormal, free)
	u.button("diag:copy", "复制诊断摘要", "", 1064, y, width, 42, uiPrimary, !u.busy)
}
