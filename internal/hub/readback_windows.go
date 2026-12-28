package hub

import (
	"fmt"

	"mousehub/internal/endgame"
	"mousehub/internal/lamzu"
	"mousehub/internal/moondrop"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
	"mousehub/internal/vaxee"
)

func (WindowsHardware) ReadRapooSettings(d Device, includeOptical bool) (Parameters, byte, error) {
	s, slot, err := rapoo.ReadSettingsBank(d.hid.r, includeOptical)
	return rapooParameters(s), slot, err
}

func (WindowsHardware) ReadSettings(d Device) (Parameters, error) {
	return (WindowsHardware{}).ReadSettingsOpt(d, false)
}

func (WindowsHardware) ReadSettingsOpt(d Device, includeOptical bool) (Parameters, error) {
	p := Parameters{}
	if d.Brand == "rapoo" {
		s, err := rapoo.ReadSettingsOpt(d.hid.r, includeOptical)
		return rapooParameters(s), err
	}
	if d.Brand == "moondrop" {
		settings, err := moondrop.ReadSettings(d.hid.m)
		if err != nil {
			return p, err
		}
		return moondropParameters(settings), nil
	}
	if d.Brand == "endgame" {
		settings, err := endgame.ReadSettings(d.hid.e)
		if err != nil {
			return p, err
		}
		return endgameParameters(settings), nil
	}
	if d.Brand == "vaxee" {
		values := map[byte][]byte{}
		for _, cmd := range []byte{7, 8, 0x13} {
			b, err := vaxee.QuerySetting(d.hid.v, cmd)
			if err != nil {
				return p, err
			}
			if len(b) < 6 || b[3] != 1 || b[4] != 1 {
				return p, platform.HIDUnsupported.Errorf("unsupported VAXEE response for %02x", cmd)
			}
			values[cmd] = b
		}
		polls := map[byte]int{1: 500, 2: 1000, 3: 2000, 4: 4000}
		p.Poll = polls[values[7][5]]
		mode := values[8][5]
		if mode < 1 || mode > 4 || p.Poll == 0 {
			return p, platform.HIDProtocol.Errorf("unknown VAXEE performance response")
		}
		p.Mode = "standard"
		if mode == 1 || mode == 3 {
			p.Mode = "competitive"
		}
		p.MotionSync = mode == 3 || mode == 4
		switch values[0x13][5] {
		case 0:
			p.Trajectory = "smooth"
		case 1:
			p.Trajectory = "stable"
		default:
			return p, platform.HIDProtocol.Errorf("unknown VAXEE trajectory response")
		}
		return p, nil
	}
	return readLamzuSettings(d, nil)
}

func rapooParameters(s rapoo.Settings) Parameters {
	return Parameters{
		Poll: s.Poll, Mode: s.Mode, MotionSync: s.MotionSync, MotionSyncSet: s.MotionSyncSet, LOD: s.LOD, Sleep: s.Sleep,
		RFPower: s.RFPower, RadioProtocol: s.RadioProtocol, RapooRT: s.RT, RapooOptical: s.Optical,
	}
}

func (WindowsHardware) ReadRapooProfileDefaults(d Device) (Parameters, rapoo.ModeBank, error) {
	return (WindowsHardware{}).ReadRapooProfileDefaultsOpt(d, false)
}

func (WindowsHardware) ReadRapooProfileDefaultsOpt(d Device, includeOptical bool) (Parameters, rapoo.ModeBank, error) {
	s, bank, err := rapoo.ReadSettingsAndModesOpt(d.hid.r, includeOptical)
	return rapooParameters(s), bank, err
}

// A nil request is a full device read. After an apply, only managed fields
// are required for confirmation, but still observe LOD for legacy profiles.
func readLamzuSettings(d Device, request *Parameters) (Parameters, error) {
	var p Parameters
	values := map[byte][]byte{}
	for _, cmd := range []byte{0x80, 0x89, 0x8b, 0x93, 0x87} {
		b, err := lamzu.QuerySetting(d.hid.l, cmd)
		if err != nil {
			return p, err
		}
		if len(b) < 9 || b[6] != 1 {
			return p, platform.HIDUnsupported.Errorf("unsupported LAMZU profile response")
		}
		values[cmd] = b
	}
	polls := map[byte]int{1: 1000, 0x10: 1000, 0x20: 2000, 0x40: 4000, 0x80: 8000}
	p.Poll = polls[values[0x80][7]]
	if p.Poll == 0 {
		return p, platform.HIDProtocol.Errorf("unknown LAMZU polling response")
	}
	high, tracking, ms := values[0x8b][7], values[0x93][7], values[0x89][7]
	if high > 1 || tracking > 1 || ms > 1 {
		return p, platform.HIDProtocol.Errorf("unknown LAMZU mode response")
	}
	p.Mode = "office"
	if high == 1 {
		p.Mode = "speed"
	}
	if tracking == 1 {
		if high != 1 {
			return p, platform.HIDUnsupported.Errorf("unsupported LAMZU mode combination")
		}
		p.Mode = "20000fps"
	}
	p.MotionSync = ms == 1
	p.Sleep = int(values[0x87][7])<<8 | int(values[0x87][8])
	if lamzu.SupportsLOD(d.MousePID) {
		lod, err := lamzu.ReadLOD(d.hid.l)
		if err != nil && (request == nil || request.LOD != 0) {
			return p, fmt.Errorf("读取 LAMZU 抬升高度失败：%w", err)
		}
		p.LOD = lod
	}
	if request != nil {
		// ApplyLamzuSetting already confirmed any explicit trajectory write.
		p.Trajectory = request.Trajectory
	} else if d.TrajectorySupported {
		trajectory, err := lamzu.ReadTrajectory(d.hid.l)
		if err != nil {
			return p, err
		}
		if trajectory == lamzu.TrajSmooth {
			p.Trajectory = "smooth"
		} else {
			p.Trajectory = "stable"
		}
	}
	return p, nil
}

func verifyApplied(d Device, want Parameters) (Parameters, error) {
	var actual Parameters
	var err error
	if d.Brand == "lamzu" {
		actual, err = readLamzuSettings(d, &want)
	} else {
		actual, err = (WindowsHardware{}).ReadSettings(d)
	}
	if err != nil {
		return Parameters{}, fmt.Errorf("设置已发送，但读回未确认：%w", err)
	}
	return actual, verifyReadback(d.Brand, actual, want)
}

func verifyReadback(brand string, actual, want Parameters) error {
	if !matchesParameters(brand, actual, want) {
		return platform.HIDVerification.Errorf("设置读回不一致：期望 %+v，实际 %+v", want, actual)
	}
	return nil
}
