package main

import (
	"bytes"
	"embed"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
	"math"
	"mousehub/internal/hub"
	"mousehub/internal/rapoo"
	"os"
	"path/filepath"
	"unsafe"
)

//go:embed assets/app.ico assets/mice/vaxee-*.png assets/mice/lamzu-*.png assets/mice/endgame-*.png
//go:embed assets/mice/moondrop-gm01.png
//go:embed assets/mice/rapoo-*.png
var embeddedAssets embed.FS

type rgbaBitmap struct {
	w, h int
	bgra []byte
}

type scaledMouseKey struct {
	asset string
	w, h  int
}

// Assets and the small size cache are owned by the UI thread.
var scaledMouseCache map[scaledMouseKey]*rgbaBitmap
var scaledMouseFIFO []scaledMouseKey

var (
	mouseBitmaps             = map[string]*rgbaBitmap{}
	logoIcon                 uintptr
	createIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
)

func loadPNGAsset(name string) (*rgbaBitmap, error) {
	f, err := embeddedAssets.Open("assets/mice/" + name + ".png")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	rgba := image.NewRGBA(b)
	// image.RGBA premultiplies on write. Swap channels without multiplying
	// by alpha a second time.
	draw.Draw(rgba, b, src, b.Min, draw.Src)
	px := rgba.Pix
	for i := 0; i < len(px); i += 4 {
		px[i], px[i+2] = px[i+2], px[i]
	}
	return &rgbaBitmap{w: b.Dx(), h: b.Dy(), bgra: px}, nil
}

func scaledMouseBitmap(key string, maxW, maxH int) (w, h int, bgra []byte, ok bool) {
	b := scaledMouseAsset(key, maxW, maxH)
	if b == nil {
		return 0, 0, nil, false
	}
	return b.w, b.h, b.bgra, true
}

func scaledMouseAsset(key string, maxW, maxH int) *rgbaBitmap {
	if key == "" || maxW <= 0 || maxH <= 0 {
		return nil
	}
	src := mouseBitmaps[key]
	if src == nil {
		var err error
		src, err = loadPNGAsset(key)
		if err != nil {
			return nil
		}
		mouseBitmaps[key] = src
	}
	if src.w <= 0 || src.h <= 0 {
		return nil
	}
	scale := min(float64(maxW)/float64(src.w), float64(maxH)/float64(src.h))
	w, h := max(1, int(math.Round(float64(src.w)*scale))), max(1, int(math.Round(float64(src.h)*scale)))
	if w == src.w && h == src.h {
		return src
	}
	k := scaledMouseKey{key, w, h}
	if b := scaledMouseCache[k]; b != nil {
		return b
	}
	px := scalePremulBGRA(src.bgra, src.w, src.h, w, h)
	if px == nil {
		return nil
	}
	if scaledMouseCache == nil {
		scaledMouseCache = make(map[scaledMouseKey]*rgbaBitmap)
	}
	if len(scaledMouseCache) >= 8 {
		old := scaledMouseFIFO[0]
		scaledMouseFIFO = scaledMouseFIFO[1:]
		delete(scaledMouseCache, old)
	}
	b := &rgbaBitmap{w: w, h: h, bgra: px}
	scaledMouseCache[k] = b
	scaledMouseFIFO = append(scaledMouseFIFO, k)
	return b
}

func releaseScaledMouseCache() {
	scaledMouseCache = nil
	scaledMouseFIFO = nil
}

// scalePremulBGRA resamples premultiplied channels together. Downsampling
// integrates each destination footprint; upsampling interpolates pixel centers.
func scalePremulBGRA(src []byte, sw, sh, dw, dh int) []byte {
	sn, dn := bgraSize(sw, sh), bgraSize(dw, dh)
	if sn == 0 || dn == 0 || len(src) < sn {
		return nil
	}
	if sw == dw && sh == dh {
		return bytes.Clone(src[:sn])
	}
	dst := make([]byte, dn)
	switch {
	case sw == dw:
		resampleBGRAVertical(dst, src, dh, sh, sw, 0.5)
	case sh == dh:
		resampleBGRAHorizontal(dst, src, dw, sw, sh, 0.5)
	case float64(dw)*float64(sh) <= float64(sw)*float64(dh):
		// Filter the axis giving the smaller intermediate first. Store
		// fractional channel values so they round to bytes only at the end.
		tmp := make([]float32, bgraSize(dw, sh))
		resampleBGRAHorizontal(tmp, src, dw, sw, sh, 0)
		resampleBGRAVertical(dst, tmp, dh, sh, dw, 0.5)
	default:
		tmp := make([]float32, bgraSize(sw, dh))
		resampleBGRAVertical(tmp, src, dh, sh, sw, 0)
		resampleBGRAHorizontal(dst, tmp, dw, sw, dh, 0.5)
	}
	return dst
}

type bgraSample interface{ byte | float32 }

type resampleWindow struct {
	left, right, inv float64
	first, last      int
}

func bgraWindow(i, dn, sn int, ratio float64) resampleWindow {
	var lo, hi float64
	if dn < sn {
		lo, hi = float64(i)*ratio, min(float64(i+1)*ratio, float64(sn))
	} else {
		// A one-pixel integration window is equivalent to bilinear weights.
		lo = max(0, min((float64(i)+0.5)*ratio-0.5, float64(sn-1)))
		hi = lo + 1
	}
	first, last := int(lo), int(math.Ceil(hi))-1
	return resampleWindow{float64(first+1) - lo, hi - float64(last), 1 / (hi - lo), first, last}
}

