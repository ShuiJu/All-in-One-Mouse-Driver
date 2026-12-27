// Package moondrop controls GM01 and GM01 Pro 2.4 GHz receivers.
package moondrop

import (
	"errors"
	"fmt"
	"mousehub/internal/platform"
	"strings"
	"time"
)

const (
	VendorID   = 0x35d8
	GM01PID    = 0x012d
	GM01ProPID = 0x0133

	// MaxMicGain is the largest supported digital gain in whole dB.
	MaxMicGain = 15

	reportSize    = 64
	reportID      = 0x4b
	opRead        = 0x80
	opWrite       = 0x01
	cmdFirmware   = 0x0c
	cmdBattery    = 0x27
	cmdOnline     = 0x31
	cmdENC        = 0x34
	cmdGain       = 0x37
	cmdGainSwitch = 0x38
	readDeadline  = 1200 * time.Millisecond
	commandGap    = 50 * time.Millisecond
)

var ErrHeadsetOffline = platform.HIDTransport.Errorf("耳机离线或未连接")
var errTimeout = platform.HIDTimeout.Errorf("HID I/O 超时")
var errWriteTimeout = platform.HIDTimeout.Errorf("HID 写入超时")

type DeviceInfo struct {
	Path, ContainerID                               string
	VID, PID, UsagePage, Usage, InputLen, OutputLen uint16
}

func (d DeviceInfo) Model() string {
	switch d.PID {
	case GM01PID:
		return "MOONDROP GM01"
	case GM01ProPID:
		return "MOONDROP GM01 Pro"
	default:
		return ""
	}
}

// IsControlDevice reports whether the HID collection matches the GM01 control interface.
func IsControlDevice(d DeviceInfo) bool {
	return d.VID == VendorID && (d.PID == GM01PID || d.PID == GM01ProPID) &&
		d.UsagePage == 0x000c && d.Usage == 0x0001 && d.InputLen >= reportSize && d.OutputLen >= reportSize
}

type Settings struct {
	ENCSupported, GainSupported, MicENC, MicGainEnabled bool
	MicGain                                             int
}

type Snapshot struct {
	LinkOnly bool // Link confirmed without a full inspection.
	Online   bool
	Firmware string
	Battery  *int
	Settings
}

type transport interface {
	write([]byte, time.Duration) error
	read([]byte, time.Duration) (int, error)
}

type protocol struct {
	optional func() bool // Set only for optional queries after the online check.
	io       transport
	sleep    func(time.Duration)
	now      func() time.Time
}

func (p protocol) send(op, cmd byte, payload ...byte) error {
	var frame [reportSize]byte
	frame[0], frame[1], frame[2], frame[3] = reportID, op, cmd, byte(len(payload))
	copy(frame[4:], payload)
	if err := p.io.write(frame[:], readDeadline); err != nil {
		// A failed request write is not evidence that the peer ignored the command.
		if errors.Is(err, errTimeout) {
			err = errWriteTimeout
		}
		return fmt.Errorf("写入 HID 命令 0x%02X：%w", cmd, err)
	}
	return nil
}

func (p protocol) query(cmd byte, size int) ([]byte, error) {
	if p.optional != nil && !p.optional() {
		return nil, errInspectionEnded
	}
	defer p.sleep(commandGap)
	if err := p.send(opRead, cmd); err != nil {
		return nil, err
	}
	deadline := p.now().Add(readDeadline)
	var frame [reportSize]byte
	for {
		remaining := deadline.Sub(p.now())
		if remaining <= 0 {
			return nil, errTimeout
		}
		n, err := p.io.read(frame[:], remaining)
		if err != nil {
			return nil, fmt.Errorf("读取 HID 命令 0x%02X：%w", cmd, err)
		}
		if p.now().After(deadline) {
			return nil, errTimeout
		}
		if n < 3 || frame[0] != reportID || frame[1] != opRead || frame[2] != cmd {
			continue
		}
		length := int(frame[3])
		if n != reportSize || length > reportSize-4 || (size >= 0 && length != size) || (size < -1 && length < -size) || length == 0 {
			return nil, platform.HIDProtocol.Errorf("HID 命令 0x%02X 的响应长度错误（报告 %d，载荷 %d）", cmd, n, length)
		}
		return frame[4 : 4+length], nil
	}
}

func (p protocol) online() error {
	v, err := p.query(cmdOnline, 1)
	if errors.Is(err, errTimeout) || (err == nil && v[0] == 0) {
		return ErrHeadsetOffline
	}
	return err
}

