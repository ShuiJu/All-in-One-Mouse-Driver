package rapoo

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"mousehub/internal/platform"
)

var (
	hid       = syscall.NewLazyDLL("hid.dll")
	getInput  = hid.NewProc("HidD_GetInputReport")
	commandMu sync.Mutex
)

type DeviceInfo struct {
	Path, ReportPath, ContainerID string
	PID                           uint16
}

func Enumerate() ([]DeviceInfo, error) {
	inventory, err := platform.EnumerateHIDInventory()
	if inventory == nil {
		return nil, err
	}
	defer inventory.Close()
	devices := EnumerateFromInventory(inventory)
	return devices, errors.Join(err, inventory.Err())
}

// EnumerateFromInventory preserves Rapoo's control/report collection pairing
// while reusing the shared HID path pass.
func EnumerateFromInventory(inventory *platform.HIDInventory) []DeviceInfo {
	return enumerateInterfacesWith(inventory.Paths(), inventory.ContainerID)
}

func enumerateInterfaces(paths []string) []DeviceInfo {
	return enumerateInterfacesWith(paths, nil)
}

func enumerateInterfacesWith(paths []string, containerID func(string) string) []DeviceInfo {
	models := [...]struct {
		pid       uint16
		reportCol string
	}{{PID, "09"}, {PIDVT2RT, "08"}}
	type collections struct {
		pid             uint16
		control, report string
	}
	found := map[string]*collections{}
	for _, path := range paths {
		lower := strings.ToLower(path)
		for _, m := range models {
			prefix := fmt.Sprintf(`\\?\hid#vid_%04x&pid_%04x&mi_01&col`, VID, m.pid)
			if !strings.HasPrefix(lower, prefix) {
				continue
			}
			rest := lower[len(prefix):]
			if len(rest) < 3 || rest[2] != '#' {
				continue
			}
			collection := rest[:2]
			if collection != "05" && collection != m.reportCol {
				continue
			}
			// Collections of one receiver share the serial part; their CM
			// paths differ in the collection index at the end of the
			// instance component, e.g. ...&0&0004#{...} vs ...&0&0007#{...}.
			tail := rest[3:]
			guid := strings.IndexByte(tail, '#')
			if guid < 0 {
				continue
			}
			index := strings.LastIndexByte(tail[:guid], '&')
			if index < 0 {
				continue
			}
			key := prefix + "#" + tail[:index] + tail[guid:]
			entry := found[key]
			if entry == nil {
				entry = &collections{pid: m.pid}
				found[key] = entry
			}
			if collection == "05" {
				entry.control = path
			} else {
				entry.report = path
			}
		}
	}
	devices := make([]DeviceInfo, 0, len(found))
	for _, entry := range found {
		if entry.control == "" {
			continue
		}
		devices = append(devices, DeviceInfo{
			Path: entry.control, ReportPath: entry.report,
			PID: entry.pid,
		})
		if containerID != nil {
			devices[len(devices)-1].ContainerID = containerID(entry.control)
		}
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Path < devices[j].Path })
	return devices
}

// ReadBattery returns the Rapoo percentage and charging flag (nil if unknown).
func ReadBattery(d DeviceInfo) (percent int, charging *bool, err error) {
	err = withDevice(d, func(command exchange) error {
		var readErr error
		percent, charging, readErr = readBattery(command)
		return readErr
	})
	return percent, charging, err
}

func ReadSettings(d DeviceInfo) (Settings, error) {
	return ReadSettingsOpt(d, false)
}

// ReadSettingsOpt reads current settings and optionally includes VT3s optical-mod registers.
func ReadSettingsOpt(d DeviceInfo, includeOptical bool) (Settings, error) {
	s, _, err := ReadSettingsBank(d, includeOptical)
	return s, err
}

// ReadSettingsBank returns the bank selected by the same layout lookup as the read.
func ReadSettingsBank(d DeviceInfo, includeOptical bool) (Settings, byte, error) {
	return readDeviceSettings(d, nil, includeOptical)
}

