package lamzu

import (
	"bytes"

	"mousehub/internal/platform"
)

// These are radio mouse identities, not additional USB control targets.
func SupportsLOD(mousePID uint16) bool {
	return mousePID == 0x0009 || mousePID == 0x0007
}

// LOD is in tenths of a millimetre. The firmware's storage check masks bit 7,
// but only these three complete bytes select a sensor register value.
func EncodeLOD(tenths int) (byte, error) {
	switch tenths {
	case 7:
		return 0x87, nil
	case 10:
		return 0x01, nil
	case 20:
		return 0x02, nil
	}
	return 0, platform.HIDInvalid.Errorf("invalid LAMZU lift-off distance: %d", tenths)
}

func ParseLODReply(report []byte) (int, error) {
	if len(report) == 65 && report[0] == 0 {
		report = report[1:]
	}
	if len(report) != 64 || !bytes.Equal(report[:7], []byte{0xa1, 0, 2, 2, 1, 0x88, 1}) {
		return 0, platform.HIDProtocol.Errorf("invalid LAMZU LOD response")
	}
	switch report[7] {
	case 0x87:
		return 7, nil
	case 0x01:
		return 10, nil
	case 0x02:
		return 20, nil
	}
	return 0, platform.HIDProtocol.Errorf("unknown LAMZU LOD byte: %02x", report[7])
}
