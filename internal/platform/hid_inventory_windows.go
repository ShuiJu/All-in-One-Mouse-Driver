package platform

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// HIDInterface is the brand-neutral portion of a present HID interface. The
// inventory resolves this data once per path and keeps ContainerID deferred
// until a consumer has selected a physical device.
type HIDInterface struct {
	Path                                  string
	VID, PID, Version                     uint16
	UsagePage, Usage                      uint16
	InputReportLength, OutputReportLength uint16
	FeatureReportLength                   uint16
	Manufacturer, Product                 string
	ContainerID                           string
}

type hidInventoryEntry struct {
	path          string
	devInfo       SetupDeviceInfo
	metadata      HIDInterface
	resolved      bool
	resolveFailed bool
	stringsRead   bool
	containerRead bool
}

// HIDInventory owns one SetupAPI device-information set for one discovery
// pass. Call Close when all brand adapters have consumed it.
type HIDInventory struct {
	devs    uintptr
	entries map[string]*hidInventoryEntry
	paths   []string
	err     error
}

var (
	hidInventorySetup           = syscall.NewLazyDLL("setupapi.dll")
	hidInventoryHID             = syscall.NewLazyDLL("hid.dll")
	hidInventorySetupGet        = hidInventorySetup.NewProc("SetupDiGetClassDevsW")
	hidInventorySetupDestroy    = hidInventorySetup.NewProc("SetupDiDestroyDeviceInfoList")
	hidInventorySetupEnum       = hidInventorySetup.NewProc("SetupDiEnumDeviceInterfaces")
	hidInventorySetupDetail     = hidInventorySetup.NewProc("SetupDiGetDeviceInterfaceDetailW")
	hidInventoryGetGUID         = hidInventoryHID.NewProc("HidD_GetHidGuid")
	hidInventoryGetAttributes   = hidInventoryHID.NewProc("HidD_GetAttributes")
	hidInventoryGetPreparsed    = hidInventoryHID.NewProc("HidD_GetPreparsedData")
	hidInventoryFreePreparsed   = hidInventoryHID.NewProc("HidD_FreePreparsedData")
	hidInventoryGetCaps         = hidInventoryHID.NewProc("HidP_GetCaps")
	hidInventoryGetManufacturer = hidInventoryHID.NewProc("HidD_GetManufacturerString")
	hidInventoryGetProduct      = hidInventoryHID.NewProc("HidD_GetProductString")
)

const (
	hidInventoryErrorNoMoreItems syscall.Errno = 259
	hidInventoryStatusSuccess    uint32        = 0x00110000
	hidInventoryMaxInterfaces                  = 4096
	hidInventoryMaxDetailBytes                 = 64 * 1024
	hidInventoryPresent                        = 0x00000002
	hidInventoryDeviceInterface                = 0x00000010
)

type hidInventoryInterfaceData struct {
	Size     uint32
	Class    syscall.GUID
	Flags    uint32
	Reserved uintptr
}

type hidInventoryAttributes struct {
	Size      uint32
	VendorID  uint16
	ProductID uint16
	Version   uint16
}

type hidInventoryCaps struct {
	Usage, UsagePage          uint16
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

// NewHIDInventory builds a synthetic inventory for adapter tests. Production
// discovery uses EnumerateHIDInventory.
func NewHIDInventory(entries []HIDInterface) *HIDInventory {
	return NewHIDInventoryWithError(entries, nil)
}

// NewHIDInventoryWithError is useful for partial-enumeration adapter tests.
// Entries remain consumable so callers can exercise error-tolerant discovery.
func NewHIDInventoryWithError(entries []HIDInterface, err error) *HIDInventory {
	i := &HIDInventory{entries: make(map[string]*hidInventoryEntry, len(entries))}
	i.err = err
	for _, item := range entries {
		key := strings.ToLower(item.Path)
		if key == "" || i.entries[key] != nil {
			continue
		}
		i.entries[key] = &hidInventoryEntry{path: item.Path, metadata: item, resolved: true, stringsRead: true, containerRead: item.ContainerID != ""}
		i.paths = append(i.paths, item.Path)
	}
	return i
}

const detailDevicePathOffset = 4

func devicePathFromDetail(buf []byte, required uint32) string {
	if required < detailDevicePathOffset+2 || uint(required) > uint(len(buf)) {
		return ""
	}
	path := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[detailDevicePathOffset])), (int(required)-detailDevicePathOffset)/2)
	return syscall.UTF16ToString(path)
}

