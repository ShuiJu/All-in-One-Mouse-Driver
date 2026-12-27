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

var (
	k32HID = syscall.NewLazyDLL("kernel32.dll")

	reVaxeeLogicalCollection = regexp.MustCompile(`&col\d+`)
	reVaxeeInterfaceNumber   = regexp.MustCompile(`&mi_\d+`)

	procCreateFileW_HID = k32HID.NewProc("CreateFileW")
	procCloseHandle_HID = k32HID.NewProc("CloseHandle")
)

const (
	GENERIC_READ  = 0x80000000
	GENERIC_WRITE = 0x40000000

	FILE_SHARE_READ  = 0x00000001
	FILE_SHARE_WRITE = 0x00000002

	OPEN_EXISTING = 3

	vaxeeCommandInterval = 100 * time.Millisecond
)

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

func buildWriteReport(buf []byte, cmd, val byte) {
	clear(buf)
	copy(buf, []byte{0x0e, 0xa5, cmd, 2, 1, val})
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

	return 0, platform.HIDTransport.Errorf("CreateFileW failed: %s: %w", path, err)
}

func closeHandle(h syscall.Handle) {
	procCloseHandle_HID.Call(uintptr(h))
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
	return SelectControls(ds, true)
}

// SelectControls can enumerate official collections without an active fallback query.
func SelectControls(ds []VaxeeDeviceInfo, allowProbe bool) ([]VaxeeDeviceInfo, error) {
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
			if !allowProbe {
				continue
			}
			if flen < 7 || getFeature(d.Path, 0x0e, make([]byte, flen)) != nil {
				continue
			}
		}

		seen[key] = struct{}{}
		out = append(out, d)
	}

	if !allowProbe {
		return out, nil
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

func applyVaxeeSettingToDevice(dev VaxeeDeviceInfo, perf PerfMode, poll PollingRate, buf []byte) error {
	if err := dev.query(0x08, buf); err != nil {
		return err
	}
	if buf[5] != byte(perf) {
		buildWriteReport(buf, 0x08, byte(perf))
		if err := sendFeatureReport(dev.Path, buf); err != nil {
			return fmt.Errorf("perf feature report failed: %w", err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	yy, err := pollingToYY(poll)
	if err != nil {
		return err
	}
	buildWriteReport(buf, 0x07, yy)
	if err := sendFeatureReport(dev.Path, buf); err != nil {
		return fmt.Errorf("poll feature report failed: %w", err)
	}
	time.Sleep(vaxeeCommandInterval)
	return nil
}

func ApplyVaxeeProfileToAll(devs []VaxeeDeviceInfo, perf PerfMode, poll PollingRate, traj TrajectoryMode) ([]VaxeeDeviceInfo, error) {
	if perf < PerfCompetitiveMSOff || perf > PerfStandardMSOn || (traj != TrajSmoothSensitive && traj != TrajStableControl) {
		return nil, platform.HIDInvalid.Errorf("invalid VAXEE performance or trajectory setting")
	}
	if _, err := pollingToYY(poll); err != nil {
		return nil, platform.HIDInvalid.Errorf("%w", err)
	}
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

	var errs []error
	if selectErr != nil {
		errs = append(errs, selectErr)
	}
	for i, dev := range controls {
		// Changing tracking can reset the effective report rate. Apply it before
		// performance and polling, and avoid resetting an unchanged setting.
		buf, err := dev.reportBuffer()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := applyVaxeeTrajectoryToDevice(dev, traj, buf); err != nil {
			errs = append(errs, fmt.Errorf("device %d trajectory: %w", i+1, err))
			continue
		}
		if err := applyVaxeeSettingToDevice(dev, perf, poll, buf); err != nil {
			errs = append(errs, fmt.Errorf("device %d setting: %w", i+1, err))
			continue
		}
	}

	return controls, errors.Join(errs...)
}

func EnumerateVaxeeDevices() ([]VaxeeDeviceInfo, error) {
	inventory, err := platform.EnumerateHIDInventory()
	if inventory == nil {
		return nil, err
	}
	defer inventory.Close()
	out, adapterErr := EnumerateVaxeeDevicesFromInventory(inventory)
	return out, errors.Join(err, adapterErr)
}

// EnumerateVaxeeDevicesFromInventory deliberately resolves descriptive HID
// strings because some VAXEE receivers use compatibility PIDs. Manufacturer
// and product recognition therefore remains the authoritative fallback.
func EnumerateVaxeeDevicesFromInventory(inventory *platform.HIDInventory) ([]VaxeeDeviceInfo, error) {
	var out []VaxeeDeviceInfo
	for _, path := range inventory.Paths() {
		meta, ok := inventory.Resolve(path, true)
		if !ok {
			continue
		}
		if !strings.Contains(strings.ToLower(meta.Manufacturer), "vaxee") && !strings.Contains(strings.ToLower(meta.Product), "vaxee") {
			continue
		}
		out = append(out, VaxeeDeviceInfo{
			Path: meta.Path, VID: meta.VID, PID: meta.PID,
			Manufacturer: meta.Manufacturer, Product: meta.Product,
			ContainerID: inventory.ContainerID(meta.Path),
			UsagePage:   meta.UsagePage, Usage: meta.Usage, FeatureLen: meta.FeatureReportLength,
		})
	}
	return out, nil
}

// Tracking protocol verified against the official v3.6 API and both real mice.
// READ/WRITE is byte3; byte5 is the value: 0=smooth, 1=stable.
// Always use WRITE (2) when changing tracking.
func trajectoryValue(mode TrajectoryMode) byte {
	if mode == TrajStableControl {
		return 1
	}
	return 0
}

func applyVaxeeTrajectoryToDevice(dev VaxeeDeviceInfo, mode TrajectoryMode, buf []byte) error {
	if err := dev.query(0x13, buf); err != nil {
		return err
	}
	want := trajectoryValue(mode)
	if buf[5] == want {
		return nil
	}
	buildWriteReport(buf, 0x13, want)
	if err := sendFeatureReport(dev.Path, buf); err != nil {
		return fmt.Errorf("trajectory feature report failed: %w", err)
	}
	time.Sleep(300 * time.Millisecond)
	return nil
}
