package main

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	dwmapi = syscall.NewLazyDLL("dwmapi.dll")

	winSetDPIContext = user32.NewProc("SetProcessDpiAwarenessContext")
	winSetDPIAware   = user32.NewProc("SetProcessDPIAware")
	winSetWindowPos  = user32.NewProc("SetWindowPos")
	winDwmAttribute  = dwmapi.NewProc("DwmSetWindowAttribute")
	winBeginPaint    = user32.NewProc("BeginPaint")
	winEndPaint      = user32.NewProc("EndPaint")
	winDrawText      = user32.NewProc("DrawTextW")

	gdiCreateDIB  = gdi.NewProc("CreateDIBSection")
	gdiCreateDC   = gdi.NewProc("CreateCompatibleDC")
	gdiDeleteDC   = gdi.NewProc("DeleteDC")
	gdiSelect     = gdi.NewProc("SelectObject")
	gdiDelete     = gdi.NewProc("DeleteObject")
	gdiBitBlt     = gdi.NewProc("BitBlt")
	gdiFlush      = gdi.NewProc("GdiFlush")
	gdiCreateFont = gdi.NewProc("CreateFontW")
	gdiSetBkMode  = gdi.NewProc("SetBkMode")
	gdiTextColor  = gdi.NewProc("SetTextColor")
)

const (
	dpiAwarenessPerMonitorV2   = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	dtVCenter                  = 0x0004
	dtSingleLine               = 0x0020
	dtCalcRect                 = 0x0400
	dtNoPrefix                 = 0x0800
	dtEndEllipsis              = 0x8000
	dtModifyString             = 0x10000
	srcCopy                    = 0x00CC0020
	dwmaUseImmersiveDarkMode   = 20
	dwmaWindowCornerPreference = 33
	dwmaBorderColor            = 34
	dwmaCaptionColor           = 35
	dwmwcpRound                = 2
)

func enableModernDPI() {
	if winSetDPIContext.Find() == nil {
		if ok, _, _ := winSetDPIContext.Call(dpiAwarenessPerMonitorV2); ok != 0 {
			return
		}
	}
	if winSetDPIAware.Find() == nil {
		winSetDPIAware.Call()
	}
}

func applyDarkWindowChrome(hwnd uintptr, captionRGB, borderRGB uint32) {
	if winDwmAttribute.Find() != nil {
		return
	}
	for _, a := range [...]struct{ id, value uint32 }{
		{dwmaUseImmersiveDarkMode, 1},
		{dwmaWindowCornerPreference, dwmwcpRound},
		{dwmaBorderColor, uint32(rgb(int(borderRGB)))},
		{dwmaCaptionColor, uint32(rgb(int(captionRGB)))},
	} {
		winDwmAttribute.Call(hwnd, uintptr(a.id), uintptr(unsafe.Pointer(&a.value)), 4)
	}
}

type bitmapInfoHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

func bgraSize(w, h int) int {
	if w <= 0 || h <= 0 || w > int(^uint(0)>>1)/4/h {
		return 0
	}
	return w * h * 4
}

func createTopDownDIB(dc uintptr, w, h int) (uintptr, []byte, error) {
	n := bgraSize(w, h)
	if n == 0 || uint64(n) > uint64(^uint32(0)) {
		return 0, nil, syscall.EINVAL
	}
	bi := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32, SizeImage: uint32(n)}
	var pixels *byte
	bmp, _, err := gdiCreateDIB.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return 0, nil, err
	}
	if pixels == nil {
		gdiDelete.Call(bmp)
		return 0, nil, syscall.EINVAL
	}
	return bmp, unsafe.Slice(pixels, n), nil
}

// renderCanvas is owned by the UI thread. Its RGB channels are always the
// display colors; BI_RGB GDI operations need not preserve the fourth byte.
type renderCanvas struct {
	w, h            int
	dc, bmp, oldBmp uintptr
	bits            []byte
	gdiDirty        bool
}

