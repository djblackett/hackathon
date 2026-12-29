package picprint

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func TestMain(m *testing.M) {
	WorkerMain()
	os.Exit(m.Run())
}

// scene has detail of every size and no symmetry.
func scene(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			v := 128 + 45*math.Sin(9*fx+4*fy*fx) + 35*math.Cos(17*fy*fy+5*fx) + 25*math.Sin(37*fx*fy+23*fx)*math.Cos(31*fy)
			if int(fx*11+fy*3)%4 == 1 && int(fy*9)%3 == 0 {
				v /= 2
			}
			v = max(0, min(255, v))
			m.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v * .8), uint8(255 - v), 255})
		}
	}
	return m
}

func file(t testing.TB, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func asPNG(m image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

func asJPEG(m image.Image, q int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: q})
	return b.Bytes()
}

// tagged stores an orientation in a JPEG.
func tagged(b []byte, turn int) []byte {
	x := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00")
	x = append(x, byte(turn), 0, 0, 0, 0, 0, 0, 0)
	seg := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(x)+2))
	return slices.Concat(b[:2], seg, x, b[2:])
}

func turn(m *image.NRGBA, t relate.Turn) *image.NRGBA {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	ww, wh := w, h
	if t >= 5 {
		ww, wh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ww, wh))
	for y := range wh {
		for x := range ww {
			sx, sy := source(x, y, w, h, t)
			out.SetNRGBA(x, y, m.NRGBAAt(sx, sy))
		}
	}
	return out
}

func far(a, b relate.Look) int { return bits.OnesCount64(a.P^b.P) + bits.OnesCount64(a.D^b.D) }

