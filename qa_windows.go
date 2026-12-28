package main

import (
	"encoding/json"
	"fmt"
	"mousehub/internal/hub"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
	"os"
	"runtime"
	"time"
)

var qaMode bool

func legacyProcesses() map[string]bool {
	if qaMode {
		return map[string]bool{}
	}
	return platform.LegacyProcesses()
}

type readOnlyHardware struct{ allBrands bool }

func (readOnlyHardware) ReadOnly() bool { return true }

func (h readOnlyHardware) Discover(blocked map[string]bool) ([]hub.Device, error) {
	devices := []hub.Device{{
		ID:             "endgame-qa-op1w-4k-v2",
		Brand:          "endgame",
		Name:           "Endgame Gear OP1w 4K v2",
		MouseModel:     "OP1w 4K v2",
		IdentityStatus: hub.IdentityCurrent,
		IdentityCode:   "OP1W-4K-V2-QA",
		IdentitySource: "隔离 UI 验证设备",
		Status:         "隔离验证：不会写入硬件",
	}}
	if h.allBrands {
		devices = append(devices,
			hub.Device{ID: "lamzu-qa-inca", Brand: "lamzu", Name: "LAMZU 8K Receiver", MouseModel: "LAMZU INCA", MousePID: 9, IdentityStatus: hub.IdentityCurrent, TrajectorySupported: true},
			hub.Device{ID: "vaxee-qa-e1", Brand: "vaxee", Name: "VAXEE E1", MouseModel: "VAXEE E1", MousePID: 0x1010, IdentityStatus: hub.IdentityCurrent, TrajectorySupported: true},
			hub.Device{ID: "moondrop-qa-gm01", Brand: "moondrop", Name: "MOONDROP GM01", MouseModel: "MOONDROP GM01", MousePID: 0x012d, IdentityStatus: hub.IdentityCurrent,
				Firmware: "1.5.0", MicENCSupported: true, MicGainSupported: true},
			hub.Device{ID: "rapoo-qa-vt3s", Brand: "rapoo", Name: rapoo.Model, MouseModel: rapoo.Model, MousePID: rapoo.PID, IdentityStatus: hub.IdentityCurrent},
			hub.Device{ID: "rapoo-qa-vt2rt", Brand: "rapoo", Name: rapoo.ModelVT2RT, MouseModel: rapoo.ModelVT2RT, MousePID: rapoo.PIDVT2RT, IdentityStatus: hub.IdentityCurrent},
		)
	}
	for i := range devices {
		d := &devices[i]
		d.Battery, d.Charging = h.Battery(*d)
		p, err := h.ReadSettings(*d)
		if err != nil {
			return nil, err
		}
		d.Applied = &p
	}
	return devices, nil
}

// The simulated device stays at its daily defaults even when the user edits
// another profile. A refresh must return the same independent readback.
func (h readOnlyHardware) ReadSettings(d hub.Device) (hub.Parameters, error) {
	if d.Brand == "rapoo" {
		p, _, err := h.ReadRapooProfileDefaults(d)
		return p, err
	}
	p := hub.DefaultConfig().Current().ForDevice(d)
	if d.Brand == "lamzu" {
		p.LOD, p.Trajectory = 7, "stable"
	}
	return p, nil
}

func (readOnlyHardware) ReadRapooProfileDefaults(d hub.Device) (hub.Parameters, rapoo.ModeBank, error) {
	p := hub.Parameters{Poll: 1000, Mode: rapoo.ModeBalanced, LOD: 10, Sleep: 120, MotionSyncSet: true,
		RFPower: rapoo.RFPowerAdaptive, RadioProtocol: rapoo.RadioProtocolTurbo}
	if rapoo.SupportsOpticalMod(d.MousePID) {
		p.RapooOptical = hub.EffectiveOptical(rapoo.OpticalSettings{})
	} else if d.MousePID == rapoo.PIDVT2RT {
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

// startGoMetrics is deliberately dormant unless the explicit diagnostic flag
// is supplied. It gives isolated QA runs heap and GC data without adding a
// ticker or allocations to normal execution.
func startGoMetrics(path string) func() {
	if path == "" {
		return func() {}
	}
	write := func() {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		payload := struct {
			Time         string `json:"time"`
			HeapAlloc    uint64 `json:"heapAlloc"`
			HeapInuse    uint64 `json:"heapInuse"`
			HeapObjects  uint64 `json:"heapObjects"`
			StackInuse   uint64 `json:"stackInuse"`
			Sys          uint64 `json:"sys"`
			NumGC        uint32 `json:"numGC"`
			NumGoroutine int    `json:"numGoroutine"`
		}{time.Now().UTC().Format(time.RFC3339Nano), m.HeapAlloc, m.HeapInuse, m.HeapObjects, m.StackInuse, m.Sys, m.NumGC, runtime.NumGoroutine()}
		if data, err := json.Marshal(payload); err == nil {
			_ = os.WriteFile(path, data, 0600)
		}
	}
	done := make(chan struct{})
	go func() {
		write()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				write()
			case <-done:
				return
			}
		}
	}()
	return func() {
		close(done)
		write()
	}
}
