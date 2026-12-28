package hub

import (
	"fmt"

	"mousehub/internal/lamzu"
	"mousehub/internal/rapoo"
)

// Target returns the committed intent, independent of the profile being edited.
// While paused a manual application remains the target even after drift.
func (c Config) Target(d Device, process string) (Parameters, string) {
	id := c.Active
	if c.AutoEnabled {
		id = c.ResolveExplain(d, process).ProfileID
	} else if _, ok := c.Find(d.manualTarget); ok {
		id = d.manualTarget
	} else if _, ok := c.Find(d.Profile); ok {
		id = d.Profile
	}
	p, _ := c.Find(id)
	return effectiveParameters(c, d, p.ForDevice(d)), id
}

func (d Device) HasObservation() bool {
	return d.Applied != nil && !identityOffline(d) && d.IdentityStatus != IdentityInvalid && d.Status != "离线"
}

func (d Device) MatchesTarget(want Parameters) bool {
	return d.HasObservation() && matchesParameters(d.Brand, *d.Applied, want)
}

type SettingField uint8

const (
	ModeField SettingField = iota
	PollField
	SyncField
	SleepField
	TrajectoryField
	LODField
	PowerSavingField
	DeepSleepField
	ENCField
	GainField
	RFPowerField
	ProtocolField
	RTField
	ScanField
	FloorField
	DebounceField
)

// SettingsPlan contains only changes to managed settings. No receiver identity,
// permission or profile metadata participates in a transfer.
type SettingsPlan struct {
	Values Parameters
	Fields []SettingField
}

func (p Profile) Overrides(d Device) bool {
	return d.ID != "" && p.Settings[DeviceScope(d)] != nil
}

func (p *Profile) ResetDevice(d Device) {
	if d.ID != "" {
		delete(p.Settings, DeviceScope(d))
		if d.Brand == "rapoo" {
			if p.RapooInherit == nil {
				p.RapooInherit = map[string]bool{}
			}
			p.RapooInherit[d.ID] = true
		}
	}
}

func (p Profile) CopyPlan(from, to Device) (SettingsPlan, error) {
	if from.ID == "" || to.ID == "" || from.ID == to.ID || from.Brand != to.Brand ||
		identityOffline(from) || identityOffline(to) || from.Status == "离线" || to.Status == "离线" ||
		from.IdentityStatus == IdentityInvalid || to.IdentityStatus == IdentityInvalid {
		return SettingsPlan{}, fmt.Errorf("设备不兼容或未连接")
	}
	if from.Brand == "rapoo" {
		known := func(pid uint16) bool { return pid == rapoo.PID || pid == rapoo.PIDVT2RT }
		if !known(from.MousePID) || !known(to.MousePID) {
			return SettingsPlan{}, fmt.Errorf("设备型号未确认")
		}
	} else if from.MousePID != to.MousePID || (from.MousePID == 0 && from.MouseModel != to.MouseModel) {
		return SettingsPlan{}, fmt.Errorf("设备型号不匹配")
	}
	if to.Brand == "moondrop" && !(from.MicENCSupported && to.MicENCSupported || from.MicGainSupported && to.MicGainSupported) {
		return SettingsPlan{}, fmt.Errorf("没有兼容的麦克风设置")
	}
	plan := planSettings(from, to, p.ForDevice(from), p.ForDevice(to), false)
	if to.Brand == "rapoo" {
		if err := rapooSettings(plan.Values).ValidateFor(to.MousePID); err != nil {
			return SettingsPlan{}, err
		}
	}
	if err := validateParams(to.Brand, plan.Values); err != nil {
		return SettingsPlan{}, err
	}
	return plan, nil
}

// ObservedPlan can be used against either the resolved target (drift) or
// an editing draft (adoption). Missing readback never clears a draft field.
func (c Config) ObservedPlan(d Device, base Parameters) SettingsPlan {
	if !d.HasObservation() {
		return SettingsPlan{Values: base}
	}
	return planSettings(d, d, *d.Applied, base, c.OpticalModEnabled(d))
}

func (c Config) AdoptObserved(p *Profile, d Device) error {
	if d.ID == "" || !d.HasObservation() {
		return fmt.Errorf("请先刷新设备")
	}
	base := p.ForDevice(d)
	if c.OpticalModEnabled(d) {
		base = effectiveParameters(c, d, base)
	}
	plan := c.ObservedPlan(d, base)
	if err := validateParams(d.Brand, plan.Values); err != nil {
		return err
	}
	if len(plan.Fields) != 0 {
		*p.EditDevice(d) = plan.Values
	}
	return nil
}

