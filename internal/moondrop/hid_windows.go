package moondrop

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"mousehub/internal/platform"
)

var (
	hid              = syscall.NewLazyDLL("hid.dll")
	setup            = syscall.NewLazyDLL("setupapi.dll")
	kernel           = syscall.NewLazyDLL("kernel32.dll")
	hidGUID          = hid.NewProc("HidD_GetHidGuid")
	hidAttributes    = hid.NewProc("HidD_GetAttributes")
	hidPreparsed     = hid.NewProc("HidD_GetPreparsedData")
	hidFree          = hid.NewProc("HidD_FreePreparsedData")
	hidCaps          = hid.NewProc("HidP_GetCaps")
	setupGet         = setup.NewProc("SetupDiGetClassDevsW")
	setupDestroy     = setup.NewProc("SetupDiDestroyDeviceInfoList")
	setupEnum        = setup.NewProc("SetupDiEnumDeviceInterfaces")
	setupDetail      = setup.NewProc("SetupDiGetDeviceInterfaceDetailW")
	createEvent      = kernel.NewProc("CreateEventW")
	readFile         = kernel.NewProc("ReadFile")
	writeFile        = kernel.NewProc("WriteFile")
	cancelIO         = kernel.NewProc("CancelIoEx")
	overlappedResult = kernel.NewProc("GetOverlappedResult")
	busMu            sync.Mutex
	pendingIO        = make(map[string]bool) // protected by busMu
	errDraining      = errors.New("GM01 HID 请求正在取消，暂不可用")
)

const (
	shareAccess         = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE
	errNoMoreItems      = syscall.Errno(259)
	errNotFound         = syscall.Errno(1168)
	errOperationAborted = syscall.Errno(995)
	maxInterfaces       = 4096
	maxDetailBytes      = 64 * 1024
)

type interfaceInfo struct {
	Size     uint32
	Class    syscall.GUID
	Flags    uint32
	Reserved uintptr
}

type caps struct {
	Usage, Page, Input, Output, Feature uint16
	Reserved                            [17]uint16
	Counts                              [10]uint16
}

func winError(name string, err error) error {
	if err == nil || err == syscall.Errno(0) {
		return fmt.Errorf("%s failed without an error code", name)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// Enumerate finds GM01-family control collections, including sleeping headsets.
func Enumerate() (devices []DeviceInfo, err error) {
	var guid syscall.GUID
	hidGUID.Call(uintptr(unsafe.Pointer(&guid)))                               // void return
	h, _, callErr := setupGet.Call(uintptr(unsafe.Pointer(&guid)), 0, 0, 0x12) // PRESENT | DEVICEINTERFACE
	if h == 0 || h == uintptr(syscall.InvalidHandle) {
		return nil, winError("SetupDiGetClassDevsW", callErr)
	}
	defer func() {
		if r, _, e := setupDestroy.Call(h); r == 0 {
			err = errors.Join(err, winError("SetupDiDestroyDeviceInfoList", e))
		}
	}()
	for i := range maxInterfaces {
		entry := interfaceInfo{Size: uint32(unsafe.Sizeof(interfaceInfo{}))}
		r, _, e := setupEnum.Call(h, 0, uintptr(unsafe.Pointer(&guid)), uintptr(i), uintptr(unsafe.Pointer(&entry)))
		if r == 0 {
			if e == errNoMoreItems {
				return devices, err
			}
			return devices, errors.Join(err, winError("SetupDiEnumDeviceInterfaces", e))
		}
		path, info, e := interfacePath(h, &entry)
		if e != nil {
			err = errors.Join(err, e)
			continue
		}
		lower := strings.ToLower(path)
		if !strings.Contains(lower, "vid_35d8&pid_012d") && !strings.Contains(lower, "vid_35d8&pid_0133") {
			continue
		}
		d, e := describe(path)
		if e != nil {
			err = errors.Join(err, e)
			continue
		}
		if IsControlDevice(d) {
			d.ContainerID = platform.DeviceContainerID(h, &info)
			devices = append(devices, d)
		}
	}
	return devices, errors.Join(err, fmt.Errorf("HID enumeration exceeded %d interfaces", maxInterfaces))
}

func interfacePath(h uintptr, entry *interfaceInfo) (string, platform.SetupDeviceInfo, error) {
	var info platform.SetupDeviceInfo
	var required uint32
	r, _, e := setupDetail.Call(h, uintptr(unsafe.Pointer(entry)), 0, 0, uintptr(unsafe.Pointer(&required)), 0)
	if r != 0 || e != syscall.ERROR_INSUFFICIENT_BUFFER {
		return "", info, winError("SetupDiGetDeviceInterfaceDetailW(size)", e)
	}
	if required < 8 || required > maxDetailBytes {
		return "", info, fmt.Errorf("invalid HID interface detail size %d", required)
	}
	buf := make([]uint32, (required+3)/4)
	buf[0] = 8
	if unsafe.Sizeof(uintptr(0)) == 4 {
		buf[0] = 6
	}
	info.Size = uint32(unsafe.Sizeof(info))
	r, _, e = setupDetail.Call(h, uintptr(unsafe.Pointer(entry)), uintptr(unsafe.Pointer(&buf[0])), uintptr(required), 0, uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return "", info, winError("SetupDiGetDeviceInterfaceDetailW", e)
	}
	// DevicePath starts at byte 4, even when cbSize is 8.
	path := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[1])), (required-4)/2)
	return syscall.UTF16ToString(path), info, nil
}

