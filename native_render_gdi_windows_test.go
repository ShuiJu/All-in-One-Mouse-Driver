package main

import (
	"bytes"
	"image/png"
	"runtime"
	"testing"
)

func TestDIBCanvasMixedTextAndRaster(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var c renderCanvas
	if !c.ensure(0, 160, 48) {
		t.Fatal("CreateDIBSection failed")
	}
	defer c.destroy()
	dc, bitmap := c.dc, c.bmp
	if !c.ensure(0, 160, 48) || c.dc != dc || c.bmp != bitmap {
		t.Fatal("same-size canvas was not reused")
	}
	var fonts fontCache
	defer fonts.destroy()
	for _, weight := range []int{400, 500, 600, 700} {
		for _, mono := range []bool{false, true} {
			f := fonts.get(20, weight, mono)
			if f == 0 || fonts.get(20, weight, mono) != f {
				t.Fatalf("font not cached for weight=%d, mono=%t", weight, mono)
			}
		}
	}
	c.clear(0x123456)
	bg := []byte{0x56, 0x34, 0x12}
	c.drawText(&fonts, "Mouse", 4, 4, 85, 32, 20, 600, 0xe9effa, dtSingleLine, false)
	c.drawText(&fonts, "Hub", 88, 4, 56, 32, 20, 600, 0xe9effa, dtSingleLine, false)
	if !c.gdiDirty {
		t.Fatal("text did not defer GDI synchronization")
	}
	c.fillRect(-2, -2, 1, 1, 0, 255)
	if !c.gdiDirty {
		t.Fatal("a clipped-out draw flushed pending text")
	}
	// Use the software renderer, not an explicit flush, before reading bits.
	c.fillRect(0, 0, 2, 2, 0x0000ff, 255)
	if c.gdiDirty {
		t.Fatal("software drawing did not synchronize pending text")
	}
	var glyphPixels [2]int
	var glyphOffset int
	for y := 4; y < 36; y++ {
		for x := 4; x < 144; x++ {
			i := (y*c.w + x) * 4
			if !bytes.Equal(c.bits[i:i+3], bg) {
				label := 0
				if x >= 88 {
					label = 1
				}
				glyphPixels[label]++
				glyphOffset = i
			}
		}
	}
	if glyphPixels[0] == 0 || glyphPixels[1] == 0 || glyphPixels[0]+glyphPixels[1] >= 140*32/2 || !bytes.Equal(c.bits[8:11], bg) {
		t.Fatalf("expected two transparent text labels over the background, changed %v pixels", glyphPixels)
	}
	glyph := [3]byte(c.bits[glyphOffset : glyphOffset+3])
	var dst renderCanvas
	if !dst.ensure(0, c.w, c.h) {
		t.Fatal("destination DIB creation failed")
	}
	defer dst.destroy()
	c.blit(dst.dc, 0, 0, c.w, c.h)
	if !c.gdiDirty {
		t.Fatal("a GDI read of the canvas was not tracked")
	}
	// Reusing the source for software drawing must complete the old BitBlt
	// first. The destination must still show the previous contents.
	c.clear(0xffffff)
	if !bytes.Equal(dst.bits[:3], []byte{255, 0, 0}) || !bytes.Equal(dst.bits[8:11], bg) || [3]byte(dst.bits[glyphOffset:glyphOffset+3]) != glyph {
		t.Fatal("blit did not preserve the mixed GDI/raster result")
	}
	c.drawText(&fonts, "Resize", 0, 0, 144, 32, 20, 600, 0, dtSingleLine, false)
	if !c.ensure(0, 92, 29) || c.bmp == bitmap || len(c.bits) != 92*29*4 {
		t.Fatal("resize did not replace the DIB")
	}
	c.drawText(&fonts, "Destroy", 0, 0, 92, 29, 20, 600, 0, dtSingleLine, false)
	c.destroy()
	if c.dc != 0 || c.bmp != 0 || c.oldBmp != 0 || c.bits != nil || c.gdiDirty {
		t.Fatal("destroy retained the canvas")
	}
}

func TestMousePNGEdgesArePremultipliedOnce(t *testing.T) {
	const name = "lamzu-inca"
	bmp, err := loadPNGAsset(name)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := embeddedAssets.Open("assets/mice/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	src, err := png.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	var tested bool
	for y := range bmp.h {
		for x := range bmp.w {
			r, g, b, a := src.At(x, y).RGBA()
			if a < 0x2000 || a > 0xc000 || max(r, g, b) < 0x1000 {
				continue
			}
			i := (y*bmp.w + x) * 4
			want := []byte{byte(b >> 8), byte(g >> 8), byte(r >> 8), byte(a >> 8)}
			if got := bmp.bgra[i : i+4]; !bytes.Equal(got, want) {
				t.Fatalf("edge at (%d,%d) BGRA=%v, want %v", x, y, got, want)
			}
			tested = true
		}
	}
	if !tested {
		t.Fatal("image has no colored semitransparent pixels to validate")
	}
}

func TestScaledMouseCacheReusesAspectFitAndCanBeReleased(t *testing.T) {
	const key = "cache-test"
	mouseBitmaps[key] = &rgbaBitmap{w: 4, h: 8, bgra: bytes.Repeat([]byte{20, 30, 60, 90}, 32)}
	t.Cleanup(func() {
		delete(mouseBitmaps, key)
		releaseScaledMouseCache()
	})
	w, h, first, ok := scaledMouseBitmap(key, 90, 12)
	if !ok || w != 6 || h != 12 || len(first) != w*h*4 {
		t.Fatalf("scaled asset = %dx%d (%d bytes), ok=%t", w, h, len(first), ok)
	}
	_, _, second, ok := scaledMouseBitmap(key, 6, 90)
	if !ok || &first[0] != &second[0] {
		t.Fatal("aspect-fit sizes with the same result didn't reuse the cache")
	}
	releaseScaledMouseCache()
	_, _, third, ok := scaledMouseBitmap(key, 90, 12)
	if !ok || &first[0] == &third[0] || !bytes.Equal(first, third) {
		t.Fatal("cache release didn't cause an identical recompute into a new buffer")
	}
}
