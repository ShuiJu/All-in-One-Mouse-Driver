package vaxee

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenHIDPathPreservesWin32Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	if _, err := openHIDPath(path); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("opening missing path: got %v, want wrapped ERROR_FILE_NOT_FOUND", err)
	}
}

func TestSelectControlsRetainsSleepingReceivers(t *testing.T) {
	ds := []VaxeeDeviceInfo{
		{Path: "missing-sleeping-receiver-a", ContainerID: "a", UsagePage: 0xff05, Usage: 1, FeatureLen: 64},
		{Path: "missing-sleeping-receiver-b", ContainerID: "b", UsagePage: 0xff05, Usage: 1, FeatureLen: 64},
		{Path: "missing-keyboard-collection-a", ContainerID: "a", UsagePage: 1, Usage: 6},
	}
	controls, err := SelectAllVaxeeControlPathsFrom(ds)
	if err != nil || len(controls) != 2 || controls[0] != ds[0] || controls[1] != ds[1] {
		t.Fatalf("official receiver collections lost without a feature response: %+v, %v", controls, err)
	}
}
