package main

import (
	"fmt"
	"log"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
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
var winGetForegroundWindow = user32.NewProc("GetForegroundWindow")
var winTrayIcon = shell32.NewProc("Shell_NotifyIconW")
var winGetMessage = user32.NewProc("GetMessageW")
var winTranslateMessage = user32.NewProc("TranslateMessage")
var winDispatchMessage = user32.NewProc("DispatchMessageW")
var winIsDialogMessage = user32.NewProc("IsDialogMessageW")
var gdiStock = gdi.NewProc("GetStockObject")
var gdiSetBkColor = gdi.NewProc("SetBkColor")
var gdiSetBrushColor = gdi.NewProc("SetDCBrushColor")
var nativeCurrent *nativeUI

const (
	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmSetText         = 0x000C
	wmPaint           = 0x000F
	wmClose           = 0x0010
	wmEraseBackground = 0x0014
	wmActivateApp     = 0x001C
	wmCancelMode      = 0x001F
	wmSetCursor       = 0x0020
	wmSetFont         = 0x0030
	wmSetIcon         = 0x0080
	wmKeyDown         = 0x0100
	wmCommand         = 0x0111
	wmCtlColorEdit    = 0x0133
	wmCtlColorStatic  = 0x0138
	wmMouseMove       = 0x0200
	wmLButtonDown     = 0x0201
	wmLButtonUp       = 0x0202
	wmLButtonDblClk   = 0x0203
	wmRButtonUp       = 0x0205
	wmMouseWheel      = 0x020A
	wmCaptureChanged  = 0x0215
	wmPowerBroadcast  = 0x0218
	wmDeviceChange    = 0x0219
	wmMouseLeave      = 0x02A3
	wmDPIChanged      = 0x02E0

	wmApp       = 0x8000
	appTray     = wmApp + 1
	appUpdate   = wmApp + 2
	appLayout   = wmApp + 3
	appShow     = wmApp + 4
	appQAView   = wmApp + 6
	appQASelect = wmApp + 7
	appQADevice = wmApp + 8
	appQATab    = wmApp + 9

	wsClipChildren = 0x02000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010

	swHide                = 0
	swShowNoActivate      = 8
	swRestore             = 9
	sizeMinimized         = 1
	htClient              = 1
	dcBrush               = 18
	nifMessage            = 1
	nifIcon               = 2
	nifTip                = 4
	nimAdd                = 0
	nimDelete             = 2
	pbtAPMSuspend         = 0x0004
	pbtAPMResumeSuspend   = 0x0007
	pbtAPMResumeAutomatic = 0x0012
	dbtDevNodesChanged    = 0x0007
	dbtDeviceArrival      = 0x8000
	dbtRemoveComplete     = 0x8004
	dbtDevInterface       = 5
	vkTab                 = 9
	tpmRightButton        = 0x0002
	tpmReturnCmd          = 0x0100
	mbYesNo               = 0x0004
	mbIconQuestion        = 0x0020
	idYes                 = 6
	eventSystemForeground = 0x0003
	wineventOutOfContext  = 0x0000
	idcArrow              = 32512
	idcHand               = 32649
	idiApplication        = 32512
	iconSmall             = 0
	iconBig               = 1
)

const (
	qaNoPopup = iota
	qaLODPopup
	qaProfilePopup
	qaMicGainPopup
)

var winDefWindow = user32.NewProc("DefWindowProcW")
var winIsVisible = user32.NewProc("IsWindowVisible")
var winReadProcessMemory = kernel32.NewProc("ReadProcessMemory")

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
type uiWindow struct {
	hwnd, instance          uintptr
	callback                uintptr
	hook, hookCallback      uintptr
	deviceNotify            uintptr
	arrowCursor, handCursor uintptr
	tray                    notifyIcon
	taskbarMessage          uint32
	windowProfile           string
	visible                 bool
	foregroundActive        bool
	width, height           int
	canvas                  renderCanvas
	sceneDirty              bool
	fonts                   fontCache
	closeOnce               sync.Once
}

type uiInteraction struct {
	hits, popupHits                     []uiHit
	dropdowns                           []uiDropdown
	edits                               [uiEditCount]uiEdit
	parkedEdits                         map[uiEditKey]string
	editSpecs                           []uiEditSpec
	building, syncingEdits              bool
	focusEdit                           string
	prompt                              *uiPrompt
	importing                           *uiImport
	menuFocus                           uiEditKey
	menuCursor                          int
	pressTarget                         uiEditContext
	programFilter                       string
	hoverID, pressID                    string
	menuID                              string
	menuScroll, wheelDelta              int
	pointer, dragStart                  point
	pointerInside, dragging             bool
	dragProfile, dropProcess, dropBrand string
}

type uiAsync struct {
	engine          *hub.Engine
	results         chan uiWorkResult
	busy            bool
	recoveryInput   bool
	rawReader       rawInputReader
	recoveryCache   recoveryInputCache
	automaticResume bool
}

type nativeUI struct {
	uiWindow
	uiInteraction
	uiAsync

	state                                hub.State
	config                               hub.Config
	draftBase                            hub.Config
	draftRevision                        uint64
	data, view                           string
	brand, selected                      string
	editingProfile                       string
	previewProgram                       string
	copyTarget                           string
	diffPage                             int
	rapooRTTab                           string
	profilePage, programPage, devicePage int
	activityPage                         int
	dirty                                bool
	note                                 string
	noteError                            bool
	text                                 uiSceneText
	layoutCache                          uiLayoutCache
	upd                                  uiUpdateState
}

func newNativeUI(e *hub.Engine, data string) (*nativeUI, error) {
	u := &nativeUI{
		uiWindow: uiWindow{width: uiWidth, height: uiHeight},
		uiAsync:  uiAsync{engine: e, results: make(chan uiWorkResult, 1)},
		data:     data, view: "home", brand: "lamzu",
	}
	u.state = e.Snapshot()
	u.loadDraft()
	u.editingProfile = u.config.Active
	nativeCurrent = u
	enableModernDPI()
	loadAppIcon()
	u.instance, _, _ = kernel32.NewProc("GetModuleHandleW").Call(0)
	u.callback = syscall.NewCallback(nativeWndProc)
	loadCursor := user32.NewProc("LoadCursorW")
	u.arrowCursor, _, _ = loadCursor.Call(0, idcArrow)
	u.handCursor, _, _ = loadCursor.Call(0, idcHand)
	wc := winClass{Proc: u.callback, Instance: u.instance, Cursor: u.arrowCursor, Name: utf(windowClassName())}
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Icon = logoIcon
	if wc.Icon == 0 {
		wc.Icon, _, _ = user32.NewProc("LoadIconW").Call(0, idiApplication)
	}
	r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 {
		nativeCurrent = nil
		releaseEmbeddedAssets()
		return nil, fmt.Errorf("register window: %v", err)
	}
	started := false
	defer func() {
		if !started {
			u.cleanup()
		}
	}()
	// Fixed-size window: caption, system menu and minimize only; no sizing frame
	// or maximize box. WS_CLIPCHILDREN protects child controls during paint.
	const style = wsClipChildren | wsCaption | wsSysMenu | wsMinimizeBox
	bounds, err := startupWindowBounds(style)
	if err != nil {
		return nil, err
	}
	u.hwnd, _, err = winCreate.Call(0, uintptr(unsafe.Pointer(wc.Name)), uintptr(unsafe.Pointer(utf(windowTitle()))), style,
		uintptr(bounds.L), uintptr(bounds.T), uintptr(bounds.R-bounds.L), uintptr(bounds.B-bounds.T), 0, 0, u.instance, 0)
	if u.hwnd == 0 {
		return nil, fmt.Errorf("create window: %v", err)
	}
	u.updateWindowTitle(u.state)
	if logoIcon != 0 {
		winSend.Call(u.hwnd, wmSetIcon, iconSmall, logoIcon)
		winSend.Call(u.hwnd, wmSetIcon, iconBig, logoIcon)
	}
	var area rect
	user32.NewProc("GetClientRect").Call(u.hwnd, uintptr(unsafe.Pointer(&area)))
	u.width = int(area.R)
	u.height = int(area.B)
	applyDarkWindowChrome(u.hwnd, uiBG, 0x1E2636)
	u.tray = notifyIcon{Window: u.hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, Callback: appTray, Icon: wc.Icon}
	u.tray.Size = uint32(unsafe.Sizeof(u.tray))
	copy(u.tray.Tip[:], utf16.Encode([]rune("Mouse Hub · 双击打开 / 右键退出")))
	if err := u.addTrayIcon(); err != nil {
		return nil, err
	}
	t, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(utf("TaskbarCreated"))))
	u.taskbarMessage = uint32(t)
	if qaMode {
		started = true
		return u, nil
	}
	u.hookCallback = syscall.NewCallback(func(h uintptr, event uint32, window uintptr, obj, child int32, thread, ms uint32) uintptr {
		// Out-of-context events run on this UI thread and can lag activation.
		if u.visible {
			u.syncForeground(true)
		}
		if !u.foregroundActive {
			e.Wake()
		}
		return 0
	})
	u.hook, _, _ = user32.NewProc("SetWinEventHook").Call(eventSystemForeground, eventSystemForeground, 0, u.hookCallback, 0, 0, wineventOutOfContext)
	if u.hook == 0 {
		return nil, fmt.Errorf("无法监听前台窗口事件")
	}
	// Register the HID interface class; Windows broadcasts arrivals/removals.
	type devFilter struct {
		Size, Type, Reserved uint32
		Class                syscall.GUID
		Name                 uint16
	}
	filter := devFilter{Type: dbtDevInterface, Class: syscall.GUID{Data1: 0x4d1e55b2, Data2: 0xf16f, Data3: 0x11cf, Data4: [8]byte{0x88, 0xcb, 0, 0x11, 0x11, 0, 0, 0x30}}}
	filter.Size = uint32(unsafe.Sizeof(filter))
	u.deviceNotify, _, err = user32.NewProc("RegisterDeviceNotificationW").Call(u.hwnd, uintptr(unsafe.Pointer(&filter)), 0)
	if u.deviceNotify == 0 {
		u.note, u.noteError = "设备列表无法自动更新，请手动刷新", true
		log.Printf("RegisterDeviceNotificationW failed, HID hotplug notifications unavailable: %v", err)
	}
	started = true
	return u, nil
}