func describe(path string) (d DeviceInfo, err error) {
	h, err := openPath(path, 0, 0)
	if err != nil {
		return d, err
	}
	defer func() { err = errors.Join(err, syscall.CloseHandle(h)) }()
	return describeHandle(h, path)
}

func describeHandle(h syscall.Handle, path string) (d DeviceInfo, err error) {
	attributes := struct {
		Size              uint32
		VID, PID, Version uint16
	}{}
	attributes.Size = uint32(unsafe.Sizeof(attributes))
	r, _, e := hidAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&attributes)))
	if byte(r) == 0 {
		return d, winError("HidD_GetAttributes", e)
	}
	var preparsed uintptr
	r, _, e = hidPreparsed.Call(uintptr(h), uintptr(unsafe.Pointer(&preparsed)))
	if byte(r) == 0 {
		return d, winError("HidD_GetPreparsedData", e)
	}
	if preparsed == 0 {
		return d, errors.New("HidD_GetPreparsedData returned no data")
	}
	defer func() {
		if r, _, e := hidFree.Call(preparsed); byte(r) == 0 {
			err = errors.Join(err, winError("HidD_FreePreparsedData", e))
		}
	}()
	var c caps
	r, _, _ = hidCaps.Call(preparsed, uintptr(unsafe.Pointer(&c)))
	if uint32(r) != 0x00110000 { // HIDP_STATUS_SUCCESS (NTSTATUS)
		return d, fmt.Errorf("HidP_GetCaps: NTSTATUS 0x%08X", uint32(r))
	}
	return DeviceInfo{Path: path, VID: attributes.VID, PID: attributes.PID, UsagePage: c.Page, Usage: c.Usage, InputLen: c.Input, OutputLen: c.Output}, nil
}

func openPath(path string, access, flags uint32) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	h, err := syscall.CreateFile(name, access, shareAccess, nil, syscall.OPEN_EXISTING, flags, 0)
	if err != nil {
		return h, fmt.Errorf("打开 GM01 HID 接口: %w", err)
	}
	return h, nil
}

type hidTransport struct {
	h             syscall.Handle
	input, output []byte
	key           string
	draining      bool
}

func (h *hidTransport) write(buf []byte, timeout time.Duration) error {
	if h.draining {
		return errDraining
	}
	if h.output != nil {
		copy(h.output, buf)
		buf = h.output
	}
	n, err := h.transfer(writeFile, buf, timeout)
	if err == nil && n != len(buf) {
		return fmt.Errorf("HID 短写：%d / %d", n, len(buf))
	}
	return err
}

func (h *hidTransport) read(buf []byte, timeout time.Duration) (int, error) {
	if h.draining {
		return 0, errDraining
	}
	if h.input != nil {
		n, err := h.transfer(readFile, h.input, timeout)
		if err != nil {
			return 0, err
		}
		if n == len(h.input) {
			return copy(buf, h.input), nil
		}
		copy(buf, h.input[:min(n, len(h.input))])
		return n, nil
	}
	return h.transfer(readFile, buf, timeout)
}