// EnumerateHIDInventory lists present paths once. HID attributes and
// capabilities are resolved lazily by Resolve after a brand adapter has
// applied its reliable path filter.
func EnumerateHIDInventory() (*HIDInventory, error) {
	var guid syscall.GUID
	hidInventoryGetGUID.Call(uintptr(unsafe.Pointer(&guid)))
	h, _, callErr := hidInventorySetupGet.Call(
		uintptr(unsafe.Pointer(&guid)), 0, 0,
		uintptr(hidInventoryPresent|hidInventoryDeviceInterface),
	)
	if h == 0 || h == ^uintptr(0) {
		return nil, fmt.Errorf("SetupDiGetClassDevsW failed: %w", callErr)
	}
	i := &HIDInventory{devs: h, entries: make(map[string]*hidInventoryEntry)}
	var scanErr error
	for index := 0; index < hidInventoryMaxInterfaces; index++ {
		data := hidInventoryInterfaceData{Size: uint32(unsafe.Sizeof(hidInventoryInterfaceData{}))}
		r, _, err := hidInventorySetupEnum.Call(h, 0, uintptr(unsafe.Pointer(&guid)), uintptr(index), uintptr(unsafe.Pointer(&data)))
		if r == 0 {
			if err == hidInventoryErrorNoMoreItems {
				i.err = scanErr
				return i, scanErr
			}
			scanErr = errors.Join(scanErr, fmt.Errorf("SetupDiEnumDeviceInterfaces failed at index %d: %w", index, err))
			break
		}
		var required uint32
		r, _, err = hidInventorySetupDetail.Call(h, uintptr(unsafe.Pointer(&data)), 0, 0, uintptr(unsafe.Pointer(&required)), 0)
		if r != 0 || err != syscall.ERROR_INSUFFICIENT_BUFFER || required < detailDevicePathOffset+2 || required > hidInventoryMaxDetailBytes {
			scanErr = errors.Join(scanErr, fmt.Errorf("SetupDiGetDeviceInterfaceDetailW size at index %d (%d bytes): %w", index, required, err))
			continue
		}
		buf := make([]byte, required)
		if unsafe.Sizeof(uintptr(0)) == 8 {
			*(*uint32)(unsafe.Pointer(&buf[0])) = 8
		} else {
			*(*uint32)(unsafe.Pointer(&buf[0])) = 6
		}
		devInfo := SetupDeviceInfo{Size: uint32(unsafe.Sizeof(SetupDeviceInfo{}))}
		r, _, err = hidInventorySetupDetail.Call(h, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&buf[0])), uintptr(required), uintptr(unsafe.Pointer(&required)), uintptr(unsafe.Pointer(&devInfo)))
		if r == 0 {
			scanErr = errors.Join(scanErr, fmt.Errorf("SetupDiGetDeviceInterfaceDetailW at index %d: %w", index, err))
			continue
		}
		path := devicePathFromDetail(buf, required)
		if path == "" {
			continue
		}
		key := strings.ToLower(path)
		if i.entries[key] == nil {
			i.entries[key] = &hidInventoryEntry{path: path, devInfo: devInfo}
			i.paths = append(i.paths, path)
		}
	}
	i.err = errors.Join(scanErr, fmt.Errorf("HID interface limit reached (%d)", hidInventoryMaxInterfaces))
	return i, i.err
}

