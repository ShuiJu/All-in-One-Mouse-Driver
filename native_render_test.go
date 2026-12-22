//go:build windows

package main

import (
	"bytes"
	"testing"
	"time"
)

// grayBGRA keeps the color channels equal so resampling weights are easy to
// verify by hand. Separate fixtures exercise channel order and alpha.
func grayBGRA(values ...byte) []byte {
	pixels := make([]byte, 0, 4*len(values))
	for _, v := range values {
		pixels = append(pixels, v, v, v, 255)
	}
	return pixels
}

func TestScalePremulBGRA(t *testing.T) {
	premul := []byte{0, 0, 0, 0, 12, 48, 96, 128}
	for _, tt := range []struct {
		name           string
		sw, sh, dw, dh int
		src, want      []byte
	}{
		{"identity", 2, 1, 2, 1, premul, premul},
		{"area both axes", 4, 2, 2, 1,
			grayBGRA(0, 20, 160, 180, 40, 60, 200, 220), grayBGRA(30, 190)},
		{"round only after both axes", 2, 2, 1, 1, grayBGRA(0, 1, 0, 0), grayBGRA(0)},
		{"fractional area", 3, 1, 2, 1, grayBGRA(0, 120, 240), grayBGRA(40, 200)},
		{"round fractional intermediates at clamped edges", 2, 2, 3, 1,
			grayBGRA(0, 0, 1, 1), grayBGRA(1, 1, 1)},
		{"bilinear and edge clamp", 2, 2, 4, 4,
			grayBGRA(0, 80, 160, 240), grayBGRA(0, 20, 60, 80, 40, 60, 100, 120, 120, 140, 180, 200, 160, 180, 220, 240)},
		{"shrink x expand y", 3, 2, 2, 4,
			grayBGRA(0, 60, 120, 120, 180, 240), grayBGRA(20, 100, 50, 130, 110, 190, 140, 220)},
		{"expand x shrink y", 2, 3, 4, 2,
			grayBGRA(0, 120, 60, 180, 120, 240), grayBGRA(20, 50, 110, 140, 100, 130, 190, 220)},
		{"single pixel broadcast", 1, 1, 3, 2, premul[4:], bytes.Repeat(premul[4:], 6)},
		{"premul expansion", 2, 1, 4, 1, premul,
			[]byte{0, 0, 0, 0, 3, 12, 24, 32, 9, 36, 72, 96, 12, 48, 96, 128}},
		{"premul reduction", 2, 1, 1, 1, premul, []byte{6, 24, 48, 64}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := bytes.Clone(tt.src)
			got := scalePremulBGRA(tt.src, tt.sw, tt.sh, tt.dw, tt.dh)
			if len(got) != tt.dw*tt.dh*4 {
				t.Fatalf("got %d bytes, want %d for %dx%d BGRA", len(got), tt.dw*tt.dh*4, tt.dw, tt.dh)
			}
			if !bytes.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			if !bytes.Equal(tt.src, before) {
				t.Error("scaler modified its source")
			}
		})
	}
}

func TestScalePremulBGRAAcrossHorizontalStrips(t *testing.T) {
	// Height is filtered first. The 130-pixel horizontal pass crosses two
	// strip boundaries, including one between interpolated samples.
	const dw, dh = 130, 3
	src := []byte{0, 0, 0, 0, 20, 48, 90, 120, 12, 60, 70, 100, 42, 24, 80, 130}
	got := scalePremulBGRA(src, 2, 2, dw, dh)
	for y := range dh {
		for x := range dw {
			wx := max(0, min(65, x-32))
			for k := range 4 {
				left := (2-y)*int(src[k]) + y*int(src[8+k])
				right := (2-y)*int(src[4+k]) + y*int(src[12+k])
				want := byte((left*(65-wx) + right*wx + 65) / 130)
				if v := got[(y*dw+x)*4+k]; v != want {
					t.Fatalf("pixel (%d,%d) channel %d = %d, want %d", x, y, k, v, want)
				}
			}
		}
	}
}

func TestScalePremulBGRAInvalid(t *testing.T) {
	large := int(^uint(0)>>1)/2 + 1
	for _, tt := range []struct {
		name           string
		sw, sh, dw, dh int
		src            []byte
	}{
		{"nil source", 1, 1, 1, 1, nil},
		{"short source", 2, 1, 1, 1, make([]byte, 7)},
		{"zero source width", 0, 1, 1, 1, make([]byte, 4)},
		{"negative source height", 1, -1, 1, 1, make([]byte, 4)},
		{"negative destination width", 1, 1, -1, 1, make([]byte, 4)},
		{"zero destination height", 1, 1, 1, 0, make([]byte, 4)},
		{"overflowing source", large, 2, 1, 1, make([]byte, 4)},
		{"overflowing destination", 1, 1, large, 2, make([]byte, 4)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := scalePremulBGRA(tt.src, tt.sw, tt.sh, tt.dw, tt.dh); got != nil {
				t.Errorf("got %d bytes, want nil", len(got))
			}
		})
	}
}

type renderPixel [4]byte

