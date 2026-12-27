package platform

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestHIDABI(t *testing.T) {
	if HIDBoolean(0xfeed0000) || !HIDBoolean(0xfeed0080) {
		t.Fatal("BOOLEAN must inspect only the low byte")
	}
	if CheckHIDTransfer(33, 33) != nil || HIDKind(CheckHIDTransfer(32, 33)) != HIDProtocol {
		t.Fatal("short output accepted or valid report rejected")
	}
}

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

func TestOpenHIDInventoryQueryPreservesWin32Error(t *testing.T) {
	if _, err := openHIDInventoryQuery(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("opening missing path: got %v, want ERROR_FILE_NOT_FOUND", err)
	}
}
