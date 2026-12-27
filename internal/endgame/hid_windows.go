//go:build windows

package endgame

import (
	"errors"
	"fmt"
	"mousehub/internal/platform"
	"strings"
	"syscall"
	"unsafe"
)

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
)

type DeviceInfo struct {
	Path        string
	VID         uint16
	PID         uint16
	FeatureLen  uint16
	Usage       uint16
	UsagePage   uint16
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

func queryDeviceInfo(path string) (DeviceInfo, bool) {
	h, err := openHIDPathForQuery(path)
	if err != nil {
		return DeviceInfo{}, false
	}
	defer closeHandle(h)

	var attr HIDD_ATTRIBUTES
	attr.Size = uint32(unsafe.Sizeof(attr))
	r1, _, _ := procHidDGetAttributes_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if !platform.HIDBoolean(r1) {
		return DeviceInfo{}, false
	}

	caps, _ := queryCaps(h)

	return DeviceInfo{
		Path: path, VID: attr.VendorID, PID: attr.ProductID,
		FeatureLen: caps.FeatureReportByteLength, Usage: caps.Usage, UsagePage: caps.UsagePage,
	}, true
}

func EnumerateDevices() ([]DeviceInfo, error) {
	inventory, err := platform.EnumerateHIDInventory()
	if inventory == nil {
		return nil, err
	}
	defer inventory.Close()
	out, adapterErr := EnumerateDevicesFromInventory(inventory)
	return out, errors.Join(err, adapterErr)
}

// EnumerateDevicesFromInventory selects OP1w control collections from the
// shared inventory. Bootloaders and input/keyboard collections are retained in
// the inventory but are rejected by IsControlDevice.
func EnumerateDevicesFromInventory(inventory *platform.HIDInventory) ([]DeviceInfo, error) {
	var out []DeviceInfo
	for _, path := range inventory.Paths() {
		lower := strings.ToLower(path)
		if !strings.Contains(lower, `vid_3367&pid_`) {
			continue
		}
		meta, ok := inventory.Resolve(path, false)
		if !ok {
			continue
		}
		info := DeviceInfo{Path: meta.Path, VID: meta.VID, PID: meta.PID, FeatureLen: meta.FeatureReportLength, Usage: meta.Usage, UsagePage: meta.UsagePage}
		if !IsControlDevice(info) {
			continue
		}
		info.ContainerID = inventory.ContainerID(info.Path)
		out = append(out, info)
	}
	return out, nil
}
