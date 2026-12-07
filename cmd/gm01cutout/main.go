// Command gm01cutout extracts the GM01 headset from its 1440×1440 product PNG.
// Usage: go run ./cmd/gm01cutout [-preview preview.png] source.png output.png
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
)

const (
	maxSide    = 520
	padding    = 8 // Source pixels; also leaves room for the resampling kernel.
	matteBand  = 3
	sampleSpan = 6
)

func main() {
	log.SetFlags(0)
	preview := flag.String("preview", "", "optional PNG preview composited over #141A24")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: gm01cutout [-preview preview.png] source.png output.png")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), flag.Arg(1), *preview); err != nil {
		log.Fatal(err)
	}
}

func run(source, output, preview string) error {
	f, err := os.Open(source)
	if err != nil {
		return err
	}
	src, err := png.Decode(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("decode %s: %w", source, err)
	}
	if src.Bounds() != image.Rect(0, 0, 1440, 1440) {
		return fmt.Errorf("expected a 1440×1440 product image, got %v", src.Bounds())
	}

	// The requested crop coordinates are inclusive.
	safe := image.Rect(595, 300, 1406, 1246)
	pixels := image.NewNRGBA(safe)
	draw.Draw(pixels, safe, src, safe.Min, draw.Src)
	// These seeds are in closed openings in the product photo, in source
	// coordinates. Other enclosed whites (notably the silver cup highlight)
	// are part of the headset, not holes.
	masked, bounds := cutout(pixels,
		image.Pt(1051, 623), // Headband D.
		image.Pt(793, 774),  // Left red yoke slot.
		image.Pt(1347, 900), // Right red yoke slot.
		image.Pt(820, 665), image.Pt(818, 683), image.Pt(818, 755), // Left coil loops.
		image.Pt(1313, 809), // Gap below the right coil.
	)
	if bounds.Empty() {
		return fmt.Errorf("no foreground found in %s", source)
	}
	trimmed := masked.SubImage(bounds.Inset(-padding).Intersect(safe)).(*image.NRGBA)
	asset := downsample(trimmed)
	if err := savePNG(output, asset); err != nil {
		return err
	}
	if preview != "" {
		composite := image.NewRGBA(asset.Bounds())
		draw.Draw(composite, composite.Bounds(), image.NewUniform(color.RGBA{R: 0x14, G: 0x1a, B: 0x24, A: 255}), image.Point{}, draw.Src)
		draw.Draw(composite, composite.Bounds(), asset, image.Point{}, draw.Over)
		if err := savePNG(preview, composite); err != nil {
			return err
		}
	}
	fmt.Printf("%s: %d×%d (source foreground %v)\n", output, asset.Bounds().Dx(), asset.Bounds().Dy(), bounds)
	return nil
}

func savePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	encodeErr := png.Encode(f, img)
	closeErr := f.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode %s: %w", path, encodeErr)
	}
	return closeErr
}

type pixelClass uint8

const (
	foreground pixelClass = iota
	whiteCandidate
	background
)

// classifyBackground marks only near-white components connected to the crop
// border or to a known opening. Include diagonal neighbors so thin diagonal
// gaps in the coils don't split an opening into multiple components.
func classifyBackground(src *image.NRGBA, holes []image.Point) []pixelClass {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	classes := make([]pixelClass, w*h)
	if b.Empty() {
		return classes
	}
	for i := range classes {
		p := src.NRGBAAt(b.Min.X+i%w, b.Min.Y+i/w)
		lo, hi := min(p.R, p.G, p.B), max(p.R, p.G, p.B)
		if lo >= 246 && hi-lo <= 10 {
			classes[i] = whiteCandidate
		}
	}

	var pending []int
	visit := func(i int) {
		if classes[i] == whiteCandidate {
			classes[i] = background
			pending = append(pending, i)
		}
	}
	for x := range w {
		visit(x)
		visit((h-1)*w + x)
	}
	for y := 1; y < h-1; y++ {
		visit(y * w)
		visit(y*w + w - 1)
	}
	for _, p := range holes {
		if p.In(b) {
			visit((p.Y-b.Min.Y)*w + p.X - b.Min.X)
		}
	}
	for len(pending) > 0 {
		i := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		x, y := i%w, i/w
		for ny := max(0, y-1); ny <= min(h-1, y+1); ny++ {
			for nx := max(0, x-1); nx <= min(w-1, x+1); nx++ {
				visit(ny*w + nx)
			}
		}
	}
	return classes
}