func pixelAt(c *renderCanvas, x, y int) renderPixel {
	i := 4 * (y*c.w + x)
	return renderPixel(c.bits[i : i+4])
}

func requireRenderPixel(t *testing.T, c *renderCanvas, x, y int, want renderPixel) {
	t.Helper()
	if got := pixelAt(c, x, y); got != want {
		t.Errorf("pixel (%d,%d) BGRA = %v, want %v", x, y, got, want)
	}
}

func TestMemoryCanvasClearAndFillRect(t *testing.T) {
	for _, size := range [][2]int{{0, 2}, {2, 0}, {-1, 2}, {2, -1}} {
		if newMemoryCanvas(size[0], size[1]) != nil {
			t.Errorf("non-positive dimensions %v did not return nil", size)
		}
	}
	c := newMemoryCanvas(5, 4)
	if c == nil || c.w != 5 || c.h != 4 || len(c.bits) != 5*4*4 {
		t.Fatal("expected a tightly packed 5x4 BGRA canvas")
	}
	bg := renderPixel{0x56, 0x34, 0x12, 255}
	c.clear(0x123456)
	for y := range c.h {
		for x := range c.w {
			requireRenderPixel(t, c, x, y, bg)
		}
	}
	c.fillRect(-2, 1, 4, 2, 0x90aaee, 128)
	c.fillRect(4, -2, 3, 3, 0x204060, 255)
	c.fillRect(0, 0, c.w, c.h, 0xffffff, 0)
	c.fillRect(c.w, 0, 4, 4, 0xffffff, 255)
	c.fillRect(0, 0, 0, 4, 0xffffff, 255)
	for y := range c.h {
		for x := range c.w {
			want := bg
			switch {
			case x < 2 && (y == 1 || y == 2):
				want = renderPixel{0xa2, 0x6f, 0x51, 255}
			case x == 4 && y == 0:
				want = renderPixel{0x60, 0x40, 0x20, 255}
			}
			requireRenderPixel(t, c, x, y, want)
		}
	}
}

func TestTranslucentSpanPreservesPixelChannels(t *testing.T) {
	c := newMemoryCanvas(3, 1)
	for i, color := range []uint32{0x123456, 0xf0c0a0, 0x020406} {
		c.fillRect(i, 0, 1, 1, color, 255)
	}
	c.fillRect(0, 0, 3, 1, 0x90aaee, 128)
	requireRenderPixel(t, c, 0, 0, renderPixel{0xa2, 0x6f, 0x51, 255})
	requireRenderPixel(t, c, 1, 0, renderPixel{0xc7, 0xb5, 0xc0, 255})
	requireRenderPixel(t, c, 2, 0, renderPixel{0x7a, 0x57, 0x49, 255})
}

func TestBlitPremulBGRA(t *testing.T) {
	c := newMemoryCanvas(3, 2)
	bg := renderPixel{201, 91, 50, 255}
	c.clear(0x325bc9)
	// Clipping left/top must preserve the source row stride and origin. Only
	// the bottom right 2x2 block survives; its pixels have distinct values.
	src := []byte{
		8, 12, 15, 255, 9, 13, 16, 255, 10, 14, 17, 255,
		11, 15, 18, 255, 18, 42, 77, 119, 0, 0, 0, 0,
		12, 16, 19, 255, 255, 0, 0, 255, 0, 255, 0, 255,
	}
	before := bytes.Clone(src)
	c.blitPremulBGRA(-1, -1, 3, 3, src, 173)
	// Round the combined value (src*173*255 + dst*(255*255 - srcA*173))
	// / (255*255) only once. Rounding src or effective alpha early produces
	// different bytes for this input.
	requireRenderPixel(t, c, 0, 0, renderPixel{150, 91, 86, 255})
	requireRenderPixel(t, c, 1, 0, bg)
	requireRenderPixel(t, c, 0, 1, renderPixel{238, 29, 16, 255})
	requireRenderPixel(t, c, 1, 1, renderPixel{65, 202, 16, 255})
	requireRenderPixel(t, c, 2, 0, bg)
	requireRenderPixel(t, c, 2, 1, bg)
	if !bytes.Equal(src, before) {
		t.Error("blit modified its source")
	}

	// Full opacity uses a separate fast path but still blends source alpha.
	c.blitPremulBGRA(2, 0, 1, 1, src[16:20], 255)
	requireRenderPixel(t, c, 2, 0, renderPixel{125, 91, 104, 255})

	// Right/bottom clipping visits only the first source pixel.
	c.blitPremulBGRA(2, 1, 3, 3, src, 255)
	requireRenderPixel(t, c, 2, 1, renderPixel{8, 12, 15, 255})
	requireRenderPixel(t, c, 1, 1, renderPixel{65, 202, 16, 255})
	requireRenderPixel(t, c, 2, 0, renderPixel{125, 91, 104, 255})
	after := bytes.Clone(c.bits)
	for _, tt := range []struct {
		name       string
		x, y, w, h int
		src        []byte
		opacity    uint8
	}{
		{"zero opacity", 0, 0, 3, 3, src, 0},
		// Clip to one pixel that differs from src[0]: the full source size
		// must still be validated before the blit writes even that pixel.
		{"short source", 2, -2, 3, 3, src[:len(src)-1], 255},
		{"off canvas", 3, 2, 3, 3, src, 255},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c.blitPremulBGRA(tt.x, tt.y, tt.w, tt.h, tt.src, tt.opacity)
			if !bytes.Equal(c.bits, after) {
				t.Error("blit unexpectedly changed destination pixels")
			}
		})
	}
}

