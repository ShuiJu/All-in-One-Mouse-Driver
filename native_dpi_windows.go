package main

import (
	"errors"
	"fmt"
	"unsafe"
)

const (
	defaultDPI     = 96
	logPixelsX     = 88
	spiGetWorkArea = 0x0030
	smCXScreen     = 0
	smCYScreen     = 1
	startupMargin  = 40 // Physical pixels on each side of the outer window.
)

var (
	winSystemDPI        = user32.NewProc("GetDpiForSystem")
	gdiGetDeviceCaps    = gdi.NewProc("GetDeviceCaps")
	winSystemParameters = user32.NewProc("SystemParametersInfoW")
	winGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	winAdjustRectForDPI = user32.NewProc("AdjustWindowRectExForDpi")
	winAdjustWindowRect = user32.NewProc("AdjustWindowRectEx")
)

// Startup uses the primary monitor, whose DPI is the system DPI.
func systemDPI() int32 {
	if winSystemDPI.Find() == nil {
		if dpi, _, _ := winSystemDPI.Call(); dpi != 0 {
			return int32(dpi)
		}
	}
	// Older Windows exposes the system DPI through the screen DC.
	if dc, _, _ := winGetDC.Call(0); dc != 0 {
		dpi, _, _ := gdiGetDeviceCaps.Call(dc, logPixelsX)
		winReleaseDC.Call(0, dc)
		if dpi != 0 {
			return int32(dpi)
		}
	}
	return defaultDPI
}

func primaryWorkArea() rect {
	var work rect
	if ok, _, _ := winSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		return work
	}
	w, _, _ := winGetSystemMetrics.Call(smCXScreen)
	h, _, _ := winGetSystemMetrics.Call(smCYScreen)
	return rect{R: int32(w), B: int32(h)}
}

func startupWindowBounds(style uintptr) (rect, error) {
	dpi := systemDPI()
	frame, err := startupWindowFrame(style, dpi)
	if err != nil {
		return rect{}, err
	}
	bounds, ok := fitStartupWindow(primaryWorkArea(), frame, dpi)
	if !ok {
		return rect{}, errors.New("primary work area is too small for the window frame")
	}
	return bounds, nil
}

// Adjust an empty client rect to get the frame overhead independent of client
// size. At startup the window has neither a menu bar nor an extended style.
func startupWindowFrame(style uintptr, dpi int32) (rect, error) {
	var frame rect
	if winAdjustRectForDPI.Find() == nil {
		if ok, _, _ := winAdjustRectForDPI.Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0, uintptr(dpi)); ok != 0 {
			return frame, nil
		}
	}
	frame = rect{}
	if ok, _, err := winAdjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0); ok == 0 {
		return rect{}, fmt.Errorf("adjust window rectangle: %w", err)
	}
	return frame, nil
}

func fitStartupWindow(work, frame rect, dpi int32) (rect, bool) {
	const aspectW, aspectH = 16, 10
	workW, workH := work.R-work.L, work.B-work.T
	frameW, frameH := frame.R-frame.L, frame.B-frame.T
	availableW, availableH := workW-frameW, workH-frameH
	if availableW < aspectW || availableH < aspectH {
		return rect{}, false
	}

	// Scale and clip in 16×10 pixel units, not separate dimensions, to keep
	// the 1280×800 client aspect ratio exact even in a clipped work area.
	target := (uiWidth/aspectW*dpi + defaultDPI/2) / defaultDPI
	limit := min((availableW-2*startupMargin)/aspectW, (availableH-2*startupMargin)/aspectH)
	units := min(target, max(1, limit)) // Reduce margins only if one unit cannot otherwise fit.
	width, height := units*aspectW+frameW, units*aspectH+frameH
	x, y := work.L+(workW-width)/2, work.T+(workH-height)/2
	return rect{x, y, x + width, y + height}, true
}
