package lamzu

import (
	"fmt"
	"mousehub/internal/platform"
	"time"
)

func QuerySetting(dev LamzuDeviceInfo, cmd byte) ([]byte, error) {
	length, err := dev.reportLength()
	if err != nil {
		return nil, err
	}
	h, err := openHIDPath(dev.Path)
	if err != nil {
		return nil, err
	}
	defer closeHandle(h)
	return querySetting(platform.HIDFeatures(h), cmd, make([]byte, length), time.Sleep)
}

func querySetting(io platform.FeatureIO, cmd byte, buf []byte, pause func(time.Duration)) ([]byte, error) {
	if cmd == 0x87 {
		incaSleep(buf, cmd, 0)
	} else {
		incaCommand(buf, cmd, 0)
	}
	if err := io.Set(buf); err != nil {
		return nil, fmt.Errorf("query %02x: %w", cmd, err)
	}
	var last error
	var malformed bool
	for range 25 {
		pause(20 * time.Millisecond)
		clear(buf)
		last = io.Get(buf)
		if last != nil {
			continue
		}
		p := buf
		if len(p) == 65 && p[0] == 0 {
			p = p[1:]
		}
		if cmd == 0x9e && (p[0] == 0xa2 || p[0] == 0xa3) && p[5] == cmd {
			malformed = true
		}
		if p[0] != 0xa1 || p[5] != cmd {
			continue
		}
		if p[6] != 1 {
			malformed = true
			continue
		}
		if cmd == 0x9e {
			if _, err := ParseTrajectoryReply(p); err != nil {
				malformed = true
				continue
			}
		}
		return p, nil
	}
	if malformed {
		if cmd == 0x9e {
			return nil, ErrTrajectoryUnsupported
		}
		return nil, platform.HIDProtocol.Errorf("invalid LAMZU readback for command %02x", cmd)
	}
	if last != nil {
		return nil, fmt.Errorf("query %02x: %w", cmd, last)
	}
	return nil, platform.HIDTimeout.Errorf("no LAMZU readback for command %02x", cmd)
}

func ReadTrajectory(dev LamzuDeviceInfo) (TrajectoryMode, error) {
	reply, err := QuerySetting(dev, 0x9e)
	if err != nil {
		return 0, err
	}
	return ParseTrajectoryReply(reply)
}

func writeTrajectory(dev LamzuDeviceInfo, mode TrajectoryMode, req []byte) error {
	incaCommand(req, 0x1e, byte(mode))
	if err := sendFeatureReport(dev.Path, req); err != nil {
		return fmt.Errorf("LAMZU trajectory write failed: %w", err)
	}
	time.Sleep(lamzuCommandInterval)
	actual, err := ReadTrajectory(dev)
	if err != nil {
		return fmt.Errorf("LAMZU trajectory write was not confirmed: %w", err)
	}
	if actual != mode {
		return platform.HIDVerification.Errorf("LAMZU trajectory readback mismatch: requested %d, received %d", mode, actual)
	}
	return nil
}
