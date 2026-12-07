//go:build windows

package vaxee

import (
	"errors"
	"fmt"
	"mousehub/internal/platform"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type HIDD_ATTRIBUTES struct {
	Size      uint32
	VendorID  uint16
	ProductID uint16
	Version   uint16
}

type SP_DEVICE_INTERFACE_DATA struct {
	CbSize             uint32
	InterfaceClassGuid GUID
	Flags              uint32
	Reserved           uintptr
}

// HIDP_CAPS 结构：包含 FeatureReportByteLength（包含 ReportID 字节）[2](https://learn.microsoft.com/zh-tw/windows-hardware/drivers/ddi/hidpi/ns-hidpi-_hidp_caps)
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

// syscall 没有 ERROR_NO_MORE_ITEMS 常量，Windows 该错误码是 259
const ERROR_NO_MORE_ITEMS syscall.Errno = 259

// HidP_GetCaps 成功状态：HIDP_STATUS_SUCCESS（常用 0x00110000）[4](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidpi/nf-hidpi-hidp_getcaps)[5](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidpi/nf-hidpi-hidp_getspecificvaluecaps)
const HIDP_STATUS_SUCCESS uint32 = 0x00110000

var (
	setupapiHID = syscall.NewLazyDLL("setupapi.dll")
	hidDLLHID   = syscall.NewLazyDLL("hid.dll")
	k32HID      = syscall.NewLazyDLL("kernel32.dll")

	reVaxeeLogicalCollection = regexp.MustCompile(`&col\d+`)
	reVaxeeInterfaceNumber   = regexp.MustCompile(`&mi_\d+`)

	procSetupDiGetClassDevsW_HID             = setupapiHID.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInterfaces_HID      = setupapiHID.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceInterfaceDetailW_HID = setupapiHID.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDeviceInfoList_HID     = setupapiHID.NewProc("SetupDiDestroyDeviceInfoList")

	procHidDGetHidGuid_HID            = hidDLLHID.NewProc("HidD_GetHidGuid")
	procHidDGetAttributes_HID         = hidDLLHID.NewProc("HidD_GetAttributes")
	procHidDGetManufacturerString_HID = hidDLLHID.NewProc("HidD_GetManufacturerString")
	procHidDGetProductString_HID      = hidDLLHID.NewProc("HidD_GetProductString")

	procHidDSetFeature_HID        = hidDLLHID.NewProc("HidD_SetFeature") // [1](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidsdi/nf-hidsdi-hidd_setfeature)
	procHidDGetFeature_HID        = hidDLLHID.NewProc("HidD_GetFeature") // [3](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidsdi/nf-hidsdi-hidd_getfeature)
	procHidDGetPreparsedData_HID  = hidDLLHID.NewProc("HidD_GetPreparsedData")
	procHidDFreePreparsedData_HID = hidDLLHID.NewProc("HidD_FreePreparsedData")
	procHidPGetCaps_HID           = hidDLLHID.NewProc("HidP_GetCaps") // [4](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidpi/nf-hidpi-hidp_getcaps)

	procCreateFileW_HID = k32HID.NewProc("CreateFileW")
	procCloseHandle_HID = k32HID.NewProc("CloseHandle")
)

const (
	DIGCF_PRESENT         = 0x00000002
	DIGCF_DEVICEINTERFACE = 0x00000010

	GENERIC_READ  = 0x80000000
	GENERIC_WRITE = 0x40000000

	FILE_SHARE_READ  = 0x00000001
	FILE_SHARE_WRITE = 0x00000002

	OPEN_EXISTING = 3

	vaxeeCommandInterval = 100 * time.Millisecond
)

// Unicode DetailData：cbSize x86=6 x64=8；但 DevicePath 偏移固定为 4（DWORD cbSize 之后）[6](https://blog.csdn.net/ShmilyCode/article/details/73105035)[7](https://www.cnblogs.com/ollie-lin/p/10188001.html)[8](https://maynoothuniversity-my.sharepoint.com/personal/shengwei_huang_2022_mumail_ie/Documents/Microsoft%20Copilot%20Chat%20Files/VAXEE%E6%8A%93%E5%8C%85%E7%AD%9B%E9%80%89%E7%BB%93%E6%9E%9C.txt)
func detailCbSizeW() uint32 {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		return 8
	}
	return 6
}

