package vaxee

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDevicePathFromDetailBounds(t *testing.T) {
	// The path starts after the four-byte cbSize, even on 64-bit Windows.
	buf := []byte{8, 0, 0, 0, 'a', 0, 'b', 0, 0, 0, 'x', 0}
	for _, tc := range []struct {
		name     string
		required uint32
		want     string
	}{
		{"terminated", uint32(len(buf)), "ab"},
		{"before terminator", 6, "a"},
		{"partial code unit", 7, "a"},
		{"no path unit", 5, ""},
		{"larger than buffer", uint32(len(buf) + 2), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := devicePathFromDetail(buf, tc.required); got != tc.want {
				t.Fatalf("devicePathFromDetail(buf, %d) = %q, want %q", tc.required, got, tc.want)
			}
		})
	}
}

func TestOpenHIDPathPreservesWin32Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	for _, open := range []func(string) (syscall.Handle, error){openHIDPath, openHIDPathForQuery} {
		if _, err := open(path); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			t.Fatalf("opening missing path: got %v, want wrapped ERROR_FILE_NOT_FOUND", err)
		}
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
