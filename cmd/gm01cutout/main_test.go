package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestCutoutKeepsEnclosedSilverHighlights(t *testing.T) {
	src := image.NewNRGBA(image.Rect(730, 880, 763, 903))
	dark := color.NRGBA{55, 55, 55, 255}
	white := color.NRGBA{253, 252, 251, 255}
	warm := color.NRGBA{253, 239, 240, 255}
	matte := color.NRGBA{155, 155, 155, 255}
	draw.Draw(src, src.Bounds(), image.NewUniform(dark), image.Point{}, draw.Src)
	pt := func(x, y int) image.Point { return src.Bounds().Min.Add(image.Pt(x, y)) }

	border := []image.Point{pt(10, 0), pt(11, 1), pt(12, 1), pt(0, 15), pt(32, 1), pt(30, 22)}
	hole := []image.Point{pt(10, 9), pt(11, 10), pt(12, 10)}
	highlights := []image.Point{pt(20, 9), pt(20, 10), pt(23, 11), pt(24, 11)}
	for _, group := range [][]image.Point{border, hole, highlights} {
		for _, p := range group {
			src.SetNRGBA(p.X, p.Y, white)
		}
	}
	warmPoint, edge := pt(28, 15), pt(12, 2)
	src.SetNRGBA(warmPoint.X, warmPoint.Y, warm)
	src.SetNRGBA(edge.X, edge.Y, matte)

	out, _ := cutout(src, hole[0], warmPoint)
	for _, group := range [][]image.Point{border, hole} {
		for _, p := range group {
			if got := out.NRGBAAt(p.X, p.Y); got.A != 0 {
				t.Errorf("background at %v has alpha %d, want 0", p, got.A)
			}
		}
	}
	for _, p := range highlights {
		if got := out.NRGBAAt(p.X, p.Y); got != white {
			t.Errorf("enclosed highlight at %v = %v, want opaque %v", p, got, white)
		}
	}
	if got := out.NRGBAAt(warmPoint.X, warmPoint.Y); got != warm {
		t.Errorf("non-neutral seed pixel = %v, want %v", got, warm)
	}
	if got := out.NRGBAAt(edge.X, edge.Y); got.A == 0 || got.A == 255 || got.R >= matte.R {
		t.Errorf("matte edge = %v, want partial alpha and reduced white spill", got)
	}
}
