package platform

import (
	"strings"
	"syscall"
	"unsafe"
)

func LegacyProcesses() map[string]bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return blockedTools()
	}
	defer syscall.CloseHandle(snap)
	return scanProcesses(snap, syscall.Process32First, syscall.Process32Next)
}

func blockedTools() map[string]bool {
	return map[string]bool{"lamzu": true, "vaxee": true, "endgame": true, "rapoo": true}
}

func scanProcesses(snap syscall.Handle, first, next func(syscall.Handle, *syscall.ProcessEntry32) error) map[string]bool {
	result := map[string]bool{}
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	err := first(snap, &p)
	for err == nil {
		name := syscall.UTF16ToString(p.ExeFile[:])
		if brand := legacyProcessBrand(name); brand != "" {
			result[brand] = true
		}
		err = next(snap, &p)
	}
	if err != syscall.ERROR_NO_MORE_FILES {
		return blockedTools()
	}
	return result
}

func legacyProcessBrand(name string) string {
	name = strings.ToLower(name)
	if name == "a hub.exe" || name == "rapoo ahub 2.0.exe" {
		return "rapoo"
	}
	for _, brand := range []string{"lamzu", "vaxee"} {
		if strings.HasPrefix(name, brand+"-autoswitch") && strings.HasSuffix(name, ".exe") {
			return brand
		}
	}
	if name == "endgame_gear_op1w_4k_v2_configuration_tool_v1_02.exe" ||
		name == "endgame_gear_op1w_4k_v2_configuration_tool.exe" ||
		name == "endgame gear op1w 4k v2 configuration tool.exe" {
		return "endgame"
	}
	return ""
}
