package parts

import (
	"archive/zip"
	"bytes"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func noise(seed uint64, w, h int) image.Image {
	r := rand.New(rand.NewPCG(seed, 1))
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = byte(r.Uint32())
	}
	return m
}

func encoded(t *testing.T) map[string][]byte {
	t.Helper()
	var j, p, g, z bytes.Buffer
	if err := jpeg.Encode(&j, noise(1, 200, 200), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&p, noise(2, 100, 100)); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&g, noise(3, 100, 100), nil); err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(&z)
	f, _ := w.Create("a.bin")
	f.Write(j.Bytes())
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	pdf := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("1 0 obj << >> endobj\n"), 500)...)
	pdf = append(pdf, "startxref\n9\n%%EOF\n"...)
	riff := append([]byte("RIFF\x00\x10\x00\x00WAVE"), bytes.Repeat([]byte{7}, 0x1000-4)...)
	mp4 := append([]byte("\x00\x00\x00\x10ftypisom\x00\x00\x00\x00\x00\x00\x10\x08mdat"), bytes.Repeat([]byte{9}, 0x1000)...)
	return map[string][]byte{"jpeg": j.Bytes(), "png": p.Bytes(), "gif": g.Bytes(), "zip": z.Bytes(), "pdf": pdf, "riff": riff, "mp4": mp4}
}

func shapeOf(b []byte) relate.End { return shape(bytes.NewReader(b), int64(len(b))) }

func TestShapeTellsWholeFromBroken(t *testing.T) {
	for name, b := range encoded(t) {
		if got := shapeOf(b); got.State != relate.EndWhole {
			t.Errorf("%s whole: %+v", name, got)
		}
		cut := b[:len(b)*2/3]
		if got := shapeOf(cut); got.State != relate.EndBroken || got.Why == "" {
			t.Errorf("%s cut: %+v", name, got)
		}
		padded := append(bytes.Clone(b), make([]byte, 5000)...)
		if got := shapeOf(padded); got.State != relate.EndWhole {
			t.Errorf("%s with zeros after it: %+v", name, got)
		}
		paddedCut := append(bytes.Clone(cut), make([]byte, 200)...)
		if got := shapeOf(paddedCut); got.State != relate.EndBroken && name != "riff" && name != "mp4" {
			t.Errorf("%s cut and padded: %+v", name, got)
		}
	}
}

func TestShapeFindsWherePictureDataStarts(t *testing.T) {
	all := encoded(t)
	for _, name := range []string{"jpeg", "png", "gif"} {
		got := shapeOf(all[name][:len(all[name])/2])
		if got.Header <= 0 || got.Header > 2000 {
			t.Errorf("%s: header ends at %d", name, got.Header)
		}
	}
}

func TestShapeMarksPicturesCutBeforeTheirData(t *testing.T) {
	all := encoded(t)
	for _, name := range []string{"jpeg", "png", "gif"} {
		if got := shapeOf(all[name][:12]); got.State != relate.EndBroken || got.Header != -1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestShapeChecksThePNGChecksums(t *testing.T) {
	b := bytes.Clone(encoded(t)["png"])
	b[len(b)/2] ^= 0x55
	if got := shapeOf(b); got.State != relate.EndBroken || !strings.Contains(got.Why, "checksum") {
		t.Errorf("%+v", got)
	}
}

func TestShapeSaysNothingAboutOtherFormats(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("just some text\n"), bytes.Repeat([]byte{1}, 5000)} {
		if got := shapeOf(b); got.State != relate.EndUnchecked {
			t.Errorf("%q: %+v", b[:min(len(b), 8)], got)
		}
	}
}

func TestShapeSurvivesDamage(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 4))
	for _, b := range encoded(t) {
		for range 3000 {
			m := bytes.Clone(b[:r.IntN(len(b))+1])
			for range r.IntN(8) {
				m[r.IntN(len(m))] = byte(r.Uint32())
			}
			shapeOf(m) // must return
		}
	}
}