// Err returns errors collected while listing paths. Partial paths remain
// usable so callers can report the error while retaining devices found before
// the failure.
func (i *HIDInventory) Err() error {
	if i == nil {
		return nil
	}
	return i.err
}

func (i *HIDInventory) Paths() []string {
	if i == nil {
		return nil
	}
	return append([]string(nil), i.paths...)
}

// Resolve opens a path only when a brand adapter has selected it. The result
// is cached, and later adapters reuse the same attributes and capabilities.
func (i *HIDInventory) Resolve(path string, wantStrings bool) (HIDInterface, bool) {
	if i == nil {
		return HIDInterface{}, false
	}
	e := i.entries[strings.ToLower(path)]
	if e == nil || e.resolveFailed {
		return HIDInterface{}, false
	}
	if !e.resolved {
		metadata, ok := queryHIDInventoryMetadata(path)
		if !ok {
			e.resolveFailed = true
			return HIDInterface{}, false
		}
		metadata.Path = e.path
		e.metadata = metadata
		e.resolved = true
	}
	if wantStrings && !e.stringsRead && i.devs != 0 {
		if h, err := openHIDInventoryQuery(path); err == nil {
			e.metadata.Manufacturer = hidInventoryString(h, hidInventoryGetManufacturer)
			e.metadata.Product = hidInventoryString(h, hidInventoryGetProduct)
			_ = syscall.CloseHandle(h)
		}
		e.stringsRead = true
	}
	return e.metadata, true
}

// ContainerID resolves the selected interface's physical container lazily.
func (i *HIDInventory) ContainerID(path string) string {
	if i == nil {
		return ""
	}
	e := i.entries[strings.ToLower(path)]
	if e == nil {
		return ""
	}
	if e.metadata.ContainerID != "" || e.containerRead {
		return e.metadata.ContainerID
	}
	e.containerRead = true
	if i.devs != 0 {
		e.metadata.ContainerID = DeviceContainerID(i.devs, &e.devInfo)
	}
	return e.metadata.ContainerID
}

func (i *HIDInventory) Close() {
	if i == nil || i.devs == 0 {
		return
	}
	hidInventorySetupDestroy.Call(i.devs)
	i.devs = 0
}

func openHIDInventoryQuery(path string) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return 0, err
	}
	return h, nil
}

func queryHIDInventoryMetadata(path string) (HIDInterface, bool) {
	h, err := openHIDInventoryQuery(path)
	if err != nil {
		return HIDInterface{}, false
	}
	defer syscall.CloseHandle(h)
	attr := hidInventoryAttributes{Size: uint32(unsafe.Sizeof(hidInventoryAttributes{}))}
	r, _, _ := hidInventoryGetAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if !HIDBoolean(r) {
		return HIDInterface{}, false
	}
	metadata := HIDInterface{VID: attr.VendorID, PID: attr.ProductID, Version: attr.Version}
	var preparsed uintptr
	r, _, _ = hidInventoryGetPreparsed.Call(uintptr(h), uintptr(unsafe.Pointer(&preparsed)))
	if HIDBoolean(r) && preparsed != 0 {
		var caps hidInventoryCaps
		if status, _, _ := hidInventoryGetCaps.Call(preparsed, uintptr(unsafe.Pointer(&caps))); uint32(status) == hidInventoryStatusSuccess {
			metadata.UsagePage, metadata.Usage = caps.UsagePage, caps.Usage
			metadata.InputReportLength, metadata.OutputReportLength, metadata.FeatureReportLength = caps.InputReportByteLength, caps.OutputReportByteLength, caps.FeatureReportByteLength
		}
		hidInventoryFreePreparsed.Call(preparsed)
	}
	return metadata, true
}

func hidInventoryString(h syscall.Handle, proc *syscall.LazyProc) string {
	var buf [256]uint16
	r, _, _ := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
	if !HIDBoolean(r) {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}