func TestCanvasRoundedSurfaces(t *testing.T) {
	black := renderPixel{0, 0, 0, 255}
	white := renderPixel{255, 255, 255, 255}
	for _, tt := range []struct {
		name string
		draw func(*renderCanvas)
		body renderPixel
		rim  renderPixel
	}{
		{"fill", func(c *renderCanvas) { c.fillRoundRect(5, 4, 38, 30, 9, 0xffffff, 255) }, white, white},
		{"stroke", func(c *renderCanvas) { c.strokeRoundRect(5, 4, 38, 30, 9, 3, 0xffffff, 255) }, black, white},
		{"fill and stroke", func(c *renderCanvas) { c.fillStrokeRoundRect(5, 4, 38, 30, 9, 0x2060a0, 0xffffff) }, renderPixel{160, 96, 32, 255}, white},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newMemoryCanvas(48, 40)
			c.clear(0)
			tt.draw(c)
			requireRenderPixel(t, c, 24, 19, tt.body)
			requireRenderPixel(t, c, 24, 4, tt.rim)
			requireRenderPixel(t, c, 24, 33, tt.rim)
			requireRenderPixel(t, c, 5, 4, black)
			requireRenderPixel(t, c, 24, 3, black)
			if tt.name == "stroke" {
				requireRenderPixel(t, c, 24, 10, black)
			}
			if tt.name == "fill and stroke" {
				partial := false
				for y := 4; y < 13; y++ {
					for x := 5; x < 14; x++ {
						if p := pixelAt(c, x, y); p[0] == p[2] && p[2] > 0 && p[2] < 255 && p[3] == 255 {
							partial = true
						}
					}
				}
				if !partial {
					t.Error("filled outline lacks a partially covered corner")
				}
				crop := newMemoryCanvas(27, 20)
				crop.clear(0)
				crop.fillStrokeRoundRect(-3, -3, 38, 30, 9, 0x2060a0, 0xffffff)
				requireRenderCrop(t, c, crop, 8, 7)
			}
		})
	}

	t.Run("gradient", func(t *testing.T) {
		c := newMemoryCanvas(48, 40)
		c.clear(0)
		c.fillGradRoundRect(5, 4, 38, 30, 9, 0xff0000, 0x0000ff, 153)
		top, mid, bottom := pixelAt(c, 24, 5), pixelAt(c, 24, 19), pixelAt(c, 24, 32)
		if !(top[2] > mid[2] && mid[2] > bottom[2] && top[0] < mid[0] && mid[0] < bottom[0]) {
			t.Errorf("expected red-to-blue vertical gradient, got top %v, mid %v, bottom %v", top, mid, bottom)
		}
		for _, p := range []renderPixel{top, mid, bottom} {
			if total := int(p[0]) + int(p[2]); total < 152 || total > 154 || p[1] != 0 || p[3] != 255 {
				t.Errorf("gradient ignored color or alpha: %v", p)
			}
		}
		requireRenderPixel(t, c, 5, 4, black)
		requireRenderPixel(t, c, 24, 19, pixelAt(c, 16, 19))
	})

	t.Run("top highlight", func(t *testing.T) {
		c := newMemoryCanvas(48, 40)
		c.clear(0)
		c.drawTopHighlight(5, 4, 38, 9, 0xffffff, 190)
		if pixelAt(c, 24, 4) == black && pixelAt(c, 24, 5) == black && pixelAt(c, 24, 6) == black {
			t.Error("top highlight missed the center of the upper rim")
		}
		requireRenderPixel(t, c, 5, 4, black)
		for y := 16; y < c.h; y++ {
			for x := range c.w {
				if pixelAt(c, x, y) != black {
					t.Fatalf("top highlight reached below the upper rim at (%d,%d)", x, y)
				}
			}
		}
	})
}

