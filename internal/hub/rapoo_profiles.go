package hub

import (
	"fmt"
	"strings"

	"mousehub/internal/rapoo"
)

type rapooProfileReader interface {
	ReadRapooProfileDefaults(Device) (Parameters, rapoo.ModeBank, error)
}

type rapooProfileOptReader interface {
	ReadRapooProfileDefaultsOpt(Device, bool) (Parameters, rapoo.ModeBank, error)
}

func rapooProfileComplete(p Parameters, needRT bool) bool {
	return p.Poll != 0 && p.Mode != "" && p.MotionSyncSet && p.LOD != 0 && p.RFPower != "" && p.RadioProtocol != "" &&
		(!needRT || p.RapooRT.Set)
}

// Fill legacy omissions only. Sleep has always been explicit, including off.
func fillRapooProfile(p, observed Parameters, bank rapoo.ModeBank) Parameters {
	if p.Poll == 0 {
		p.Poll = observed.Poll
	}
	if p.Mode == "" {
		if p.Poll == observed.Poll {
			p.Mode = observed.Mode
		} else if mode := bank.ModeAt(p.Poll); mode != "" {
			p.Mode = mode
		} else {
			p.Mode = rapoo.DefaultMode(p.Poll)
		}
	}
	if !p.MotionSyncSet {
		p.MotionSync, p.MotionSyncSet = observed.MotionSync, observed.MotionSyncSet
	}
	if p.LOD == 0 {
		p.LOD = observed.LOD
	}
	if p.RFPower == "" {
		p.RFPower = observed.RFPower
	}
	if p.RadioProtocol == "" {
		p.RadioProtocol = observed.RadioProtocol
	}
	if !p.RapooRT.Set && observed.RapooRT.Set {
		p.RapooRT = observed.RapooRT
	}
	if !p.RapooOptical.Set && observed.RapooOptical.Set {
		p.RapooOptical = observed.RapooOptical
	}
	return p
}

func (c Config) needsRapooDefaults(d Device) bool {
	needRT := rapoo.SupportsRT(d.MousePID)
	for _, profile := range c.Profiles {
		if !rapooProfileComplete(profile.ForDevice(d), needRT) {
			return true
		}
	}
	return false
}

// Preserve defaults committed by the engine since an open draft was cloned.
func carryRapooDefaults(next, current Config) {
	for i := range next.Profiles {
		p := &next.Profiles[i]
		old, ok := current.Find(p.ID)
		if !ok {
			continue
		}
		for key, baseline := range old.Settings {
			id, ok := strings.CutPrefix(key, "rapoo:")
			if !ok || !rapooProfileComplete(*baseline, false) {
				continue
			}
			d := Device{ID: id, Brand: "rapoo"}
			if params := p.ForDevice(d); !rapooProfileComplete(params, baseline.RapooRT.Set) || (baseline.RapooOptical.Set && !params.RapooOptical.Set) {
				// The draft may change sleep or other explicit fields while the
				// receiver is being read. Only supply its missing values.
				*p.EditDevice(d) = fillRapooProfile(params, *baseline, rapoo.ModeBank{})
			}
		}
	}
}

// Called with io and mu held. Persist all profiles from the same observation
// before any can overwrite a firmware setting another profile still needs.
func (e *Engine) initializeRapooProfiles(d Device) (Parameters, error) {
	var (
		actual Parameters
		bank   rapoo.ModeBank
		err    error
	)
	includeOptical := e.state.Config.OpticalModEnabled(d)
	if optReader, ok := e.hw.(rapooProfileOptReader); ok {
		actual, bank, err = optReader.ReadRapooProfileDefaultsOpt(d, includeOptical)
	} else if reader, ok := e.hw.(rapooProfileReader); ok {
		actual, bank, err = reader.ReadRapooProfileDefaults(d)
	} else {
		return Parameters{}, fmt.Errorf("需要先读取鼠标当前设置")
	}
	if err != nil {
		return Parameters{}, err
	}
	next := Clone(e.state.Config)
	needRT := actual.RapooRT.Set
	for i := range next.Profiles {
		p := &next.Profiles[i]
		if params := p.ForDevice(d); !rapooProfileComplete(params, needRT) || (actual.RapooOptical.Set && !params.RapooOptical.Set) {
			*p.EditDevice(d) = fillRapooProfile(params, actual, bank)
		}
	}
	if err := SaveConfig(e.path, next); err != nil {
		return Parameters{}, fmt.Errorf("保存配置失败：%w", err)
	}
	e.state.Config = next
	return actual, nil
}
