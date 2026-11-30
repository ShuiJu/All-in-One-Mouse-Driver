package main

import (
	"fmt"
	"log"
	"mousehub/internal/hub"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var gdi = syscall.NewLazyDLL("gdi32.dll")
var winCreate = user32.NewProc("CreateWindowExW")
var winPost = user32.NewProc("PostMessageW")
var winSend = user32.NewProc("SendMessageW")
var winShow = user32.NewProc("ShowWindow")
var winTrayIcon = shell32.NewProc("Shell_NotifyIconW")
var gdiStock = gdi.NewProc("GetStockObject")
var gdiSetBkColor = gdi.NewProc("SetBkColor")
var gdiSetBrushColor = gdi.NewProc("SetDCBrushColor")
var nativeCurrent *nativeUI

const appUpdate = 0x8002
const appLayout = 0x8003
const appQAView = 0x8006

var winSystemDPI = user32.NewProc("GetDpiForSystem")
var winDefWindow = user32.NewProc("DefWindowProcW")
var winIsVisible = user32.NewProc("IsWindowVisible")

type rect struct{ L, T, R, B int32 }
type point struct{ X, Y int32 }
type winMsg struct {
	H       uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type winClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	IconSmall                          uintptr
}
type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Area               rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type drawItem struct {
	Type, ID, ItemID, Action, State uint32
	Window, DC                      uintptr
	Area                            rect
	Data                            uintptr
}
type nativeUI struct {
	editingProfile                                                        string
	profilePage, programPage, devicePage                                  int
	hwnd, instance, callback, hook, hookCallback, deviceNotify            uintptr
	arrowCursor, handCursor                                               uintptr
	engine                                                                *hub.Engine
	state                                                                 hub.State
	config                                                                hub.Config
	data, view, brand, selected, note, windowProfile                      string
	dirty, busy, visible, noteError, recoveryInput, recoveryInputNotified bool
	width, height                                                         int
	canvas                                                                renderCanvas
	fonts                                                                 fontCache
	hits, popupHits                                                       []uiHit
	dropdowns                                                             []uiDropdown
	edits                                                                 [uiEditCount]uiEdit
	editSpecs                                                             []uiEditSpec
	building, syncingEdits                                                bool
	focusEdit, hoverID, pressID, menuID                                   string
	menuScroll, wheelDelta                                                int
	pointer, dragStart                                                    point
	pointerInside, dragging                                               bool
	dragProfile, dropProcess                                              string
	tray                                                                  notifyIcon
	taskbarMessage                                                        uint32
	results                                                               chan uiWorkResult
	closeOnce                                                             sync.Once
}

func newNativeUI(e *hub.Engine, data string) (*nativeUI, error) {
	u := &nativeUI{engine: e, data: data, view: "home", brand: "lamzu", width: uiWidth, height: uiHeight, results: make(chan uiWorkResult, 1)}
	u.state = e.Snapshot()
	u.config = hub.Clone(u.state.Config)
	u.editingProfile = u.config.Active
	nativeCurrent = u
	enableModernDPI()
	loadAppIcon()
	u.instance, _, _ = kernel32.NewProc("GetModuleHandleW").Call(0)
	u.callback = syscall.NewCallback(nativeWndProc)
	loadCursor := user32.NewProc("LoadCursorW")
	u.arrowCursor, _, _ = loadCursor.Call(0, 32512)
	u.handCursor, _, _ = loadCursor.Call(0, 32649)
	wc := winClass{Proc: u.callback, Instance: u.instance, Cursor: u.arrowCursor, Name: utf(windowClassName())}
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Icon = logoIcon
	if wc.Icon == 0 {
		wc.Icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 {
		releaseEmbeddedAssets()
		return nil, fmt.Errorf("register window: %v", err)
	}
	started := false
	defer func() {
		if !started {
			if u.hwnd != 0 {
				user32.NewProc("DestroyWindow").Call(u.hwnd)
			}
			u.cleanup()
		}
	}()
	screenW, _, _ := user32.NewProc("GetSystemMetrics").Call(0)
	screenH, _, _ := user32.NewProc("GetSystemMetrics").Call(1)
	dpi := 96
	if winSystemDPI.Find() == nil {
		if v, _, _ := winSystemDPI.Call(); v != 0 {
			dpi = int(v)
		}
	}
	scale := min(1.25, max(1.0, float64(dpi)/96.0))
	width, height := int(1280*scale), int(820*scale)
	if screenW > 80 {
		width = min(int(screenW)-80, width)
	}
	if screenH > 80 {
		height = min(int(screenH)-80, height)
	}
	// Fixed-size window: caption, system menu and minimize only; no sizing frame
	// or maximize box. WS_CLIPCHILDREN protects child controls during paint.
	u.hwnd, _, err = winCreate.Call(0, uintptr(unsafe.Pointer(wc.Name)), uintptr(unsafe.Pointer(utf(windowTitle()))), 0x02CA0000, uintptr(max(0, (int(screenW)-width)/2)), uintptr(max(0, (int(screenH)-height)/2)), uintptr(width), uintptr(height), 0, 0, u.instance, 0)
	if u.hwnd == 0 {
		return nil, fmt.Errorf("create window: %v", err)
	}
	u.updateWindowTitle(u.state)
	if logoIcon != 0 {
		winSend.Call(u.hwnd, 0x0080, 0, logoIcon) // WM_SETICON ICON_SMALL
		winSend.Call(u.hwnd, 0x0080, 1, logoIcon) // WM_SETICON ICON_BIG
	}
	var area rect
	user32.NewProc("GetClientRect").Call(u.hwnd, uintptr(unsafe.Pointer(&area)))
	u.width = int(area.R)
	u.height = int(area.B)
	applyDarkWindowChrome(u.hwnd, uiBG, 0x1E2636)
	u.tray = notifyIcon{Window: u.hwnd, ID: 1, Flags: 7, Callback: 0x8001, Icon: wc.Icon}
	u.tray.Size = uint32(unsafe.Sizeof(u.tray))
	copy(u.tray.Tip[:], utf16.Encode([]rune("Mouse Hub · 双击打开 / 右键退出")))
	if err := u.addTrayIcon(); err != nil {
		return nil, err
	}
	t, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(utf("TaskbarCreated"))))
	u.taskbarMessage = uint32(t)
	u.hookCallback = syscall.NewCallback(func(h uintptr, event uint32, window uintptr, obj, child int32, thread, ms uint32) uintptr {
		e.Wake()
		return 0
	})
	u.hook, _, _ = user32.NewProc("SetWinEventHook").Call(3, 3, 0, u.hookCallback, 0, 0, 0)
	if u.hook == 0 && !qaMode {
		return nil, fmt.Errorf("无法监听前台窗口事件")
	}
	if qaMode {
		started = true
		return u, nil
	}
	// Register the HID interface class; Windows broadcasts arrivals/removals.
	type devFilter struct {
		Size, Type, Reserved uint32
		Class                syscall.GUID
		Name                 uint16
	}
	filter := devFilter{Type: 5, Class: syscall.GUID{Data1: 0x4d1e55b2, Data2: 0xf16f, Data3: 0x11cf, Data4: [8]byte{0x88, 0xcb, 0, 0x11, 0x11, 0, 0, 0x30}}}
	filter.Size = uint32(unsafe.Sizeof(filter))
	u.deviceNotify, _, _ = user32.NewProc("RegisterDeviceNotificationW").Call(u.hwnd, uintptr(unsafe.Pointer(&filter)), 0)
	started = true
	return u, nil
}

