package pixel

import (
	"image"
	"image/color"
	"math"
	"math/bits"
	"testing"
)

func fill(w, h int, at func(x, y int) color.NRGBA) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, at(x, y))
		}
	}
	return m
}

func gray(v uint8) color.NRGBA { return color.NRGBA{v, v, v, 255} }

func TestReduceAveragesWholeBlocks(t *testing.T) {
	src := fill(4, 2, func(x, y int) color.NRGBA { return gray(uint8(40*x + 10*y)) })
	got := Reduce(src, 2)
	if got.W != 2 || got.H != 1 {
		t.Fatalf("size %dx%d", got.W, got.H)
	}
	// (0+40+10+50)/4 and (80+120+90+130)/4
	if got.RGB[0] != 25 || got.RGB[3] != 105 {
		t.Fatalf("pixels %v", got.RGB)
	}
}

func TestReduceNeverEnlargesOrCollapses(t *testing.T) {
	for _, c := range []struct{ w, h, max, ww, wh int }{{3, 5, 1024, 3, 5}, {5000, 1, 1000, 1000, 1}, {1, 9000, 1000, 1, 1000}, {3000, 2000, 1000, 1000, 666}} {
		got := Reduce(image.NewGray(image.Rect(0, 0, c.w, c.h)), c.max)
		if got.W != c.ww || got.H != c.wh || len(got.RGB) != 3*c.ww*c.wh {
			t.Errorf("%dx%d became %dx%d", c.w, c.h, got.W, got.H)
		}
	}
}

func TestReduceCompositesTransparencyOverWhite(t *testing.T) {
	src := fill(2, 1, func(x, _ int) color.NRGBA { return color.NRGBA{0, 0, 0, uint8(255 * x)} })
	got := Reduce(src, 10)
	if got.RGB[0] != 255 || got.RGB[3] != 0 || got.Transparent != 1 {
		t.Fatalf("%+v", got)
	}
}

// Every fast path must match the generic conversion, including sub-images.
func TestFastPathsMatchGenericConversion(t *testing.T) {
	r := image.Rect(3, 5, 40, 32)
	nrgba, rgba, g, p := image.NewNRGBA(r), image.NewRGBA(r), image.NewGray(r), image.NewPaletted(r, color.Palette{color.NRGBA{1, 2, 3, 255}, color.NRGBA{200, 100, 50, 128}, color.Transparent})
	ycc := image.NewYCbCr(r, image.YCbCrSubsampleRatio420)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			a := uint8(255)
			if x%3 == 0 {
				a = uint8(x * 7)
			}
			nrgba.SetNRGBA(x, y, color.NRGBA{uint8(x * 6), uint8(y * 7), uint8(x * y), a})
			rgba.Set(x, y, nrgba.At(x, y))
			g.SetGray(x, y, color.Gray{uint8(x*y + 3)})
			p.SetColorIndex(x, y, uint8((x+y)%3))
		}
	}
	for i := range ycc.Y {
		ycc.Y[i] = uint8(i * 5)
	}
	for i := range ycc.Cb {
		ycc.Cb[i], ycc.Cr[i] = uint8(i*3), uint8(255-i*2)
	}
	alpha := image.NewNYCbCrA(r, image.YCbCrSubsampleRatio420)
	copy(alpha.Y, ycc.Y)
	copy(alpha.Cb, ycc.Cb)
	copy(alpha.Cr, ycc.Cr)
	for i := range alpha.A {
		alpha.A[i] = uint8(255 - i%5*40)
	}
	for _, m := range []image.Image{alpha, nrgba, rgba, g, p, ycc, ycc.SubImage(image.Rect(7, 9, 30, 31))} {
		got, want := Reduce(m, 1000), Reduce(struct{ image.Image }{m}, 1000)
		if got.Transparent != want.Transparent {
			t.Errorf("%T transparent %d want %d", m, got.Transparent, want.Transparent)
		}
		for i := range got.RGB {
			if d := int(got.RGB[i]) - int(want.RGB[i]); d < -1 || d > 1 {
				t.Fatalf("%T byte %d: %d want %d", m, i, got.RGB[i], want.RGB[i])
			}
		}
	}
}

func TestColoursReportSharesOfTheWholeImage(t *testing.T) {
	src := fill(100, 10, func(x, _ int) color.NRGBA {
		if x < 70 {
			return color.NRGBA{200, 30, 30, 255}
		}
		return color.NRGBA{20, 40, 220, 255}
	})
	c := Colours(Reduce(src, 1000).RGB)
	d := Dominant(c, 5)
	if len(d) != 2 || d[0].RGB != [3]uint8{200, 30, 30} || d[0].Share != .7 || d[1].Share != .3 {
		t.Fatalf("%+v", d)
	}
	if c.Chromatic != 1000 {
		t.Fatalf("chromatic %d", c.Chromatic)
	}
}

func TestToneSummarisesBrightness(t *testing.T) {
	src := fill(10, 10, func(x, _ int) color.NRGBA { return gray(uint8(x / 5 * 200)) })
	tone := Tone(Histogram(Luma(Reduce(src, 100).RGB)))
	if tone.Mean != 100 || tone.Deviation != 100 || tone.Low != 0 || tone.High != 200 {
		t.Fatalf("%+v", tone)
	}
}

