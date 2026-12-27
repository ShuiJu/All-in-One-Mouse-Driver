package hub

import (
	"errors"
	"testing"

	"mousehub/internal/endgame"
	"mousehub/internal/lamzu"
	"mousehub/internal/moondrop"
	"mousehub/internal/platform"
	"mousehub/internal/rapoo"
	"mousehub/internal/vaxee"
)

func TestSharedHIDInventoryBrandAdaptersKeepSelectionBoundaries(t *testing.T) {
	const guid = `#{4d1e55b2-f16f-11cf-88cb-001111000030}`
	entries := []platform.HIDInterface{
		{Path: `\\?\hid#vid_37b0&pid_0010&mi_02#lamzu`, VID: 0x37b0, PID: 0x0010, FeatureReportLength: 64},
		{Path: `\\?\hid#vid_37b0&pid_0010&mi_00#lamzu-input`, VID: 0x37b0, PID: 0x0010, FeatureReportLength: 64},
		{Path: `\\?\hid#vid_3367&pid_1970&mi_01&col02#endgame`, VID: endgame.VendorID, PID: endgame.ReceiverPID, UsagePage: 0xff01, Usage: 2, FeatureReportLength: 0x411},
		{Path: `\\?\hid#vid_3367&pid_1969&mi_01&col02#bootloader`, VID: endgame.VendorID, PID: 0x1969, UsagePage: 0xff01, Usage: 2, FeatureReportLength: 0x411},
		{Path: `\\?\hid#vid_35d8&pid_012d&mi_00#gm01`, VID: moondrop.VendorID, PID: moondrop.GM01PID, UsagePage: 0x000c, Usage: 1, InputReportLength: 64, OutputReportLength: 64},
		{Path: `\\?\hid#vid_35d8&pid_012d&mi_00#gm01-keyboard`, VID: moondrop.VendorID, PID: moondrop.GM01PID, UsagePage: 1, Usage: 6, InputReportLength: 8, OutputReportLength: 8},
		{Path: `\\?\hid#vaxee-compatible#control`, VID: 0x1234, PID: 0x5678, Manufacturer: "VAXEE", Product: "Receiver", UsagePage: 0xff05, Usage: 1, FeatureReportLength: 64},
		{Path: `\\?\hid#unrelated#mouse`, VID: 0x1111, PID: 0x2222, Manufacturer: "Other", Product: "Mouse"},
		{Path: `\\?\hid#vid_24ae&pid_1411&mi_01&col05#9&38452661&0&0004` + guid, VID: rapoo.VID, PID: rapoo.PID},
		{Path: `\\?\hid#vid_24ae&pid_1411&mi_01&col09#9&38452661&0&0008` + guid, VID: rapoo.VID, PID: rapoo.PID},
	}
	inventory := platform.NewHIDInventory(entries)

	lamzuDevices, err := lamzu.EnumerateLamzuDevicesFromInventory(inventory)
	if err != nil || len(lamzuDevices) != 1 || !lamzu.IsControlDevice(lamzuDevices[0]) {
		t.Fatalf("LAMZU adapter selected %+v, error=%v", lamzuDevices, err)
	}
	endgameDevices, err := endgame.EnumerateDevicesFromInventory(inventory)
	if err != nil || len(endgameDevices) != 1 || endgameDevices[0].PID != endgame.ReceiverPID {
		t.Fatalf("Endgame adapter selected %+v, error=%v", endgameDevices, err)
	}
	moondropDevices, err := moondrop.EnumerateFromInventory(inventory)
	if err != nil || len(moondropDevices) != 1 || !moondrop.IsControlDevice(moondropDevices[0]) {
		t.Fatalf("MOONDROP adapter selected %+v, error=%v", moondropDevices, err)
	}
	vaxeeDevices, err := vaxee.EnumerateVaxeeDevicesFromInventory(inventory)
	if err != nil || len(vaxeeDevices) != 1 || vaxeeDevices[0].Manufacturer != "VAXEE" {
		t.Fatalf("VAXEE adapter selected %+v, error=%v", vaxeeDevices, err)
	}
	rapooDevices := rapoo.EnumerateFromInventory(inventory)
	if len(rapooDevices) != 1 || rapooDevices[0].ReportPath == "" {
		t.Fatalf("Rapoo adapter lost collection pairing: %+v", rapooDevices)
	}
}

func TestSharedHIDInventoryPreservesPartialEnumerationError(t *testing.T) {
	want := errors.New("synthetic detail failure")
	inventory := platform.NewHIDInventoryWithError([]platform.HIDInterface{{Path: "unrelated"}}, want)
	if !errors.Is(inventory.Err(), want) {
		t.Fatalf("inventory error=%v, want %v", inventory.Err(), want)
	}
	if got := rapoo.EnumerateFromInventory(inventory); len(got) != 0 {
		t.Fatalf("unrelated partial entry produced devices: %+v", got)
	}
}
