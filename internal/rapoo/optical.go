package rapoo

import (
	"mousehub/internal/platform"
)

// OpticalSettings configures the key scan rate and hidden release debounce
// floor/delay on optical-switch-modded VT3s (24AE:1411, V1.45 firmware).
type OpticalSettings struct {
	Set                 bool `json:"set,omitempty"`
	KeyScanHz           int  `json:"keyScanHz,omitempty"`           // 0=preserve, or 1000/2000/4000/8000
	DisableReleaseFloor bool `json:"disableReleaseFloor,omitempty"` // LOW_DC_SWITCH: false=8ms floor on (0), true=off (1)
	ReleaseDebounceMS   int  `json:"releaseDebounceMS,omitempty"`   // 0=preserve, or 1/2/4/8 ms
}

// IsZero lets Settings/Parameters omit the object when optical mod is inactive.
func (o OpticalSettings) IsZero() bool { return !o.Set }

// SupportsOpticalMod reports whether the PID supports VT3s optical-switch mod
// key scan rate and release debounce registers.
func SupportsOpticalMod(pid uint16) bool { return pid == PID }

func scanHzToIndex(hz int) (byte, bool) {
	switch hz {
	case 1000:
		return 3, true
	case 2000:
		return 4, true
	case 4000:
		return 5, true
	case 8000:
		return 6, true
	default:
		return 0, false
	}
}

func scanIndexToHz(idx byte) (int, bool) {
	switch idx {
	case 3:
		return 1000, true
	case 4:
		return 2000, true
	case 5:
		return 4000, true
	case 6:
		return 8000, true
	default:
		return 0, false
	}
}

func isValidReleaseMS(ms int) bool {
	switch ms {
	case 1, 2, 4, 8:
		return true
	default:
		return false
	}
}

func (o OpticalSettings) Validate() error {
	if !o.Set {
		return nil
	}
	if o.KeyScanHz != 0 {
		if _, ok := scanHzToIndex(o.KeyScanHz); !ok {
			return platform.HIDInvalid.Errorf("按键扫描率须为 1000/2000/4000/8000 Hz（或 0 保持当前）")
		}
	}
	if o.ReleaseDebounceMS != 0 && !isValidReleaseMS(o.ReleaseDebounceMS) {
		return platform.HIDInvalid.Errorf("释放去抖须为 1/2/4/8 ms（或 0 保持当前）")
	}
	return nil
}

type opticalLayout struct {
	profile     uint8
	hardware    block
	scanBlock   block
	scanByte    block
	delays      block
	releaseByte block
	lowDC       block
}

var opticalHardwareBlock = block{0x0058, 4, "硬件标识"}

func opticalLayoutFor(profile uint8, base uint16) *opticalLayout {
	return &opticalLayout{
		profile:     profile,
		hardware:    opticalHardwareBlock,
		scanBlock:   block{base + 0x280, 8, "回报率与按键扫描率"},
		scanByte:    block{base + 0x281, 1, "按键扫描率"},
		delays:      block{base + 0x2c0, 2, "按下与释放去抖"},
		releaseByte: block{base + 0x2c1, 1, "释放去抖"},
		lowDC:       block{base + 0x2da, 1, "8ms 释放下限开关"},
	}
}

func checkOpticalHardware(display string, l *opticalLayout, command exchange) error {
	hw, err := l.hardware.read(command)
	if err != nil {
		return err
	}
	if hw[0] != 1 || hw[1] != 0 || hw[2] != 0 || hw[3] != 0 {
		return platform.HIDUnsupported.Errorf("%s 硬件标识 %x 不是已验证的标准版，已停止光微动操作", display, hw[:4])
	}
	return nil
}

func checkOpticalProfile(display string, profile uint8, command exchange) error {
	current, err := activeBankBlock.read(command)
	if err != nil {
		return err
	}
	if current[0] != profile {
		return platform.HIDConflict.Errorf("%s 活动配置槽由 %d 变为 %d，已中止光微动写入", display, profile, current[0])
	}
	return nil
}

func writeOpticalByte(display string, profile uint8, b block, value byte, command exchange) error {
	if err := checkOpticalProfile(display, profile, command); err != nil {
		return err
	}
	request := b.request()
	request[2] = 0xa5
	request[8] = value
	_, err := command(request)
	return err
}

func readOptical(display string, l *opticalLayout, command exchange) (OpticalSettings, error) {
	if err := checkOpticalHardware(display, l, command); err != nil {
		return OpticalSettings{}, err
	}
	scanData, err := l.scanBlock.read(command)
	if err != nil {
		return OpticalSettings{}, err
	}
	scanHz, ok := scanIndexToHz(scanData[1])
	if !ok {
		return OpticalSettings{}, platform.HIDProtocol.Errorf("%s 返回未知按键扫描档位 0x%02X", display, scanData[1])
	}
	delays, err := l.delays.read(command)
	if err != nil {
		return OpticalSettings{}, err
	}
	dcData, err := l.lowDC.read(command)
	if err != nil {
		return OpticalSettings{}, err
	}
	if dcData[0] > 1 || delays[0] > 32 || delays[1] > 32 {
		return OpticalSettings{}, platform.HIDProtocol.Errorf("%s 返回超范围去抖配置 dc=%d delays=%d/%d", display, dcData[0], delays[0], delays[1])
	}
	out := OpticalSettings{
		Set:                 true,
		KeyScanHz:           scanHz,
		DisableReleaseFloor: dcData[0] == 1,
	}
	if isValidReleaseMS(int(delays[1])) {
		out.ReleaseDebounceMS = int(delays[1])
	}
	return out, nil
}