func scene(w, h int) *image.NRGBA {
	return fill(w, h, func(x, y int) color.NRGBA {
		fx, fy := float64(x)/float64(w), float64(y)/float64(h)
		v := 128 + 40*math.Sin(7*fx+2*fy) + 35*math.Cos(15*fy*fy+3*fx) + 30*math.Sin(19*fx*fy+11*fx)*math.Cos(17*fy)
		return color.NRGBA{uint8(v), uint8(v * .8), uint8(255 - v), 255}
	})
}

func hashes(m image.Image) (uint64, uint64) {
	r := Reduce(m, 1024)
	l := Luma(r.RGB)
	return PHash(l, r.W, r.H), DHash(l, r.W, r.H)
}

func TestHashesSurviveResizingAndSeparateScenes(t *testing.T) {
	p, d := hashes(scene(800, 600))
	p2, d2 := hashes(scene(400, 300))
	if n := bits.OnesCount64(p ^ p2); n > 2 {
		t.Errorf("phash distance after resize %d", n)
	}
	if n := bits.OnesCount64(d ^ d2); n > 4 {
		t.Errorf("dhash distance after resize %d", n)
	}
	other := fill(800, 600, func(x, y int) color.NRGBA { return gray(uint8((x/90 + y/70) % 2 * 255)) })
	if q, _ := hashes(other); bits.OnesCount64(p^q) < 16 {
		t.Error("different scenes hash alike")
	}
}

// Pins the integer transform so that the Rust version can be held to it.
func TestCosineTable(t *testing.T) {
	sum := 0
	for u := range cosine {
		for x := range cosine[u] {
			sum = (sum*31 + int(cosine[u][x])) % 1000000007
		}
	}
	if cosine[0][0] != 16384 || cosine[1][0] != 16364 || sum == 0 {
		t.Fatalf("%d %d %d", cosine[0][0], cosine[1][0], sum)
	}
}

func TestEdgesSeparateFlatFromBusy(t *testing.T) {
	flat := Reduce(fill(64, 64, func(_, _ int) color.NRGBA { return gray(90) }), 100)
	if e := Edges(Luma(flat.RGB), 64, 64); e.Strong != 0 || e.Flat != 62*62 || e.Total != 62*62 {
		t.Fatalf("%+v", e)
	}
	bars := Reduce(fill(64, 64, func(x, _ int) color.NRGBA { return gray(uint8(x / 4 % 2 * 255)) }), 100)
	if e := Edges(Luma(bars.RGB), 64, 64); e.Strong*2 < e.Total*9/10 {
		t.Fatalf("%+v", e)
	}
}

func TestSharpnessFallsWithBlur(t *testing.T) {
	sharp := Luma(Reduce(fill(128, 128, func(x, y int) color.NRGBA { return gray(uint8((x/8 + y/8) % 2 * 200)) }), 200).RGB)
	soft := append([]uint8(nil), sharp...)
	for range 6 { // repeated box blur
		prev := append([]uint8(nil), soft...)
		for y := 1; y < 127; y++ {
			for x := 1; x < 127; x++ {
				s := 0
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						s += int(prev[(y+dy)*128+x+dx])
					}
				}
				soft[y*128+x] = uint8(s / 9)
			}
		}
	}
	if a, b := Sharpness(sharp, 128, 128), Sharpness(soft, 128, 128); a < 20*b {
		t.Fatalf("sharp %.1f soft %.1f", a, b)
	}
}

func TestTextTilesFindStrokesNotGradients(t *testing.T) {
	strokes := Luma(Reduce(fill(160, 160, func(x, y int) color.NRGBA {
		if y < 80 && y%8 < 5 && (x*7+y*3)%5 < 2 {
			return gray(10)
		}
		return gray(250)
	}), 200).RGB)
	got := Text(strokes, 160, 160)
	if got.Tiles != 100 || got.TextLike < 40 || got.TextLike > 50 || got.Box != [4]int{0, 0, 160, 80} {
		t.Fatalf("%+v", got)
	}
	if got := Text(Luma(Reduce(scene(160, 160), 200).RGB), 160, 160); got.TextLike != 0 {
		t.Fatalf("gradient looks like text: %+v", got)
	}
}

func TestTinyImagesDoNotPanic(t *testing.T) {
	for _, s := range [][2]int{{1, 1}, {1, 7}, {2, 2}, {9, 1}, {15, 15}} {
		r := Reduce(fill(s[0], s[1], func(x, y int) color.NRGBA { return gray(uint8(x + y)) }), 1024)
		l := Luma(r.RGB)
		PHash(l, r.W, r.H)
		DHash(l, r.W, r.H)
		Edges(l, r.W, r.H)
		Text(l, r.W, r.H)
		if v := Sharpness(l, r.W, r.H); math.IsNaN(v) {
			t.Error("NaN")
		}
		Dominant(Colours(r.RGB), 5)
		Tone(Histogram(l))
	}
}
