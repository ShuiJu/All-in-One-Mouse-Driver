package lamzu

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenHIDPathPreservesWin32Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	err := ApplyLamzuSetting(path, PerfOffice, Poll1000, false, 30, nil, 7)
	if !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		t.Fatalf("opening missing path: got %v, want wrapped ERROR_FILE_NOT_FOUND", err)
	}
}
