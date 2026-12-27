//go:build windows

package lamzu

import (
	"errors"
	"fmt"
	"log"
	"mousehub/internal/platform"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var packetDumpDiagnostics bool

// SetPacketDumpDiagnostics enables the opt-in LAMZU packet prefix log. The
// default keeps normal profile switches free of formatting and disk writes.
func SetPacketDumpDiagnostics(enabled bool) { packetDumpDiagnostics = enabled }

type HIDD_ATTRIBUTES struct {
	Size      uint32
	VendorID  uint16
	ProductID uint16
	Version   uint16
}

type HIDP_CAPS struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

const HIDP_STATUS_SUCCESS uint32 = 0x00110000

var (
	hidDLLHID = syscall.NewLazyDLL("hid.dll")
	k32HID    = syscall.NewLazyDLL("kernel32.dll")

	procHidDGetAttributes_HID = hidDLLHID.NewProc("HidD_GetAttributes")

	procHidDGetPreparsedData_HID  = hidDLLHID.NewProc("HidD_GetPreparsedData")
	procHidDFreePreparsedData_HID = hidDLLHID.NewProc("HidD_FreePreparsedData")
	procHidPGetCaps_HID           = hidDLLHID.NewProc("HidP_GetCaps")

	procCreateFileW_HID = k32HID.NewProc("CreateFileW")
	procCloseHandle_HID = k32HID.NewProc("CloseHandle")
)

const (
	GENERIC_READ  = 0x80000000
	GENERIC_WRITE = 0x40000000

	FILE_SHARE_READ  = 0x00000001
	FILE_SHARE_WRITE = 0x00000002

	OPEN_EXISTING = 3

	lamzuCommandInterval = 100 * time.Millisecond
)

type LamzuDeviceInfo struct {
	Path        string
	VID         uint16
	PID         uint16
	FeatureLen  uint16
	ContainerID string
}

func openHIDPath(path string) (syscall.Handle, error) {
	p16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, _, _ := procCreateFileW_HID.Call(
		uintptr(unsafe.Pointer(p16)),
		uintptr(GENERIC_READ|GENERIC_WRITE),
		uintptr(FILE_SHARE_READ|FILE_SHARE_WRITE),
		0,
		uintptr(OPEN_EXISTING),
		0,
		0,
	)
	if h != 0 && h != uintptr(syscall.InvalidHandle) {
		return syscall.Handle(h), nil
	}
	h2, _, err := procCreateFileW_HID.Call(
		uintptr(unsafe.Pointer(p16)),
		uintptr(GENERIC_WRITE),
		uintptr(FILE_SHARE_READ|FILE_SHARE_WRITE),
		0,
		uintptr(OPEN_EXISTING),
		0,
		0,
	)
	if h2 != 0 && h2 != uintptr(syscall.InvalidHandle) {
		return syscall.Handle(h2), nil
	}
	return 0, platform.HIDTransport.Errorf("CreateFileW failed: %s: %w", path, err)
}

func openHIDPathForQuery(path string) (syscall.Handle, error) {
	p16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, _, err := procCreateFileW_HID.Call(
		uintptr(unsafe.Pointer(p16)),
		0,
		uintptr(FILE_SHARE_READ|FILE_SHARE_WRITE),
		0,
		uintptr(OPEN_EXISTING),
		0,
		0,
	)
	if h != 0 && h != uintptr(syscall.InvalidHandle) {
		return syscall.Handle(h), nil
	}
	return 0, platform.HIDTransport.Errorf("CreateFileW(query) failed: %s: %w", path, err)
}

func closeHandle(h syscall.Handle) {
	procCloseHandle_HID.Call(uintptr(h))
}

func queryCaps(h syscall.Handle) (HIDP_CAPS, error) {
	var pp uintptr
	r1, _, err := procHidDGetPreparsedData_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&pp)))
	if !platform.HIDBoolean(r1) {
		return HIDP_CAPS{}, fmt.Errorf("HidD_GetPreparsedData failed: %w", err)
	}
	if pp == 0 {
		return HIDP_CAPS{}, fmt.Errorf("HidD_GetPreparsedData returned no data")
	}
	defer procHidDFreePreparsedData_HID.Call(pp)

	var caps HIDP_CAPS
	st, _, _ := procHidPGetCaps_HID.Call(pp, uintptr(unsafe.Pointer(&caps)))
	if uint32(st) != HIDP_STATUS_SUCCESS {
		return HIDP_CAPS{}, fmt.Errorf("HidP_GetCaps failed: 0x%08x", uint32(st))
	}
	return caps, nil
}