func (h *hidTransport) transfer(proc *syscall.LazyProc, buf []byte, timeout time.Duration) (n int, err error) {
	if timeout <= 0 {
		return 0, errTimeout
	}
	deadline := time.Now().Add(timeout)
	event, _, e := createEvent.Call(0, 1, 0, 0) // manual-reset event
	if event == 0 {
		return 0, winError("CreateEventW", e)
	}
	defer func() {
		if !h.draining {
			err = errors.Join(err, syscall.CloseHandle(syscall.Handle(event)))
		}
	}()
	ov := syscall.Overlapped{HEvent: syscall.Handle(event)}
	var pinned runtime.Pinner
	pinned.Pin(&ov)
	pinned.Pin(&buf[0])
	defer func() {
		if !h.draining {
			pinned.Unpin()
		}
	}()
	// The operation may outlive this call. Take the byte count from
	// GetOverlappedResult, not lpNumberOfBytesTransferred.
	r, _, e := proc.Call(uintptr(h.h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, uintptr(unsafe.Pointer(&ov)))
	if r == 0 && e != syscall.ERROR_IO_PENDING {
		return 0, winError(proc.Name, e)
	}
	status := uint32(syscall.WAIT_OBJECT_0)
	var waitErr, cancelErr error
	if r == 0 {
		remaining := max(time.Until(deadline), 0)
		status, waitErr = syscall.WaitForSingleObject(syscall.Handle(event), uint32((remaining+time.Millisecond-1)/time.Millisecond))
	}
	if status != syscall.WAIT_OBJECT_0 || waitErr != nil {
		if r, _, e := cancelIO.Call(uintptr(h.h), uintptr(unsafe.Pointer(&ov))); r == 0 && e != errNotFound {
			cancelErr = winError("CancelIoEx", e)
		}
		// Drivers usually acknowledge cancellation immediately. If not, hand
		// off ownership rather than holding the engine's I/O lock indefinitely.
		if ready, _ := syscall.WaitForSingleObject(syscall.Handle(event), 25); ready != syscall.WAIT_OBJECT_0 {
			h.draining = true
			pendingIO[h.key] = true
			go func(handle syscall.Handle, key string) {
				var count uint32
				overlappedResult.Call(uintptr(handle), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&count)), 1)
				pinned.Unpin()
				syscall.CloseHandle(syscall.Handle(event))
				syscall.CloseHandle(handle)
				busMu.Lock()
				delete(pendingIO, key)
				busMu.Unlock()
			}(h.h, h.key)
			// Not a capability timeout: no more transfers can use this handle.
			return 0, errors.Join(errDraining, cancelErr, waitErr)
		}
	}
	var count uint32
	// Even when cancellation fails or races completion, retire the pending I/O
	// before closing its event or allowing the Go buffers to move or disappear.
	r, _, e = overlappedResult.Call(uintptr(h.h), uintptr(unsafe.Pointer(&ov)), uintptr(unsafe.Pointer(&count)), 1)
	if waitErr != nil {
		err = winError("WaitForSingleObject", waitErr)
	} else if status == syscall.WAIT_TIMEOUT && (r != 0 || e == errOperationAborted) {
		err = errTimeout
	} else if status != syscall.WAIT_OBJECT_0 && status != syscall.WAIT_TIMEOUT {
		err = fmt.Errorf("WaitForSingleObject: unexpected result 0x%X", status)
	}
	if r == 0 && !(status == syscall.WAIT_TIMEOUT && e == errOperationAborted) {
		err = errors.Join(err, winError("GetOverlappedResult", e))
	}
	if cancelErr == nil {
		return int(count), err
	}
	// A cancellation failure is a transport error, not an unsupported command.
	if err == errTimeout {
		return int(count), cancelErr
	}
	return int(count), errors.Join(err, cancelErr)
}

func transact[T any](d DeviceInfo, fn func(protocol) (T, error)) (value T, err error) {
	busMu.Lock()
	defer busMu.Unlock()
	key := strings.ToLower(d.Path)
	if pendingIO[key] {
		return value, errDraining
	}
	h, err := openPath(d.Path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, syscall.FILE_FLAG_OVERLAPPED)
	if err != nil {
		return value, err
	}
	wire := &hidTransport{h: h, key: key}
	defer func() {
		if !wire.draining {
			err = errors.Join(err, syscall.CloseHandle(h))
		}
	}()
	time.Sleep(200 * time.Millisecond)
	actual, err := describeHandle(h, d.Path)
	if err != nil {
		return value, err
	}
	if !IsControlDevice(actual) || (d.PID != 0 && actual.PID != d.PID) {
		return value, errors.New("HID 接口不再匹配 GM01 接收器")
	}
	if actual.InputLen > reportSize {
		wire.input = make([]byte, actual.InputLen)
	}
	if actual.OutputLen > reportSize {
		wire.output = make([]byte, actual.OutputLen)
	}
	return fn(protocol{io: wire, sleep: time.Sleep, now: time.Now})
}

func Inspect(d DeviceInfo) (Snapshot, error) {
	return transact(d, protocol.inspect)
}

func ReadSettings(d DeviceInfo) (Settings, error) {
	return transact(d, func(p protocol) (Settings, error) {
		if err := p.online(); err != nil {
			return Settings{}, err
		}
		s, _, err := p.settings()
		return s, err
	})
}

func ReadBattery(d DeviceInfo) (*int, error) {
	return transact(d, func(p protocol) (*int, error) {
		if err := p.online(); err != nil {
			return nil, err
		}
		return p.battery()
	})
}

func ApplySettings(d DeviceInfo, s Settings) error {
	_, err := transact(d, func(p protocol) (struct{}, error) {
		return struct{}{}, p.apply(d, s)
	})
	return err
}