func (u *nativeUI) addTrayIcon() error {
	if r, _, callErr := winTrayIcon.Call(nimAdd, uintptr(unsafe.Pointer(&u.tray))); r == 0 {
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
	case wmActivateApp:
		// The hidden tray menu also calls SetForegroundWindow.
		u.syncForeground(wp != 0)
		if wp == 0 {
			u.cancelDrag()
		}
	case wmInputDeviceChange:
		u.recoveryCache = recoveryInputCache{}
		return 0
	case wmInput:
		if u.recoveryInput {
			if u.engine.NeedsRecovery() {
				u.recoveryCache.activity(u.engine, u.rawReader.mouseHandle(lp), resolveRawMouse)
			} else {
				u.syncRecoveryInput(false)
			}
		}
		// Foreground WM_INPUT needs DefWindowProc to release OS resources.
		if uint8(wp) != 0 {
			return 0
		}
	case wmEraseBackground:
		return 1
	case wmCtlColorEdit, wmCtlColorStatic: // The latter also covers read-only EDIT.
		gdiTextColor.Call(wp, rgb(int(uiText)))
		gdiSetBkColor.Call(wp, rgb(int(uiInputBG)))
		brush, _, _ := gdiStock.Call(dcBrush)
		gdiSetBrushColor.Call(wp, rgb(int(uiInputBG)))
		return brush
	case wmPaint:
		u.paint(hwnd)
		return 0
	case wmSize:
		if wp == sizeMinimized {
			u.suspendCanvas()
		} else {
			u.width, u.height = int(lp&65535), int((lp>>16)&65535)
			if u.hwnd != 0 && !u.visible {
				shown, _, _ := winIsVisible.Call(hwnd)
				if shown != 0 {
					u.resumeCanvas()
					u.syncForeground(true)
				}
			}
			if u.visible {
				winPost.Call(hwnd, appLayout, 0, 0)
			}
		}
		return 0
	case wmDPIChanged:
		var r rect
		if copyWindowMessageData(lp, unsafe.Pointer(&r), unsafe.Sizeof(r)) {
			winSetWindowPos.Call(hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoActivate|swpNoZOrder)
		}
		return 0
	case wmSetCursor:
		if wp == hwnd && uint16(lp) == htClient {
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
	case wmMouseMove:
		u.mouseMove(messagePoint(lp))
		return 0
	case wmMouseLeave:
		u.pointerInside = false
		if u.setHover("") {
			u.repaint()
		}
		return 0
	case wmLButtonDown, wmLButtonDblClk:
		u.mouseDown(messagePoint(lp))
		return 0
	case wmLButtonUp:
		u.mouseUp(messagePoint(lp))
		return 0
	case wmCaptureChanged, wmCancelMode:
		if u.clearPress() {
			u.repaint()
		}
		if msg == wmCancelMode {
			if h, _, _ := winGetCapture.Call(); h == hwnd {
				winReleaseCapture.Call()
			}
		}
		return 0
	case wmMouseWheel:
		before := u.menuScroll
		if u.scrollPopup(int(int16(wp >> 16))) {
			if qaMode && before != u.menuScroll {
				return 1
			}
			return 0
		}
	case wmKeyDown: // EDIT key messages are also handled in run.
		if u.keyDown(wp) {
			return 0
		}
	case wmCommand:
		if u.editCommand(lp, wp>>16) {
			return 0
		}
	case wmClose:
		u.hide()
		return 0
	case wmDestroy:
		u.stopUpdates()
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	case wmPowerBroadcast:
		if !qaMode {
			u.powerEvent(wp)
		}
		return 1
	case wmDeviceChange:
		if qaMode {
			return 0
		}
		if wp == dbtRemoveComplete || wp == dbtDeviceArrival || wp == dbtDevNodesChanged {
			u.recoveryCache = recoveryInputCache{}
		}
		if wp == dbtRemoveComplete {
			path := deviceNotificationPath(lp)
			u.engine.DeviceRemoved(path, platform.InterfaceContainerID(path))
			if u.visible {
				u.onEngineUpdate()
			}
		}
		if wp == dbtDeviceArrival {
			u.engine.DevicesChanged()
		}
		return 0
	case appTray:
		if lp == wmLButtonDblClk {
			u.show()
		}
		if lp == wmRButtonUp {
			u.trayMenu()
		}
		return 0
	case appShow:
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
	case appUpdateNotice:
		u.onUpdateNotice()
		return 0
	case appQAView:
		if !qaMode || !u.visible || wp >= uintptr(len(uiPages)) {
			return 0
		}
		page := uiPages[wp].id
		u.navigate(page)
		u.closeDropdown()
		if u.view != page {
			return 0
		}
		switch lp {
		case qaNoPopup:
			return 1
		case qaLODPopup:
			u.toggleDropdown("lod")
		case qaProfilePopup:
			u.toggleDropdown("header:profile")
		case qaMicGainPopup:
			u.toggleDropdown("micGain")
		}
		if u.activeDropdown() != nil {
			return 1
		}
		return 0
	case appQADevice:
		if !qaMode || !u.visible || wp >= uintptr(len(u.state.Devices)) || !u.validEdits() {
			return 0
		}
		u.closeDropdown()
		u.selected = u.state.Devices[wp].ID
		u.devicePage = int(wp) / devicesPerPage
		u.layout()
		return 1
	case appQATab:
		if !qaMode || !u.visible || u.view != "rt" || wp >= uintptr(len(rapooRTTabs)) || !u.validEdits() {
			return 0
		}
		u.rapooRTTab = rapooRTTabs[wp].id
		u.layout()
		return 1
	case appQASelect:
		if qaMode && u.menuID == "header:profile" {
			if d := u.activeDropdown(); d != nil && wp < uintptr(d.count) {
				choose := d.choose
				u.closeDropdown()
				choose(int(wp))
				return 1
			}
		}
		return 0
	}
	if uint32(msg) == u.taskbarMessage && u.taskbarMessage != 0 {
		_ = u.addTrayIcon()
		return 0
	}
	r, _, _ := winDefWindow.Call(hwnd, msg, wp, lp)
	return r
}

// Pointer-bearing window messages lend us their data only during the callback.
// Copy it synchronously into Go-owned storage with Win32 rather than turning
// an integer LPARAM into a Go pointer. An unreadable source fails the copy.
func copyWindowMessageData(addr uintptr, dst unsafe.Pointer, size uintptr) bool {
	if addr == 0 {
		return false
	}
	process, err := syscall.GetCurrentProcess() // Pseudo-handle; do not close.
	if err != nil {
		return false
	}
	var copied uintptr
	ok, _, _ := winReadProcessMemory.Call(uintptr(process), addr, uintptr(dst), size, uintptr(unsafe.Pointer(&copied)))
	return uint32(ok) != 0 && copied == size
}

const deviceInterfaceNameOffset = 28

// DEV_BROADCAST_DEVICEINTERFACE_W has a 28-byte fixed header followed by a
// UTF-16 interface name. Ignore global devnode broadcasts: HID registration
// already supplies the interface-specific arrival/removal notifications.
func deviceNotificationPath(lp uintptr) string {
	var header struct{ size, deviceType, _ uint32 }
	if !copyWindowMessageData(lp, unsafe.Pointer(&header), unsafe.Sizeof(header)) {
		return ""
	}
	if header.deviceType != dbtDevInterface || header.size < deviceInterfaceNameOffset+2 || header.size > 65536 {
		return ""
	}
	name := make([]uint16, (header.size-deviceInterfaceNameOffset)/2)
	if !copyWindowMessageData(lp+deviceInterfaceNameOffset, unsafe.Pointer(&name[0]), uintptr(len(name))*2) {
		return ""
	}
	for i, c := range name {
		if c == 0 {
			return syscall.UTF16ToString(name[:i])
		}
	}
	return "" // No NUL within the advertised size.
}
func (u *nativeUI) run(hidden bool) {
	defer u.stopUpdates() // Also covers GetMessage failure or an external WM_QUIT.
	if hidden {
		u.hide()
	} else {
		u.show()
	}
	var m winMsg
	for {
		r, _, err := winGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) < 0 {
			log.Printf("GetMessageW: %v", err)
		}
		if int32(r) <= 0 {
			break
		}
		if m.Message == wmKeyDown && m.H != u.hwnd && u.keyDown(m.W) {
			continue
		}
		var handled uintptr
		if u.focusEdit != "" || m.Message == wmKeyDown && m.W == vkTab {
			handled, _, _ = winIsDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&m)))
		}
		if handled == 0 {
			winTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			winDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
func (u *nativeUI) notify() { winPost.Call(u.hwnd, appUpdate, 0, 0) }

// Windows can follow an automatic resume with a user-present resume,
// even after the first rediscovery has already completed.
func (u *nativeUI) powerEvent(event uintptr) {
	switch event {
	case pbtAPMSuspend:
		u.automaticResume = false
		return
	case pbtAPMResumeAutomatic:
		u.automaticResume = true
	case pbtAPMResumeSuspend:
		if u.automaticResume {
			u.automaticResume = false
			return
		}
	default:
		return
	}
	u.recoveryCache = recoveryInputCache{}
	u.engine.Resume()
}

func (u *nativeUI) syncRecoveryInput(enabled bool) {
	if !enabled || u.recoveryCache.generation != u.engine.RecoveryGeneration() {
		u.recoveryCache = recoveryInputCache{}
	}
	if u.recoveryInput == enabled {
		return
	}
	if err := setRecoveryMouseInput(u.hwnd, enabled); err != nil {
		if enabled {
			log.Printf("Monitor mouse wake: %v", err)
			u.note, u.noteError = "鼠标唤醒后请手动刷新设备", true
		}
		return
	}
	u.recoveryInput = enabled
}

func (u *nativeUI) updateWindowTitle(state hub.State) {
	name := u.committedProfileName(state)
	if u.hwnd == 0 || u.windowProfile == name {
		return
	}
	winSend.Call(u.hwnd, wmSetText, 0, uintptr(unsafe.Pointer(utf(windowTitle()+": "+name))))
	u.windowProfile = name
}
func (u *nativeUI) onEngineUpdate() {
	var result uiWorkResult
	var completed bool
	select {
	case result = <-u.results:
		completed = true
	default:
	}
	if completed {
		u.busy, u.note, u.noteError = false, result.note, result.failed
		if result.preview != nil && u.visible {
			u.importing = result.preview
		}
		if result.committed {
			u.importing = nil
			u.dirty = false
			u.clearEditDrafts()
		}
	}
	if !qaMode {
		u.syncRecoveryInput(u.engine.NeedsRecovery())
	}
	if !u.visible {
		// Hidden clean windows have no scene or draft to reconcile. Recovery
		// registration above is sufficient until a pending operation completes
		// or the window is shown again.
		if !completed && !u.busy && !u.dirty {
			return
		}
		next := u.engine.Snapshot()
		u.updateWindowTitle(next)
		return
	}
	next := u.engine.Snapshot()
	// Collect against the old device before layout reassigns the pooled input.
	if u.dirty && !result.committed {
		if old := u.selectedDevice(); old != nil {
			retained := false
			for i := range next.Devices {
				if next.Devices[i].ID == old.ID {
					retained = true
					break
				}
			}
			if !retained {
				u.parkInvalidEdits()
			}
		}
	}
	u.state = next
	if !u.dirty && !u.busy {
		u.loadDraft()
	}
	u.layout()
}

func (u *nativeUI) resumeCanvas() {
	if u.visible {
		return
	}
	u.visible = true
	u.state = u.engine.Snapshot()
	if !u.dirty && !u.busy {
		u.loadDraft()
	}
	u.engine.SetVisible(true)
}

func (u *nativeUI) syncForeground(active bool) {
	active = active && u.visible && u.hwnd != 0
	if active {
		fg, _, _ := winGetForegroundWindow.Call()
		active = fg == u.hwnd
	}
	if active == u.foregroundActive {
		return
	}
	u.foregroundActive = active
	if !active && u.upd.task != nil {
		u.cancelUpdate()
		u.layout()
	}
	u.engine.SetForeground(active)
	if active {
		u.maybeAutoCheckUpdate()
	}
}

func (u *nativeUI) show() {
	u.resumeCanvas()
	u.layout()
	winShow.Call(u.hwnd, swRestore)
	user32.NewProc("SetForegroundWindow").Call(u.hwnd)
	u.syncForeground(true)
}

func (u *nativeUI) hide() {
	u.suspendCanvas()
	winShow.Call(u.hwnd, swHide)
}

func (u *nativeUI) suspendCanvas() {
	u.stopUpdates()
	clean := !u.dirty && !u.busy
	if u.visible && (!u.busy || u.dirty) {
		u.parkInvalidEdits()
	}
	u.visible = false
	u.engine.SetVisible(false)
	u.cancelDrag()
	u.menuID, u.hoverID, u.pointerInside = "", "", false
	u.prompt, u.menuFocus, u.importing = nil, uiEditKey{}, nil
	u.destroyEdits()
	u.canvas.destroy()
	u.sceneDirty = true
	u.fonts.destroy()
	releaseMouseImages()
	u.hits, u.popupHits, u.dropdowns, u.editSpecs = nil, nil, nil, nil
	u.text = uiSceneText{}
	u.layoutCache = uiLayoutCache{}
	if clean {
		u.state = hub.State{}
		u.config, u.draftBase, u.draftRevision = hub.Config{}, hub.Config{}, 0
	}
}
func (u *nativeUI) cleanup() {
	u.closeOnce.Do(func() {
		u.stopUpdates()
		u.syncRecoveryInput(false)
		if u.hook != 0 {
			user32.NewProc("UnhookWinEvent").Call(u.hook)
		}
		if u.deviceNotify != 0 {
			user32.NewProc("UnregisterDeviceNotification").Call(u.deviceNotify)
		}
		winTrayIcon.Call(nimDelete, uintptr(unsafe.Pointer(&u.tray)))
		u.destroyEdits()
		if u.hwnd != 0 {
			if valid, _, _ := user32.NewProc("IsWindow").Call(u.hwnd); valid != 0 {
				winDestroy.Call(u.hwnd)
			}
		}
		nativeCurrent = nil
		u.canvas.destroy()
		u.fonts.destroy()
		user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(utf(windowClassName()))), u.instance)
		releaseEmbeddedAssets()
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
	c, _, _ := user32.NewProc("TrackPopupMenu").Call(m, tpmReturnCmd|tpmRightButton, uintptr(p.X), uintptr(p.Y), 0, u.hwnd, 0)
	if c == 1 {
		u.show()
	}
	if c == 2 {
		u.quit()
	}
}
func (u *nativeUI) quit() {
	if !u.upd.handoff && u.busy {
		return
	}
	if !u.upd.handoff && u.dirty {
		r, _, _ := user32.NewProc("MessageBoxW").Call(u.hwnd, uintptr(unsafe.Pointer(utf("尚有未保存的更改。放弃更改并退出？"))), uintptr(unsafe.Pointer(utf("Mouse Hub"))), mbYesNo|mbIconQuestion)
		if r != idYes {
			return
		}
	}
	u.stopUpdates()
	u.destroyEdits()
	winDestroy.Call(u.hwnd)
}

type uiWorkResult struct {
	preview           *uiImport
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
	u.runWork(pending, func() uiWorkResult {
		result := uiWorkResult{note: success, committed: true}
		if err := fn(); err != nil {
			_, result.committed = err.(uiApplyError)
			result.note, result.failed = err.Error(), true
		}
		return result
	})
}

func (u *nativeUI) runWork(pending string, fn func() uiWorkResult) {
	if u.busy {
		return
	}
	u.busy, u.note, u.noteError = true, pending, false
	u.layout()
	go func() {
		u.results <- fn()
		u.notify()
	}()
}