func (p protocol) firmware() (string, error) {
	v, err := p.query(cmdFirmware, -1)
	return strings.Trim(string(v), "\x00 \t\r\n\v\f"), err
}

func (p protocol) battery() (*int, error) {
	v, err := p.query(cmdBattery, -6)
	if err != nil {
		return nil, err
	}
	level := 0
	if v[4] != 0 {
		level = min(int(v[5]), 100)
	}
	return &level, nil
}

func (p protocol) probe(cmd byte) (byte, bool, error) {
	v, err := p.query(cmd, 1)
	if errors.Is(err, errTimeout) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return v[0], true, nil
}

func (p protocol) settings() (s Settings, rawGain byte, err error) {
	enc, encOK, encErr := p.probe(cmdENC)
	sw, swOK, swErr := p.probe(cmdGainSwitch)
	gain, gainOK, gainErr := p.probe(cmdGain)
	s.ENCSupported = encOK
	s.MicENC = enc != 0
	s.GainSupported = swOK && gainOK
	if s.GainSupported {
		s.MicGainEnabled = sw != 0
		s.MicGain = min(MaxMicGain, (int(gain)+5)/10)
	}
	return s, gain, errors.Join(encErr, swErr, gainErr)
}

var errInspectionEnded = errors.New("headset inspection ended")

func (p protocol) inspect() (Snapshot, error) { return p.observe(nil) }

// The online reply is essential for auto switching. Further reads are
// optional. The write and verification paths never install this gate.
func (p protocol) observe(eligible func() bool) (s Snapshot, err error) {
	if err := p.online(); err != nil {
		return s, err
	}
	s.Online = true
	if eligible != nil && !eligible() {
		s.LinkOnly = true
		return s, nil
	}
	p.optional = eligible
	var fwErr, batteryErr, settingsErr error
	s.Firmware, fwErr = p.firmware()
	s.Battery, batteryErr = p.battery()
	s.Settings, _, settingsErr = p.settings()
	if eligible != nil && !eligible() {
		return Snapshot{Online: true, LinkOnly: true}, nil
	}
	return s, errors.Join(fwErr, batteryErr, settingsErr)
}

func (p protocol) apply(d DeviceInfo, s Settings) error {
	if err := p.online(); err != nil {
		return err
	}
	current, currentRaw, err := p.settings()
	if err != nil {
		return err
	}
	raw := byte(max(0, min(MaxMicGain, s.MicGain)) * 10)
	if s.MicENC && !current.ENCSupported || (s.MicGainEnabled || raw != 0) && !current.GainSupported {
		if d.PID == GM01ProPID {
			return platform.HIDUnsupported.Errorf("当前耳机固件不支持所选麦克风设置，请升级耳机固件（GM01 Pro：双麦降噪需 1.5.3+，数字增益需 1.5.8+）")
		}
		return platform.HIDUnsupported.Errorf("当前耳机固件不支持所选麦克风设置，请升级耳机固件至 1.5.0+")
	}
	if current.ENCSupported && current.MicENC != s.MicENC {
		if err := p.set(cmdENC, asByte(s.MicENC), 80*time.Millisecond); err != nil {
			return err
		}
		if err := p.verify(cmdENC, asByte(s.MicENC)); err != nil {
			return err
		}
	}
	if current.GainSupported && (current.MicGainEnabled != s.MicGainEnabled || currentRaw != raw) {
		if err := p.set(cmdGainSwitch, asByte(s.MicGainEnabled), 60*time.Millisecond); err != nil {
			return err
		}
		if err := p.set(cmdGain, raw, 80*time.Millisecond); err != nil {
			return err
		}
		return errors.Join(p.verify(cmdGainSwitch, asByte(s.MicGainEnabled)), p.verify(cmdGain, raw))
	}
	return nil
}

func asByte(enabled bool) byte {
	if enabled {
		return 1
	}
	return 0
}

func (p protocol) set(cmd, value byte, settle time.Duration) error {
	defer p.sleep(settle)
	return p.send(opWrite, cmd, value)
}

func (p protocol) verify(cmd, want byte) error {
	v, err := p.query(cmd, 1)
	if err != nil {
		return err
	}
	got := v[0]
	if cmd != cmdGain {
		got = asByte(got != 0)
	}
	if got != want {
		return platform.HIDVerification.Errorf("HID 命令 0x%02X 回读不一致：写入 %d，读回 %d", cmd, want, got)
	}
	return nil
}