// ReadSettingsAndModesOpt reads settings, inactive rate slots, and optionally optical-mod registers.
func ReadSettingsAndModesOpt(d DeviceInfo, includeOptical bool) (Settings, ModeBank, error) {
	var bank ModeBank
	s, _, err := readDeviceSettings(d, &bank, includeOptical)
	return s, bank, err
}

func readDeviceSettings(d DeviceInfo, bank *ModeBank, includeOptical bool) (s Settings, slot byte, err error) {
	m := modelFor(d.PID)
	err = withDevice(d, func(command exchange) error {
		l, layoutErr := layoutFor(m, command)
		if layoutErr != nil {
			return layoutErr
		}
		var readErr error
		slot = l.slot
		s, readErr = readSettingsOpt(m, l, command, bank, includeOptical)
		return readErr
	})
	return s, slot, err
}

type Baseline struct {
	ActiveBank byte
	Settings   Settings
}

func ApplySettings(d DeviceInfo, s Settings) error {
	_, err := ApplySettingsDiff(d, nil, s)
	return err
}

// ApplySettingsDiff only accepts a baseline from the same connection. The
// caller fences sessions, and this transaction verifies the active bank.
func ApplySettingsDiff(d DeviceInfo, prev *Baseline, s Settings) (slot byte, err error) {
	if err := s.ValidateFor(d.PID); err != nil {
		return 0, err
	}
	err = withDevice(d, func(command exchange) error {
		var applyErr error
		slot, applyErr = applyInBank(modelFor(d.PID), command, prev, s)
		return applyErr
	})
	return slot, err
}

func applyInBank(m modelKind, command exchange, prev *Baseline, next Settings) (byte, error) {
	l, err := layoutFor(m, command)
	if err != nil {
		return 0, err
	}
	var confirmed *Settings
	if prev != nil && prev.ActiveBank == l.slot {
		confirmed = &prev.Settings
	}
	return l.slot, applySettingsDiff(m, l, command, confirmed, next)
}

func withDevice(d DeviceInfo, fn func(exchange) error) error {
	commandMu.Lock()
	defer commandMu.Unlock()
	if platform.LegacyProcesses()["rapoo"] {
		return platform.HIDConflict.Errorf("请先退出雷柏 A HUB 或 RAPOO AHUB 2.0")
	}
	m := modelFor(d.PID)
	path, err := syscall.UTF16PtrFromString(d.Path)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return platform.HIDTransport.Errorf("打开%s HID：%w", m.display, err)
	}
	defer syscall.CloseHandle(h)
	return fn(func(request [reportSize]byte) ([reportSize]byte, error) { return transact(h, request, m.display) })
}

func transact(h syscall.Handle, request [reportSize]byte, display string) (reply [reportSize]byte, err error) {
	var written uint32
	platform.CountHIDTransfer()
	if err := syscall.WriteFile(h, request[:], &written, nil); err != nil {
		return reply, platform.HIDTransport.Errorf("写入%s HID：%w", display, err)
	}
	if err := platform.CheckHIDTransfer(int(written), reportSize); err != nil {
		return reply, fmt.Errorf("%s: %w", display, err)
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for {
		reply[0] = reportID
		platform.CountHIDTransfer()
		r, _, err := getInput.Call(uintptr(h), uintptr(unsafe.Pointer(&reply[0])), reportSize)
		if !platform.HIDBoolean(r) {
			return reply, platform.HIDTransport.Errorf("读取%s HID：%w", display, err)
		}
		// HidD requests report 6; the receiver overwrites that byte with
		// status: 1 = complete, 2 = radio command pending.
		switch reply[0] {
		case 1:
			return reply, nil
		case 2:
			if time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			return reply, platform.HIDTimeout.Errorf("%s 无线回复超时", display)
		default:
			return reply, platform.HIDProtocol.Errorf("%s 返回异常状态 0x%02X", display, reply[0])
		}
	}
}