func (u *nativeUI) addTrayIcon() error {
	if r, _, callErr := winTrayIcon.Call(0, uintptr(unsafe.Pointer(&u.tray))); r == 0 {
		if !qaMode {
			return fmt.Errorf("无法创建系统托盘图标")
		}
		log.Printf("QA: 无法创建系统托盘图标，继续启动：%v", callErr)
	}
	return nil
}

func nativeWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	u := nativeCurrent
	if u == nil {
		r, _, _ := winDefWindow.Call(hwnd, msg, wp, lp)
		return r
	}
	switch msg {
	case 0x001C: // WM_ACTIVATEAPP
		if wp != 0 {
			u.engine.RefreshDevices()
		} else {
			u.cancelDrag()
		}
	case wmInput:
		if u.recoveryInput && !u.recoveryInputNotified {
			u.recoveryInputNotified = u.engine.NotifyMouseActivity(rawInputDevicePath(lp))
		}
		// Foreground WM_INPUT needs DefWindowProc to release OS resources.
		if uint8(wp) != 0 {
			return 0
		}
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC (read-only EDIT)
		gdiTextColor.Call(wp, rgb(int(uiText)))
		gdiSetBkColor.Call(wp, rgb(int(uiInputBG)))
		brush, _, _ := gdiStock.Call(18) // DC_BRUSH
		gdiSetBrushColor.Call(wp, rgb(int(uiInputBG)))
		return brush
	case 0x000F: // WM_PAINT
		u.paint(hwnd)
		return 0
	case 0x0005: // WM_SIZE
		if wp == 1 { // SIZE_MINIMIZED
			u.suspendCanvas()
		} else {
			u.width, u.height = int(lp&65535), int((lp>>16)&65535)
			if u.hwnd != 0 && !u.visible {
				shown, _, _ := winIsVisible.Call(hwnd)
				if shown != 0 {
					u.resumeCanvas()
				}
			}
			if u.visible {
				winPost.Call(hwnd, appLayout, 0, 0)
			}
		}
		return 0
	case 0x02E0: // WM_DPICHANGED
		if lp != 0 {
			r := (*rect)(unsafe.Pointer(lp))
			winSetWindowPos.Call(hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x0014)
		}
		return 0
	case 0x0020: // WM_SETCURSOR / HTCLIENT
		if wp == hwnd && uint16(lp) == 1 {
			cursor := u.arrowCursor
			var p point
			winGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
			winScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
			if u.hitAt(p) != nil {
				cursor = u.handCursor
			}
			winSetCursor.Call(cursor)
			return 1
		}
	case 0x0200: // WM_MOUSEMOVE
		u.mouseMove(messagePoint(lp))
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		u.pointerInside = false
		if u.setHover("") {
			u.repaint()
		}
		return 0
	case 0x0201, 0x0203: // WM_LBUTTONDOWN, WM_LBUTTONDBLCLK
		u.mouseDown(messagePoint(lp))
		return 0
	case 0x0202: // WM_LBUTTONUP
		u.mouseUp(messagePoint(lp))
		return 0
	case 0x0215, 0x001F: // WM_CAPTURECHANGED, WM_CANCELMODE
		if u.clearPress() {
			u.repaint()
		}
		if msg == 0x001F {
			if h, _, _ := winGetCapture.Call(); h == hwnd {
				winReleaseCapture.Call()
			}
		}
		return 0
	case 0x020A: // WM_MOUSEWHEEL
		if u.scrollPopup(int(int16(wp >> 16))) {
			return 0
		}
	case 0x0100: // WM_KEYDOWN (EDIT key messages are also handled in run)
		if u.keyDown(wp) {
			return 0
		}
	case 0x0111: // WM_COMMAND
		if u.editCommand(lp, wp>>16) {
			return 0
		}
	case 0x0010: // WM_CLOSE
		u.hide()
		return 0
	case 0x0002: // WM_DESTROY
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	case 0x0219: // WM_DEVICECHANGE
		if qaMode {
			return 0
		}
		if wp == 0x8004 {
			u.engine.DeviceRemoved(deviceNotificationPath(lp))
		}
		if wp == 0x8000 {
			u.engine.DevicesChanged()
		}
		return 0
	case 0x8001:
		if lp == 0x203 {
			u.show()
		}
		if lp == 0x205 {
			u.trayMenu()
		}
		return 0
	case 0x8004:
		u.show()
		return 0
	case appLayout:
		if u.visible {
			u.layout()
		}
		return 0
	case appUpdate:
		u.onEngineUpdate()
		return 0
	case appQAView:
		if qaMode && wp < uintptr(len(uiPages)) {
			u.navigate(uiPages[wp].id)
			u.closeDropdown()
			if lp == 1 && len(u.dropdowns) > 0 {
				u.toggleDropdown(u.dropdowns[0].id)
			}
			return 0
		}
	}
	if uint32(msg) == u.taskbarMessage && u.taskbarMessage != 0 {
		_ = u.addTrayIcon()
		return 0
	}
	r, _, _ := winDefWindow.Call(hwnd, msg, wp, lp)
	return r
}

