package rapoo

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"mousehub/internal/platform"
)

var (
	reportPreparsed = hid.NewProc("HidD_GetPreparsedData")
	reportFree      = hid.NewProc("HidD_FreePreparsedData")
	reportCaps      = hid.NewProc("HidP_GetCaps")
	reportKernel    = syscall.NewLazyDLL("kernel32.dll")
	reportRead      = reportKernel.NewProc("ReadFile")
	reportResult    = reportKernel.NewProc("GetOverlappedResult")
)

const batteryReportMin = 9

func batteryReport(buf []byte) (int, *bool, bool) {
	// Windows includes report ID 7 before the SDK's payload bytes 6 and 7.
	if len(buf) < batteryReportMin || buf[0] != 7 {
		return 0, nil, false
	}
	percent, charging, err := decodeBattery(buf[7], buf[8])
	return percent, charging, err == nil
}

func inputReportLength(h syscall.Handle) (int, error) {
	var data uintptr
	if r, _, err := reportPreparsed.Call(uintptr(h), uintptr(unsafe.Pointer(&data))); !platform.HIDBoolean(r) {
		return 0, fmt.Errorf("HidD_GetPreparsedData: %w", err)
	}
	defer reportFree.Call(data)
	var caps struct {
		Usage, Page, Input, Output, Feature uint16
		Reserved                            [17]uint16
		Counts                              [10]uint16
	}
	if r, _, _ := reportCaps.Call(data, uintptr(unsafe.Pointer(&caps))); uint32(r) != 0x00110000 { // HIDP_STATUS_SUCCESS
		return 0, fmt.Errorf("HidP_GetCaps: NTSTATUS 0x%08X", uint32(r))
	}
	if caps.Input < batteryReportMin {
		return 0, fmt.Errorf("雷柏 HID 输入报告长度不足：%d", caps.Input)
	}
	return int(caps.Input), nil
}

// WatchBattery listens on the receiver's input collection until cancellation or
// a transport error. It never requests a report or opens the control collection.
func WatchBattery(ctx context.Context, d DeviceInfo, report func(percent int, charging *bool)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.ReportPath == "" {
		return fmt.Errorf("未找到雷柏电量报告接口")
	}
	if platform.LegacyProcesses()["rapoo"] {
		return platform.HIDConflict.Errorf("请先退出雷柏 A HUB 或 RAPOO AHUB 2.0")
	}
	path, err := syscall.UTF16PtrFromString(d.ReportPath)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return fmt.Errorf("打开雷柏电量报告接口：%w", err)
	}
	defer syscall.CloseHandle(h)
	size, err := inputReportLength(h)
	if err != nil {
		return err
	}
	buf := make([]byte, size)
	var ov syscall.Overlapped
	var pinned runtime.Pinner
	pinned.Pin(&ov)
	pinned.Pin(&buf[0])
	defer pinned.Unpin()

	// Serialize cancellation with submission, not completion: cancellation must
	// not miss an operation between the context check and ReadFile.
	var submit sync.Mutex
	cancelled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		submit.Lock()
		syscall.CancelIoEx(h, nil)
		submit.Unlock()
		close(cancelled)
	})
	defer func() {
		if !stop() {
			<-cancelled
		}
	}()
	for {
		submit.Lock()
		if err := ctx.Err(); err != nil {
			submit.Unlock()
			return err
		}
		// There is exactly one outstanding operation on this dedicated handle,
		// so GetOverlappedResult can wait on the handle itself (no hEvent).
		ov = syscall.Overlapped{}
		r, _, readErr := reportRead.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(size), 0, uintptr(unsafe.Pointer(&ov)))
		submit.Unlock()
		if r == 0 && readErr != syscall.ERROR_IO_PENDING {
			return fmt.Errorf("ReadFile: %w", readErr)
		}
		var n uint32
		r, _, readErr = reportResult.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&n)), 1)
		if err := ctx.Err(); err != nil {
			return err
		}
		if r == 0 {
			return fmt.Errorf("GetOverlappedResult: %w", readErr)
		}
		if n == 0 {
			return io.EOF
		}
		// Input collections can multiplex shorter report IDs. Validate
		// the actual packet against the battery format below.
		if n > uint32(len(buf)) {
			return platform.HIDProtocol.Errorf("invalid input length %d", n)
		}
		if percent, charging, ok := batteryReport(buf[:n]); ok {
			report(percent, charging)
		}
	}
}
