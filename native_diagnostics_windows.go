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
		return uiWorkResult{note: "已完成刷新"}
	})
}

func (u *nativeUI) copyDiagnostics() {
	if !u.visible || !u.foregroundActive || u.busy {
		return
	}
	u.note, u.noteError = "诊断摘要已复制", false
	if !copyUnicode(u.hwnd, u.text.diagnostics.Summary()) {
		u.note, u.noteError = "无法访问剪贴板，请重试", true
	}
	u.layout()
}

func (u *nativeUI) diagnosticsPanel() {
	u.card(692, 82, 560, 398, 16)
	u.label("设备诊断", 712, 99, 220, 36, 23, 700, uiText, 0)
	if u.building {
		var counters hub.Counters
		if u.engine != nil {
			counters = u.engine.Counters()
		}
		u.text.diagnostics = u.state.Diagnostics(u.selected, appVersion, counters)
	}
	for i, line := range u.text.diagnostics.Lines[1:] {
		u.label(line, 712, 144+i*33, 520, 32, 13, 500, uiMuted, 0)
	}
	d := u.selectedDevice()
	free := !u.busy && u.state.RefreshingID == ""
	single := free && d != nil && !u.state.Conflicts[d.Brand]
	retry := single && d.CanRetry()
	if u.building {
		if single {
			u.hit("diag:current", 712, 406, 124, 42, func() { u.refreshDevice(u.selected) })
		}
		if free {
			u.hit("diag:all", 844, 406, 124, 42, func() { u.refreshDevice("") })
		}
		if retry {
			u.hit("diag:retry", 976, 406, 124, 42, func() { u.refreshDevice(u.selected) })
		}
		if !u.busy {
			u.hit("diag:copy", 1108, 406, 124, 42, u.copyDiagnostics)
		}
	}
	u.button("diag:current", "刷新当前设备", "", 712, 406, 124, 42, uiNormal, single)
	u.button("diag:all", "刷新全部设备", "", 844, 406, 124, 42, uiNormal, free)
	u.button("diag:retry", "重试失败读取", "", 976, 406, 124, 42, uiNormal, retry)
	u.button("diag:copy", "复制诊断摘要", "", 1108, 406, 124, 42, uiPrimary, !u.busy)
}
