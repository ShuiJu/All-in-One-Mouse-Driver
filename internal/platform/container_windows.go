package platform

import (
	"fmt"
	"syscall"
	"unsafe"
)

// SetupDeviceInfo matches SP_DEVINFO_DATA, filled by SetupAPI when retrieving
// an interface's path and subsequently used to query its device properties.
type SetupDeviceInfo struct {
	Size     uint32
	Class    syscall.GUID
	DevInst  uint32
	Reserved uintptr
}

var setupDeviceProperty = syscall.NewLazyDLL("setupapi.dll").NewProc("SetupDiGetDevicePropertyW")

// DEVPKEY_Device_ContainerId.
var deviceContainerKey = struct {
	GUID syscall.GUID
	PID  uint32
}{syscall.GUID{Data1: 0x8c7ed206, Data2: 0x3f8a, Data3: 0x4827, Data4: [8]byte{0xb3, 0xab, 0xae, 0x9e, 0x1f, 0xae, 0xfc, 0x6c}}, 2}

func DeviceContainerID(devs uintptr, info *SetupDeviceInfo) string {
	if devs == 0 || info == nil {
		return ""
	}
	const devpropTypeGUID = 0x0000000d
	var propType, required uint32
	var id syscall.GUID
	r, _, _ := setupDeviceProperty.Call(devs, uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&deviceContainerKey)), uintptr(unsafe.Pointer(&propType)), uintptr(unsafe.Pointer(&id)), unsafe.Sizeof(id), uintptr(unsafe.Pointer(&required)), 0)
	if r == 0 || propType != devpropTypeGUID || required != uint32(unsafe.Sizeof(id)) || id == (syscall.GUID{}) {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", id.Data1, id.Data2, id.Data3, id.Data4[:2], id.Data4[2:])
}
