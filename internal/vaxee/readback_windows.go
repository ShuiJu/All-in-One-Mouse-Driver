package vaxee

import (
	"fmt"
	"time"

	"mousehub/internal/platform"
)

func (dev VaxeeDeviceInfo) reportBuffer() ([]byte, error) {
	if dev.FeatureLen < 7 {
		return nil, platform.HIDInvalid.Errorf("invalid VAXEE feature length: %d", dev.FeatureLen)
	}
	return make([]byte, dev.FeatureLen), nil
}

// QuerySetting reads a setting using the official READ opcode. It never writes
// a configuration value. Calls are serialized by the application's engine.
func QuerySetting(dev VaxeeDeviceInfo, cmd byte) ([]byte, error) {
	buf, err := dev.reportBuffer()
	if err != nil {
		return nil, err
	}
	if err := dev.query(cmd, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (dev VaxeeDeviceInfo) query(cmd byte, buf []byte) error {
	h, err := openHIDPath(dev.Path)
	if err != nil {
		return err
	}
	defer closeHandle(h)
	return querySetting(platform.HIDFeatures(h), cmd, buf, time.Sleep)
}

func querySetting(io platform.FeatureIO, cmd byte, buf []byte, pause func(time.Duration)) error {
	var last error
	var malformed bool
	for range 5 {
		clear(buf)
		copy(buf, []byte{0x0e, 0xa5, cmd, 1, 1})
		if err := io.Set(buf); err != nil {
			return fmt.Errorf("query %02x: %w", cmd, err)
		}
		pause(vaxeeCommandInterval)
		clear(buf)
		buf[0] = 0x0e
		last = io.Get(buf)
		if last != nil {
			continue
		}
		if validSetting(buf, cmd) {
			return nil
		}
		// A receiver without a mouse may leave the input buffer untouched.
		if buf[1] != 0 || buf[2] != 0 {
			malformed = true
		}
	}
	if malformed {
		return platform.HIDProtocol.Errorf("invalid VAXEE readback for command %02x", cmd)
	}
	if last != nil {
		return fmt.Errorf("query %02x: %w", cmd, last)
	}
	return platform.HIDTimeout.Errorf("no VAXEE readback for command %02x", cmd)
}

func validSetting(b []byte, cmd byte) bool {
	if len(b) < 6 || b[0] != 0x0e || b[1] != 0xa5 || b[2] != cmd || b[3] != 1 || b[4] != 1 {
		return false
	}
	switch cmd {
	case 0x07, 0x08:
		return b[5] >= 1 && b[5] <= 4
	case 0x13:
		return b[5] <= 1
	}
	return false
}
