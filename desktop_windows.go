package main

import (
	"fmt"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var shell32 = syscall.NewLazyDLL("shell32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")

type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

const (
	wmInput             = 0x00ff
	wmInputDeviceChange = 0x00fe
	rawInputDevNotify   = 0x00002000
	rawInputSink        = 0x00000100
	rawInputRemove      = 0x00000001
	rawMousePage        = 0x01
	rawMouseUsage       = 0x02
)

// setRecoveryMouseInput subscribes to mouse activity only while the engine
// has a pending device recovery. It does not send any HID command.
func setRecoveryMouseInput(hwnd uintptr, enabled bool) error {
	device := rawInputDevice{UsagePage: rawMousePage, Usage: rawMouseUsage}
	if enabled {
		device.Flags = rawInputSink | rawInputDevNotify
		device.Target = hwnd
	} else {
		device.Flags = rawInputRemove
	}
	r, _, err := user32.NewProc("RegisterRawInputDevices").Call(
		uintptr(unsafe.Pointer(&device)),
		1,
		unsafe.Sizeof(device),
	)
	if r == 0 {
		return err
	}
	return nil
}

type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

const (
	ridHeader      = 0x10000005
	ridiDeviceName = 0x20000007
)

// Raw Input APIs return (UINT)-1 on failure, not a pointer-width value.
func rawInputUINTFailed(result uintptr) bool { return uint32(result) == ^uint32(0) }

var getRawInputData = user32.NewProc("GetRawInputData")
var getRawInputDeviceInfo = user32.NewProc("GetRawInputDeviceInfoW")

// WM_INPUT is dispatched on the UI thread. Reuse fixed, aligned header
// storage and leave the report payload in Windows.
type rawInputReader struct {
	header rawInputHeader
	size   uint32
}

func (r *rawInputReader) mouseHandle(raw uintptr) uintptr {
	if raw == 0 {
		return 0
	}
	const bytes = unsafe.Sizeof(rawInputHeader{})
	r.size = uint32(bytes)
	n, _, _ := syscall.SyscallN(getRawInputData.Addr(), raw, ridHeader,
		uintptr(unsafe.Pointer(&r.header)), uintptr(unsafe.Pointer(&r.size)), bytes)
	if n != bytes || r.header.Type != 0 {
		return 0
	}
	return r.header.Device
}

func rawInputDevicePath(device uintptr) string {
	nameSize := uint32(0)
	r, _, _ := getRawInputDeviceInfo.Call(device, ridiDeviceName, 0, uintptr(unsafe.Pointer(&nameSize)))
	if rawInputUINTFailed(r) || nameSize == 0 {
		return ""
	}
	name := make([]uint16, nameSize+1)
	r, _, _ = getRawInputDeviceInfo.Call(device, ridiDeviceName, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&nameSize)))
	if rawInputUINTFailed(r) {
		return ""
	}
	return syscall.UTF16ToString(name)
}

type rawMouseMatch struct {
	path, containerID, receiver string
	nonMatching                 bool
}

type recoveryInputCache struct {
	generation uint64
	handles    map[uintptr]rawMouseMatch
	next       map[string]time.Time
}

func resolveRawMouse(handle uintptr) (string, string) {
	path := rawInputDevicePath(handle)
	return path, platform.InterfaceContainerID(path)
}

type mouseRecovery interface {
	NeedsRecovery() bool
	RecoveryGeneration() uint64
	ResolveRecovery(path, containerID string) (string, bool)
	NotifyRecovery(id string, generation uint64) bool
}

func (c *recoveryInputCache) activity(e mouseRecovery, handle uintptr, resolve func(uintptr) (string, string)) bool {
	if !e.NeedsRecovery() {
		*c = recoveryInputCache{}
		return false
	}
	if handle == 0 {
		return false
	}
	gen := e.RecoveryGeneration()
	if c.generation != gen || c.handles == nil {
		*c = recoveryInputCache{gen, make(map[uintptr]rawMouseMatch), make(map[string]time.Time)}
	}
	match, found := c.handles[handle]
	if !found {
		match.path, match.containerID = resolve(handle)
		match.receiver, found = e.ResolveRecovery(match.path, match.containerID)
		match.nonMatching = !found
		c.handles[handle] = match
	}
	// Most 8 kHz packets end here, without a clock read or an engine lock.
	if match.nonMatching {
		return false
	}
	now := time.Now()
	if now.Before(c.next[match.receiver]) {
		return false
	}
	c.next[match.receiver] = now.Add(hub.RecoveryActivityCooldown)
	return e.NotifyRecovery(match.receiver, gen)
}

