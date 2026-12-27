package rapoo

import (
	"mousehub/internal/platform"
)

const (
	VID        = 0x24ae
	PID        = 0x1411
	Model      = "RAPOO VT3s"
	PIDVT2RT   = 0x1b20
	ModelVT2RT = "RAPOO VT2 RT"

	reportSize = 33
	reportID   = 6
	disabled   = 0xff
	minMinutes = 2
	maxMinutes = 120
)

type modelKind struct {
	pid            uint16
	display        string
	minLOD, maxLOD int
	slots          bool
	rt             bool
	optical        bool
}

var (
	vt3sModel  = modelKind{pid: PID, display: "雷柏 VT3s", minLOD: 10, maxLOD: 20, slots: true, optical: true}
	vt2rtModel = modelKind{pid: PIDVT2RT, display: "雷柏 VT2 RT", minLOD: 7, maxLOD: 17, slots: true, rt: true}
)

func modelFor(pid uint16) modelKind {
	if pid == PIDVT2RT {
		return vt2rtModel
	}
	m := vt3sModel
	m.optical = SupportsOpticalMod(pid)
	return m
}

// MinLOD returns the lowest supported LOD in tenths of a millimetre.
func MinLOD(pid uint16) int { return modelFor(pid).minLOD }

// SupportsRT reports whether the model exposes the rapid-trigger page.
func SupportsRT(pid uint16) bool { return modelFor(pid).rt }

// ModelForPID returns the display model for a supported Rapoo receiver.
func ModelForPID(pid uint16) string {
	if pid == PIDVT2RT {
		return ModelVT2RT
	}
	return Model
}

type block struct {
	offset uint16
	size   byte
	name   string
}

type layout struct {
	slot                                        byte
	poll, modes, lod, sync, sleep, rf, protocol block
	rt                                          *rtLayout
	optical                                     *opticalLayout
}

type rtLayout struct {
	leftTravel, rightTravel, leftRTLevel, rightRTLevel block
	leftRT, rightRT                                    block
	feedbackType                                       block
	leftVibrationPress, leftVibrationRelease           block
	rightVibrationPress, rightVibrationRelease         block
	leftBeepPress, leftBeepRelease, leftBeepVolume     block
	rightBeepPress, rightBeepRelease, rightBeepVolume  block
}

func rtLayoutFor(base uint16) *rtLayout {
	b := func(offset uint16, name string) block { return block{base + offset, 1, name} }
	return &rtLayout{
		leftTravel: b(744, "左键触发行程"), rightTravel: b(752, "右键触发行程"),
		leftRTLevel: b(745, "左键 RT 行程"), rightRTLevel: b(753, "右键 RT 行程"),
		leftRT: b(740, "左键 RT 开关"), rightRT: b(748, "右键 RT 开关"),
		feedbackType:       b(758, "振动反馈类型"),
		leftVibrationPress: b(756, "左键点击反馈"), leftVibrationRelease: b(757, "左键点击反馈释放"),
		rightVibrationPress: b(760, "右键点击反馈"), rightVibrationRelease: b(761, "右键点击反馈释放"),
		leftBeepPress: b(764, "左键音效"), leftBeepRelease: b(765, "左键音效释放"), leftBeepVolume: b(766, "左键音量"),
		rightBeepPress: b(768, "右键音效"), rightBeepRelease: b(769, "右键音效释放"), rightBeepVolume: b(770, "右键音量"),
	}
}

var vt3sLayout = layout{
	poll: block{0x0c80, 4, "回报率"}, modes: block{0x0cdc, 8, "性能模式"},
	lod: block{0x0c84, 4, "LOD"}, sync: block{0x0c85, 4, "移动同步"},
	sleep: block{0x0cc2, 4, "休眠"}, rf: block{0x0cd8, 4, "无线射频策略"},
	protocol: block{0x0060, 4, "通讯协议"}, optical: opticalLayoutFor(1, 0x0a00),
}

// VT2 RT keeps per-profile settings in eight onboard banks. Mouse Hub reads
// the active bank index and only edits that bank; it never switches banks.
var vt2rtBases = [...]uint16{1536, 2560, 3584, 4608, 5632, 6656, 7680, 8704}

var activeBankBlock = block{0x010c, 1, "当前配置槽"}

func layoutFor(m modelKind, command exchange) (layout, error) {
	if !m.slots {
		return vt3sLayout, nil
	}
	current, err := activeBankBlock.read(command)
	if err != nil {
		return layout{}, err
	}
	if int(current[0]) >= len(vt2rtBases) {
		return layout{}, platform.HIDProtocol.Errorf("%s 返回未知配置槽 %d", m.display, current[0])
	}
	base := vt2rtBases[current[0]]
	l := layout{
		slot: current[0],
		poll: block{base + 0x280, 4, "回报率"}, modes: block{base + 0x2dc, 8, "性能模式"},
		lod: block{base + 0x284, 4, "LOD"}, sync: block{base + 0x285, 4, "移动同步"},
		sleep: block{base + 0x2c2, 4, "休眠"}, rf: block{base + 0x2d8, 4, "无线射频策略"},
		protocol: block{0x0060, 4, "通讯协议"},
	}
	if m.rt {
		l.rt = rtLayoutFor(base)
	}
	if m.optical {
		l.optical = opticalLayoutFor(current[0], base)
	}
	return l, nil
}

func (b block) request() [reportSize]byte {
	return [reportSize]byte{reportID, 0xa5, 0xa4, b.size, byte(b.offset), byte(b.offset >> 8)}
}

func (b block) read(command exchange) ([8]byte, error) {
	r, err := command(b.request())
	var data [8]byte
	copy(data[:], r[4:4+int(b.size)])
	return data, err
}

func (b block) update(command exchange, display string, index int, value byte) error {
	data, err := b.read(command)
	if err != nil || data[index] == value {
		return err
	}
	data[index] = value
	return b.write(command, display, data)
}

func (b block) write(command exchange, display string, data [8]byte) error {
	request := b.request()
	request[2] = 0xa5
	copy(request[8:], data[:b.size])
	if _, err := command(request); err != nil {
		return err
	}
	// Write ACKs only report the protocol status; the payload byte is not an
	// error code and may carry current data. Verify the setting by reading back.
	actual, err := b.read(command)
	if err != nil {
		return err
	}
	if actual != data {
		return platform.HIDVerification.Errorf("%s %s读回 %x，预期 %x", display, b.name, actual[:b.size], data[:b.size])
	}
	return nil
}