func TestCanvasCirclesAndLine(t *testing.T) {
	black := renderPixel{0, 0, 0, 255}
	white := renderPixel{255, 255, 255, 255}
	c := newMemoryCanvas(48, 40)
	c.clear(0)
	c.fillCircle(22.5, 18.5, 10.75, 0xffffff, 255)
	requireRenderPixel(t, c, 22, 18, white)
	requireRenderPixel(t, c, 13, 18, white)
	requireRenderPixel(t, c, 13, 9, black)
	if edge := pixelAt(c, 33, 18)[0]; edge == 0 || edge == 255 {
		t.Errorf("subpixel circle edge has coverage %d, want partial coverage", edge)
	}

	c.clear(0)
	c.strokeCircle(22.5, 18.5, 10.75, 3, 0xffffff, 255)
	requireRenderPixel(t, c, 22, 18, black)
	left, right := pixelAt(c, 12, 18)[0], pixelAt(c, 32, 18)[0]
	if left == 0 || right == 0 || left != right {
		t.Errorf("ring must cover symmetric rim pixels (left %d, right %d)", left, right)
	}
	requireRenderPixel(t, c, 13, 9, black)

	c.clear(0)
	c.drawLineAA(6.5, 5.5, 34.5, 33.5, 2.5, 0xffffff, 255)
	for _, xy := range [][2]int{{6, 5}, {16, 15}, {28, 27}, {34, 33}} {
		requireRenderPixel(t, c, xy[0], xy[1], white)
	}
	if edge := pixelAt(c, 20, 17)[0]; edge == 0 || edge == 255 {
		t.Errorf("diagonal line edge has coverage %d, want partial coverage", edge)
	}
	if a, b := pixelAt(c, 20, 17), pixelAt(c, 18, 19); a != b {
		t.Errorf("diagonal coverage differs across the centerline: %v vs %v", a, b)
	}
	requireRenderPixel(t, c, 20, 10, black)
	requireRenderPixel(t, c, 40, 38, black)
}

func TestCanvasSoftEffects(t *testing.T) {
	c := newMemoryCanvas(64, 56)
	c.clear(0)
	c.drawRadialGlow(32.5, 26.5, 16, 8, 0xffffff, 120)
	center := pixelAt(c, 32, 26)[0]
	inner := pixelAt(c, 36, 26)[0]
	outer := pixelAt(c, 40, 26)[0]
	if center != 120 || !(center > inner && inner > outer && outer > 0) {
		t.Errorf("glow must peak at center and decay toward edge: %d, %d, %d", center, inner, outer)
	}
	requireRenderPixel(t, c, 24, 26, pixelAt(c, 40, 26))
	requireRenderPixel(t, c, 32, 30, pixelAt(c, 40, 26)) // Equal normalized distance on the short axis.
	requireRenderPixel(t, c, 32, 37, renderPixel{0, 0, 0, 255})
	requireRenderPixel(t, c, 53, 26, renderPixel{0, 0, 0, 255})

	c.clear(0xffffff)
	c.drawSoftShadow(12, 12, 38, 22, 6, 8, 0, 110)
	core := pixelAt(c, 31, 23)[0]
	near := pixelAt(c, 31, 35)[0]
	far := pixelAt(c, 31, 39)[0]
	if core < 145 || !(core < near && near < far && far <= 255) {
		t.Errorf("shadow must darken most within shape and fade outward: %d, %d, %d", core, near, far)
	}
	requireRenderPixel(t, c, 31, 48, renderPixel{255, 255, 255, 255})
	shifted := newMemoryCanvas(c.w, c.h)
	shifted.clear(0xffffff)
	shifted.drawSoftShadow(12, 12, 38, 22, 6, 8, 5, 110)
	for y := 5; y < c.h; y++ {
		for x := range c.w {
			if got, want := pixelAt(shifted, x, y), pixelAt(c, x, y-5); got != want {
				t.Fatalf("shadow offset at (%d,%d): got %v, want %v", x, y, got, want)
			}
		}
	}
}

// Compare against a translated crop, rather than assume whether all coverage
// is strictly inside nominal bounds (e.g. a shadow deliberately extends out).
func requireRenderCrop(t *testing.T, full, crop *renderCanvas, x0, y0 int) {
	t.Helper()
	background := pixelAt(full, 0, 0)
	changed := false
	for y := range crop.h {
		for x := range crop.w {
			got, want := pixelAt(crop, x, y), pixelAt(full, x+x0, y+y0)
			// Translation can move a fractional float32 coverage across a byte
			// rounding boundary. Integer fixture probes elsewhere are exact.
			if !renderPixelsNear(got, want) {
				t.Fatalf("clipped pixel (%d,%d) = %v, want %v (±1 RGB)", x, y, got, want)
			}
			changed = changed || got != background
		}
	}
	if !changed {
		t.Fatal("crop did not exercise any painted pixels")
	}
}

func renderPixelsNear(p, q renderPixel) bool {
	if p[3] != q[3] {
		return false
	}
	for ch := range 3 {
		if d := int(p[ch]) - int(q[ch]); d < -1 || d > 1 {
			return false
		}
	}
	return true
}

