package main

import (
	"encoding/binary"
	"math"
)

// The canvas is opaque BGRA; only the RGB bytes of the destination participate in blending.
const rasterOpaque = 0xff000000

func (c *renderCanvas) clear(color uint32) {
	c.fillRect(0, 0, c.w, c.h, color, 255)
}

func rasterClipExtent(start, size, limit int) (int, int) {
	if size <= 0 || start >= limit {
		return 0, 0
	}
	if start < 0 {
		return 0, min(start+size, limit)
	}
	return start, start + min(size, limit-start)
}

func (c *renderCanvas) fillRect(x, y, w, h int, color uint32, alpha uint8) {
	if alpha == 0 {
		return
	}
	x0, x1 := rasterClipExtent(x, w, c.w)
	y0, y1 := rasterClipExtent(y, h, c.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.flushGDI()
	stride := c.w * 4
	start := y0*stride + x0*4
	width := (x1 - x0) * 4
	if alpha == 255 {
		// Generate the opaque span once and copy it down the rectangle.
		row := c.bits[start : start+width]
		rasterOpaqueSpan(row, color)
		if width == stride {
			// A full-width block can be doubled at each copy, including on clear.
			block := c.bits[start : y1*stride]
			for n := width; n < len(block); {
				n += copy(block[n:], block[:n])
			}
			return
		}
		for i := start + stride; i < y1*stride; i += stride {
			copy(c.bits[i:i+width], row)
		}
		return
	}
	ink := rasterSource(color, uint32(alpha), 0, 0)
	for i := start; i < y1*stride; i += stride {
		ink.span(c.bits[i : i+width])
	}
}

func rasterOpaqueSpan(dst []byte, color uint32) {
	color |= rasterOpaque
	pair := uint64(color) | uint64(color)<<32
	for len(dst) >= 32 {
		_ = dst[31]
		binary.LittleEndian.PutUint64(dst, pair)
		binary.LittleEndian.PutUint64(dst[8:], pair)
		binary.LittleEndian.PutUint64(dst[16:], pair)
		binary.LittleEndian.PutUint64(dst[24:], pair)
		dst = dst[32:]
	}
	for len(dst) >= 8 {
		binary.LittleEndian.PutUint64(dst, pair)
		dst = dst[8:]
	}
	if len(dst) != 0 {
		binary.LittleEndian.PutUint32(dst, color)
	}
}

const rasterRB = 0x00ff00ff
const rasterG = 0x0000ff00

// R and B occupy independent 16-bit lanes. Keeping the source terms weighted
// saves the same multiplications on every pixel of a translucent span.
type rasterInk struct {
	rb, g uint32
	keep  uint32
}

func rasterSource(c0, a0, c1, a1 uint32) rasterInk {
	return rasterInk{
		rb:   (c0&rasterRB)*a0 + (c1&rasterRB)*a1,
		g:    (c0&rasterG)*a0 + (c1&rasterG)*a1,
		keep: 255 - a0 - a1,
	}
}

func (ink rasterInk) over(dst uint32) uint32 {
	rb := ink.rb + (dst&rasterRB)*ink.keep + 0x00800080
	g := ink.g + (dst&rasterG)*ink.keep + 0x00008000
	// Rounded division by 255 in each lane; all unrounded sums are <= 65025.
	rb = (rb + ((rb >> 8) & rasterRB)) >> 8
	g = (g + (g >> 8)) >> 8
	return rasterOpaque | rb&rasterRB | g&rasterG
}

func (ink rasterInk) span(dst []byte) {
	// Process two pixels together; the weighted sums cannot carry across lanes.
	const duplicate = uint64(0x100000001)
	const rbMask, gMask = rasterRB * duplicate, rasterG * duplicate
	if len(dst) >= 8 {
		sourceRB := uint64(ink.rb+0x00800080) * duplicate
		sourceG := uint64(ink.g+0x00008000) * duplicate
		keep := uint64(ink.keep)
		for len(dst) >= 8 {
			v := binary.LittleEndian.Uint64(dst)
			rb := sourceRB + (v&rbMask)*keep
			g := sourceG + (v&gMask)*keep
			rb = (rb + ((rb >> 8) & rbMask)) >> 8
			g = (g + ((g >> 8) & gMask)) >> 8
			binary.LittleEndian.PutUint64(dst, rasterOpaque*duplicate|rb&rbMask|g&gMask)
			dst = dst[8:]
		}
	}
	if len(dst) != 0 {
		v := binary.LittleEndian.Uint32(dst)
		binary.LittleEndian.PutUint32(dst, ink.over(v))
	}
}

func rasterPaintSpan(dst []byte, color, alpha uint32) {
	switch alpha {
	case 0:
	case 255:
		rasterOpaqueSpan(dst, color)
	default:
		rasterSource(color, alpha, 0, 0).span(dst)
	}
}

func rasterPaintPixel(dst []byte, color, alpha uint32) {
	if alpha == 255 {
		binary.LittleEndian.PutUint32(dst, color|rasterOpaque)
	} else if alpha != 0 {
		v := binary.LittleEndian.Uint32(dst)
		binary.LittleEndian.PutUint32(dst, rasterSource(color, alpha, 0, 0).over(v))
	}
}

func rasterCoverage(coverage float32, alpha uint8) uint32 {
	return uint32(max(0, min(1, coverage))*float32(alpha) + 0.5)
}

func rasterSqrt(v float32) float32 { return float32(math.Sqrt(float64(v))) }

// Pixel i is sampled at i+.5. Bounds are inclusive in geometric space;
// a sample exactly on the outer AA limit will simply have zero coverage.
func rasterPixelSpan(left, right float32, lo, hi int) (int, int) {
	if !(left <= right) {
		return lo, lo
	}
	return int(math.Ceil(float64(max(float32(lo), min(float32(hi), left-0.5))))),
		int(math.Floor(float64(max(float32(lo), min(float32(hi), right+0.5)))))
}

// A rounded rectangle is the Cartesian core [l,r] x [t,b] swept by a disk.
type rasterRound struct {
	l, t, r, b, radius float32
}

func rasterMakeRound(l, t, r, b, radius float32) rasterRound {
	if !(radius > 0) {
		radius = 0
	}
	radius = min(radius, min(r-l, b-t)*0.5)
	return rasterRound{l + radius, t + radius, r - radius, b - radius, radius}
}

func (s rasterRound) yDistance(y float32) float32 { return max(s.t-y, y-s.b) }

func (s rasterRound) distance(x, dy float32) float32 {
	dx := max(s.l-x, x-s.r)
	if dx > 0 && dy > 0 {
		return rasterSqrt(dx*dx+dy*dy) - s.radius
	}
	return max(dx, dy) - s.radius
}

// Contour returns the samples whose SDF is at most padding. Negative padding
// erodes the shape; once past the corner radius the contour is rectangular.
func (s rasterRound) contour(dy, padding float32, lo, hi int) (int, int) {
	r := s.radius + padding
	if dy > r {
		return lo, lo
	}
	dx := r
	if dy > 0 {
		dx = rasterSqrt((r - dy) * (r + dy))
	}
	return rasterPixelSpan(s.l-dx, s.r+dx, lo, hi)
}

type rasterRoundRow struct {
	lo, hi, flatL, flatR int
	dy                   float32
	flat                 uint32
}

func (s rasterRound) row(y float32, lo, hi int, alpha uint8) rasterRoundRow {
	dy := s.yDistance(y)
	lo, hi = s.contour(dy, 0.5, lo, hi)
	row := rasterRoundRow{lo: lo, hi: hi, flatL: lo, flatR: lo, dy: dy}
	if lo >= hi {
		return row
	}
	if dy <= s.radius-0.5 {
		row.flatL, row.flatR = s.contour(dy, -0.5, lo, hi)
		row.flat = uint32(alpha)
	} else {
		// Above/below the solid contour: the top/bottom can have a wide
		// span of uniform fractional coverage (e.g. a fractional inset).
		inset := min(dy, 0)
		row.flatL, row.flatR = rasterPixelSpan(s.l-inset, s.r+inset, lo, hi)
		row.flat = rasterCoverage(0.5+s.radius-dy, alpha)
	}
	if row.flatR < row.flatL {
		row.flatR = row.flatL
	}
	return row
}

func (s rasterRound) coverage(row rasterRoundRow, x int, alpha uint8) uint32 {
	if x >= row.flatL && x < row.flatR {
		return row.flat
	}
	return rasterCoverage(0.5-s.distance(float32(x)+0.5, row.dy), alpha)
}

func (s rasterRound) paintRow(dst []byte, row rasterRoundRow, lo, hi int, color uint32, alpha uint8) {
	l := max(lo, min(hi, row.flatL))
	r := max(l, min(hi, row.flatR))
	for x := lo; x < l; x++ {
		rasterPaintPixel(dst[x*4:], color, rasterCoverage(0.5-s.distance(float32(x)+0.5, row.dy), alpha))
	}
	rasterPaintSpan(dst[l*4:r*4], color, row.flat)
	for x := r; x < hi; x++ {
		rasterPaintPixel(dst[x*4:], color, rasterCoverage(0.5-s.distance(float32(x)+0.5, row.dy), alpha))
	}
}

type rasterRoundStyle struct {
	top, bottom, border uint32
	alpha               uint8
	stroke              float32 // inset width; zero for fill only
	outline             bool    // leave the interior untouched
}

func (p rasterRoundStyle) paintPair(dst []byte, outer, inner uint32) {
	// A single source-over: the fill owns the inner coverage, and only the
	// difference belongs to the ring. No overlapping layers or edge halos.
	inner = min(inner, outer)
	if p.outline {
		rasterPaintSpan(dst, p.border, outer-inner)
	} else if inner == 0 {
		rasterPaintSpan(dst, p.border, outer)
	} else if outer == inner {
		rasterPaintSpan(dst, p.top, inner)
	} else {
		ink := rasterSource(p.border, outer-inner, p.top, inner)
		if outer == 255 {
			rasterOpaqueSpan(dst, ink.over(0))
		} else {
			ink.span(dst)
		}
	}
}

func (c *renderCanvas) rasterDrawRound(l, t, r, b, radius float32, yLimit int, p rasterRoundStyle) {
	if p.alpha == 0 || !(l < r && t < b) {
		return
	}
	x0, x1 := rasterPixelSpan(l-0.5, r+0.5, 0, c.w)
	y0, y1 := rasterPixelSpan(t-0.5, b+0.5, 0, yLimit)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.flushGDI()
	shape := rasterMakeRound(l, t, r, b, radius)
	sw := p.stroke
	var inner rasterRound
	hasInner := sw > 0 && l+sw < r-sw && t+sw < b-sw
	if hasInner {
		inner = rasterMakeRound(l+sw, t+sw, r-sw, b-sw, shape.radius-sw)
	}
	gradient := p.top != p.bottom && sw == 0
	gradientScale := 255 / max(1, b-t-1)
	stride := c.w * 4
	for y := y0; y < y1; y++ {
		py := float32(y) + 0.5
		row := shape.row(py, x0, x1, p.alpha)
		if row.lo >= row.hi {
			continue
		}
		dst := c.bits[y*stride : (y+1)*stride]
		color := p.top
		if sw > 0 {
			color = p.border
		} else if gradient {
			mix := uint32(max(0, min(255, (py-t-0.5)*gradientScale)) + 0.5)
			color = rasterSource(p.top, 255-mix, p.bottom, mix).over(0)
		}
		if !hasInner {
			shape.paintRow(dst, row, row.lo, row.hi, color, p.alpha)
			continue
		}
		in := inner.row(py, row.lo, row.hi, p.alpha)
		if in.lo >= in.hi {
			shape.paintRow(dst, row, row.lo, row.hi, color, p.alpha)
			continue
		}
		shape.paintRow(dst, row, row.lo, in.lo, color, p.alpha)
		flatL := min(in.hi, max(row.flatL, in.flatL))
		flatR := max(flatL, min(row.flatR, in.flatR))
		for x := in.lo; x < flatL; x++ {
			p.paintPair(dst[x*4:x*4+4], shape.coverage(row, x, p.alpha), inner.coverage(in, x, p.alpha))
		}
		p.paintPair(dst[flatL*4:flatR*4], row.flat, in.flat)
		for x := flatR; x < in.hi; x++ {
			p.paintPair(dst[x*4:x*4+4], shape.coverage(row, x, p.alpha), inner.coverage(in, x, p.alpha))
		}
		shape.paintRow(dst, row, in.hi, row.hi, color, p.alpha)
	}
}

func (c *renderCanvas) rasterFillRound(l, t, r, b, radius float32, color uint32, alpha uint8) {
	c.rasterDrawRound(l, t, r, b, radius, c.h, rasterRoundStyle{top: color, bottom: color, alpha: alpha})
}

func (c *renderCanvas) rasterStrokeRound(l, t, r, b, radius, width float32, color uint32, alpha uint8) {
	if width > 0 {
		c.rasterDrawRound(l, t, r, b, radius, c.h, rasterRoundStyle{border: color, alpha: alpha, stroke: width, outline: true})
	}
}

func (c *renderCanvas) fillRoundRect(x, y, w, h int, radius float32, color uint32, alpha uint8) {
	if !(radius > 0) {
		c.fillRect(x, y, w, h, color, alpha)
		return
	}
	l, t := float32(x), float32(y)
	c.rasterFillRound(l, t, l+float32(w), t+float32(h), radius, color, alpha)
}

func (c *renderCanvas) fillGradRoundRect(x, y, w, h int, radius float32, topColor, bottomColor uint32, alpha uint8) {
	if topColor == bottomColor {
		c.fillRoundRect(x, y, w, h, radius, topColor, alpha)
		return
	}
	l, t := float32(x), float32(y)
	c.rasterDrawRound(l, t, l+float32(w), t+float32(h), radius, c.h,
		rasterRoundStyle{top: topColor, bottom: bottomColor, alpha: alpha})
}

func (c *renderCanvas) strokeRoundRect(x, y, w, h int, radius, strokeW float32, color uint32, alpha uint8) {
	l, t := float32(x), float32(y)
	c.rasterStrokeRound(l, t, l+float32(w), t+float32(h), radius, strokeW, color, alpha)
}

func (c *renderCanvas) fillStrokeRoundRect(x, y, w, h int, radius float32, fillColor, borderColor uint32) {
	if fillColor == borderColor {
		c.fillRoundRect(x, y, w, h, radius, fillColor, 255)
		return
	}
	l, t := float32(x), float32(y)
	c.rasterDrawRound(l, t, l+float32(w), t+float32(h), radius, c.h,
		rasterRoundStyle{top: fillColor, border: borderColor, alpha: 255, stroke: 1})
}

func (c *renderCanvas) drawTopHighlight(x, y, w int, radius float32, color uint32, alpha uint8) {
	if w <= 0 || y >= c.h || alpha == 0 {
		return
	}
	if !(radius > 0) {
		c.fillRect(x, y, w, 1, color, alpha)
		return
	}
	radius = min(radius, float32(w)*0.5)
	l, t := float32(x), float32(y)
	limit := int(min(float32(c.h), t+float32(math.Ceil(float64(radius)))))
	if limit <= 0 {
		return
	}
	c.rasterDrawRound(l, t, l+float32(w), t+2*radius+2, radius, limit,
		rasterRoundStyle{border: color, alpha: alpha, stroke: 1, outline: true})
}

func (c *renderCanvas) drawSoftShadow(x, y, w, h int, radius, blur float32, offsetY int, maxAlpha uint8) {
	if w <= 0 || h <= 0 || maxAlpha == 0 {
		return
	}
	l, t := float32(x), float32(y)+float32(offsetY)
	r, b := l+float32(w), t+float32(h)
	if !(blur > 0) {
		c.rasterFillRound(l, t, r, b, radius, 0, maxAlpha)
		return
	}
	shape := rasterMakeRound(l, t, r, b, radius)
	x0, x1 := rasterPixelSpan(l-blur, r+blur, 0, c.w)
	y0, y1 := rasterPixelSpan(t-blur, b+blur, 0, c.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.flushGDI()
	stride := c.w * 4
	invBlur := min(1/blur, math.MaxFloat32)
	for yy := y0; yy < y1; yy++ {
		dy := shape.yDistance(float32(yy) + 0.5)
		lo, hi := shape.contour(dy, blur, x0, x1)
		if lo >= hi {
			continue
		}
		dst := c.bits[yy*stride : (yy+1)*stride]
		var flatL, flatR int
		flatAlpha := uint32(maxAlpha)
		if dy <= shape.radius {
			flatL, flatR = shape.contour(dy, 0, lo, hi)
		} else {
			flatL, flatR = rasterPixelSpan(shape.l, shape.r, lo, hi)
			flatAlpha = rasterShadowAlpha(dy-shape.radius, invBlur, maxAlpha)
		}
		for xx := lo; xx < flatL; xx++ {
			rasterPaintPixel(dst[xx*4:], 0, rasterShadowAlpha(shape.distance(float32(xx)+0.5, dy), invBlur, maxAlpha))
		}
		rasterPaintSpan(dst[flatL*4:flatR*4], 0, flatAlpha)
		for xx := flatR; xx < hi; xx++ {
			rasterPaintPixel(dst[xx*4:], 0, rasterShadowAlpha(shape.distance(float32(xx)+0.5, dy), invBlur, maxAlpha))
		}
	}
}

func rasterShadowAlpha(distance, invBlur float32, maxAlpha uint8) uint32 {
	t := max(0, 1-max(0, distance)*invBlur)
	return uint32(float32(maxAlpha)*t*t*(3-2*t) + 0.5)
}

func (c *renderCanvas) drawRadialGlow(cx, cy, rx, ry float32, color uint32, maxAlpha uint8) {
	if !(rx > 0 && ry > 0) || maxAlpha == 0 {
		return
	}
	y0, y1 := rasterPixelSpan(cy-ry, cy+ry, 0, c.h)
	if y0 >= y1 {
		return
	}
	c.flushGDI()
	invX, invY := min(1/rx, math.MaxFloat32), min(1/ry, math.MaxFloat32)
	stride := c.w * 4
	// Outside this contour the falloff rounds to zero. The remaining
	// samples share a palette of preweighted source terms.
	cutoff := rasterSqrt(0.5 / float32(maxAlpha))
	var inks [256]rasterInk
	for a := uint32(1); a <= uint32(maxAlpha); a++ {
		inks[a] = rasterSource(color, a, 0, 0)
	}
	for y := y0; y < y1; y++ {
		dy := (float32(y) + 0.5 - cy) * invY
		remain := 1 - dy*dy
		if remain <= cutoff {
			continue
		}
		dx := rasterSqrt(remain-cutoff) * rx
		lo, hi := rasterPixelSpan(cx-dx, cx+dx, 0, c.w)
		dst := c.bits[y*stride+lo*4 : y*stride+hi*4]
		for x := lo; x < hi; x++ {
			xd := (float32(x) + 0.5 - cx) * invX
			t := remain - xd*xd
			a := uint8(float32(maxAlpha)*t*t + 0.5)
			if a != 0 {
				v := binary.LittleEndian.Uint32(dst)
				binary.LittleEndian.PutUint32(dst, inks[a].over(v))
			}
			dst = dst[4:]
		}
	}
}

func (c *renderCanvas) fillCircle(cx, cy, r float32, color uint32, alpha uint8) {
	c.rasterFillRound(cx-r, cy-r, cx+r, cy+r, r, color, alpha)
}

func (c *renderCanvas) strokeCircle(cx, cy, r, strokeW float32, color uint32, alpha uint8) {
	c.rasterStrokeRound(cx-r, cy-r, cx+r, cy+r, r, strokeW, color, alpha)
}

func (c *renderCanvas) drawLineAA(x0, y0, x1, y1, width float32, color uint32, alpha uint8) {
	if !(width > 0) || alpha == 0 {
		return
	}
	r := width * 0.5
	if x0 == x1 || y0 == y1 {
		c.rasterFillRound(min(x0, x1)-r, min(y0, y1)-r, max(x0, x1)+r, max(y0, y1)+r, r, color, alpha)
		return
	}
	if y0 > y1 {
		x0, x1 = x1, x0
		y0, y1 = y1, y0
	}
	vx, vy := x1-x0, y1-y0
	length := rasterSqrt(vx*vx + vy*vy)
	if !(length > 0 && length <= math.MaxFloat32) {
		return
	}
	line := rasterLine{x0, x1, vx, vy, vy / length, -vx / length}
	outer := r + 0.5
	inner := r - 0.5
	yLo, yHi := rasterPixelSpan(y0-outer, y1+outer, 0, c.h)
	if yLo >= yHi {
		return
	}
	c.flushGDI()
	stride := c.w * 4
	for y := yLo; y < yHi; y++ {
		dy := float32(y) + 0.5 - y0
		lo, hi := line.contour(dy, outer, 0, c.w)
		if lo >= hi {
			continue
		}
		dst := c.bits[y*stride : (y+1)*stride]
		flatL, flatR := lo, lo
		if inner > 0 {
			flatL, flatR = line.contour(dy, inner, lo, hi)
		}
		for x := lo; x < flatL; x++ {
			rasterPaintPixel(dst[x*4:], color, line.coverage(float32(x)+0.5, dy, outer, alpha))
		}
		rasterPaintSpan(dst[flatL*4:flatR*4], color, uint32(alpha))
		for x := flatR; x < hi; x++ {
			rasterPaintPixel(dst[x*4:], color, line.coverage(float32(x)+0.5, dy, outer, alpha))
		}
	}
}

type rasterLine struct {
	x0, x1 float32
	vx, vy float32
	nx, ny float32 // unit normal pointing right
}

// The boundary at each side switches between a straight segment and the
// two round caps at the tangency heights of the offset line.
func (l rasterLine) boundary(dy, r, side float32) float32 {
	offset := side * r * l.ny
	if dy < offset {
		return l.x0 + side*rasterSqrt(max(0, (r-dy)*(r+dy)))
	}
	endDY := dy - l.vy
	if endDY > offset {
		return l.x1 + side*rasterSqrt(max(0, (r-endDY)*(r+endDY)))
	}
	return l.x0 + ((dy-offset)/l.vy)*l.vx + side*r*l.nx
}

func (l rasterLine) contour(dy, r float32, lo, hi int) (int, int) {
	if dy < -r || dy > l.vy+r {
		return lo, lo
	}
	return rasterPixelSpan(l.boundary(dy, r, -1), l.boundary(dy, r, 1), lo, hi)
}

func (l rasterLine) coverage(x, dy, outer float32, alpha uint8) uint32 {
	dx := x - l.x0
	// The tangent is (-ny,nx). Inside the straight portion the distance
	// is just the projection onto the normal; only the caps need a sqrt.
	along := dy*l.nx - dx*l.ny
	if along < 0 {
		return rasterCoverage(outer-rasterSqrt(dx*dx+dy*dy), alpha)
	}
	endX, endY := x-l.x1, dy-l.vy
	if endY*l.nx-endX*l.ny > 0 {
		return rasterCoverage(outer-rasterSqrt(endX*endX+endY*endY), alpha)
	}
	normal := dx*l.nx + dy*l.ny
	return rasterCoverage(outer-max(normal, -normal), alpha)
}

func (c *renderCanvas) drawToggleSwitch(x, y, w, h int, on, hovered, enabled bool) {
	if w <= 0 || h <= 0 {
		return
	}
	type togglePalette struct{ track, border, thumb uint32 }
	var palette togglePalette
	switch {
	case !enabled && on:
		palette = togglePalette{0x324260, 0x465575, 0x8b9cb9}
	case !enabled:
		palette = togglePalette{0x2a3038, 0x363e49, 0x75808d}
	case on && hovered:
		palette = togglePalette{0x5283ff, 0x82a6ff, 0xffffff}
	case on:
		palette = togglePalette{0x396cf4, 0x6490ff, 0xffffff}
	case hovered:
		palette = togglePalette{0x414e60, 0x62728a, 0xe4edfa}
	default:
		palette = togglePalette{0x333c49, 0x495564, 0xcbd6e6}
	}
	knob := float32(min(w, h)) * 0.5
	c.fillStrokeRoundRect(x, y, w, h, knob, palette.track, palette.border)
	cx := float32(x) + knob
	if on {
		cx = float32(x) + float32(w) - knob
	}
	c.fillCircle(cx, float32(y)+float32(h)*0.5, knob*0.73, palette.thumb, 255)
}

func (c *renderCanvas) drawBatteryIcon(x, y, w, h, pct int, known, charging bool) {
	if w <= 0 || h <= 0 {
		return
	}
	const (
		outlineColor = 0x91a2bb
		healthyColor = 0x61d2a0
		mediumColor  = 0xefbb70
		lowColor     = 0xf0777d
		chargingFill = 0x398b77
		chargingMark = 0xf3f8ff
	)
	l, t := float32(x), float32(y)
	fw, fh := float32(w), float32(h)
	terminal := max(1, fw*0.13)
	body := max(fw*0.5, fw-terminal)
	r := l + body
	stroke := min(min(body, fh)*0.25, max(1, fh*0.10))
	radius := min(body*0.25, fh*0.24)
	c.rasterFillRound(r, t+fh*0.32, l+fw, t+fh*0.68, fh*0.10, outlineColor, 255)
	c.rasterStrokeRound(l, t, r, t+fh, radius, stroke, outlineColor, 255)
	cx, cy := l+body*0.5, t+fh*0.5
	if known && pct > 0 {
		pad := stroke + min(fh, body)*0.06
		fillW := (body - 2*pad) * float32(min(pct, 100)) / 100
		fillColor := uint32(healthyColor)
		switch {
		case charging:
			fillColor = chargingFill
		case pct <= 20:
			fillColor = lowColor
		case pct <= 45:
			fillColor = mediumColor
		}
		c.rasterFillRound(l+pad, t+pad, l+pad+fillW, t+fh-pad, max(0, radius-pad), fillColor, 255)
	}
	scale := min(body, fh)
	if charging {
		width := max(1, scale*0.11)
		c.drawLineAA(cx+scale*0.09, cy-scale*0.29, cx-scale*0.12, cy, width, chargingMark, 255)
		c.drawLineAA(cx-scale*0.12, cy, cx+scale*0.13, cy, width, chargingMark, 255)
		c.drawLineAA(cx+scale*0.13, cy, cx-scale*0.08, cy+scale*0.29, width, chargingMark, 255)
	} else if !known {
		c.drawLineAA(cx-scale*0.17, cy, cx+scale*0.17, cy, max(1, scale*0.10), outlineColor, 255)
	}
}

func (c *renderCanvas) drawVectorIcon(name string, x, y, size int, color uint32, alpha uint8) {
	if size <= 0 || alpha == 0 || x >= c.w || y >= c.h || x <= -size || y <= -size {
		return
	}
	if alpha == 255 {
		c.rasterIcon(name, float32(x), float32(y), float32(size)/24, color)
		return
	}

	// At reduced opacity, composite the icon as a unit. Otherwise overlapping
	// segments (e.g. the center of a plus) become brighter than the given alpha.
	// Small, fixed stack tiles also handle icons bigger than the usual toolbar
	// size without allocating a surface or making clipping depend on icon size.
	const tile = 32
	var scratch [tile * tile * 4]byte
	x0, x1 := rasterClipExtent(x, size, c.w)
	y0, y1 := rasterClipExtent(y, size, c.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.flushGDI()
	for yy := y0; yy < y1; yy += tile {
		for xx := x0; xx < x1; xx += tile {
			w, h := min(tile, x1-xx), min(tile, y1-yy)
			mask := renderCanvas{w: w, h: h, bits: scratch[:w*h*4]}
			clear(mask.bits)
			mask.rasterIcon(name, float32(x)-float32(xx), float32(y)-float32(yy), float32(size)/24, 0xffffff)
			for row := range h {
				start := ((yy+row)*c.w + xx) * 4
				dst := c.bits[start : start+w*4]
				src := mask.bits[row*w*4 : (row+1)*w*4]
				for col := range w {
					coverage := src[col*4]
					if coverage == 0 {
						continue
					}
					a := uint32(coverage)*uint32(alpha) + 128
					rasterPaintPixel(dst[col*4:], color, (a+(a>>8))>>8)
				}
			}
		}
	}
}

func (c *renderCanvas) rasterIcon(name string, originX, originY, scale float32, color uint32) {
	width := 1.8 * scale
	line := func(x0, y0, x1, y1 float32) {
		c.drawLineAA(originX+x0*scale, originY+y0*scale, originX+x1*scale, originY+y1*scale, width, color, 255)
	}
	path := func(points ...float32) {
		for i := 2; i < len(points); i += 2 {
			line(points[i-2], points[i-1], points[i], points[i+1])
		}
	}
	box := func(l, t, r, b, radius float32) {
		c.rasterStrokeRound(originX+l*scale, originY+t*scale, originX+r*scale, originY+b*scale, radius*scale, width, color, 255)
	}
	ring := func(cx, cy, r float32) {
		c.strokeCircle(originX+cx*scale, originY+cy*scale, r*scale, width, color, 255)
	}
	dot := func(cx, cy, r float32) {
		c.fillCircle(originX+cx*scale, originY+cy*scale, r*scale, color, 255)
	}

	switch name {
	case "home":
		path(3, 11, 12, 3.5, 21, 11)
		path(5.5, 9, 5.5, 20, 10, 20, 10, 14.5, 14, 14.5, 14, 20, 18.5, 20, 18.5, 9)
	case "perf":
		path(4.5, 18, 3.5, 14.5, 4.5, 10.5, 7.5, 7, 12, 5.5, 16.5, 7, 19.5, 10.5, 20.5, 14.5, 19.5, 18)
		line(4.5, 18, 19.5, 18)
		line(12, 14.5, 16, 10)
		dot(12, 14.5, 1.35)
	case "tune":
		line(5, 4, 5, 9)
		line(5, 13, 5, 20)
		line(12, 4, 12, 13)
		line(12, 17, 12, 20)
		line(19, 4, 19, 7)
		line(19, 11, 19, 20)
		dot(5, 11, 2.15)
		dot(12, 15, 2.15)
		dot(19, 9, 2.15)
	case "bolt":
		path(13.5, 3, 5.5, 13, 12, 13, 10.5, 21, 18.5, 11, 12, 11, 13.5, 3)
	case "profiles":
		path(7, 5.5, 8.5, 3.5, 18.5, 3.5, 20.5, 5.5, 20.5, 16.5)
		box(3.5, 6.5, 17.5, 21, 2.6)
		line(7.5, 11, 13.5, 11)
		line(7.5, 15, 12, 15)
	case "info":
		ring(12, 12, 9.5)
		dot(12, 7.8, 1.15)
		line(12, 11.5, 12, 16.5)
	case "settings":
		ring(12, 12, 7.7)
		ring(12, 12, 3.4)
		for _, d := range [...]struct{ x, y float32 }{{1, 0}, {0.7071, 0.7071}, {0, 1}, {-0.7071, 0.7071}, {-1, 0}, {-0.7071, -0.7071}, {0, -1}, {0.7071, -0.7071}} {
			line(12+6.9*d.x, 12+6.9*d.y, 12+9.7*d.x, 12+9.7*d.y)
		}
	case "chevron-left":
		path(14.5, 6, 8.5, 12, 14.5, 18)
	case "chevron-right":
		path(9.5, 6, 15.5, 12, 9.5, 18)
	case "chevron-down":
		path(6, 9.5, 12, 15.5, 18, 9.5)
	case "plus":
		line(5, 12, 19, 12)
		line(12, 5, 12, 19)
	case "close":
		line(6, 6, 18, 18)
		line(18, 6, 6, 18)
	case "check":
		path(4.5, 12.5, 9.5, 17.5, 19.5, 7)
	case "copy":
		path(5, 16, 3.5, 14.5, 3.5, 5, 5, 3.5, 14.5, 3.5, 16, 5)
		box(7, 7, 21, 21, 2.5)
	case "trash":
		line(4, 6.5, 20, 6.5)
		path(9, 6.5, 9.5, 3.8, 14.5, 3.8, 15, 6.5)
		path(6, 7, 7, 19.5, 8.5, 21, 15.5, 21, 17, 19.5, 18, 7)
		line(10, 11, 10.4, 17)
		line(14, 11, 13.6, 17)
	case "arrow-up-right":
		line(5.5, 18.5, 18.5, 5.5)
		path(10, 5.5, 18.5, 5.5, 18.5, 14)
	case "grip":
		for i := range 3 {
			y := 6 + 6*float32(i)
			dot(9, y, 1.45)
			dot(15, y, 1.45)
		}
	case "power":
		line(12, 3, 12, 11)
		path(7, 6.3, 4.5, 9.4, 4, 13.2, 5.6, 17.3, 8.4, 19.5, 12, 20.4, 15.6, 19.5, 18.4, 17.3, 20, 13.2, 19.5, 9.4, 17, 6.3)
	case "mouse":
		box(5.5, 2.8, 18.5, 21.2, 6.5)
		line(12, 6.5, 12, 10.5)
	case "headset":
		// Clip the lower half of an SDF ring to form an arc. Short vertical
		// extensions join the arc to the rounded cushion outlines.
		cy := originY + 11*scale
		c.rasterDrawRound(originX+3*scale, originY+2*scale, originX+21*scale, originY+20*scale,
			9*scale, min(c.h, int(cy+0.5)), rasterRoundStyle{border: color, alpha: 255, stroke: width, outline: true})
		line(3.9, 10.5, 3.9, 13)
		line(20.1, 10.5, 20.1, 13)
		box(3.2, 12, 8.3, 19, 2.55)
		box(15.7, 12, 20.8, 19, 2.55)
		path(19, 19, 17, 21, 12.5, 21)
	case "download":
		path(4.5, 15, 4.5, 19, 6, 20.5, 18, 20.5, 19.5, 19, 19.5, 15)
		line(12, 3.5, 12, 15.5)
		path(7.5, 11, 12, 15.5, 16.5, 11)
	case "target":
		ring(12, 12, 8.3)
		dot(12, 12, 2.2)
		line(12, 2.5, 12, 6.3)
		line(12, 17.7, 12, 21.5)
		line(2.5, 12, 6.3, 12)
		line(17.7, 12, 21.5, 12)
	}
}