func newMemoryCanvas(w, h int) *renderCanvas {
	if n := bgraSize(w, h); n != 0 {
		return &renderCanvas{w: w, h: h, bits: make([]byte, n)}
	}
	return nil
}

func (c *renderCanvas) ensure(refDC uintptr, w, h int) bool {
	if c.dc != 0 && c.w == w && c.h == h {
		return true
	}
	dc, _, _ := gdiCreateDC.Call(refDC)
	if dc == 0 {
		return false
	}
	bmp, bits, err := createTopDownDIB(dc, w, h)
	if err != nil {
		gdiDeleteDC.Call(dc)
		return false
	}
	old, _, _ := gdiSelect.Call(dc, bmp)
	if old == 0 || old == ^uintptr(0) {
		gdiDelete.Call(bmp)
		gdiDeleteDC.Call(dc)
		return false
	}
	c.destroy()
	*c = renderCanvas{w: w, h: h, dc: dc, bmp: bmp, oldBmp: old, bits: bits}
	return true
}

func (c *renderCanvas) destroy() {
	if c.dc != 0 {
		c.flushGDI()
		gdiSelect.Call(c.dc, c.oldBmp)
		gdiDeleteDC.Call(c.dc)
		gdiDelete.Call(c.bmp)
	}
	*c = renderCanvas{}
}

// blit copies the canvas origin to (x,y) in the destination DC.
func (c *renderCanvas) blit(dstDC uintptr, x, y, w, h int) {
	if c.dc == 0 || dstDC == 0 || w <= 0 || h <= 0 {
		return
	}
	gdiBitBlt.Call(dstDC, uintptr(x), uintptr(y), uintptr(min(w, c.w)), uintptr(min(h, c.h)), c.dc, 0, 0, srcCopy)
	// A batched read of the source must finish before the CPU can change it.
	c.gdiDirty = true
}

// Synchronize pending GDI access on the owner thread before the CPU touches bits.
func (c *renderCanvas) flushGDI() {
	if c.gdiDirty {
		syscall.SyscallN(gdiFlush.Addr())
		c.gdiDirty = false
	}
}

func (c *renderCanvas) blitPremulBGRA(dstX, dstY, sw, sh int, src []byte, opacity uint8) {
	n := bgraSize(sw, sh)
	if n == 0 || len(src) < n || opacity == 0 || dstX >= c.w || dstY >= c.h || dstX <= -sw || dstY <= -sh {
		return
	}
	x0, x1 := rasterClipExtent(dstX, sw, c.w)
	y0, y1 := rasterClipExtent(dstY, sh, c.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.flushGDI()
	rowBytes := (x1 - x0) * 4
	op := uint32(opacity)
	for y := y0; y < y1; y++ {
		si := ((y-dstY)*sw + x0 - dstX) * 4
		di := (y*c.w + x0) * 4
		s, d := src[si:si+rowBytes], c.bits[di:di+rowBytes]
		for i := 0; i < rowBytes; i += 4 {
			sp, dp := s[i:i+4], d[i:i+4]
			a := uint32(sp[3])
			if a == 0 {
				continue
			}
			if opacity == 255 {
				if a == 255 {
					copy(dp, sp)
					continue
				}
				inv := 255 - a
				for ch := range 3 {
					dp[ch] = sp[ch] + byte((uint32(dp[ch])*inv+127)/255)
				}
			} else {
				inv := 255*255 - a*op
				for ch := range 3 {
					dp[ch] = byte((uint32(sp[ch])*op*255 + uint32(dp[ch])*inv + 32512) / (255 * 255))
				}
			}
			dp[3] = 255
		}
	}
}

type fontKey struct {
	pixels, weight int
	mono           bool
}

type fontCache map[fontKey]uintptr

var (
	uiFontFace   = utf("Microsoft YaHei UI")
	monoFontFace = utf("Consolas")
)

func (f *fontCache) get(pixels, weight int, mono bool) uintptr {
	if pixels <= 0 || pixels > 1<<31-1 {
		return 0
	}
	key := fontKey{pixels, weight, mono}
	if handle := (*f)[key]; handle != 0 {
		return handle
	}
	face := uiFontFace
	if mono {
		face = monoFontFace
	}
	handle, _, _ := gdiCreateFont.Call(uintptr(-pixels), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face))) // CLEARTYPE_QUALITY
	if handle != 0 {
		if *f == nil {
			*f = make(fontCache)
		}
		(*f)[key] = handle
	}
	return handle
}