const detailDevicePathOffset = 4

type VaxeeDeviceInfo struct {
	Path         string
	VID          uint16
	PID          uint16
	Manufacturer string
	Product      string
	ContainerID  string
	UsagePage    uint16
	Usage        uint16
	FeatureLen   uint16
}

// 生成指定长度的 feature report（保证 buffer 长度符合 caps.FeatureReportByteLength）[1](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidsdi/nf-hidsdi-hidd_setfeature)[2](https://learn.microsoft.com/zh-tw/windows-hardware/drivers/ddi/hidpi/ns-hidpi-_hidp_caps)
func buildReportSized(total int, cmd byte, val byte) []byte {
	if total < 6 {
		total = 6
	}
	buf := make([]byte, total)
	buf[0] = 0x0e // ReportID 14（你的抓包就是 0x0e）[9](https://blog.csdn.net/frederick_master/article/details/78845161)
	buf[1] = 0xa5
	buf[2] = cmd
	buf[3] = 0x02
	buf[4] = 0x01
	buf[5] = val
	return buf
}

func sendFeatureReport(path string, report []byte) error {
	if len(report) == 0 {
		return fmt.Errorf("empty report")
	}
	h, err := openHIDPath(path)
	if err != nil {
		return err
	}
	defer closeHandle(h)

	r1, _, err := procHidDSetFeature_HID.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&report[0])),
		uintptr(len(report)),
	)
	if r1 == 0 {
		return fmt.Errorf("HidD_SetFeature failed: %w", err)
	}
	return nil
}

func getFeature(path string, reportID byte, length int) ([]byte, error) {
	if length <= 0 {
		return nil, fmt.Errorf("invalid length")
	}
	h, err := openHIDPath(path)
	if err != nil {
		return nil, err
	}
	defer closeHandle(h)

	buf := make([]byte, length)
	buf[0] = reportID // HidD_GetFeature 需要第一个字节写 report ID [3](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidsdi/nf-hidsdi-hidd_getfeature)
	r1, _, err := procHidDGetFeature_HID.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("HidD_GetFeature failed: %w", err)
	}
	return buf, nil
}

func openHIDPath(path string) (syscall.Handle, error) {
	p16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}

	// RW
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

	// Write only（有些设备只允许写）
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

	return 0, fmt.Errorf("CreateFileW failed: %s: %w", path, err)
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
	return 0, fmt.Errorf("CreateFileW(query) failed: %s: %w", path, err)
}

func closeHandle(h syscall.Handle) {
	procCloseHandle_HID.Call(uintptr(h))
}

func hidGuid() GUID {
	var g GUID
	procHidDGetHidGuid_HID.Call(uintptr(unsafe.Pointer(&g)))
	return g
}

func devicePathFromDetail(buf []byte, required uint32) string {
	if required < detailDevicePathOffset+2 || uint(required) > uint(len(buf)) {
		return ""
	}
	path := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[detailDevicePathOffset])), (int(required)-detailDevicePathOffset)/2)
	return syscall.UTF16ToString(path)
}

