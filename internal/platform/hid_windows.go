package platform

import (
	"errors"
	"fmt"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// HIDBoolean decodes a Windows BOOLEAN. Only AL is defined. Win32 BOOL and
// HidP NTSTATUS returns have different ABIs and must not use this helper.
func HIDBoolean(r uintptr) bool { return byte(r) != 0 }

type HIDErrorKind uint8

const (
	HIDTransport HIDErrorKind = iota + 1
	HIDTimeout
	HIDProtocol
	HIDConflict
	HIDUnsupported
	HIDVerification
	HIDInvalid
)

type hidError struct {
	kind  HIDErrorKind
	cause error
}

func (e *hidError) Error() string         { return e.cause.Error() }
func (e *hidError) Unwrap() error         { return e.cause }
func (e *hidError) HIDKind() HIDErrorKind { return e.kind }

func (k HIDErrorKind) Errorf(format string, args ...any) error {
	return &hidError{k, fmt.Errorf(format, args...)}
}

func HIDKind(err error) HIDErrorKind {
	var classified interface{ HIDKind() HIDErrorKind }
	if errors.As(err, &classified) {
		return classified.HIDKind()
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return HIDUnsupported
	}
	return 0
}

// CheckHIDTransfer is for APIs reporting actual byte counts. HidD feature
// calls report only BOOLEAN, so adapters also validate the packet contents.
func CheckHIDTransfer(got, want int) error {
	if got != want || want <= 0 {
		return HIDProtocol.Errorf("HID transfer length %d, expected %d", got, want)
	}
	return nil
}

var (
	setFeature = hidInventoryHID.NewProc("HidD_SetFeature")
	getFeature = hidInventoryHID.NewProc("HidD_GetFeature")
)

// Count submitted active HID reports at the actual OS boundary, including
// retries and failed calls. Enumeration and unsolicited input are excluded.
var reportTransfers atomic.Uint64

func CountHIDTransfer()    { reportTransfers.Add(1) }
func HIDTransfers() uint64 { return reportTransfers.Load() }

type FeatureIO interface {
	Set([]byte) error
	Get([]byte) error
}

// HIDFeatures borrows an open synchronous handle. The caller owns the report
// buffer, including its report ID, and can reuse it after the call returns.
type HIDFeatures syscall.Handle

func (h HIDFeatures) Set(report []byte) error { return h.transfer(setFeature, report) }
func (h HIDFeatures) Get(report []byte) error { return h.transfer(getFeature, report) }

func (h HIDFeatures) transfer(proc *syscall.LazyProc, report []byte) error {
	if len(report) == 0 || len(report) > 65535 {
		return HIDInvalid.Errorf("%s: invalid report size %d", proc.Name, len(report))
	}
	CountHIDTransfer()
	r, _, err := proc.Call(uintptr(h), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	if !HIDBoolean(r) {
		return HIDTransport.Errorf("%s failed: %w", proc.Name, err)
	}
	return nil
}
