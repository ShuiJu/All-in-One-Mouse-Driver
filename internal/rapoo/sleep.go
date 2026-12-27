package rapoo

import (
	"mousehub/internal/platform"
)

// ValidateSleep accepts seconds, the unit stored by Mouse Hub profiles.
func ValidateSleep(seconds int) error {
	return validateSleep("雷柏鼠标", seconds)
}

func validateSleep(display string, seconds int) error {
	if seconds != 0 && (seconds%60 != 0 || seconds < minMinutes*60 || seconds > maxMinutes*60) {
		return platform.HIDInvalid.Errorf("%s 休眠须为关闭（0）或 2–120 整分钟", display)
	}
	return nil
}

type exchange func([reportSize]byte) ([reportSize]byte, error)

// The four-byte block contains the timeout in its low byte. Higher bytes
// belong to the same block but are not part of Mouse Hub's sleep setting.
func readSleep(display string, b block, command exchange) (int, [8]byte, error) {
	block, err := b.read(command)
	if err != nil {
		return 0, block, err
	}
	switch minutes := int(block[0]); {
	case minutes == disabled:
		return 0, block, nil
	case minutes >= minMinutes && minutes <= maxMinutes:
		return minutes * 60, block, nil
	default:
		return 0, block, platform.HIDProtocol.Errorf("%s 返回未知休眠档位 0x%02X", display, minutes)
	}
}

func applySleep(display string, b block, command exchange, seconds int) error {
	current, block, err := readSleep(display, b, command)
	if err != nil || current == seconds {
		return err
	}
	block[0] = byte(seconds / 60)
	if seconds == 0 {
		block[0] = disabled
	}
	return b.write(command, display, block)
}
