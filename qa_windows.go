package main

import (
	"fmt"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
)

var qaMode bool

func legacyProcesses() map[string]bool {
	if qaMode {
		return map[string]bool{}
	}
	return platform.LegacyProcesses()
}

type readOnlyHardware struct{ allBrands bool }

func (h readOnlyHardware) Discover() ([]hub.Device, error) {
	battery, _ := (readOnlyHardware{}).Battery(hub.Device{})
	devices := []hub.Device{{
		ID:             "endgame-qa-op1w-4k-v2",
		Brand:          "endgame",
		Name:           "Endgame Gear OP1w 4K v2",
		MouseModel:     "OP1w 4K v2",
		Battery:        battery,
		IdentityStatus: hub.IdentityCurrent,
		IdentityCode:   "OP1W-4K-V2-QA",
		IdentitySource: "隔离 UI 验证设备",
		Status:         "隔离验证：不会写入硬件",
	}}
	if h.allBrands {
		devices = append(devices,
			hub.Device{ID: "lamzu-qa-inca", Brand: "lamzu", Name: "LAMZU 8K Receiver", MouseModel: "LAMZU INCA", MousePID: 9, IdentityStatus: hub.IdentityCurrent, TrajectorySupported: true, Battery: battery},
			hub.Device{ID: "vaxee-qa-e1", Brand: "vaxee", Name: "VAXEE E1", MouseModel: "VAXEE E1", MousePID: 0x1010, IdentityStatus: hub.IdentityCurrent, Battery: battery},
			hub.Device{ID: "moondrop-qa-gm01", Brand: "moondrop", Name: "MOONDROP GM01", MouseModel: "MOONDROP GM01", MousePID: 0x012d, IdentityStatus: hub.IdentityCurrent,
				Firmware: "1.5.0", MicENCSupported: true, MicGainSupported: true, Battery: battery},
		)
	}
	return devices, nil
}
func (readOnlyHardware) Apply(hub.Device, hub.Parameters) error {
	return fmt.Errorf("UI 验证模式不写入设备")
}
func (readOnlyHardware) Battery(hub.Device) (*int, bool) {
	battery := 82
	return &battery, false
}
func windowClassName() string {
	if qaMode {
		return "MouseHub.Native.QA.Window"
	}
	return "MouseHub.Native.Window"
}
func windowTitle() string {
	if qaMode {
		return "Mouse Hub · UI 验证"
	}
	return "Mouse Hub"
}
