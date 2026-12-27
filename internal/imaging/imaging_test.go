package imaging

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func analyse(t testing.TB, b []byte) evidence.ImageAnalysis {
	t.Helper()
	return Analyze(context.Background(), b, Defaults)
}

// busy has detail in every row so that recovered rows can be told apart.
func busy(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x*5 + y*3), uint8(x*y + 40), uint8(90 + y*7), 255})
		}
	}
	return m
}

func encoded(t testing.TB, format string, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, m)
	case "jpeg":
		err = jpeg.Encode(&b, m, &jpeg.Options{Quality: 90})
	case "gif":
		err = gif.Encode(&b, m, nil)
	case "tiff":
		err = tiff.Encode(&b, m, nil)
	case "bmp":
		err = bmp.Encode(&b, m)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func bmff(major string, compatible ...string) []byte {
	b := []byte("\x00\x00\x00\x00ftyp" + major + "\x00\x00\x00\x00" + strings.Join(compatible, ""))
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	ispe := func(w, h uint32) []byte {
		p := []byte("\x00\x00\x00\x14ispe\x00\x00\x00\x00")
		return binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(p, w), h)
	}
	return append(append(append(b, "\x00\x00\x00\x40meta"...), ispe(512, 512)...), ispe(4032, 3024)...)
}

