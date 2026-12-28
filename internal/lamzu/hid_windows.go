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

// Validate the same handle that will carry the preflight and settings.
func controlReportLength(h syscall.Handle, path string) (int, error) {
	var attr HIDD_ATTRIBUTES
	attr.Size = uint32(unsafe.Sizeof(attr))
	r1, _, err := procHidDGetAttributes_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if !platform.HIDBoolean(r1) {
		return 0, platform.HIDTransport.Errorf("HidD_GetAttributes failed: %w", err)
	}
	caps, err := queryCaps(h)
	if err != nil {
		return 0, platform.HIDTransport.Errorf("query LAMZU capabilities: %w", err)
	}
	dev := LamzuDeviceInfo{Path: path, VID: attr.VendorID, PID: attr.ProductID, FeatureLen: caps.FeatureReportByteLength}
	return dev.reportLength()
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

// A nil trajectory and zero LOD leave the corresponding firmware settings
// untouched. The hub verifies the full profile, including LOD, after applying.
func ApplyLamzuSetting(path string, perf PerfMode, poll PollingRate, motionSync bool, sleepSec int, trajectory *TrajectoryMode, lod int) error {
	h, err := openHIDPath(path)
	if err != nil {
		return err
	}
	defer closeHandle(h)
	length, err := controlReportLength(h, path)
	if err != nil {
		return err
	}
	return applyLamzuSetting(platform.HIDFeatures(h), make([]byte, length), time.Sleep, perf, poll, motionSync, sleepSec, trajectory, lod)
}

func applyLamzuSetting(io platform.FeatureIO, req []byte, pause func(time.Duration), perf PerfMode, poll PollingRate, motionSync bool, sleepSec int, trajectory *TrajectoryMode, lod int) error {
	commands, count, err := incaPerfCommands(perf)
	if err != nil {
		return err
	}
	yy, err := pollingToYY(poll)
	if err != nil {
		return err
	}
	if sleepSec < 0 || sleepSec > 65535 || (len(req) != 64 && len(req) != 65) {
		return platform.HIDInvalid.Errorf("invalid LAMZU sleep duration or feature length")
	}
	var rawLOD byte
	if lod != 0 {
		rawLOD, err = EncodeLOD(lod)
		if err != nil {
			return err
		}
	}
	if trajectory != nil {
		if err := validateTrajectory(*trajectory); err != nil {
			return err
		}
		if _, err := querySetting(io, 0x9e, req, pause); err != nil {
			return err
		}
	}
	// Prove that this receiver returns the profile-group LOD page before
	// changing any setting. Skip a redundant persistent write.
	if lod != 0 {
		reply, err := querySetting(io, 0x88, req, pause)
		if err != nil {
			return err
		}
		if reply[7] == rawLOD {
			rawLOD = 0
		}
	}

	send := func() error {
		dump12("[SEND]", req)
		if err := io.Set(req); err != nil {
			return fmt.Errorf("LAMZU command %02x: %w", req[len(req)-64+5], err)
		}
		pause(lamzuCommandInterval)
		return nil
	}
	drain := func() {
		clear(req)
		if io.Get(req) == nil {
			dump12("[READ]", req)
		}
	}
	incaCommand(req, 0x00, yy)
	if err := send(); err != nil {
		return err
	}
	drain()
	var sync byte
	if motionSync {
		sync = 1
	}
	incaCommand(req, 0x09, sync)
	if err := send(); err != nil {
		return err
	}
	drain()
	for _, command := range commands[:count] {
		incaCommand(req, command.cmd, command.val)
		if err := send(); err != nil {
			return err
		}
	}
	pause(lamzuCommandInterval)
	drain()
	incaSleep(req, 0x07, sleepSec)
	if err := send(); err != nil {
		return err
	}
	drain()
	if rawLOD != 0 {
		incaCommand(req, 0x08, rawLOD)
		if err := send(); err != nil {
			return err
		}
		drain()
	}
	if trajectory != nil {
		return writeTrajectory(io, *trajectory, req, pause)
	}
	return nil
}