func queryDeviceInfo(path string) (LamzuDeviceInfo, bool) {
	h, err := openHIDPathForQuery(path)
	if err != nil {
		return LamzuDeviceInfo{}, false
	}
	defer closeHandle(h)

	var attr HIDD_ATTRIBUTES
	attr.Size = uint32(unsafe.Sizeof(attr))
	r1, _, _ := procHidDGetAttributes_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if !platform.HIDBoolean(r1) {
		return LamzuDeviceInfo{}, false
	}

	caps, _ := queryCaps(h)

	return LamzuDeviceInfo{
		Path: path, VID: attr.VendorID, PID: attr.ProductID,
		FeatureLen: caps.FeatureReportByteLength,
	}, true
}

func sendFeatureReport(path string, report []byte) error {
	h, err := openHIDPath(path)
	if err != nil {
		return err
	}
	defer closeHandle(h)
	return platform.HIDFeatures(h).Set(report)
}

func getFeature(path string, id byte, buf []byte) error {
	h, err := openHIDPath(path)
	if err != nil {
		return err
	}
	defer closeHandle(h)
	clear(buf)
	buf[0] = id
	return platform.HIDFeatures(h).Get(buf)
}

func EnumerateLamzuDevices() ([]LamzuDeviceInfo, error) {
	inventory, err := platform.EnumerateHIDInventory()
	if inventory == nil {
		return nil, err
	}
	defer inventory.Close()
	out, adapterErr := EnumerateLamzuDevicesFromInventory(inventory)
	return out, errors.Join(err, adapterErr)
}

// EnumerateLamzuDevicesFromInventory consumes one shared path inventory. The
// VID/PID path is reliable for LAMZU, so unrelated interfaces never open a HID
// handle during this adapter pass.
func EnumerateLamzuDevicesFromInventory(inventory *platform.HIDInventory) ([]LamzuDeviceInfo, error) {
	var out []LamzuDeviceInfo
	seen := make(map[string]struct{})
	for _, path := range inventory.Paths() {
		lower := strings.ToLower(path)
		if !strings.Contains(lower, `vid_37b0&pid_0010`) {
			continue
		}
		meta, ok := inventory.Resolve(path, false)
		if !ok {
			continue
		}
		info := LamzuDeviceInfo{Path: meta.Path, VID: meta.VID, PID: meta.PID, FeatureLen: meta.FeatureReportLength}
		if !isKnownLamzuProduct(info.VID, info.PID) || !IsControlDevice(info) {
			continue
		}
		key := strings.ToLower(info.Path)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		info.ContainerID = inventory.ContainerID(info.Path)
		out = append(out, info)
	}
	return out, nil
}

func isKnownLamzuProduct(vid, pid uint16) bool {
	return vid == 0x37b0 && pid == 0x0010
}

// IsControlDevice accepts only the LAMZU receiver's mi_02 control path.
func IsControlDevice(dev LamzuDeviceInfo) bool {
	if !isKnownLamzuProduct(dev.VID, dev.PID) || (len(dev.Path) >= 4 && strings.EqualFold(dev.Path[len(dev.Path)-4:], `\kbd`)) {
		return false
	}
	_, fields, ok := strings.Cut(dev.Path, "#")
	if !ok {
		return false
	}
	fields, _, ok = strings.Cut(fields, "#")
	if !ok {
		return false
	}
	for fields != "" {
		field, rest, _ := strings.Cut(fields, "&")
		if strings.EqualFold(field, "mi_02") {
			return true
		}
		fields = rest
	}
	return false
}

func selectedControlDevice(path string) (LamzuDeviceInfo, error) {
	dev, ok := queryDeviceInfo(path)
	if !ok || !IsControlDevice(dev) {
		return LamzuDeviceInfo{}, fmt.Errorf("selected LAMZU control interface is unavailable")
	}
	return dev, nil
}

// INCA has a fixed 64-byte payload, with an optional leading ReportID 0.
// Do not pad a short descriptor on send but pass it unchanged on read.
func (dev LamzuDeviceInfo) reportLength() (int, error) {
	if !IsControlDevice(dev) {
		return 0, platform.HIDUnsupported.Errorf("unsupported LAMZU control interface")
	}
	if dev.FeatureLen != 64 && dev.FeatureLen != 65 {
		return 0, platform.HIDInvalid.Errorf("invalid LAMZU feature length: %d", dev.FeatureLen)
	}
	return int(dev.FeatureLen), nil
}

func incaCommand(buf []byte, cmd, val byte) {
	clear(buf)
	copy(buf[len(buf)-64:], []byte{0, 0, 2, 2, 1, cmd, 1, val})
}

func incaSleep(buf []byte, cmd byte, seconds int) {
	clear(buf)
	copy(buf[len(buf)-64:], []byte{0, 0, 2, 3, 0, cmd, 1, byte(seconds >> 8), byte(seconds)})
}

func dump12(tag string, b []byte) {
	if !packetDumpDiagnostics {
		return
	}
	// 濡傛灉闀垮害鏄?65锛岃烦杩囩 0 瀛楄妭 ReportID锛屾墦鍗?payload 鐨勫墠 12 瀛楄妭
	start := 0
	if len(b) == 65 {
		start = 1
	}
	n := 12
	if len(b)-start < n {
		n = len(b) - start
	}
	log.Printf("%s %x", tag, b[start:start+n])
}

