package rapoo

import (
	"mousehub/internal/platform"
)

const (
	ModeOffice      = "office"
	ModeBalanced    = "balanced"
	ModeFire        = "fire"
	ModeTurbo       = "turbo"
	ModeCompetitive = "competitive"
	ModeFrenzy      = "frenzy"

	RFPowerAdaptive      = "adaptive"
	RFPowerFull          = "full"
	RadioProtocolTurbo   = "turbo"
	RadioProtocolInitial = "initial"

	initialProtocolCode = 2
)

var modes = [...]string{ModeOffice, ModeBalanced, ModeFire, ModeTurbo, ModeCompetitive, ModeFrenzy}

// The mode bank stores a separate mode byte for each rate, in ascending Hz.
var rates = [...]struct {
	hz                     int
	wire, minMode, maxMode byte
}{
	{125, 0x08, 0, 1}, {250, 0x04, 0, 1}, {500, 0x02, 0, 2},
	{1000, 0x01, 1, 5}, {2000, 0x84, 2, 5}, {4000, 0x82, 3, 5}, {8000, 0x81, 3, 5},
}

type Settings struct {
	Poll          int             `json:"pollHz"` // zero: preserve
	Mode          string          `json:"mode"`   // empty: preserve the selected rate's mode
	MotionSync    bool            `json:"motionSync"`
	MotionSyncSet bool            `json:"-"`
	LOD           int             `json:"lodTenthsMm"` // zero: preserve
	Sleep         int             `json:"sleepSeconds"`
	RFPower       string          `json:"rfPower,omitempty"`       // empty: preserve
	RadioProtocol string          `json:"radioProtocol,omitempty"` // empty: preserve
	RT            RTSettings      `json:"rt,omitzero"`
	Optical       OpticalSettings `json:"optical,omitzero"`
}

func rateIndex(hz int) int {
	for i, r := range rates {
		if r.hz == hz {
			return i
		}
	}
	return -1
}

func SupportsMode(hz int, mode string) bool {
	i := rateIndex(hz)
	if i < 0 {
		return false
	}
	r := rates[i]
	for _, name := range modes[r.minMode : r.maxMode+1] {
		if mode == name {
			return true
		}
	}
	return false
}

func (s Settings) Validate() error {
	return s.ValidateFor(PID)
}

func (s Settings) ValidateFor(pid uint16) error {
	return s.validate(modelFor(pid))
}

// ValidateAny validates shared profile settings without knowing which model
// the receiver-scoped configuration will be applied to.
func (s Settings) ValidateAny() error {
	m := modelFor(PID)
	m.display, m.minLOD, m.maxLOD, m.rt, m.optical = "雷柏鼠标", 7, 20, true, true
	return s.validate(m)
}

func (s Settings) validate(m modelKind) error {
	if s.Poll != 0 && rateIndex(s.Poll) < 0 {
		return platform.HIDUnsupported.Errorf("%s 不支持 %d Hz", m.display, s.Poll)
	}
	if s.Mode != "" && !SupportsMode(s.Poll, s.Mode) {
		return platform.HIDUnsupported.Errorf("%s 的 %d Hz 不支持性能模式 %q", m.display, s.Poll, s.Mode)
	}
	if s.LOD != 0 && (s.LOD < m.minLOD || s.LOD > m.maxLOD) {
		return platform.HIDInvalid.Errorf("%s LOD 须为 %d.%d–%d.%d mm", m.display, m.minLOD/10, m.minLOD%10, m.maxLOD/10, m.maxLOD%10)
	}
	if s.RFPower != "" && s.RFPower != RFPowerAdaptive && s.RFPower != RFPowerFull {
		return platform.HIDInvalid.Errorf("%s 无线射频策略无效：%q", m.display, s.RFPower)
	}
	if s.RadioProtocol != "" && s.RadioProtocol != RadioProtocolTurbo && s.RadioProtocol != RadioProtocolInitial {
		return platform.HIDInvalid.Errorf("%s 通讯协议无效：%q", m.display, s.RadioProtocol)
	}
	if s.RT.Set {
		if !m.rt {
			return platform.HIDUnsupported.Errorf("%s 不支持按键触发设置", m.display)
		}
		if err := s.RT.Validate(); err != nil {
			return platform.HIDInvalid.Errorf("%s %w", m.display, err)
		}
	}
	if s.Optical.Set {
		if !m.optical {
			return platform.HIDUnsupported.Errorf("%s 不支持光微动扫描与去抖设置", m.display)
		}
		if err := s.Optical.Validate(); err != nil {
			return platform.HIDInvalid.Errorf("%s %w", m.display, err)
		}
	}
	return validateSleep(m.display, s.Sleep)
}

// ModeBank holds the receiver's mode selection for each polling rate.
type ModeBank [8]byte

func (b ModeBank) ModeAt(hz int) string {
	i := rateIndex(hz)
	if i < 0 {
		return ""
	}
	r := rates[i]
	code := b[i]
	if code < r.minMode || code > r.maxMode {
		return ""
	}
	return modes[code]
}

// DefaultMode selects the lowest supported mode when changing to a rate that
// cannot use the previously selected mode.
func DefaultMode(hz int) string {
	if i := rateIndex(hz); i >= 0 {
		return modes[rates[i].minMode]
	}
	return ""
}

func readSettings(m modelKind, l layout, command exchange, modeBank *ModeBank) (s Settings, err error) {
	return readSettingsOpt(m, l, command, modeBank, false)
}