func TestCanvasPrimitiveMaskOpacityAndClipping(t *testing.T) {
	for _, tt := range []struct {
		name string
		ink  byte
		draw func(*renderCanvas, int, int, uint8)
	}{
		{"round rect", 255, func(c *renderCanvas, x, y int, a uint8) { c.fillRoundRect(x, y, 31, 24, 8.5, 0xffffff, a) }},
		{"gradient", 200, func(c *renderCanvas, x, y int, a uint8) {
			c.fillGradRoundRect(x, y, 31, 24, 8.5, 0xc8c8c8, 0xe8e8e8, a)
		}},
		{"round rect stroke", 255, func(c *renderCanvas, x, y int, a uint8) { c.strokeRoundRect(x, y, 31, 24, 8.5, 2.25, 0xffffff, a) }},
		{"top highlight", 255, func(c *renderCanvas, x, y int, a uint8) { c.drawTopHighlight(x, y, 31, 8.5, 0xffffff, a) }},
		{"shadow", 0, func(c *renderCanvas, x, y int, a uint8) { c.drawSoftShadow(x, y, 31, 24, 8.5, 4, 3, a) }},
		{"glow", 255, func(c *renderCanvas, x, y int, a uint8) {
			c.drawRadialGlow(float32(x)+15.5, float32(y)+12.5, 15, 12, 0xffffff, a)
		}},
		{"circle", 255, func(c *renderCanvas, x, y int, a uint8) {
			c.fillCircle(float32(x)+15.5, float32(y)+12.5, 10.25, 0xffffff, a)
		}},
		{"circle stroke", 255, func(c *renderCanvas, x, y int, a uint8) {
			c.strokeCircle(float32(x)+15.5, float32(y)+12.5, 10.25, 2.25, 0xffffff, a)
		}},
		{"line", 255, func(c *renderCanvas, x, y int, a uint8) {
			c.drawLineAA(float32(x), float32(y)+0.25, float32(x)+30, float32(y)+22.75, 2.25, 0xffffff, a)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			full := newMemoryCanvas(64, 54)
			full.clear(0x0c0c0c)
			blank := bytes.Clone(full.bits)
			tt.draw(full, 12, 11, 0)
			if !bytes.Equal(full.bits, blank) {
				t.Fatal("zero opacity changed canvas")
			}
			tt.draw(full, 12, 11, 255)
			half := newMemoryCanvas(full.w, full.h)
			half.clear(0x0c0c0c)
			tt.draw(half, 12, 11, 128)
			var changed, attenuated, partial bool
			for i := 0; i < len(full.bits); i += 4 {
				f, h := full.bits[i], half.bits[i]
				if full.bits[i+3] != 255 || half.bits[i+3] != 255 {
					t.Fatalf("alpha byte changed at pixel %d", i/4)
				}
				lo, hi := min(f, 12), max(f, 12)
				if h < lo || h > hi {
					t.Fatalf("half opacity escaped [%d, %d]: %d", lo, hi, h)
				}
				changed = changed || f != 12
				attenuated = attenuated || (h != f && h != 12)
				partial = partial || (f > min(tt.ink, 12) && f < max(tt.ink, 12))
			}
			if !changed || !attenuated || !partial {
				t.Errorf("mask coverage: changed=%t opacity attenuated=%t partial edge=%t", changed, attenuated, partial)
			}
			requireRenderPixel(t, full, 0, 0, renderPixel{12, 12, 12, 255})
			// Trim the top/left of the shape and (except for the highlight)
			// also part of the bottom, keeping some visible coverage.
			y0 := 14
			if tt.name == "top highlight" {
				y0 = 12
			}
			crop := newMemoryCanvas(24, 17)
			crop.clear(0x0c0c0c)
			tt.draw(crop, 12-16, 11-y0, 255)
			requireRenderCrop(t, full, crop, 16, y0)
		})
	}
}

func TestCanvasToggleSwitchStates(t *testing.T) {
	draw := func(on, hovered, enabled bool) *renderCanvas {
		c := newMemoryCanvas(76, 42)
		c.clear(0x0c0c0c)
		c.drawToggleSwitch(8, 7, 60, 28, on, hovered, enabled)
		return c
	}
	off, on := draw(false, false, true), draw(true, false, true)
	disabled := draw(false, false, false)
	intensity := func(p renderPixel) int { return int(p[0]) + int(p[1]) + int(p[2]) }
	for _, state := range []struct {
		name           string
		image          *renderCanvas
		thumbX, trackX int
	}{
		{"off", off, 22, 54},
		{"on", on, 54, 22},
		{"disabled off", disabled, 22, 54},
		{"disabled on", draw(true, false, false), 54, 22},
	} {
		thumb := intensity(pixelAt(state.image, state.thumbX, 21))
		track := intensity(pixelAt(state.image, state.trackX, 21))
		if thumb <= track || track <= 36 {
			t.Errorf("%s: expected brighter thumb on its side of visible track, got %d vs %d", state.name, thumb, track)
		}
		requireRenderPixel(t, state.image, 8, 7, renderPixel{12, 12, 12, 255})
	}
	if bytes.Equal(off.bits, draw(false, true, true).bits) {
		t.Error("hovered enabled switch did not change appearance")
	}
	if bytes.Equal(off.bits, disabled.bits) {
		t.Error("disabling the switch did not change appearance")
	}
	if !bytes.Equal(disabled.bits, draw(false, true, false).bits) {
		t.Error("disabled switch reacted to hover")
	}
	crop := newMemoryCanvas(46, 24)
	crop.clear(0x0c0c0c)
	crop.drawToggleSwitch(-6, -2, 60, 28, false, false, true)
	requireRenderCrop(t, off, crop, 14, 9)
}