type incaPerfCommand struct {
	cmd byte
	val byte
}

func incaPerfCommands(perf PerfMode) ([4]incaPerfCommand, int, error) {
	commands := [4]incaPerfCommand{
		{cmd: 0x0B, val: 0x00},
		{cmd: 0x13, val: 0x00},
	}
	switch perf {
	case PerfOffice:
		return commands, 2, nil
	case PerfSpeed:
		commands[2] = incaPerfCommand{cmd: 0x0B, val: 0x01}
		return commands, 3, nil
	case Perf20000FPS:
		commands[2] = incaPerfCommand{cmd: 0x13, val: 0x01}
		commands[3] = incaPerfCommand{cmd: 0x0B, val: 0x01}
		return commands, 4, nil
	default:
		return commands, 0, fmt.Errorf("unknown perf mode: %v", perf)
	}
}

func applyIncaPerfMode(path string, req []byte, perf PerfMode) error {
	commands, count, err := incaPerfCommands(perf)
	if err != nil {
		return err
	}
	for i := range count {
		command := commands[i]
		incaCommand(req, command.cmd, command.val)
		dump12("[SEND perf]", req)
		if err := sendFeatureReport(path, req); err != nil {
			return fmt.Errorf("perf command 0x%02x/0x%02x failed: %w", command.cmd, command.val, err)
		}
		time.Sleep(lamzuCommandInterval)
	}
	return nil
}

// A nil trajectory preserves the policy currently selected by the firmware.
func ApplyLamzuSetting(path string, perf PerfMode, poll PollingRate, motionSync bool, sleepSec int, trajectory *TrajectoryMode) error {
	// Respect the selected control path; never redirect a write to another mouse.
	dev, err := selectedControlDevice(path)
	if err != nil {
		return err
	}
	if _, _, err := incaPerfCommands(perf); err != nil {
		return err
	}
	if sleepSec < 0 || sleepSec > 65535 {
		return fmt.Errorf("sleep must be between 0 and 65535 seconds")
	}
	if trajectory != nil {
		if err := validateTrajectory(*trajectory); err != nil {
			return err
		}
		if _, err := ReadTrajectory(dev); err != nil {
			return err
		}
	}

	flen, err := dev.reportLength()
	if err != nil {
		return err
	}
	req, resp := make([]byte, flen), make([]byte, flen)

	// 1) polling
	yy, err := pollingToYY(poll) // 1000->0x01,2000->0x20... [1](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
	if err != nil {
		return err
	}
	incaCommand(req, 0x00, yy)
	dump12("[SEND poll ]", req)
	if err := sendFeatureReport(path, req); err != nil {
		return fmt.Errorf("poll set failed: %w", err)
	}
	time.Sleep(lamzuCommandInterval)
	if getFeature(path, 0x00, resp) == nil {
		dump12("[READ poll ]", resp)
	}

	// 2) motion sync
	msVal := byte(0x00)
	if motionSync {
		msVal = 0x01
	}
	incaCommand(req, 0x09, msVal) // CMD=0x09 [1](blob:https://m365.cloud.microsoft/cc5afcbc-93a5-4d76-9405-c2ed4901931e)
	dump12("[SEND ms   ]", req)
	if err := sendFeatureReport(path, req); err != nil {
		return fmt.Errorf("motion sync set failed: %w", err)
	}
	time.Sleep(lamzuCommandInterval)
	if getFeature(path, 0x00, resp) == nil {
		dump12("[READ ms   ]", resp)
	}

	// 3) perf mode: reset 0x0B/0x13 first, then apply the final state.
	if err := applyIncaPerfMode(path, req, perf); err != nil {
		return err
	}
	time.Sleep(lamzuCommandInterval)
	if getFeature(path, 0x00, resp) == nil {
		dump12("[READ perf ]", resp)
	}

	// 4) sleep cmd=0x07 hi lo (big-endian) [2](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/%E7%8E%B0%E5%9C%A8%E7%9A%84%E4%BB%A3%E7%A0%81.txt)[3](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/INCA%E6%8A%93%E5%8C%85%E7%AD%9B%E9%80%89%E7%BB%93%E6%9E%9C-%E5%88%86%E6%AE%B5.txt)
	incaSleep(req, 0x07, sleepSec)
	dump12("[SEND sleep]", req)
	if err := sendFeatureReport(path, req); err != nil {
		return fmt.Errorf("sleep set failed: %w", err)
	}
	time.Sleep(lamzuCommandInterval)
	if getFeature(path, 0x00, resp) == nil {
		dump12("[READ sleep]", resp)
	}
	if trajectory != nil {
		return writeTrajectory(dev, *trajectory, req)
	}

	return nil
}