func hidGetString(h syscall.Handle, proc *syscall.LazyProc) string {
	buf := make([]uint16, 256)
	r1, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
	if r1 == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// 读取 HIDP_CAPS（拿 FeatureReportByteLength / UsagePage / Usage）[4](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/hidpi/nf-hidpi-hidp_getcaps)[2](https://learn.microsoft.com/zh-tw/windows-hardware/drivers/ddi/hidpi/ns-hidpi-_hidp_caps)
func queryCaps(h syscall.Handle) (HIDP_CAPS, error) {
	var pp uintptr
	r1, _, err := procHidDGetPreparsedData_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&pp)))
	if r1 == 0 {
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

func queryDeviceInfo(hDevInfo uintptr, devInfoData *platform.SetupDeviceInfo, path string) (VaxeeDeviceInfo, bool) {
	h, err := openHIDPathForQuery(path)
	if err != nil {
		return VaxeeDeviceInfo{}, false
	}
	defer closeHandle(h)

	var attr HIDD_ATTRIBUTES
	attr.Size = uint32(unsafe.Sizeof(attr))
	r1, _, _ := procHidDGetAttributes_HID.Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if r1 == 0 {
		return VaxeeDeviceInfo{}, false
	}

	manu := hidGetString(h, procHidDGetManufacturerString_HID)
	prod := hidGetString(h, procHidDGetProductString_HID)

	caps, capErr := queryCaps(h)
	// caps 失败不影响枚举展示，但会影响后续“选择控制通道”
	if capErr != nil {
		return VaxeeDeviceInfo{
			Path: path, VID: attr.VendorID, PID: attr.ProductID,
			Manufacturer: manu, Product: prod, ContainerID: platform.DeviceContainerID(hDevInfo, devInfoData),
		}, true
	}

	return VaxeeDeviceInfo{
		Path: path, VID: attr.VendorID, PID: attr.ProductID,
		Manufacturer: manu, Product: prod, ContainerID: platform.DeviceContainerID(hDevInfo, devInfoData),
		UsagePage: caps.UsagePage, Usage: caps.Usage,
		FeatureLen: caps.FeatureReportByteLength,
	}, true
}

func vaxeeDeviceKey(dev VaxeeDeviceInfo) string {
	key := strings.ToLower(strings.TrimSpace(dev.ContainerID))
	if key != "" {
		return key
	}
	key = vaxeePhysicalKey(dev.Path)
	if key != "" {
		return key
	}
	return fmt.Sprintf("%04x:%04x:%s:%s", dev.VID, dev.PID, strings.ToLower(dev.Manufacturer), strings.ToLower(dev.Product))
}

func orderedVaxeeInterfaces(devs []VaxeeDeviceInfo) []VaxeeDeviceInfo {
	order := make([]VaxeeDeviceInfo, 0, len(devs))
	// Match the official WebHID control collection first. Merely accepting
	// GetFeature does not establish that an interface returns device data.
	for _, d := range devs {
		if d.UsagePage == 0xff05 && d.Usage == 1 {
			order = append(order, d)
		}
	}
	for _, d := range devs {
		if d.UsagePage == 0xff05 && d.Usage == 1 {
			continue
		}
		if strings.HasSuffix(strings.ToLower(d.Path), `\kbd`) {
			continue
		}
		order = append(order, d)
	}
	for _, d := range devs {
		if strings.HasSuffix(strings.ToLower(d.Path), `\kbd`) {
			order = append(order, d)
		}
	}
	return order
}

func SelectAllVaxeeControlPathsFrom(ds []VaxeeDeviceInfo) ([]VaxeeDeviceInfo, error) {
	if len(ds) == 0 {
		return nil, fmt.Errorf("no VAXEE HID device found")
	}

	physicalCount := CountUniqueVaxeeDevices(ds)
	seen := make(map[string]struct{}, physicalCount)
	out := make([]VaxeeDeviceInfo, 0, physicalCount)

	for _, d := range orderedVaxeeInterfaces(ds) {
		key := vaxeeDeviceKey(d)
		if key == "" {
			key = strings.ToLower(strings.TrimSpace(d.Path))
		}
		if _, ok := seen[key]; ok {
			continue
		}

		flen := int(d.FeatureLen)
		if flen <= 0 {
			flen = 64
		}
		// The official collection is identifiable without a live feature
		// response, so retain receivers whose mouse is asleep or not ready.
		if d.UsagePage != 0xff05 || d.Usage != 1 {
			if _, err := getFeature(d.Path, 0x0e, flen); err != nil {
				continue
			}
		}

		seen[key] = struct{}{}
		out = append(out, d)
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no VAXEE top-level collection accepts Feature ReportID=0x0e")
	}
	if physicalCount > len(out) {
		return out, fmt.Errorf("found %d VAXEE device(s), but only %d expose the control report", physicalCount, len(out))
	}
	return out, nil
}

func vaxeePhysicalKey(path string) string {
	key := strings.ToLower(strings.TrimSpace(path))
	key = strings.TrimSuffix(key, `\kbd`)
	key = reVaxeeInterfaceNumber.ReplaceAllString(key, "")
	key = reVaxeeLogicalCollection.ReplaceAllString(key, "")
	return key
}

func CountUniqueVaxeeDevices(devs []VaxeeDeviceInfo) int {
	if len(devs) == 0 {
		return 0
	}
	seen := make(map[string]struct{}, len(devs))
	for _, dev := range devs {
		seen[vaxeeDeviceKey(dev)] = struct{}{}
	}
	return len(seen)
}

func applyVaxeeSettingToDevice(dev VaxeeDeviceInfo, perf PerfMode, poll PollingRate) error {
	flen := int(dev.FeatureLen)
	if flen <= 0 {
		flen = 64
	}

	// 1) 性能模式 cmd=0x08
	current, err := QuerySetting(dev, 0x08)
	if err != nil {
		return err
	}
	if current[5] != byte(perf) {
		if err := sendFeatureReport(dev.Path, buildReportSized(flen, 0x08, byte(perf))); err != nil {
			return fmt.Errorf("perf feature report failed: %w", err)
		}
		time.Sleep(300 * time.Millisecond)
	}

	// 2) 回报率 cmd=0x07
	yy, err := pollingToYY(poll)
	if err != nil {
		return err
	}
	if err := sendFeatureReport(dev.Path, buildReportSized(flen, 0x07, yy)); err != nil {
		return fmt.Errorf("poll feature report failed: %w", err)
	}
	time.Sleep(vaxeeCommandInterval)
	return nil
}

func ApplyVaxeeProfileToAll(devs []VaxeeDeviceInfo, perf PerfMode, poll PollingRate, traj TrajectoryMode) ([]VaxeeDeviceInfo, error) {
	if len(devs) == 0 {
		var err error
		devs, err = EnumerateVaxeeDevices()
		if err != nil {
			return nil, err
		}
	}

	controls, selectErr := SelectAllVaxeeControlPathsFrom(devs)
	if len(controls) == 0 {
		return nil, selectErr
	}

	var errs []string
	if selectErr != nil {
		errs = append(errs, selectErr.Error())
	}
	for i, dev := range controls {
		// Changing tracking can reset the effective report rate. Apply it before
		// performance and polling, and avoid resetting an unchanged setting.
		if err := applyVaxeeTrajectoryToDevice(dev, traj); err != nil {
			errs = append(errs, fmt.Sprintf("device %d trajectory: %v", i+1, err))
			continue
		}
		if err := applyVaxeeSettingToDevice(dev, perf, poll); err != nil {
			errs = append(errs, fmt.Sprintf("device %d setting: %v", i+1, err))
			continue
		}
	}

	if len(errs) > 0 {
		return controls, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return controls, nil
}

func EnumerateVaxeeDevices() ([]VaxeeDeviceInfo, error) {
	g := hidGuid()

	hDevInfo, _, err := procSetupDiGetClassDevsW_HID.Call(
		uintptr(unsafe.Pointer(&g)), 0, 0,
		uintptr(DIGCF_PRESENT|DIGCF_DEVICEINTERFACE),
	)
	if hDevInfo == 0 || hDevInfo == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("SetupDiGetClassDevsW failed: %w", err)
	}
	defer procSetupDiDestroyDeviceInfoList_HID.Call(hDevInfo)

	var out []VaxeeDeviceInfo
	var detailFailure error
	const maxInterfaces, maxDetailSize = 4096, 65536
	for idx := 0; idx < maxInterfaces; idx++ {
		var ifData SP_DEVICE_INTERFACE_DATA
		ifData.CbSize = uint32(unsafe.Sizeof(ifData))
		var devInfoData platform.SetupDeviceInfo
		devInfoData.Size = uint32(unsafe.Sizeof(devInfoData))

		r1, _, eEnum := procSetupDiEnumDeviceInterfaces_HID.Call(
			hDevInfo, 0,
			uintptr(unsafe.Pointer(&g)),
			uintptr(idx),
			uintptr(unsafe.Pointer(&ifData)),
		)
		if r1 == 0 {
			if eEnum == ERROR_NO_MORE_ITEMS {
				return out, detailFailure
			}
			return out, errors.Join(detailFailure, fmt.Errorf("SetupDiEnumDeviceInterfaces failed at index %d: %w", idx, eEnum))
		}

		// query required size
		var required uint32
		rSize, _, sizeErr := procSetupDiGetDeviceInterfaceDetailW_HID.Call(
			hDevInfo,
			uintptr(unsafe.Pointer(&ifData)),
			0, 0,
			uintptr(unsafe.Pointer(&required)),
			0,
		)
		if rSize != 0 || sizeErr != syscall.ERROR_INSUFFICIENT_BUFFER || required < detailDevicePathOffset+2 || required > maxDetailSize {
			if detailFailure == nil {
				detailFailure = fmt.Errorf("SetupDiGetDeviceInterfaceDetailW size at index %d (%d bytes): %w", idx, required, sizeErr)
			}
			continue
		}

		buf := make([]byte, required)
		*(*uint32)(unsafe.Pointer(&buf[0])) = detailCbSizeW()

		r2, _, detailErr := procSetupDiGetDeviceInterfaceDetailW_HID.Call(
			hDevInfo,
			uintptr(unsafe.Pointer(&ifData)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(required),
			uintptr(unsafe.Pointer(&required)),
			uintptr(unsafe.Pointer(&devInfoData)),
		)
		if r2 == 0 {
			if detailFailure == nil {
				detailFailure = fmt.Errorf("SetupDiGetDeviceInterfaceDetailW at index %d: %w", idx, detailErr)
			}
			continue
		}

		path := devicePathFromDetail(buf, required)
		if path == "" {
			continue
		}

		info, ok := queryDeviceInfo(hDevInfo, &devInfoData, path)
		if !ok {
			continue
		}
		if !strings.Contains(strings.ToLower(info.Manufacturer), "vaxee") && !strings.Contains(strings.ToLower(info.Product), "vaxee") {
			continue
		}
		out = append(out, info)
	}
	return out, errors.Join(detailFailure, fmt.Errorf("HID interface limit reached (%d)", maxInterfaces))
}

// Tracking protocol verified against the official v3.6 API and both real mice.
// READ/WRITE is byte3; byte5 is the value: 0=smooth, 1=stable.
// Always use WRITE (2) when changing tracking.
func buildTrajectoryReportSized(total int, mode TrajectoryMode) []byte {
	if total < 6 {
		total = 6
	}
	buf := make([]byte, total)
	buf[0] = 0x0e
	buf[1] = 0xa5
	buf[2] = 0x13 // cmd/page
	buf[3] = 0x02 // WRITE, per official trackTrailSetting (v3.6).
	buf[4] = 0x01
	buf[5] = 0x00
	if mode == TrajStableControl {
		buf[5] = 0x01
	}
	return buf
}

func applyVaxeeTrajectoryToDevice(dev VaxeeDeviceInfo, mode TrajectoryMode) error {
	current, err := QuerySetting(dev, 0x13)
	if err != nil {
		return err
	}
	want := byte(0)
	if mode == TrajStableControl {
		want = 1
	}
	if current[5] == want {
		return nil
	}
	flen := int(dev.FeatureLen)
	if flen <= 0 {
		flen = 64
	}

	if err := sendFeatureReport(dev.Path, buildTrajectoryReportSized(flen, mode)); err != nil {
		return fmt.Errorf("trajectory feature report failed: %w", err)
	}
	time.Sleep(300 * time.Millisecond)
	return nil
}