func applyOpticalDiff(display string, l *opticalLayout, command exchange, prev *OpticalSettings, next OpticalSettings) error {
	if err := next.Validate(); err != nil {
		return platform.HIDInvalid.Errorf("%s %w", display, err)
	}
	if !next.Set {
		return nil
	}
	hasPrev := prev != nil && prev.Set
	if hasPrev && *prev == next {
		return nil
	}
	if err := checkOpticalHardware(display, l, command); err != nil {
		return err
	}
	if err := checkOpticalProfile(display, l.profile, command); err != nil {
		return err
	}
	original, err := l.scanBlock.read(command)
	if err != nil {
		return err
	}
	saved := original[1]
	if _, ok := scanIndexToHz(saved); !ok {
		return platform.HIDProtocol.Errorf("%s 返回未知按键扫描档位 0x%02X，已停止写入", display, saved)
	}
	delays, err := l.delays.read(command)
	if err != nil {
		return err
	}
	dcData, err := l.lowDC.read(command)
	if err != nil {
		return err
	}
	dc := dcData[0]
	if dc > 1 || delays[0] > 32 || delays[1] > 32 {
		return platform.HIDProtocol.Errorf("%s 去抖配置超出已验证范围 dc=%d delays=%d/%d，已停止写入", display, dc, delays[0], delays[1])
	}

	setScan := func(idx byte) error {
		if err := writeOpticalByte(display, l.profile, l.scanByte, idx, command); err != nil {
			return err
		}
		current, err := l.scanBlock.read(command)
		if err != nil {
			return err
		}
		expected := original
		expected[1] = idx
		if current != expected {
			return platform.HIDVerification.Errorf("%s 按键扫描率回读 %x，预期 %x", display, current[:], expected[:])
		}
		return nil
	}

	if next.KeyScanHz != 0 && (!hasPrev || prev.KeyScanHz != next.KeyScanHz) {
		target, _ := scanHzToIndex(next.KeyScanHz)
		// After power loss, sleep, or profile reload the firmware may keep
		// saved == target while clamping the active scan rate back to 1000 Hz (3),
		// and only recomputes on a value change. Toggle 3 -> target on first apply.
		if !hasPrev && target > 3 && saved == target {
			if err := setScan(3); err != nil {
				return err
			}
			if err := setScan(target); err != nil {
				return err
			}
		} else if saved != target {
			if err := setScan(target); err != nil {
				return err
			}
		}
	}

	if !hasPrev || prev.DisableReleaseFloor != next.DisableReleaseFloor || prev.ReleaseDebounceMS != next.ReleaseDebounceMS {
		desiredDC := byte(0)
		if next.DisableReleaseFloor {
			desiredDC = 1
		}
		desiredRelease := delays[1]
		if next.ReleaseDebounceMS > 0 {
			desiredRelease = byte(next.ReleaseDebounceMS)
		}
		writeRelease := func() error {
			if delays[1] == desiredRelease {
				return nil
			}
			if err := writeOpticalByte(display, l.profile, l.releaseByte, desiredRelease, command); err != nil {
				return err
			}
			currentDelays, err := l.delays.read(command)
			if err != nil {
				return err
			}
			if currentDelays[0] != delays[0] || currentDelays[1] != desiredRelease {
				return platform.HIDVerification.Errorf("%s 释放去抖回读 %d/%d ms，预期 %d/%d ms", display, currentDelays[0], currentDelays[1], delays[0], desiredRelease)
			}
			return nil
		}
		writeDC := func() error {
			if dc == desiredDC {
				return nil
			}
			if err := writeOpticalByte(display, l.profile, l.lowDC, desiredDC, command); err != nil {
				return err
			}
			currentDC, err := l.lowDC.read(command)
			if err != nil {
				return err
			}
			if currentDC[0] != desiredDC {
				return platform.HIDVerification.Errorf("%s 8ms 释放下限开关回读 %d，预期 %d", display, currentDC[0], desiredDC)
			}
			return nil
		}
		if desiredDC == 1 {
			// Update the release byte before lifting the 8ms floor so the mouse
			// never briefly runs with an older, too-low release delay.
			if err := writeRelease(); err != nil {
				return err
			}
			if err := writeDC(); err != nil {
				return err
			}
		} else {
			// Re-enable the 8ms floor before changing the release byte.
			if err := writeDC(); err != nil {
				return err
			}
			if err := writeRelease(); err != nil {
				return err
			}
		}
	}

	return checkOpticalProfile(display, l.profile, command)
}

// ParseLiveStatus decodes a VT3s Report ID 7 live status broadcast packet.
func ParseLiveStatus(buf []byte) (profile uint8, pollHz int, scanHz int, ok bool) {
	if len(buf) < 19 || buf[0] != 0x07 || buf[1] != 0x10 {
		return 0, 0, 0, false
	}
	if buf[13] != 0x11 || buf[14] != 0x46 || (buf[15]&0x0f) != 1 {
		return 0, 0, 0, false
	}
	scanHz, ok = scanIndexToHz(buf[10])
	if !ok {
		return 0, 0, 0, false
	}
	for _, r := range rates {
		if r.wire == buf[11] {
			pollHz = r.hz
			break
		}
	}
	if pollHz == 0 || buf[12] > 7 {
		return 0, 0, 0, false
	}
	return buf[12], pollHz, scanHz, true
}