func TestCanvasBatteryIconStates(t *testing.T) {
	draw := func(pct int, known, charging bool) *renderCanvas {
		c := newMemoryCanvas(80, 40)
		c.clear(0x0c0c0c)
		c.drawBatteryIcon(8, 8, 64, 24, pct, known, charging)
		return c
	}
	empty, low, high, full := draw(0, true, false), draw(25, true, false), draw(75, true, false), draw(100, true, false)
	unknown, charging := draw(0, false, false), draw(0, true, true)
	if pixelAt(low, 19, 20) == pixelAt(empty, 19, 20) || pixelAt(low, 48, 20) != pixelAt(empty, 48, 20) {
		t.Error("25% charge should fill the left but not the right interior")
	}
	if pixelAt(high, 47, 20) == pixelAt(empty, 47, 20) || pixelAt(high, 58, 20) != pixelAt(empty, 58, 20) || pixelAt(full, 58, 20) == pixelAt(empty, 58, 20) {
		t.Error("75% and 100% charge should extend progressively farther right")
	}
	// The terminal should be a projection at the right center, not a
	// full-height bar. Verify this without relying on its color.
	rightmost := func(y int) int {
		for x := empty.w - 1; x >= 0; x-- {
			if pixelAt(empty, x, y) != (renderPixel{12, 12, 12, 255}) {
				return x
			}
		}
		return -1
	}
	if center, top := rightmost(20), rightmost(10); top < 8 || center <= top {
		t.Errorf("battery terminal did not project from the right center: center x=%d, top x=%d", center, top)
	}
	// The unknown state adds a compact central mark; the charging mark
	// differs from the dash and reaches further vertically.
	markHeight := func(c *renderCanvas) int {
		n := 0
		for y := 11; y < 29; y++ {
			for x := 30; x < 46; x++ {
				if pixelAt(c, x, y) != pixelAt(empty, x, y) {
					n++
					break
				}
			}
		}
		return n
	}
	if dash, bolt := markHeight(unknown), markHeight(charging); dash == 0 || bolt <= dash {
		t.Errorf("expected charging bolt taller than unknown dash, got dash=%d, charging=%d rows", dash, bolt)
	}
	if !bytes.Equal(charging.bits, draw(0, false, true).bits) {
		t.Error("charging marker did not take precedence over the unknown-state dash")
	}
	if !bytes.Equal(unknown.bits, draw(100, false, false).bits) {
		t.Error("unknown battery drew a charge level")
	}
	if !bytes.Equal(empty.bits, draw(-10, true, false).bits) || !bytes.Equal(full.bits, draw(150, true, false).bits) {
		t.Error("known battery did not clamp charge to 0–100%")
	}
	crop := newMemoryCanvas(47, 20)
	crop.clear(0x0c0c0c)
	crop.drawBatteryIcon(-3, -2, 64, 24, 75, true, false)
	requireRenderCrop(t, high, crop, 11, 10)
}

var renderIconNames = [...]string{
	"home", "perf", "tune", "bolt", "profiles", "info", "settings",
	"chevron-left", "chevron-right", "chevron-down", "plus", "close", "check",
	"copy", "trash", "arrow-up-right", "grip", "power", "mouse", "headset", "download", "target",
}

