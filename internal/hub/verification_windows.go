package hub

import (
	"fmt"

	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
)

// VerificationRecord is shared by cmd/verify and cmd/restore. Name is only
// for display. ActiveBank is nullable because slot zero is valid.
type VerificationRecord struct {
	Name         string
	DeviceID     string
	Brand        string
	MousePID     uint16
	IdentityCode string
	GlassMode    bool
	Baseline     *Parameters
	ActiveBank   *byte  `json:",omitempty"`
	ModeBank     []byte `json:",omitempty"`
	Steps        []string
	Error        string
	Restored     bool
}

func (r VerificationRecord) Match(devices []Device) (Device, error) {
	if r.DeviceID == "" || r.Brand == "" || r.MousePID == 0 || r.IdentityCode == "" {
		return Device{}, fmt.Errorf("missing physical or native identity for %q (name-only evidence cannot be restored)", r.Name)
	}
	var found Device
	for _, d := range devices {
		if d.ID != r.DeviceID {
			continue
		}
		if found.ID != "" {
			return Device{}, fmt.Errorf("ambiguous device ID %q", r.DeviceID)
		}
		found = d
	}
	if found.Brand != r.Brand || found.IdentityStatus != IdentityCurrent ||
		found.MousePID != r.MousePID || found.IdentityCode != r.IdentityCode || found.GlassMode != r.GlassMode {
		return Device{}, fmt.Errorf("no matching online receiver and mouse for %s", r.DeviceID)
	}
	return found, nil
}

func (hw WindowsHardware) CaptureBaseline(d Device) (VerificationRecord, error) {
	r := VerificationRecord{Name: d.Name, DeviceID: d.ID, Brand: d.Brand, MousePID: d.MousePID, IdentityCode: d.IdentityCode, GlassMode: d.GlassMode}
	if _, err := r.Match([]Device{d}); err != nil {
		return r, err
	}
	if platform.LegacyProcesses()[d.Brand] {
		return r, fmt.Errorf("configuration tool active for %s", d.Brand)
	}
	var base Parameters
	if d.Brand == "rapoo" {
		s, slot, modes, err := rapoo.ReadVerificationBaseline(d.hid.r)
		if err != nil {
			return r, err
		}
		r.ActiveBank, r.ModeBank = &slot, modes[:]
		base = rapooParameters(s)
	} else {
		var err error
		base, err = hw.ReadSettings(d)
		if err != nil {
			return r, err
		}
	}
	r.Baseline = &base
	return r, nil
}

// ValidateForWrite must succeed before testing anything that needs restoration.
func (r VerificationRecord) ValidateForWrite(d Device) error {
	if _, err := r.Match([]Device{d}); err != nil {
		return err
	}
	if r.Baseline == nil {
		return fmt.Errorf("missing baseline")
	}
	base := *r.Baseline
	switch r.Brand {
	case "lamzu":
		if d.TrajectorySupported != (base.Trajectory != "") {
			return fmt.Errorf("LAMZU trajectory capability differs from baseline")
		}
	case "vaxee", "endgame":
	case "rapoo":
		if r.ActiveBank == nil || *r.ActiveBank >= 8 || len(r.ModeBank) != len(rapoo.ModeBank{}) {
			return fmt.Errorf("missing or invalid Rapoo bank evidence")
		}
		if (d.MousePID != rapoo.PID && d.MousePID != rapoo.PIDVT2RT) || base.RapooOptical.Set ||
			!rapooProfileComplete(base, rapoo.SupportsRT(d.MousePID)) || rapoo.ModeBank(r.ModeBank).ModeAt(base.Poll) != base.Mode {
			return fmt.Errorf("inconsistent Rapoo baseline")
		}
		return rapooSettings(base).ValidateFor(d.MousePID)
	default:
		return fmt.Errorf("no write verification matrix for %s", r.Brand)
	}
	return validateParams(r.Brand, base)
}

// A nil test requests restoration. Recheck conflicts and native identity
// before every test case and restoration, including deferred restoration.
func (hw WindowsHardware) ApplyVerification(d Device, r VerificationRecord, test *Parameters) error {
	if err := r.ValidateForWrite(d); err != nil {
		return err
	}
	if platform.LegacyProcesses()[d.Brand] {
		return fmt.Errorf("configuration tool active for %s", d.Brand)
	}
	d = hw.RefreshIdentity(d)
	if err := r.ValidateForWrite(d); err != nil {
		return err
	}
	p := *r.Baseline
	if test != nil {
		p = *test
	}
	if d.Brand == "rapoo" {
		var restore *rapoo.ModeBank
		if test == nil {
			restore = (*rapoo.ModeBank)(r.ModeBank)
		}
		return rapoo.ApplyVerification(d.hid.r, rapooSettings(p), *r.ActiveBank, restore)
	}
	return hw.Apply(d, p)
}