func cutout(src *image.NRGBA, holes ...image.Point) (*image.NRGBA, image.Rectangle) {
	b := src.Bounds()
	w := b.Dx()
	classes := classifyBackground(src, holes)
	index := func(x, y int) int { return (y-b.Min.Y)*w + x - b.Min.X }

	// Record how many pixels separate each foreground pixel from the background
	// mask, capped outside the matte band. Keep the rest of the headset opaque.
	depth := make([]uint8, len(classes))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := index(x, y)
			if classes[i] == background {
				continue
			}
			d := matteBand + 1
			for dy := max(-matteBand, b.Min.Y-y); dy <= min(matteBand, b.Max.Y-1-y); dy++ {
				for dx := max(-matteBand, b.Min.X-x); dx <= min(matteBand, b.Max.X-1-x); dx++ {
					if classes[i+dy*w+dx] == background {
						d = min(d, max(abs(dx), abs(dy)))
					}
				}
			}
			depth[i] = uint8(d)
		}
	}

	out := image.NewNRGBA(b)
	var bounds image.Rectangle
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := index(x, y)
			if depth[i] == 0 {
				continue
			}
			p := src.NRGBAAt(x, y)
			if depth[i] <= matteBand {
				// Use a nearby un-matted color as the foreground estimate. If the
				// feature is too thin to have an interior, use its deepest nearby
				// sample (or itself), rather than eroding it to meet an assumed color.
				fx, fy := x, y
				bestDepth, bestDistance := depth[i], 0
				for dy := max(-sampleSpan, b.Min.Y-y); dy <= min(sampleSpan, b.Max.Y-1-y); dy++ {
					for dx := max(-sampleSpan, b.Min.X-x); dx <= min(sampleSpan, b.Max.X-1-x); dx++ {
						distance := dx*dx + dy*dy
						d := depth[i+dy*w+dx]
						if distance <= sampleSpan*sampleSpan && (d > bestDepth || d == bestDepth && distance < bestDistance) {
							fx, fy, bestDepth, bestDistance = x+dx, y+dy, d, distance
						}
					}
				}
				p = unmatte(p, src.NRGBAAt(fx, fy))
			}
			out.SetNRGBA(x, y, p)
			bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
		}
	}
	return out, bounds
}

func abs(n int) int {
	return max(n, -n)
}

func unmatte(p, foreground color.NRGBA) color.NRGBA {
	// Project the observed white-to-pixel difference onto the estimated
	// white-to-foreground difference. Bound coverage so the inverse blend
	// can reproduce each channel without clipping a saturated color.
	r, g, b := float64(255-p.R), float64(255-p.G), float64(255-p.B)
	fr, fg, fb := float64(255-foreground.R), float64(255-foreground.G), float64(255-foreground.B)
	coverage := max(max(r, g, b)/255, min(1, (r*fr+g*fg+b*fb)/(fr*fr+fg*fg+fb*fb)))
	alpha := uint8(math.Ceil(255 * coverage))
	a := float64(alpha) / 255
	// Cfg = (C - (1 - alpha)*255) / alpha = 255 - (255-C)/alpha.
	return color.NRGBA{R: quantize(255 - r/a), G: quantize(255 - g/a), B: quantize(255 - b/a), A: alpha}
}

func quantize(v float64) uint8 {
	return uint8(math.Round(max(0, min(255, v))))
}

type tap struct {
	index  int
	weight float64
}

// lanczosWeights expands the filter radius for minification to suppress aliasing.
func lanczosWeights(input, output int) [][]tap {
	weights := make([][]tap, output)
	scale := float64(input) / float64(output)
	for i := range weights {
		center := (float64(i)+0.5)*scale - 0.5
		left := max(0, int(math.Ceil(center-3*scale)))
		right := min(input-1, int(math.Floor(center+3*scale)))
		var total float64
		weights[i] = make([]tap, 0, right-left+1)
		for j := left; j <= right; j++ {
			x := (center - float64(j)) / scale
			weight := sinc(x) * sinc(x/3)
			weights[i] = append(weights[i], tap{j, weight})
			total += weight
		}
		for j := range weights[i] {
			weights[i][j].weight /= total
		}
	}
	return weights
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	x *= math.Pi
	return math.Sin(x) / x
}

type premultiplied struct{ r, g, b, a float64 }

func downsample(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := max(w, h)
	outW, outH := (w*maxSide+longest/2)/longest, (h*maxSide+longest/2)/longest
	wx, wy := lanczosWeights(w, outW), lanczosWeights(h, outH)
	// Filter RGB premultiplied by alpha so transparent pixels never donate
	// color. Keep full precision until both passes are complete.
	rows := make([]premultiplied, outW*h)
	for y := range h {
		for x, weights := range wx {
			var v premultiplied
			for _, t := range weights {
				p := src.NRGBAAt(b.Min.X+t.index, b.Min.Y+y)
				a := float64(p.A) * t.weight
				v.r += float64(p.R) * a
				v.g += float64(p.G) * a
				v.b += float64(p.B) * a
				v.a += a
			}
			rows[y*outW+x] = v
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for y, weights := range wy {
		for x := 0; x < outW; x++ {
			var v premultiplied
			for _, t := range weights {
				p := rows[t.index*outW+x]
				v.r += p.r * t.weight
				v.g += p.g * t.weight
				v.b += p.b * t.weight
				v.a += p.a * t.weight
			}
			if a := quantize(v.a); a != 0 {
				out.SetNRGBA(x, y, color.NRGBA{R: quantize(v.r / v.a), G: quantize(v.g / v.a), B: quantize(v.b / v.a), A: a})
			}
		}
	}
	return out
}
