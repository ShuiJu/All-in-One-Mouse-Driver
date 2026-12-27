package endgame

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenHIDPathPreservesWin32Error(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing")
	for _, open := range []func(string) (syscall.Handle, error){openHIDPath, openHIDPathForQuery} {
		if _, err := open(path); !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			t.Fatalf("opening missing path: got %v, want wrapped ERROR_FILE_NOT_FOUND", err)
		}
	}
}
