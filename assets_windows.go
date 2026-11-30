package main

import (
	"bytes"
	"embed"
	"image"
	"image/draw"
	"image/png"
	"math"
	"mousehub/internal/hub"
	"os"
	"path/filepath"
	"unsafe"
)

//go:embed assets/app.ico assets/mice/*.png
var embeddedAssets embed.FS

type rgbaBitmap struct {
	w, h   int
	handle uintptr
	bgra   []byte
}

type scaledMouseKey struct {
	asset string
	w, h  int
}

// Assets and the small size cache are owned by the UI thread.
var scaledMouseCache map[scaledMouseKey]*rgbaBitmap

var (
	mouseBitmaps = map[string]*rgbaBitmap{}
	logoIcon     uintptr
)

func loadPNGAsset(name string) (*rgbaBitmap, error) {
	raw, err := embeddedAssets.ReadFile("assets/mice/" + name + ".png")
	if err != nil {
		return nil, err
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	hbmp, px, err := createTopDownDIB(0, w, h)
	if err != nil {
		return nil, err
	}
	// Draw into the DIB's storage directly; image.RGBA premultiplies on write.
	rgba := image.RGBA{Pix: px, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	draw.Draw(&rgba, rgba.Rect, src, b.Min, draw.Src)
	// Convert RGBA to BGRA without multiplying by alpha again.
	for i := 0; i < len(px); i += 4 {
		px[i], px[i+2] = px[i+2], px[i]
	}
	return &rgbaBitmap{w: w, h: h, handle: hbmp, bgra: px}, nil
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
	if len(scaledMouseCache) >= 8 {
		releaseScaledMouseCache()
	}
	if scaledMouseCache == nil {
		scaledMouseCache = make(map[scaledMouseKey]*rgbaBitmap)
	}
	b := &rgbaBitmap{w: w, h: h, bgra: px}
	scaledMouseCache[k] = b
	return b
}

func releaseScaledMouseCache() {
	for _, b := range scaledMouseCache {
		if b.handle != 0 {
			gdiDelete.Call(b.handle)
		}
	}
	scaledMouseCache = nil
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
		resampleBGRA(dst, src, dh, sh, dw, dw, 1, sw, 1, 0.5)
	case sh == dh:
		resampleBGRA(dst, src, dw, sw, dh, 1, dw, 1, sw, 0.5)
	case float64(dw)*float64(sh) <= float64(sw)*float64(dh):
		// Filter the axis giving the smaller intermediate first; round only at the end.
		tmp := make([]float64, bgraSize(dw, sh))
		resampleBGRA(tmp, src, dw, sw, sh, 1, dw, 1, sw, 0)
		resampleBGRA(dst, tmp, dh, sh, dw, dw, 1, dw, 1, 0.5)
	default:
		tmp := make([]float64, bgraSize(sw, dh))
		resampleBGRA(tmp, src, dh, sh, sw, sw, 1, sw, 1, 0)
		resampleBGRA(dst, tmp, dw, sw, dh, 1, dw, 1, sw, 0.5)
	}
	return dst
}

type bgraSample interface{ byte | float64 }

// Strides are in pixels, along and between lines on the filtered axis.
func resampleBGRA[D, S bgraSample](dst []D, src []S, dn, sn, lines, dStep, dLine, sStep, sLine int, bias float64) {
	ratio := float64(sn) / float64(dn)
	for i := range dn {
		var lo, hi float64
		if dn < sn {
			lo, hi = float64(i)*ratio, min(float64(i+1)*ratio, float64(sn))
		} else {
			// A one-pixel integration window is equivalent to bilinear weights.
			lo = max(0, min((float64(i)+0.5)*ratio-0.5, float64(sn-1)))
			hi = lo + 1
		}
		first, end := int(lo), int(math.Ceil(hi))
		inv := 1 / (hi - lo)
		for line := range lines {
			var sum [4]float64
			for j := first; j < end; j++ {
				weight := min(hi, float64(j+1)) - max(lo, float64(j))
				p := (j*sStep + line*sLine) * 4
				pix := src[p : p+4]
				for k := range sum {
					sum[k] += float64(pix[k]) * weight
				}
			}
			p := (i*dStep + line*dLine) * 4
			pix := dst[p : p+4]
			for k, v := range sum {
				pix[k] = D(v*inv + bias)
			}
		}
	}
}

func loadAppIcon() {
	raw, err := embeddedAssets.ReadFile("assets/app.ico")
	if err != nil {
		return
	}
	dir := os.TempDir()
	path := filepath.Join(dir, "MouseHub-app.ico")
	if old, err := os.ReadFile(path); err != nil || !bytes.Equal(old, raw) {
		_ = os.WriteFile(path, raw, 0600)
	}
	h, _, _ := user32.NewProc("LoadImageW").Call(0, uintptr(unsafe.Pointer(utf(path))), 1, 0, 0, 0x00000010)
	logoIcon = h
}

func releaseMouseImages() {
	releaseScaledMouseCache()
	for _, b := range mouseBitmaps {
		if b != nil && b.handle != 0 {
			gdiDelete.Call(b.handle)
		}
	}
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
