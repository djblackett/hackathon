package picprint

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// noise is a picture without any plain area.
func noise(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	x := uint32(1)
	for i := range m.Pix {
		x = x*1664525 + 1013904223
		if m.Pix[i] = uint8(x >> 24); i%4 == 3 {
			m.Pix[i] = 255
		}
	}
	return m
}

// slow hides the type of a picture, so that only At is left.
type slow struct{ image.Image }

func TestDigestDependsOnPixelsAlone(t *testing.T) {
	src := noise(37, 21)
	want := Digest(src)
	rgba := image.NewRGBA(src.Rect)
	draw.Draw(rgba, src.Rect, src, image.Point{}, draw.Src)
	deep := image.NewNRGBA64(src.Rect)
	draw.Draw(deep, src.Rect, src, image.Point{}, draw.Src)
	big := image.NewNRGBA(image.Rect(0, 0, 60, 50))
	draw.Draw(big, image.Rect(5, 7, 42, 28), src, image.Point{}, draw.Src)
	for name, m := range map[string]image.Image{"premultiplied": rgba, "16 bits": deep, "part of a larger one": big.SubImage(image.Rect(5, 7, 42, 28)), "any type": slow{src}} {
		if Digest(m) != want {
			t.Errorf("%s: the same pixels have another digest", name)
		}
	}
	gray, rgb := image.NewGray(src.Rect), image.NewRGBA(src.Rect)
	draw.Draw(gray, src.Rect, src, image.Point{}, draw.Src)
	draw.Draw(rgb, src.Rect, gray, image.Point{}, draw.Src)
	if Digest(gray) != Digest(rgb) {
		t.Error("grey stored as one channel and as three differ")
	}
}

// The fast conversions have to be exactly those of image/color, or a PNG made
// from a JPEG would not have its pixels.
func TestDigestOfChromaSubsampledPictures(t *testing.T) {
	src := noise(64, 48)
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411} {
		m := image.NewYCbCr(image.Rect(0, 0, 63, 47), ratio)
		copy(m.Y, src.Pix)
		copy(m.Cb, src.Pix[4000:])
		copy(m.Cr, src.Pix[6000:])
		a := image.NewNRGBA(m.Rect)
		for y := range 47 {
			for x := range 63 {
				a.Set(x, y, m.At(x, y))
			}
		}
		if Digest(m) != Digest(a) {
			t.Errorf("%v: the digest is not that of the decoded colours", ratio)
		}
	}
}

func TestDigestSeesEveryDifference(t *testing.T) {
	src := noise(40, 30)
	want := Digest(src)
	change := func(do func(m *image.NRGBA)) *image.NRGBA {
		m := noise(40, 30)
		do(m)
		return m
	}
	deep := image.NewNRGBA64(src.Rect)
	draw.Draw(deep, src.Rect, src, image.Point{}, draw.Src)
	deep.Pix[1]++ // the low byte of one sample
	flat := image.NewNRGBA(image.Rect(0, 0, 30, 40))
	copy(flat.Pix, src.Pix)
	hidden := func(v uint8) *image.NRGBA {
		return change(func(m *image.NRGBA) { m.SetNRGBA(3, 3, color.NRGBA{v, 0, 0, 0}) })
	}
	for name, m := range map[string]image.Image{
		"one step in one sample":  change(func(m *image.NRGBA) { m.Pix[4*777+2] ^= 1 }),
		"transparency":            change(func(m *image.NRGBA) { m.Pix[4*777+3] = 254 }),
		"the low byte of 16 bits": deep,
		"the shape":               flat,
	} {
		if Digest(m) == want {
			t.Errorf("%s makes no difference", name)
		}
	}
	if Digest(hidden(9)) == Digest(hidden(8)) {
		t.Error("colour under a transparent pixel makes no difference")
	}
}