func (f *fontCache) destroy() {
	for _, handle := range *f {
		gdiDelete.Call(handle)
	}
	*f = nil
}

func (c *renderCanvas) drawText(fonts *fontCache, s string, x, y, w, h, pixels, weight int, color uint32, flags uintptr, mono bool) {
	if c.dc == 0 || fonts == nil || s == "" || w <= 0 || h <= 0 {
		return
	}
	// ClearType renders against the RGB already in the DIB. Leave pending
	// GDI work batched until the next software drawing operation needs bits.
	drawNativeText(c.dc, fonts.get(pixels, weight, mono), s, rect{int32(x), int32(y), int32(x + w), int32(y + h)}, color, flags)
	if flags&dtCalcRect == 0 {
		c.gdiDirty = true
	}
}

// With DT_CALCRECT, return the measured width without painting into the DIB.
func drawNativeText(dc, font uintptr, s string, area rect, color uint32, flags uintptr) int {
	if dc == 0 || s == "" {
		return 0
	}
	s = boundedNativeText(s)
	// Keep conversion on the stack even when a diagnostic or hardware error
	// supplies an unusually long UTF-8 string.
	var scratch [256]uint16
	text := scratch[:0]
	for _, r := range s {
		if r <= 0xffff {
			if r != 0 {
				text = append(text, uint16(r))
			}
		} else {
			hi, lo := utf16.EncodeRune(r)
			text = append(text, uint16(hi), uint16(lo))
		}
	}
	if len(text) == 0 {
		return 0
	}
	if font != 0 {
		old, _, _ := syscall.SyscallN(gdiSelect.Addr(), dc, font)
		if old != 0 && old != ^uintptr(0) {
			defer syscall.SyscallN(gdiSelect.Addr(), dc, old)
		}
	}
	drawText := winDrawText.Addr()
	// Do not let DrawTextW extend the buffer in either mode.
	flags = (flags &^ dtModifyString) | dtNoPrefix
	if flags&dtCalcRect != 0 {
		syscall.SyscallN(drawText, dc, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), uintptr(unsafe.Pointer(&area)), flags)
		return int(area.R - area.L)
	}
	oldMode, _, _ := syscall.SyscallN(gdiSetBkMode.Addr(), dc, 1) // TRANSPARENT
	oldColor, _, _ := syscall.SyscallN(gdiTextColor.Addr(), dc, rgb(int(color)))
	syscall.SyscallN(drawText, dc, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), uintptr(unsafe.Pointer(&area)), flags)
	if oldColor != 0xffffffff {
		syscall.SyscallN(gdiTextColor.Addr(), dc, oldColor)
	}
	if oldMode != 0 {
		syscall.SyscallN(gdiSetBkMode.Addr(), dc, oldMode)
	}
	return 0
}

// boundedNativeText returns a view of s that fits the fixed UTF-16 conversion
// buffer. It never allocates. The UI layout stores this view for model-derived
// notices, while the renderer keeps the same bound as a final safety net.
func boundedNativeText(s string) string {
	const maxUTF16Units = 255
	units := 0
	for offset, r := range s {
		n := 1
		if r > 0xffff {
			n = 2
		}
		if units+n > maxUTF16Units {
			return s[:offset]
		}
		units += n
	}
	return s
}
