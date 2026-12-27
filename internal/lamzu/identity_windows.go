package lamzu

import (
	"errors"
	"mousehub/internal/platform"
	"time"
)

// ReadIdentity sends the official route-2 general firmware query once. It does
// not change pairing/settings or wake the mouse; sleeping devices may time out.
func ReadIdentity(dev LamzuDeviceInfo) (Identity, error) {
	length, err := dev.reportLength()
	if err != nil {
		return Identity{}, err
	}
	h, err := openHIDPath(dev.Path)
	if err != nil {
		return Identity{}, err
	}
	defer closeHandle(h)
	off := 0
	if length == 65 {
		off = 1
	}
	request := make([]byte, length)
	request[off+2] = 2
	request[off+3] = 0x10
	request[off+5] = 0x81
	io := platform.HIDFeatures(h)
	if err := io.Set(request); err != nil {
		return Identity{}, err
	}
	response := request
	for range 25 {
		time.Sleep(20 * time.Millisecond)
		clear(response)
		if err = io.Get(response); err != nil {
			continue
		}
		id, parseErr := ParseIdentity(response)
		if parseErr == nil || errors.Is(parseErr, ErrNoMouse) {
			return id, parseErr
		}
	}
	if err != nil {
		return Identity{}, err
	}
	return Identity{}, platform.HIDTimeout.Errorf("%w: reply %x", ErrIdentityUnavailable, response[off:off+12])
}