func planSettings(from, to Device, src, dst Parameters, optical bool) SettingsPlan {
	same := from.ID == to.ID
	p := dst
	switch to.Brand {
	case "moondrop":
		if from.MicENCSupported && to.MicENCSupported {
			p.MicENC = src.MicENC
		}
		if from.MicGainSupported && to.MicGainSupported {
			p.MicGainEnabled, p.MicGain = src.MicGainEnabled, src.MicGain
		}
	case "lamzu", "vaxee", "endgame":
		if src.Poll > 0 {
			p.Poll = src.Poll
		}
		if src.Mode != "" {
			p.Mode = src.Mode
		}
		p.MotionSync = src.MotionSync
		switch to.Brand {
		case "lamzu":
			p.Sleep = src.Sleep
			if src.LOD != 0 && (!same || dst.LOD != 0) && lamzu.SupportsLOD(to.MousePID) {
				p.LOD = src.LOD
			}
			if from.TrajectorySupported && to.TrajectorySupported && src.Trajectory != "" && (!same || dst.Trajectory != "") {
				p.Trajectory = src.Trajectory
			}
		case "vaxee":
			if src.Trajectory != "" {
				p.Trajectory = src.Trajectory
			}
		case "endgame":
			p.PowerSaving, p.DeepSleep = src.PowerSaving, src.DeepSleep
			if src.LOD == 10 || (to.GlassMode && src.LOD == 20) || (!to.GlassMode && src.LOD >= 7 && src.LOD <= 17) {
				p.LOD = src.LOD
			}
		}
	case "rapoo":
		p.Sleep = src.Sleep
		if src.Poll > 0 && (!same || dst.Poll > 0) {
			p.Poll = src.Poll
			if src.Mode != "" && (!same || dst.Mode != "") {
				p.Mode = src.Mode
			} else if dst.Mode != "" && !rapoo.SupportsMode(p.Poll, dst.Mode) {
				p.Poll = dst.Poll
			}
		}
		if src.MotionSyncSet && (!same || dst.MotionSyncSet) {
			p.MotionSync, p.MotionSyncSet = src.MotionSync, true
		}
		minLOD := rapoo.MinLOD(to.MousePID)
		if src.LOD >= minLOD && src.LOD <= minLOD+10 && (!same || dst.LOD != 0) {
			p.LOD = src.LOD
		}
		if src.RFPower != "" && (!same || dst.RFPower != "") {
			p.RFPower = src.RFPower
		}
		if src.RadioProtocol != "" && (!same || dst.RadioProtocol != "") {
			p.RadioProtocol = src.RadioProtocol
		}
		if rapoo.SupportsRT(from.MousePID) && rapoo.SupportsRT(to.MousePID) && src.RapooRT.Set && (!same || dst.RapooRT.Set) {
			p.RapooRT = src.RapooRT
		}
		if optical && same && src.RapooOptical.Set && dst.RapooOptical.Set {
			p.RapooOptical.DisableReleaseFloor = src.RapooOptical.DisableReleaseFloor
			if src.RapooOptical.KeyScanHz != 0 && dst.RapooOptical.KeyScanHz != 0 {
				p.RapooOptical.KeyScanHz = src.RapooOptical.KeyScanHz
			}
			if src.RapooOptical.ReleaseDebounceMS != 0 && dst.RapooOptical.ReleaseDebounceMS != 0 {
				p.RapooOptical.ReleaseDebounceMS = src.RapooOptical.ReleaseDebounceMS
			}
		}
	}
	plan := SettingsPlan{Values: p}
	add := func(k SettingField, changed bool) {
		if changed {
			plan.Fields = append(plan.Fields, k)
		}
	}
	add(ModeField, p.Mode != dst.Mode)
	add(PollField, p.Poll != dst.Poll)
	add(SyncField, p.MotionSync != dst.MotionSync || p.MotionSyncSet != dst.MotionSyncSet)
	add(SleepField, p.Sleep != dst.Sleep)
	add(TrajectoryField, p.Trajectory != dst.Trajectory)
	add(LODField, p.LOD != dst.LOD)
	add(PowerSavingField, p.PowerSaving != dst.PowerSaving)
	add(DeepSleepField, p.DeepSleep != dst.DeepSleep)
	add(ENCField, p.MicENC != dst.MicENC)
	add(GainField, p.MicGainEnabled != dst.MicGainEnabled || p.MicGain != dst.MicGain)
	add(RFPowerField, p.RFPower != dst.RFPower)
	add(ProtocolField, p.RadioProtocol != dst.RadioProtocol)
	add(RTField, p.RapooRT != dst.RapooRT)
	add(ScanField, p.RapooOptical.KeyScanHz != dst.RapooOptical.KeyScanHz)
	add(FloorField, p.RapooOptical.DisableReleaseFloor != dst.RapooOptical.DisableReleaseFloor)
	add(DebounceField, p.RapooOptical.ReleaseDebounceMS != dst.RapooOptical.ReleaseDebounceMS)
	return plan
}