func readSettingsOpt(m modelKind, l layout, command exchange, modeBank *ModeBank, includeOptical bool) (s Settings, err error) {
	p, err := l.poll.read(command)
	if err != nil {
		return s, err
	}
	for _, r := range rates {
		if p[0] == r.wire {
			s.Poll = r.hz
			break
		}
	}
	if s.Poll == 0 {
		return s, platform.HIDProtocol.Errorf("%s 返回未知回报率 0x%02X", m.display, p[0])
	}
	bank, err := l.modes.read(command)
	if err != nil {
		return s, err
	}
	s.Mode = ModeBank(bank).ModeAt(s.Poll)
	if s.Mode == "" {
		return s, platform.HIDProtocol.Errorf("%s 的 %d Hz 返回未知性能模式 0x%02X", m.display, s.Poll, bank[rateIndex(s.Poll)])
	}
	if modeBank != nil {
		*modeBank = ModeBank(bank)
	}
	// The LOD block also contains the first byte of the Motion Sync block.
	sensor, err := l.lod.read(command)
	if err != nil {
		return s, err
	}
	if sensor[0] < 1 || sensor[0] > 11 || sensor[1] > 1 {
		return s, platform.HIDProtocol.Errorf("%s 返回未知传感器设置 %x", m.display, sensor[:2])
	}
	s.LOD = m.minLOD + int(sensor[0]) - 1
	s.MotionSyncSet, s.MotionSync = true, sensor[1] == 1
	s.Sleep, _, err = readSleep(m.display, l.sleep, command)
	if err != nil {
		return s, err
	}
	rf, err := l.rf.read(command)
	if err != nil {
		return s, err
	}
	switch rf[0] {
	case 0:
		s.RFPower = RFPowerAdaptive
	case 1:
		s.RFPower = RFPowerFull
	default:
		return s, platform.HIDProtocol.Errorf("%s 返回未知无线射频策略 0x%02X", m.display, rf[0])
	}
	protocol, err := l.protocol.read(command)
	if err != nil {
		return s, err
	}
	switch protocol[0] {
	case 0:
		s.RadioProtocol = RadioProtocolTurbo
	case initialProtocolCode:
		s.RadioProtocol = RadioProtocolInitial
	default:
		return s, platform.HIDProtocol.Errorf("%s 返回未知通讯协议 0x%02X", m.display, protocol[0])
	}
	if l.rt != nil {
		s.RT, err = readRT(m.display, l.rt, command)
		if err != nil {
			return s, err
		}
	}
	if includeOptical && l.optical != nil {
		s.Optical, err = readOptical(m.display, l.optical, command)
		if err != nil {
			return s, err
		}
	}
	return s, nil
}

func applySettings(m modelKind, l layout, command exchange, s Settings) error {
	return applySettingsDiff(m, l, command, nil, s)
}

func applySettingsDiff(m modelKind, l layout, command exchange, prev *Settings, s Settings) error {
	if prev != nil && *prev == s {
		return nil
	}
	if s.Poll != 0 {
		i := rateIndex(s.Poll)
		// Modes are stored per polling rate, so recheck the target rate's mode
		// slot whenever either Poll or Mode changed relative to prev.
		if s.Mode != "" && (prev == nil || prev.Poll != s.Poll || prev.Mode != s.Mode) {
			for code, name := range modes {
				if name == s.Mode {
					if err := l.modes.update(command, m.display, i, byte(code)); err != nil {
						return err
					}
					break
				}
			}
		}
		if prev == nil || prev.Poll != s.Poll {
			if err := l.poll.update(command, m.display, 0, rates[i].wire); err != nil {
				return err
			}
		}
	}
	if s.LOD != 0 && (prev == nil || prev.LOD != s.LOD) {
		if err := l.lod.update(command, m.display, 0, byte(s.LOD-m.minLOD+1)); err != nil {
			return err
		}
	}
	if s.MotionSyncSet && (prev == nil || !prev.MotionSyncSet || prev.MotionSync != s.MotionSync) {
		var value byte
		if s.MotionSync {
			value = 1
		}
		if err := l.sync.update(command, m.display, 0, value); err != nil {
			return err
		}
	}
	if prev == nil || prev.Sleep != s.Sleep {
		if err := applySleep(m.display, l.sleep, command, s.Sleep); err != nil {
			return err
		}
	}
	if s.RFPower != "" && (prev == nil || prev.RFPower != s.RFPower) {
		var value byte
		if s.RFPower == RFPowerFull {
			value = 1
		}
		if err := l.rf.update(command, m.display, 0, value); err != nil {
			return err
		}
	}
	if s.RT.Set {
		if l.rt == nil {
			return platform.HIDUnsupported.Errorf("%s 不支持按键触发设置", m.display)
		}
		var prevRT *RTSettings
		if prev != nil && prev.RT.Set {
			prevRT = &prev.RT
		}
		if err := applyRTDiff(m.display, l.rt, command, prevRT, s.RT); err != nil {
			return err
		}
	}
	if s.Optical.Set {
		if l.optical == nil {
			return platform.HIDUnsupported.Errorf("%s 不支持光微动扫描与去抖设置", m.display)
		}
		var prevOptical *OpticalSettings
		if prev != nil && prev.Optical.Set {
			prevOptical = &prev.Optical
		}
		if err := applyOpticalDiff(m.display, l.optical, command, prevOptical, s.Optical); err != nil {
			return err
		}
	}
	// Change the protocol last so a link transition cannot interrupt other writes.
	if s.RadioProtocol != "" && (prev == nil || prev.RadioProtocol != s.RadioProtocol) {
		var value byte
		if s.RadioProtocol == RadioProtocolInitial {
			value = initialProtocolCode
		}
		return l.protocol.update(command, m.display, 0, value)
	}
	return nil
}