func worst(a, b []uint8) (d int) {
	for i := range a {
		d = max(d, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
	}
	return d
}

func TestCellsCountPixelsByTheirShare(t *testing.T) {
	// 5 pixels in 2 cells: the middle one belongs to both.
	b := newBoxes(0, 0, 5, 1, 2, 1, 1)
	b.add(0, []uint8{10, 20, 100, 30, 60})
	got := b.out(2.5)
	if got[0] != 32 || got[1] != 56 { // (10+20+50)/2.5 and (50+30+60)/2.5
		t.Errorf("%v", got)
	}
	// The same rule over rows, and a cell smaller than a pixel.
	b = newBoxes(0, 0, 1, 3, 2, 2, 1)
	for y, v := range []uint8{10, 40, 100} {
		b.add(y, []uint8{v})
	}
	if got = b.out(.75); !slices.Equal(got, []uint8{20, 20, 80, 80}) {
		t.Errorf("%v", got)
	}
}

func TestPrintOfOnePictureInManyForms(t *testing.T) {
	src := scene(640, 420)
	want := Read(context.Background(), file(t, "a", asPNG(src)), true)
	if p := want.Picture; p.Outcome != relate.Whole || p.Width != 640 || p.Height != 420 || p.Pixels != Digest(src) || p.Looks == nil || len(p.Strips) != 3 || p.Known != [4]float32{0, 0, 1, 1} || len(want.Marks) < 20 {
		t.Fatalf("%+v, %d marks", p, len(want.Marks))
	}
	for _, x := range []struct {
		name string
		b    []byte
	}{
		{"jpeg", asJPEG(src, 60)},
		{"shown upright by a stored orientation", tagged(asJPEG(turn(src, 8), 95), 6)},
		{"mirrored twice", tagged(asJPEG(turn(src, 2), 95), 2)},
		{"transposed twice", tagged(asJPEG(turn(src, 5), 95), 5)},
	} {
		got := Read(context.Background(), file(t, "b", x.b), false)
		if p := got.Picture; p.Width != 640 || p.Height != 420 || p.Pixels == want.Picture.Pixels || p.Looks == nil || far(p.Looks[0], want.Picture.Looks[0]) > 3 {
			t.Errorf("%s: %+v", x.name, p)
			continue
		}
		if d := worst(got.Raster.Luma, want.Raster.Luma); d > 30 {
			t.Errorf("%s: the rasters differ by up to %d", x.name, d)
		}
		if d := worst(got.Raster.Cb, want.Raster.Cb) + worst(got.Raster.Cr, want.Raster.Cr); d > 24 {
			t.Errorf("%s: the colours differ by up to %d", x.name, d)
		}
	}
	for k := relate.Turn(1); k <= 8; k++ {
		// What Looks calls position k is the picture after that turn.
		got := Read(context.Background(), file(t, "c", asPNG(turn(src, k))), false)
		if far(got.Picture.Looks[0], want.Picture.Looks[k-1]) > 2 {
			t.Errorf("position %d is not the turned picture", k)
		}
	}
}

// A view of the original has to equal the cropped and turned copy.
func TestDetailIsWhatACopyShows(t *testing.T) {
	src := scene(600, 400)
	for _, stored := range []relate.Turn{1, 6, 3} {
		back := map[relate.Turn]relate.Turn{1: 1, 6: 8, 3: 3}[stored]
		p := file(t, "a", tagged(asJPEG(turn(src, back), 100), int(stored)))
		for k := relate.Turn(1); k <= 8; k++ {
			v := relate.View{Left: .25, Top: .25, Right: .75, Bottom: .75, Turn: k}
			w, h := 150, 100
			if k >= 5 {
				w, h = h, w
			}
			got := Detail(context.Background(), p, v, w, h)
			part := image.NewNRGBA(image.Rect(0, 0, 300, 200))
			for y := range 200 {
				copy(part.Pix[y*part.Stride:][:4*300], src.Pix[src.PixOffset(150, 100+y):])
			}
			want := Detail(context.Background(), file(t, "b", asPNG(turn(part, k))), relate.View{Right: 1, Bottom: 1}, w, h)
			if got == nil || want == nil || got.W != w || worst(got.Luma, want.Luma) > 12 {
				t.Errorf("stored as %d, position %d: %v", stored, k, got != nil && want != nil)
			}
		}
	}
}

func TestDamagedPicturesKeepTheirRows(t *testing.T) {
	src := scene(500, 400)
	b := asJPEG(src, 90)
	whole := Read(context.Background(), file(t, "a", b), false)
	cut := Read(context.Background(), file(t, "b", b[:len(b)*6/10]), true)
	p := cut.Picture
	if p.Outcome != relate.Partly || p.Pixels != "" || p.Looks != nil || p.Known[3] < .4 || p.Known[3] > .8 || p.Width != 500 || p.Height != 400 || len(cut.Marks) != 0 {
		t.Fatalf("%+v", p)
	}
	if n := int(p.Known[3] * 4); len(p.Strips) != n || n < 1 || far(p.Strips[n-1], whole.Picture.Strips[n-1]) > 2 {
		t.Errorf("%d strips of %v", len(p.Strips), p.Known)
	}
	// Rows that were not read stay black, so they cannot look like a match.
	if cut.Raster.Luma[255*256+10] != 0 {
		t.Error("the missing part is not empty")
	}
}

func TestPicturesWithTooLittleToCompare(t *testing.T) {
	plain := image.NewGray(image.Rect(0, 0, 300, 200))
	for _, m := range []image.Image{plain, scene(20, 200)} {
		p := Read(context.Background(), file(t, "a", asPNG(m)), true)
		if p.Picture.Pixels == "" || p.Picture.Looks != nil || p.Raster != nil || len(p.Marks) > 0 {
			t.Errorf("%+v", p.Picture)
		}
	}
	if p := Read(context.Background(), file(t, "a", []byte("no picture at all")), true); p.Picture.Outcome != relate.Plain {
		t.Errorf("%+v", p.Picture)
	}
	if p := Read(context.Background(), filepath.Join(t.TempDir(), "gone"), true); p.Picture.Outcome != relate.Failed {
		t.Errorf("%+v", p.Picture)
	}
}

func TestColourProfilesAreToldApart(t *testing.T) {
	b := asPNG(scene(64, 64))
	chunk := func(id string, body []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
		return append(append(append(out, id...), body...), 0, 0, 0, 0) // checksum of an ancillary chunk
	}
	gamma := slices.Concat(b[:33], chunk("gAMA", []byte{0, 0, 0xb1, 0x8f}), b[33:])
	if imaging.Profile("png", b) != "" || imaging.Profile("png", gamma) == "" {
		t.Error("the stored gamma was not seen")
	}
	j := asJPEG(scene(64, 64), 90)
	icc := slices.Concat(j[:2], []byte{0xff, 0xe2, 0, 20}, []byte("ICC_PROFILE\x00\x01\x01abcd"), j[2:])
	if imaging.Profile("jpeg", j) != "" || imaging.Profile("jpeg", icc) == "" {
		t.Error("the stored profile was not seen")
	}
}

func TestWorkerAnswersAsTheFunctionsDo(t *testing.T) {
	r := NewReader()
	defer r.Close()
	path := file(t, "a", asPNG(scene(300, 200)))
	want := Read(context.Background(), path, true)
	got, err := r.Read(context.Background(), path, time.Minute, true)
	if err != nil || got.Picture.Pixels != want.Picture.Pixels || got.Picture.Looks == nil || *got.Picture.Looks != *want.Picture.Looks || !slices.Equal(got.Marks, want.Marks) || !slices.Equal(got.Raster.Luma, want.Raster.Luma) {
		t.Errorf("%v %+v", err, got.Picture)
	}
	if d := r.Detail(context.Background(), path, time.Minute, relate.View{Right: 1, Bottom: 1}, 30, 20); d == nil || d.W != 30 || len(d.Luma) != 600 {
		t.Errorf("%+v", d)
	}
	if n := r.Need(context.Background(), path, time.Minute); n < working+3*4*300*200 || n > working+4*4*300*200 {
		t.Errorf("%d bytes", n)
	}
	if d := r.Detail(context.Background(), path, time.Minute, relate.View{Right: 1, Bottom: 1}, 3000, 3000); d != nil {
		t.Error("a detail of any size is given")
	}
}
