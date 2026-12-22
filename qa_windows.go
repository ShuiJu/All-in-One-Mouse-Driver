package main

import (
	"fmt"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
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
			hub.Device{ID: "rapoo-qa-vt3s", Brand: "rapoo", Name: rapoo.Model, MouseModel: rapoo.Model, MousePID: rapoo.PID, IdentityStatus: hub.IdentityCurrent},
			hub.Device{ID: "rapoo-qa-vt2rt", Brand: "rapoo", Name: rapoo.ModelVT2RT, MouseModel: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, IdentityStatus: hub.IdentityCurrent},
		)
	}
	return devices, nil
}
func (readOnlyHardware) ReadRapooProfileDefaults(d hub.Device) (hub.Parameters, rapoo.ModeBank, error) {
	p := hub.Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, MotionSyncSet: true,
		RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo}
	if d.MousePID == rapoo.PIDVT2RT {
		p.RapooRT = rapoo.RTSettings{Set: true, TriggerTravelLeft: 1, TriggerTravelRight: 3,
			RTLeft: true, RTRight: true, RTLevelLeft: 2, RTLevelRight: 2, FeedbackType: 0,
			VibrationPressLeft: 4, VibrationReleaseLeft: 4, VibrationPressRight: 3, VibrationReleaseRight: 3,
			BeepPressLeft: 6, BeepReleaseLeft: 6, BeepVolumeLeft: 0,
			BeepPressRight: 6, BeepReleaseRight: 6, BeepVolumeRight: 0}
	}
	return p, rapoo.ModeBank{}, nil
}

func (readOnlyHardware) Apply(hub.Device, hub.Parameters) error {
	return fmt.Errorf("UI 验证模式不写入设备")
}
func (readOnlyHardware) Battery(d hub.Device) (*int, *bool) {
	battery := 82
	if d.Brand == "moondrop" {
		return &battery, nil
	}
	charging := d.Brand == "rapoo"
	return &battery, &charging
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
