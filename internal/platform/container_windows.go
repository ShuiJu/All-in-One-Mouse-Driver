package platform

import (
	"fmt"
	"strings"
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

var cfgmgr32 = syscall.NewLazyDLL("cfgmgr32.dll")
var locateDevNode = cfgmgr32.NewProc("CM_Locate_DevNodeW")
var devNodeProperty = cfgmgr32.NewProc("CM_Get_DevNode_PropertyW")

// DEVPKEY_Device_ContainerId.
var deviceContainerKey = struct {
	GUID syscall.GUID
	PID  uint32
}{syscall.GUID{Data1: 0x8c7ed206, Data2: 0x3f8a, Data3: 0x4827, Data4: [8]byte{0xb3, 0xab, 0xae, 0x9e, 0x1f, 0xae, 0xfc, 0x6c}}, 2}

const devpropTypeGUID = 0x0000000d

func DeviceContainerID(devs uintptr, info *SetupDeviceInfo) string {
	if devs == 0 || info == nil {
		return ""
	}
	var id syscall.GUID
	var propType, required uint32
	// SetupAPI reports BOOL; Configuration Manager reports CONFIGRET.
	r, _, _ := setupDeviceProperty.Call(devs, uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&deviceContainerKey)), uintptr(unsafe.Pointer(&propType)), uintptr(unsafe.Pointer(&id)), unsafe.Sizeof(id), uintptr(unsafe.Pointer(&required)), 0)
	if r == 0 {
		return ""
	}
	return formatContainerID(id, propType, required)
}

// InterfaceContainerID resolves an interface's PnP devnode without a SetupAPI scan.
func InterfaceContainerID(interfacePath string) string {
	instance := interfaceInstanceID(interfacePath)
	if instance == "" {
		return ""
	}
	name, err := syscall.UTF16PtrFromString(instance)
	if err != nil {
		return ""
	}
	var node uint32
	// PHANTOM also permits lookup of a devnode that just stopped being present.
	const locatePhantom = 1
	r, _, _ := locateDevNode.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(name)), locatePhantom)
	if r != 0 {
		return ""
	}
	var id syscall.GUID
	var propType uint32
	size := uint32(unsafe.Sizeof(id))
	r, _, _ = devNodeProperty.Call(uintptr(node), uintptr(unsafe.Pointer(&deviceContainerKey)), uintptr(unsafe.Pointer(&propType)), uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&size)), 0)
	if r != 0 {
		return ""
	}
	return formatContainerID(id, propType, size)
}

func interfaceInstanceID(path string) string {
	if !strings.HasPrefix(path, `\\?\`) && !strings.HasPrefix(path, `\??\`) {
		return ""
	}
	instance, suffix, ok := strings.Cut(path[4:], "#{")
	if !ok || len(suffix) < 37 || suffix[36] != '}' || strings.Count(instance, "#") != 2 || strings.Contains(instance, `\`) {
		return ""
	}
	return strings.ReplaceAll(instance, "#", `\`)
}

func formatContainerID(id syscall.GUID, propType, size uint32) string {
	if propType != devpropTypeGUID || size != uint32(unsafe.Sizeof(id)) || id == (syscall.GUID{}) {
		return ""
	}
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", id.Data1, id.Data2, id.Data3, id.Data4[:2], id.Data4[2:])
}