// DEV_BROADCAST_DEVICEINTERFACE_W has a 28-byte fixed header followed by a
// UTF-16 interface name. Ignore global devnode broadcasts: HID registration
// already supplies the interface-specific arrival/removal notifications.
func deviceNotificationPath(lp uintptr) string {
	if lp == 0 {
		return ""
	}
	header := (*[3]uint32)(unsafe.Pointer(lp))
	size := header[0]
	if header[1] != 5 || size < 30 || size > 65536 {
		return ""
	}
	name := unsafe.Slice((*uint16)(unsafe.Pointer(lp+28)), (size-28)/2)
	return syscall.UTF16ToString(name)
}
func (u *nativeUI) run(hidden bool) {
	if hidden {
		u.hide()
	} else {
		u.show()
	}
	var m winMsg
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if m.Message == 0x100 && m.H != u.hwnd && u.keyDown(m.W) {
			continue
		}
		var handled uintptr
		if u.focusEdit != "" || m.Message == 0x100 && m.W == 9 {
			handled, _, _ = user32.NewProc("IsDialogMessageW").Call(u.hwnd, uintptr(unsafe.Pointer(&m)))
		}
		if handled == 0 {
			user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
func (u *nativeUI) notify() { winPost.Call(u.hwnd, appUpdate, 0, 0) }
func (u *nativeUI) syncRecoveryInput(enabled bool) {
	if u.recoveryInput == enabled {
		return
	}
	if err := setRecoveryMouseInput(u.hwnd, enabled); err != nil {
		if enabled {
			u.note, u.noteError = "无法监听鼠标恢复活动："+err.Error(), true
		}
		return
	}
	u.recoveryInput = enabled
}

func (u *nativeUI) updateWindowTitle(state hub.State) {
	id := state.Config.Active
	if state.Config.AutoEnabled {
		device := hub.Device{Brand: u.brand}
		for i := range state.Devices {
			if state.Devices[i].ID == u.selected {
				device = state.Devices[i]
				break
			}
		}
		if device.Profile != "" {
			id = device.Profile
		} else {
			_, id = state.Config.Resolve(device, state.Foreground)
		}
	}
	profile, ok := state.Config.Find(id)
	if !ok {
		profile, ok = state.Config.Find(state.Config.Active)
	}
	if !ok || u.hwnd == 0 || u.windowProfile == profile.Name {
		return
	}
	winSend.Call(u.hwnd, 0x000C, 0, uintptr(unsafe.Pointer(utf(windowTitle()+": "+profile.Name))))
	u.windowProfile = profile.Name
}
func (u *nativeUI) onEngineUpdate() {
	var completed *uiWorkResult
	select {
	case result := <-u.results:
		completed = &result
	default:
	}
	next, ok := u.engine.TrySnapshot()
	if !ok {
		if completed == nil {
			return
		}
		next = completed.state
	}
	if completed != nil {
		u.busy, u.note, u.noteError = false, completed.note, completed.failed
		if completed.committed {
			u.dirty = false
		}
	}
	if !qaMode {
		u.syncRecoveryInput(u.engine.NeedsRecovery())
	}
	u.recoveryInputNotified = false
	if !u.visible {
		u.updateWindowTitle(next)
		return
	}
	// Collect against the old device before layout reassigns the pooled input.
	if completed == nil && !u.busy {
		if old := u.selectedDevice(); old != nil {
			retained := false
			for i := range next.Devices {
				if next.Devices[i].ID == old.ID {
					retained = true
					break
				}
			}
			if !retained {
				u.validEdits()
			}
		}
	}
	u.state = next
	if !u.dirty && !u.busy {
		u.config = hub.Clone(next.Config)
	}
	u.layout()
}

func (u *nativeUI) resumeCanvas() {
	if u.visible {
		return
	}
	u.visible = true
	if next, ok := u.engine.TrySnapshot(); ok {
		u.state = next
		if !u.dirty && !u.busy {
			u.config = hub.Clone(next.Config)
		}
	}
	u.engine.SetVisible(true)
}

func (u *nativeUI) show() {
	u.resumeCanvas()
	winShow.Call(u.hwnd, 9)
	user32.NewProc("SetForegroundWindow").Call(u.hwnd)
	u.layout()
}

func (u *nativeUI) hide() {
	u.suspendCanvas()
	winShow.Call(u.hwnd, 0)
}

func (u *nativeUI) suspendCanvas() {
	if u.visible {
		u.validEdits()
	}
	u.visible = false
	u.engine.SetVisible(false)
	u.cancelDrag()
	u.menuID, u.hoverID, u.pointerInside = "", "", false
	u.destroyEdits()
	u.canvas.destroy()
	u.fonts.destroy()
	releaseMouseImages()
	u.hits, u.popupHits, u.dropdowns, u.editSpecs = nil, nil, nil, nil
}
func (u *nativeUI) cleanup() {
	u.closeOnce.Do(func() {
		u.syncRecoveryInput(false)
		if u.hook != 0 {
			user32.NewProc("UnhookWinEvent").Call(u.hook)
		}
		if u.deviceNotify != 0 {
			user32.NewProc("UnregisterDeviceNotification").Call(u.deviceNotify)
		}
		winTrayIcon.Call(2, uintptr(unsafe.Pointer(&u.tray)))
		nativeCurrent = nil
		u.destroyEdits()
		u.canvas.destroy()
		u.fonts.destroy()
		releaseEmbeddedAssets()
		user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(utf(windowClassName()))), u.instance)
		if instanceHandle != 0 {
			syscall.CloseHandle(syscall.Handle(instanceHandle))
		}
	})
}
func (u *nativeUI) trayMenu() {
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	defer user32.NewProc("DestroyMenu").Call(m)
	user32.NewProc("AppendMenuW").Call(m, 0, 1, uintptr(unsafe.Pointer(utf("打开 Mouse Hub"))))
	user32.NewProc("AppendMenuW").Call(m, 0, 2, uintptr(unsafe.Pointer(utf("退出"))))
	var p point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	user32.NewProc("SetForegroundWindow").Call(u.hwnd)
	c, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x102, uintptr(p.X), uintptr(p.Y), 0, u.hwnd, 0)
	if c == 1 {
		u.show()
	}
	if c == 2 {
		u.quit()
	}
}
func (u *nativeUI) quit() {
	if u.busy {
		return
	}
	if u.dirty {
		r, _, _ := user32.NewProc("MessageBoxW").Call(u.hwnd, uintptr(unsafe.Pointer(utf("尚有未保存的更改。放弃更改并退出？"))), uintptr(unsafe.Pointer(utf("Mouse Hub"))), 0x24)
		if r != 6 {
			return
		}
	}
	u.destroyEdits()
	winDestroy.Call(u.hwnd)
}

type uiWorkResult struct {
	state             hub.State
	note              string
	failed, committed bool
}

// Interface errors from applying a saved config must not make an already
// committed change appear unsaved. Validation and disk errors stay dirty.
type uiApplyError struct{ error }

func (u *nativeUI) work(fn func() error, success string) {
	u.startWork(fn, "正在处理…", success)
}

func (u *nativeUI) startWork(fn func() error, pending, success string) {
	if u.busy {
		return
	}
	u.busy, u.note, u.noteError = true, pending, false
	u.layout()
	go func() {
		result := uiWorkResult{note: success, committed: true}
		if err := fn(); err != nil {
			_, result.committed = err.(uiApplyError)
			result.note, result.failed = err.Error(), true
		}
		result.state = u.engine.Snapshot()
		u.results <- result
		u.notify()
	}()
}