func resampleBGRAPixel[D, S bgraSample](dst []D, src []S, step int, w resampleWindow, bias float64) {
	p := w.first * step
	pix := src[p : p+4]
	if w.first == w.last {
		for k := range 4 {
			dst[k] = D(float64(pix[k]) + bias)
		}
		return
	}
	var sum [4]float64
	for k := range sum {
		sum[k] = float64(pix[k]) * w.left
	}
	for j := w.first + 1; j < w.last; j++ {
		p = j * step
		pix = src[p : p+4]
		for k := range sum {
			sum[k] += float64(pix[k])
		}
	}
	p = w.last * step
	pix = src[p : p+4]
	for k, v := range sum {
		dst[k] = D((v+float64(pix[k])*w.right)*w.inv + bias)
	}
}

func resampleBGRAHorizontal[D, S bgraSample](dst []D, src []S, dw, sw, h int, bias float64) {
	ratio := float64(sw) / float64(dw)
	ds, ss := dw*4, sw*4
	// Cache a strip of weights on the stack, then walk each row contiguously
	// instead of crossing all rows at each column.
	var windows [64]resampleWindow
	for x := 0; x < dw; x += len(windows) {
		strip := windows[:min(len(windows), dw-x)]
		for i := range strip {
			strip[i] = bgraWindow(x+i, dw, sw, ratio)
		}
		for y := range h {
			row := src[y*ss : (y+1)*ss]
			out := dst[y*ds+x*4 : y*ds+(x+len(strip))*4]
			for i, w := range strip {
				resampleBGRAPixel(out[i*4:i*4+4], row, 4, w, bias)
			}
		}
	}
}

func resampleBGRAVertical[D, S bgraSample](dst []D, src []S, dh, sh, w int, bias float64) {
	ratio := float64(sh) / float64(dh)
	stride := w * 4
	for y := range dh {
		window := bgraWindow(y, dh, sh, ratio)
		out := dst[y*stride : (y+1)*stride]
		for x := range w {
			resampleBGRAPixel(out[x*4:x*4+4], src[x*4:], stride, window, bias)
		}
	}
}

func loadAppIcon() {
	raw, err := embeddedAssets.ReadFile("assets/app.ico")
	if err != nil {
		return
	}
	if image := firstIconImage(raw); image != nil {
		logoIcon, _, _ = createIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&image[0])), uintptr(len(image)), 1, 0x00030000, 0, 0, 0x00000040,
		)
		if logoIcon != 0 {
			return
		}
	}
	// Keep the file fallback for older Windows builds or icon encodings that
	// CreateIconFromResourceEx cannot decode.
	dir := os.TempDir()
	path := filepath.Join(dir, "MouseHub-app.ico")
	if old, err := os.ReadFile(path); err != nil || !bytes.Equal(old, raw) {
		_ = os.WriteFile(path, raw, 0600)
	}
	h, _, _ := user32.NewProc("LoadImageW").Call(0, uintptr(unsafe.Pointer(utf(path))), 1, 0, 0, 0x00000010)
	logoIcon = h
}

func firstIconImage(raw []byte) []byte {
	if len(raw) < 22 || binary.LittleEndian.Uint16(raw[0:2]) != 0 || binary.LittleEndian.Uint16(raw[2:4]) != 1 {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if count <= 0 || len(raw) < 6+count*16 {
		return nil
	}
	best, bestArea := []byte(nil), -1
	for i := 0; i < count; i++ {
		entry := raw[6+i*16 : 22+i*16]
		size := int(binary.LittleEndian.Uint32(entry[8:12]))
		offset := int(binary.LittleEndian.Uint32(entry[12:16]))
		width, height := int(entry[0]), int(entry[1])
		if width == 0 {
			width = 256
		}
		if height == 0 {
			height = 256
		}
		area := width * height
		if size <= 0 || offset < 0 || offset > len(raw)-size || area <= bestArea {
			continue
		}
		best, bestArea = raw[offset:offset+size], area
	}
	return best
}

func releaseMouseImages() {
	releaseScaledMouseCache()
	mouseBitmaps = map[string]*rgbaBitmap{}
}

func releaseEmbeddedAssets() {
	releaseMouseImages()
	if logoIcon != 0 {
		user32.NewProc("DestroyIcon").Call(logoIcon)
		logoIcon = 0
	}
}

func mouseAssetKey(d *hub.Device) string {
	if d != nil && d.Brand == "moondrop" && deviceOnline(d) {
		return "moondrop-gm01"
	}
	if d == nil || d.IdentityStatus == hub.IdentityCached || d.IdentityStatus == hub.IdentityUnavailable || d.IdentityStatus == hub.IdentityDisconnected {
		return ""
	}
	if d.Brand == "lamzu" {
		if d.MouseModel == "LAMZU INCA" {
			return "lamzu-inca"
		}
		return ""
	}
	if d.Brand == "endgame" && d.MouseModel == "OP1w 4K v2" {
		return "endgame-op1w4kv2"
	}
	if d.Brand == "rapoo" {
		switch d.MousePID {
		case rapoo.PID:
			return "rapoo-vt3s"
		case rapoo.PIDVT2RT:
			return "rapoo-vt2rt"
		}
	}
	if d.Brand != "vaxee" {
		return ""
	}
	switch d.MousePID {
	case 0x1010:
		return "vaxee-e1"
	case 0x1011:
		return "vaxee-np01sv2"
	}
	return ""
}