func TestCanvasVectorIcons(t *testing.T) {
	const x, y, size = 9, 8, 29
	masks := make(map[string]string, len(renderIconNames))
	for _, name := range renderIconNames {
		t.Run(name, func(t *testing.T) {
			full := newMemoryCanvas(48, 44)
			full.clear(0x0c0c0c)
			blank := bytes.Clone(full.bits)
			full.drawVectorIcon(name, x, y, size, 0xffffff, 0)
			if !bytes.Equal(full.bits, blank) {
				t.Fatal("zero-opacity icon changed canvas")
			}
			full.drawVectorIcon(name, x, y, size, 0xffffff, 255)
			half := newMemoryCanvas(full.w, full.h)
			half.clear(0x0c0c0c)
			half.drawVectorIcon(name, x, y, size, 0xffffff, 128)
			mask := make([]byte, full.w*full.h)
			var covered int
			var partial, attenuated bool
			for i := range mask {
				p, h := renderPixel(full.bits[4*i:4*i+4]), renderPixel(half.bits[4*i:4*i+4])
				if p[3] != 255 || h[3] != 255 || h[0] < 12 || h[0] > p[0] {
					t.Fatalf("incorrect coverage at (%d,%d): full %v, half %v", i%full.w, i/full.w, p, h)
				}
				if p[0] == 12 {
					continue
				}
				px, py := i%full.w, i/full.w
				if px < x-1 || px > x+size || py < y-1 || py > y+size {
					t.Fatalf("icon painted outside its bounds at (%d,%d)", px, py)
				}
				partial = partial || p[0] < 255
				attenuated = attenuated || (h[0] > 12 && h[0] < p[0])
				if p[0] >= 80 {
					mask[i] = 1
					covered++
				}
			}
			if covered < 8 || covered >= size*size/2 || !partial || !attenuated {
				t.Errorf("expected sparse, partially antialiased icon with variable opacity: covered=%d partial=%t attenuated=%t", covered, partial, attenuated)
			}
			key := string(mask)
			if prev, duplicate := masks[key]; duplicate {
				t.Errorf("icon has same coverage mask as %s", prev)
			}
			masks[key] = name

			crop := newMemoryCanvas(23, 23)
			crop.clear(0x0c0c0c)
			crop.drawVectorIcon(name, -3, -3, size, 0xffffff, 255)
			requireRenderCrop(t, full, crop, x+3, y+3)
		})
	}

	// Check the orientation of easily confused pairs, independent of line
	// thickness and antialiasing. Use small windows around the tips.
	for _, tt := range []struct {
		name                       string
		inkX, inkY, clearX, clearY int
	}{
		{"chevron-left", 8, 12, 16, 12},
		{"chevron-right", 16, 12, 8, 12},
		{"chevron-down", 12, 16, 12, 8},
		{"plus", 12, 6, 6, 6},
		{"close", 6, 6, 12, 6},
		{"download", 8, 11, 8, 8},
	} {
		t.Run(tt.name+" orientation", func(t *testing.T) {
			c := newMemoryCanvas(36, 36)
			c.clear(0)
			c.drawVectorIcon(tt.name, 5, 5, 24, 0xffffff, 255)
			coverage := func(cx, cy int) byte {
				var peak byte
				for dy := -1; dy <= 0; dy++ {
					for dx := -1; dx <= 0; dx++ {
						peak = max(peak, pixelAt(c, 5+cx+dx, 5+cy+dy)[0])
					}
				}
				return peak
			}
			if ink, clear := coverage(tt.inkX, tt.inkY), coverage(tt.clearX, tt.clearY); ink < 128 || clear > 32 {
				t.Errorf("unexpected glyph orientation: ink coverage %d, clear coverage %d", ink, clear)
			}
			// Swapping supplied red and white must not change the coverage mask.
			red := newMemoryCanvas(c.w, c.h)
			red.clear(0)
			red.drawVectorIcon(tt.name, 5, 5, 24, 0xff0000, 255)
			for i := 0; i < len(c.bits); i += 4 {
				if p := renderPixel(red.bits[i : i+4]); p != (renderPixel{0, 0, c.bits[i+2], 255}) {
					t.Fatalf("supplied icon color at pixel %d = %v", i/4, p)
				}
			}
		})
	}
}

func TestHeadsetIconGeometry(t *testing.T) {
	c := newMemoryCanvas(24, 24)
	c.clear(0)
	c.drawVectorIcon("headset", 0, 0, 24, 0xffffff, 255)
	for _, point := range []struct {
		name string
		x, y int
	}{
		{"headband", 11, 3},
		{"left earcup", 3, 15},
		{"right earcup", 20, 15},
		{"mic boom", 14, 20},
	} {
		if peak := pixelAt(c, point.x, point.y)[0]; peak < 128 {
			t.Errorf("missing %s: coverage %d", point.name, peak)
		}
	}
	for _, p := range [][2]int{{12, 11}, {5, 15}, {18, 15}, {7, 21}} {
		requireRenderPixel(t, c, p[0], p[1], renderPixel{0, 0, 0, 255})
	}
}

const (
	renderFrameWidth  = 1280
	renderFrameHeight = 850
	renderArtWidth    = 264
	renderArtHeight   = 312
)