func TestIdentifiesFormatsFromContent(t *testing.T) {
	m := busy(20, 10)
	for want, b := range map[string][]byte{
		"jpeg": encoded(t, "jpeg", m), "png": encoded(t, "png", m), "gif": encoded(t, "gif", m), "tiff": encoded(t, "tiff", m), "bmp": encoded(t, "bmp", m),
		"webp": fixture(t, "lossy.webp"), "avif": fixture(t, "scene.avif"), "ico": fixture(t, "png.ico"), "heif": bmff("heic", "mif1", "heic"),
	} {
		if got := analyse(t, b); got.Format != want {
			t.Errorf("%s identified as %q", want, got.Format)
		}
	}
	if got := analyse(t, bmff("mif1", "mif1", "avif")); got.Format != "avif" {
		t.Errorf("generic brand resolved to %q", got.Format)
	}
	for name, b := range map[string][]byte{
		"empty": nil, "text": []byte("BM is how this sentence starts, but it is not a picture at all."), "video": bmff("isom", "mp42"),
		"cursor": append([]byte{0, 0, 2, 0, 1, 0}, make([]byte, 40)...), "zeros": make([]byte, 200), "wave": []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00"),
	} {
		if got := analyse(t, b); got.Status != evidence.ImageUnknown || got.Format != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestDecodesEveryLocalFormat(t *testing.T) {
	m := busy(60, 40)
	for name, b := range map[string][]byte{
		"jpeg": encoded(t, "jpeg", m), "png": encoded(t, "png", m), "gif": encoded(t, "gif", m), "tiff": encoded(t, "tiff", m), "bmp": encoded(t, "bmp", m),
		"progressive": fixture(t, "progressive.jpg"), "lossy webp": fixture(t, "lossy.webp"), "lossless webp": fixture(t, "lossless.webp"),
		"animated webp": fixture(t, "animated.webp"), "png icon": fixture(t, "png.ico"), "bmp icon": fixture(t, "bmp.ico"),
	} {
		got := analyse(t, b)
		if got.Status != evidence.ImageDecoded || got.Problem != "" || got.Observed.Pixels == nil || got.Observed.Pixels.PHash == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if o := analyse(t, fixture(t, "png.ico")).Observed; o.Width != 64 || o.Height != 64 || o.Frames != 2 {
		t.Errorf("icon %+v", o)
	}
	if o := analyse(t, fixture(t, "bmp.ico")).Observed; o.Width != 32 || o.Height != 32 {
		t.Errorf("bitmap icon %+v", o)
	}
	if o := analyse(t, fixture(t, "animated.webp")).Observed; o.Width != 80 || o.Height != 60 || o.Frames != 2 {
		t.Errorf("animation %+v", o)
	}
}

func TestReportsFormatsWithoutADecoder(t *testing.T) {
	for name, b := range map[string][]byte{"avif": fixture(t, "scene.avif"), "heif": bmff("heic", "mif1", "heic")} {
		got := analyse(t, b)
		if got.Status != evidence.ImageUnsupported || got.Next != "decoder" || got.Observed.Width == 0 || got.Observed.Pixels != nil {
			t.Errorf("%s: %+v %+v", name, got, got.Observed)
		}
	}
	// The grid is described beside its smaller tiles.
	if o := analyse(t, bmff("heic", "mif1", "heic")).Observed; o.Width != 4032 || o.Height != 3024 {
		t.Errorf("%+v", o)
	}
	if o := analyse(t, fixture(t, "scene.avif")).Observed; o.Width != 160 || o.CameraModel != "Example X100" {
		t.Errorf("%+v", o)
	}
}

func field(a evidence.ImageAnalysis, source string) string {
	for _, f := range a.Embedded {
		if f.Source == source {
			return f.Text
		}
	}
	return ""
}

func TestReadsEmbeddedMetadata(t *testing.T) {
	for _, name := range []string{"metadata.jpg", "lossy.webp"} {
		a := analyse(t, fixture(t, name))
		o := a.Observed
		if o.Captured != "2021-07-04T05:06:07" || o.CameraMake != "Example" || o.Orientation != 6 || o.Shape != "portrait" || !o.HasLocation || !o.Exposure {
			t.Errorf("%s: %+v", name, o)
		}
		if field(a, "xmp:title") != "Lighthouse at Cape Winter" || field(a, "xmp:headline") != "Harbour opening day" || field(a, "exif:ImageDescription") != "Ferry crossing at dawn" {
			t.Errorf("%s: %+v", name, a.Embedded)
		}
	}
	if a := analyse(t, fixture(t, "metadata.jpg")); field(a, "jpeg:comment") != "plain comment" {
		t.Errorf("%+v", a.Embedded)
	}
	a := analyse(t, fixture(t, "text.png"))
	if field(a, "png:Title") != "Orchard survey map" || field(a, "png:Description") != "Plot boundaries – north field" || a.Observed.Software != "ExampleDraw 3" {
		t.Errorf("%+v", a.Embedded)
	}
}

func TestMeasuresPixels(t *testing.T) {
	flat := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	p := analyse(t, encoded(t, "png", flat)).Observed.Pixels
	if p.TransparentShare != 1 || !p.Blank || p.PHash != "" {
		t.Errorf("transparent image: %+v", p)
	}
	two := image.NewGray(image.Rect(0, 0, 64, 64))
	for i := range two.Pix {
		two.Pix[i] = uint8(i / 3 % 2 * 255)
	}
	if p := analyse(t, encoded(t, "png", two)).Observed.Pixels; !p.Grayscale || !p.Bilevel || p.Blank {
		t.Errorf("bilevel: %+v", p)
	}
	if p := analyse(t, encoded(t, "png", busy(64, 64))).Observed.Pixels; p.Grayscale || p.Bilevel || len(p.Colours) == 0 {
		t.Errorf("colour: %+v", p)
	}
}

func TestRecoversTruncatedImages(t *testing.T) {
	m := busy(320, 240)
	for name, b := range map[string][]byte{
		"jpeg": encoded(t, "jpeg", m), "png": encoded(t, "png", m), "bmp": encoded(t, "bmp", m), "webp": fixture(t, "lossy.webp"),
	} {
		whole := analyse(t, b)
		got := analyse(t, b[:len(b)*6/10])
		p := got.Observed.Pixels
		if got.Status != evidence.ImagePartial || got.Next != "recover" || p == nil {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		// The missing part must be left out, not measured as real pixels.
		if h := whole.Observed.Height; p.RecoveredRows < h*3/10 || p.RecoveredRows > h*8/10 {
			t.Errorf("%s: %d of %d rows", name, p.RecoveredRows, h)
		}
		if got.Observed.Width != whole.Observed.Width || got.Problem == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// An early progressive scan covers the whole picture at low detail.
	b := fixture(t, "progressive.jpg")
	got := analyse(t, b[:len(b)*6/10])
	if got.Status != evidence.ImagePartial || got.Observed.Pixels.Width != 160 || got.Observed.Pixels.Height != 120 {
		t.Errorf("progressive: %+v", got)
	}
}

func TestSurvivesDamage(t *testing.T) {
	m := busy(80, 60)
	noEnd := encoded(t, "png", m)
	noEnd = noEnd[:len(noEnd)-12]
	if got := analyse(t, noEnd); got.Status != evidence.ImagePartial || got.Observed.Pixels.RecoveredRows != 60 {
		t.Errorf("missing IEND: %+v", got)
	}
	badSum := encoded(t, "png", m)
	badSum[len(badSum)-14] ^= 1
	if got := analyse(t, badSum); got.Status != evidence.ImagePartial || got.Observed.Pixels.RecoveredRows != 60 {
		t.Errorf("bad checksum: %+v", got)
	}
	if got := analyse(t, encoded(t, "jpeg", m)[:300]); got.Format != "jpeg" || got.Status != evidence.ImageDamaged || got.Next != "recover" {
		t.Errorf("header only: %+v", got)
	}
	if got := analyse(t, encoded(t, "gif", m)[:810]); got.Status != evidence.ImageDamaged || got.Observed.Width != 80 {
		t.Errorf("gif without pixels: %+v", got)
	}
}

// Interlaced GIFs, a common default, degrade to coarser rows.
func TestRecoversInterlacedGIF(t *testing.T) {
	b := fixture(t, "interlaced.gif")
	whole := analyse(t, b)
	got := analyse(t, b[:len(b)/2])
	if got.Status != evidence.ImagePartial || got.Observed.Pixels.Height != whole.Observed.Pixels.Height || got.Observed.Pixels.RecoveredRows != 0 {
		t.Fatalf("%+v", got)
	}
	a, c := whole.Observed.Pixels.Brightness, got.Observed.Pixels.Brightness
	if a-c > 6 || c-a > 6 {
		t.Errorf("brightness %.1f became %.1f", a, c)
	}
	if got := analyse(t, b[:900]); got.Status != evidence.ImageDamaged {
		t.Errorf("%+v", got)
	}
}

// Any prefix or corrupted byte must produce a report, never a panic.
func TestNoInputPanics(t *testing.T) {
	inputs := [][]byte{encoded(t, "gif", busy(30, 20)), encoded(t, "tiff", busy(30, 20)), encoded(t, "bmp", busy(30, 20)), bmff("heic", "mif1")}
	for _, name := range []string{"metadata.jpg", "progressive.jpg", "lossy.webp", "lossless.webp", "animated.webp", "scene.avif", "png.ico", "bmp.ico", "text.png"} {
		inputs = append(inputs, fixture(t, name))
	}
	for _, b := range inputs {
		for i := 0; i < len(b); i += 1 + len(b)/60 {
			analyse(t, b[:i])
			c := slices.Clone(b)
			c[i] ^= 0xff
			analyse(t, c)
		}
	}
}

func pngHeader(w, h uint32, depth, kind byte) []byte {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	b = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(b, w), h)
	b = append(b, depth, kind, 0, 0, 0)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[12:]))
}

func TestRefusesDecompressionBombs(t *testing.T) {
	for name, b := range map[string][]byte{"square": pngHeader(50000, 50000, 8, 6), "line": pngHeader(1<<31-1, 1, 8, 2), "deep": pngHeader(6000, 6000, 16, 6)} {
		got := analyse(t, append(b, make([]byte, 100)...))
		if got.Status != evidence.ImageLimited || got.Next != "inspect" || got.Observed.Width == 0 || got.Observed.Pixels != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	small := Defaults
	small.Pixels = 100
	if got := Analyze(context.Background(), encoded(t, "png", busy(20, 20)), small); got.Status != evidence.ImageLimited {
		t.Errorf("%+v", got)
	}
}

func TestStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Analyze(ctx, encoded(t, "png", busy(20, 20)), Defaults); got.Observed.Pixels != nil || got.Problem != "cancelled" {
		t.Errorf("%+v", got)
	}
}

func TestFilesOverTheReadLimitAreStillIdentified(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large")
	if err := os.WriteFile(path, append(encoded(t, "png", busy(20, 10)), make([]byte, 4096)...), 0600); err != nil {
		t.Fatal(err)
	}
	small := Defaults
	small.FileBytes = 1024
	got, err := AnalyzeFile(context.Background(), path, small)
	if err != nil || got.Status != evidence.ImageLimited || got.Observed.Width != 20 {
		t.Fatalf("%+v %v", got, err)
	}
}

// WebP stores luma as 16-235. Reading it as JPEG's 0-255 greys black and white.
func TestWebPColoursUseTheirFullRange(t *testing.T) {
	m, err := Decode(fixture(t, "range.webp"), Defaults)
	if err != nil {
		t.Fatal(err)
	}
	for x, want := range map[int][3]int{16: {0, 0, 0}, 48: {255, 255, 255}, 80: {255, 0, 0}} {
		r, g, b, _ := m.At(x, 16).RGBA()
		for i, v := range [3]int{int(r >> 8), int(g >> 8), int(b >> 8)} {
			if v < want[i]-4 || v > want[i]+4 {
				t.Errorf("x=%d: got %d %d %d, want %v", x, r>>8, g>>8, b>>8, want)
				break
			}
		}
	}
}

func TestHashesMatchAcrossFormatsAndSizes(t *testing.T) {
	a, b := analyse(t, fixture(t, "progressive.jpg")), analyse(t, fixture(t, "lossy.webp"))
	if !Similar(a, b) {
		t.Errorf("same picture in two formats: %s %s", a.Observed.Pixels.PHash, b.Observed.Pixels.PHash)
	}
	if c := analyse(t, encoded(t, "png", busy(160, 120))); Similar(a, c) {
		t.Error("different pictures look alike")
	}
	x, _ := strconv.ParseUint(a.Observed.Pixels.PHash, 16, 64)
	if bits.OnesCount64(x) != 31 && bits.OnesCount64(x) != 32 {
		t.Errorf("unbalanced hash %x", x)
	}
	blank := analyse(t, encoded(t, "png", image.NewGray(image.Rect(0, 0, 50, 50))))
	if Similar(blank, blank) {
		t.Error("blank pictures carry no identity")
	}
}

// Damage in the middle must not cost the intact rows above it.
func TestRecoversRowsAboveCorruption(t *testing.T) {
	m := busy(640, 480)
	for _, format := range []string{"jpeg", "png", "gif"} {
		b := encoded(t, format, m)
		clean := Analyze(context.Background(), b, Limits{FileBytes: 1 << 20, Pixels: 1 << 20, DecodeBytes: 1 << 24, Side: 1000})
		// A run of zeros can be valid JPEG data, so use stray markers.
		copy(b[len(b)/2:], bytes.Repeat([]byte("\xff\xc4"), 300))
		got := Analyze(context.Background(), b, Defaults)
		if got.Status != evidence.ImagePartial || got.Observed.Pixels == nil || clean.Status != evidence.ImageDecoded {
			t.Errorf("%s: %+v", format, got)
			continue
		}
		if n := got.Observed.Pixels.RecoveredRows; n < 480/5 || n > 480*3/4 {
			t.Errorf("%s: %d rows", format, n)
		}
	}
	b := encoded(t, "gif", m)
	got := analyse(t, b[:len(b)/2])
	if got.Status != evidence.ImagePartial || got.Observed.Pixels.RecoveredRows < 480/5 {
		t.Errorf("truncated gif: %+v", got)
	}
}

// Rows are only reported as genuine if they equal the undamaged ones.
func TestRecoveredRowsAreGenuine(t *testing.T) {
	m := busy(320, 240)
	for _, format := range []string{"jpeg", "png", "gif"} {
		b := encoded(t, format, m)
		c := codecs[format]
		whole, err := c.decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		cfg, _ := c.config(bytes.NewReader(b))
		for _, cut := range []int{3, 5, 8} {
			part, rows := salvage(format, b[:len(b)*cut/10], cfg, c.decode)
			if part == nil || rows == 0 {
				t.Errorf("%s at %d0%%: nothing recovered", format, cut)
				continue
			}
			for y := range rows {
				if !sameRow(whole, part, y) {
					t.Errorf("%s at %d0%%: row %d of %d differs", format, cut, y, rows)
					break
				}
			}
		}
	}
}
