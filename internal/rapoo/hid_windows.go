package rapoo

import (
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
	hidGUID   = hid.NewProc("HidD_GetHidGuid")
	getInput  = hid.NewProc("HidD_GetInputReport")
	cfg       = syscall.NewLazyDLL("cfgmgr32.dll")
	listSize  = cfg.NewProc("CM_Get_Device_Interface_List_SizeW")
	listPaths = cfg.NewProc("CM_Get_Device_Interface_ListW")
	commandMu sync.Mutex
)

const (
	bufferSmall = 0x1a // CR_BUFFER_SMALL: PnP list changed between calls
	presentOnly = 0    // CM_GET_DEVICE_INTERFACE_LIST_PRESENT
)

type DeviceInfo struct {
	Path, ReportPath, ContainerID string
	PID                           uint16
}

func Enumerate() ([]DeviceInfo, error) {
	var guid syscall.GUID
	hidGUID.Call(uintptr(unsafe.Pointer(&guid)))
	for range 3 {
		var n uint32
		r, _, _ := listSize.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&guid)), 0, presentOnly)
		if r != 0 {
			return nil, fmt.Errorf("CM_Get_Device_Interface_List_SizeW: CONFIGRET 0x%X", r)
		}
		if n <= 1 {
			return nil, nil
		}
		buf := make([]uint16, n)
		r, _, _ = listPaths.Call(uintptr(unsafe.Pointer(&guid)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), presentOnly)
		if r == bufferSmall {
			continue
		}
		if r != 0 {
			return nil, fmt.Errorf("CM_Get_Device_Interface_ListW: CONFIGRET 0x%X", r)
		}
		var paths []string
		start := 0
		for i, c := range buf {
			if c != 0 {
				continue
			}
			if i == start {
				break
			}
			paths = append(paths, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
		return enumerateInterfaces(paths), nil
	}
	return nil, fmt.Errorf("雷柏 HID 接口列表正在变化")
}

func enumerateInterfaces(paths []string) []DeviceInfo {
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
			ContainerID: platform.InterfaceContainerID(entry.control), PID: entry.pid,
		})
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
	return readDeviceSettings(d, nil, false)
}

// ReadSettingsOpt reads current settings and optionally includes VT3s optical-mod registers.
func ReadSettingsOpt(d DeviceInfo, includeOptical bool) (Settings, error) {
	return readDeviceSettings(d, nil, includeOptical)
}

// ReadSettingsAndModes reads current settings and inactive rate slots in one session.
func ReadSettingsAndModes(d DeviceInfo) (Settings, ModeBank, error) {
	var bank ModeBank
	s, err := readDeviceSettings(d, &bank, false)
	return s, bank, err
}

// ReadSettingsAndModesOpt reads settings, inactive rate slots, and optionally optical-mod registers.
func ReadSettingsAndModesOpt(d DeviceInfo, includeOptical bool) (Settings, ModeBank, error) {
	var bank ModeBank
	s, err := readDeviceSettings(d, &bank, includeOptical)
	return s, bank, err
}

func readDeviceSettings(d DeviceInfo, bank *ModeBank, includeOptical bool) (s Settings, err error) {
	m := modelFor(d.PID)
	err = withDevice(d, func(command exchange) error {
		l, layoutErr := layoutFor(m, command)
		if layoutErr != nil {
			return layoutErr
		}
		var readErr error
		s, readErr = readSettingsOpt(m, l, command, bank, includeOptical)
		return readErr
	})
	return s, err
}

func ApplySettings(d DeviceInfo, s Settings) error {
	return ApplySettingsDiff(d, nil, s)
}

// ApplySettingsDiff uses an optional confirmed baseline prev to skip redundant
// radio reads and writes for unchanged fields. Pass nil to reconcile all fields.
func ApplySettingsDiff(d DeviceInfo, prev *Settings, s Settings) error {
	if err := s.ValidateFor(d.PID); err != nil {
		return err
	}
	if prev != nil && *prev == s {
		return nil
	}
	m := modelFor(d.PID)
	return withDevice(d, func(command exchange) error {
		l, err := layoutFor(m, command)
		if err != nil {
			return err
		}
		return applySettingsDiff(m, l, command, prev, s)
	})
}

// PreserveModes snapshots even inactive rate slots for multi-rate hardware verification.
func PreserveModes(d DeviceInfo) (func() error, error) {
	m := modelFor(d.PID)
	var saved layout
	var bank [8]byte
	if err := withDevice(d, func(command exchange) (err error) {
		l, err := layoutFor(m, command)
		if err != nil {
			return err
		}
		saved = l
		bank, err = l.modes.read(command)
		return err
	}); err != nil {
		return nil, err
	}
	return func() error {
		return withDevice(d, func(command exchange) error {
			return saved.modes.write(command, m.display, bank)
		})
	}, nil
}

func withDevice(d DeviceInfo, fn func(exchange) error) error {
	commandMu.Lock()
	defer commandMu.Unlock()
	if platform.LegacyProcesses()["rapoo"] {
		return fmt.Errorf("请先退出雷柏 A HUB 或 RAPOO AHUB 2.0")
	}
	m := modelFor(d.PID)
	path, err := syscall.UTF16PtrFromString(d.Path)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("打开%s HID：%w", m.display, err)
	}
	defer syscall.CloseHandle(h)
	return fn(func(request [reportSize]byte) ([reportSize]byte, error) { return transact(h, request, m.display) })
}

func transact(h syscall.Handle, request [reportSize]byte, display string) (reply [reportSize]byte, err error) {
	var written uint32
	if err := syscall.WriteFile(h, request[:], &written, nil); err != nil {
		return reply, fmt.Errorf("写入%s HID：%w", display, err)
	}
	if written != reportSize {
		return reply, fmt.Errorf("%s HID 短写：%d / %d", display, written, reportSize)
	}
	deadline := time.Now().Add(300 * time.Millisecond)
	for {
		reply[0] = reportID
		r, _, err := getInput.Call(uintptr(h), uintptr(unsafe.Pointer(&reply[0])), reportSize)
		if byte(r) == 0 {
			return reply, fmt.Errorf("读取%s HID：%w", display, err)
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
			return reply, fmt.Errorf("%s 无线回复超时", display)
		default:
			return reply, fmt.Errorf("%s 返回异常状态 0x%02X", display, reply[0])
		}
	}
}