// Create premultiplied device art once, as with the application PNG cache.
// A translucent elliptical silhouette exercises both edge and opaque blits.
func prepareRenderFrame(t testing.TB) (*renderCanvas, []byte) {
	t.Helper()
	c := newMemoryCanvas(renderFrameWidth, renderFrameHeight)
	const sw, sh = 88, 104
	src := make([]byte, sw*sh*4)
	for y := range sh {
		for x := range sw {
			dx, dy := (float64(x)+0.5-sw/2)/(sw/2-1), (float64(y)+0.5-sh/2)/(sh/2-1)
			alpha := uint8(max(0, min(255, (1-dx*dx-dy*dy)*850)))
			i := (y*sw + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = alpha, uint8(int(alpha)*3/4), alpha/2, alpha
		}
	}
	art := scalePremulBGRA(src, sw, sh, renderArtWidth, renderArtHeight)
	if c == nil || len(art) != renderArtWidth*renderArtHeight*4 {
		t.Fatal("could not prepare representative frame")
	}
	return c, art
}

// Compose a full device/dashboard frame without any HWND, text, asset I/O,
// allocations for fixture setup, or page/layout work in the timed path.
func drawRepresentativeRenderFrame(c *renderCanvas, art []byte) {
	c.clear(0x101218)
	c.fillGradRoundRect(0, 0, renderFrameWidth, 66, 0, 0x282d3a, 0x181e28, 255)
	c.drawVectorIcon("mouse", 30, 20, 25, 0xd4deef, 255)
	c.drawBatteryIcon(1168, 24, 56, 18, 72, true, true)
	c.fillRect(0, 65, renderFrameWidth, 1, 0x46536c, 120)

	// Rail and the primary device art panel.
	c.fillStrokeRoundRect(22, 92, 90, 670, 22, 0x1a202b, 0x32394a)
	for i, name := range renderIconNames[:6] {
		y := 114 + 69*i
		if i == 0 {
			c.fillGradRoundRect(34, y-9, 66, 51, 12, 0x365686, 0x2d4163, 255)
			c.drawTopHighlight(34, y-9, 66, 12, 0xd4e5ff, 70)
		}
		c.drawVectorIcon(name, 54, y+3, 26, 0xe1e8f6, 240)
	}
	c.drawSoftShadow(138, 92, 652, 503, 27, 15, 7, 95)
	c.fillGradRoundRect(138, 92, 652, 503, 27, 0x242c3a, 0x191e29, 255)
	c.drawRadialGlow(460, 353, 265, 190, 0x477dda, 104)
	c.strokeRoundRect(138, 92, 652, 503, 27, 1, 0x425474, 170)
	c.drawTopHighlight(138, 92, 652, 27, 0xd1defb, 76)
	c.blitPremulBGRA(332, 180, renderArtWidth, renderArtHeight, art, 244)
	c.drawVectorIcon("arrow-up-right", 733, 539, 22, 0xcbdfff, 255)

	// Device selectors, progress bar, controls, and action buttons.
	c.fillStrokeRoundRect(138, 621, 652, 141, 22, 0x1d2430, 0x354257)
	for i := range 3 {
		x := 156 + 205*i
		c.fillRoundRect(x, 642, 188, 96, 15, 0x293648, 255)
		c.drawVectorIcon("mouse", x+14, 661, 32, 0xbad1f9, 235)
		c.fillCircle(float32(x+164), 668, 4.25, 0x76c594, 255)
		c.strokeCircle(float32(x+164), 668, 7.25, 1, 0x76c594, 136)
		c.drawBatteryIcon(x+71, 691, 54, 17, 90-i*31, i != 2, i == 0)
	}
	c.drawSoftShadow(817, 92, 441, 670, 22, 12, 5, 85)
	c.fillStrokeRoundRect(817, 92, 441, 670, 22, 0x202631, 0x364050)
	for i := range 4 {
		y := 139 + 109*i
		c.fillGradRoundRect(839, y, 397, 86, 15, 0x293446, 0x242c3a, 255)
		c.drawVectorIcon(renderIconNames[14+i], 856, y+27, 29, 0xaecaff, 255)
		c.drawToggleSwitch(1148, y+27, 62, 30, i%2 == 0, i == 1, i != 3)
	}
	c.fillRoundRect(848, 609, 371, 9, 4.5, 0x161c25, 255)
	c.fillRoundRect(848, 609, 237, 9, 4.5, 0x709de7, 255)
	c.fillCircle(1083.5, 613.5, 8.5, 0xd0e4ff, 255)
	c.drawLineAA(846, 643, 1224, 643, 1, 0x5a6c88, 130)
	c.fillGradRoundRect(848, 670, 170, 62, 12, 0x546fa6, 0x395584, 255)
	c.drawVectorIcon("check", 920, 686, 25, 0xe4eeff, 255)
	c.fillStrokeRoundRect(1040, 670, 179, 62, 12, 0x293648, 0x465571)
	c.drawVectorIcon("download", 1115, 686, 25, 0xe4eeff, 255)

	c.fillRect(0, 787, renderFrameWidth, 63, 0x151b24, 255)
	c.drawVectorIcon("chevron-left", 28, 806, 21, 0xdbebff, 255)
	c.drawVectorIcon("chevron-right", 59, 806, 21, 0xdbebff, 255)
	c.drawVectorIcon("power", 1216, 805, 24, 0xdbebff, 255)
}

func TestRepresentativeRenderFrameTime(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping wall-clock render smoke test in short mode")
	}
	c, art := prepareRenderFrame(t)
	for range 2 {
		drawRepresentativeRenderFrame(c, art)
	}
	// Use the best of several small batches so a brief scheduler stall is
	// not a failure. This only guards against gross regressions on CI;
	// BenchmarkRepresentativeRenderFrame measures steady-state cost.
	const framesPerSample = 4
	const limit = 15 * time.Millisecond
	best := time.Duration(1<<63 - 1)
	for range 3 {
		start := time.Now()
		for range framesPerSample {
			drawRepresentativeRenderFrame(c, art)
		}
		best = min(best, time.Since(start)/framesPerSample)
	}
	if best > limit {
		t.Errorf("1280x850 software frame took %s/frame (best batch), exceeds CI smoke threshold %s", best, limit)
	}
	withArt := pixelAt(c, 463, 335)
	drawRepresentativeRenderFrame(c, nil)
	if withArt == pixelAt(c, 463, 335) || pixelAt(c, 845, 170) == pixelAt(c, 808, 170) {
		t.Error("frame lost its device art or controls")
	}
	t.Logf("1280x850 software frame: %s/frame (best batch)", best)
}

func BenchmarkRepresentativeRenderFrame(b *testing.B) {
	c, art := prepareRenderFrame(b)
	b.ReportAllocs()
	for b.Loop() {
		drawRepresentativeRenderFrame(c, art)
	}
}