func utf(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func message(s string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf(s))), uintptr(unsafe.Pointer(utf("Mouse Hub"))), 0x10)
}

func singleInstance() syscall.Handle {
	mutex := `Local\MouseHub.SingleInstance`
	if qaMode {
		mutex += ".QA"
	}
	// CreateMutexW does not clear last-error on first creation; stale ERROR_ALREADY_EXISTS would falsely claim a peer.
	kernel32.NewProc("SetLastError").Call(0)
	h, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(utf(mutex))))
	if h == 0 {
		message("无法创建应用实例：" + err.Error())
		return 0
	}
	if err == syscall.ERROR_ALREADY_EXISTS {
		// The first process can still be loading configuration or creating
		// its window. A missing HWND never grants controller ownership.
		syscall.CloseHandle(syscall.Handle(h))
		find := user32.NewProc("FindWindowW")
		class := utf(windowClassName())
		for attempt := range 41 {
			if attempt != 0 {
				time.Sleep(50 * time.Millisecond)
			}
			hwnd, _, _ := find.Call(uintptr(unsafe.Pointer(class)), 0)
			if hwnd != 0 {
				if ok, _, _ := winPost.Call(hwnd, appShow, 0, 0); ok != 0 {
					break
				}
			}
		}
		return 0
	}
	return syscall.Handle(h)
}

type notifyIcon struct {
	Size        uint32
	Window      uintptr
	ID          uint32
	Flags       uint32
	Callback    uint32
	Icon        uintptr
	Tip         [128]uint16
	State       uint32
	StateMask   uint32
	Info        [256]uint16
	Version     uint32
	InfoTitle   [64]uint16
	InfoFlags   uint32
	GUID        syscall.GUID
	BalloonIcon uintptr
}
type openFileName struct {
	Size            uint32
	Owner           uintptr
	Instance        uintptr
	Filter          *uint16
	CustomFilter    *uint16
	MaxCustomFilter uint32
	FilterIndex     uint32
	File            *uint16
	MaxFile         uint32
	FileTitle       *uint16
	MaxFileTitle    uint32
	InitialDir      *uint16
	Title           *uint16
	Flags           uint32
	FileOffset      uint16
	FileExtension   uint16
	DefaultExt      *uint16
	CustData        uintptr
	Hook            uintptr
	Template        *uint16
	Reserved        uintptr
	ReservedDWORD   uint32
	FlagsEx         uint32
}

const (
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
)

func chooseFile(owner uintptr, save bool, title, filter, ext string) (string, error) {
	buf := make([]uint16, 32768)
	filter16 := utf16.Encode([]rune(filter))
	const common = ofnExplorer | ofnNoChangeDir | ofnPathMustExist
	ofn := openFileName{Owner: owner, Filter: &filter16[0], File: &buf[0], MaxFile: uint32(len(buf)), Title: utf(title), DefaultExt: utf(ext), Flags: common | ofnFileMustExist}
	ofn.Size = uint32(unsafe.Sizeof(ofn))
	name := "GetOpenFileNameW"
	if save {
		name = "GetSaveFileNameW"
		ofn.Flags = common | ofnOverwritePrompt
		copy(buf, utf16.Encode([]rune("MouseHub-config.json")))
	}
	dll := syscall.NewLazyDLL("comdlg32.dll")
	r, _, _ := dll.NewProc(name).Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		code, _, _ := dll.NewProc("CommDlgExtendedError").Call()
		if code != 0 {
			return "", fmt.Errorf("文件选择失败：0x%x", code)
		}
		return "", nil
	}
	return syscall.UTF16ToString(buf), nil
}
