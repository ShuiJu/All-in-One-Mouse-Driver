package rapoo

import "fmt"

func readBattery(command exchange) (int, *bool, error) {
	reply, err := command([reportSize]byte{reportID, 0xa5, 0xaa})
	if err != nil {
		return 0, nil, err
	}
	return decodeBattery(reply[1], reply[2])
}

// GetElectricity and input report 7 share the same BatStatus and percentage.
func decodeBattery(status, value byte) (int, *bool, error) {
	if value > 100 {
		return 0, nil, fmt.Errorf("雷柏鼠标返回无效电量 0x%02X", value)
	}
	percent := int(value)
	var charging bool
	switch status {
	case 1: // On battery.
	case 2, 3: // Slow or fast charging.
		charging = true
	default:
		return percent, nil, nil
	}
	return percent, &charging, nil
}
