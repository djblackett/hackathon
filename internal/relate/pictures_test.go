package relate_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/picprint"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// album compares pictures with the real decoder and the real descriptions. Only
// the workers are missing.
type album struct {
	t     testing.TB
	files []relate.File
	open  []imaging.Opened
	ras   []*relate.Raster
	stop  bool // a limit was reached
}

func (a *album) Raster(i int) *relate.Raster { return a.ras[i] }
func (a *album) Fetch([]int)                 {}
func (a *album) Detail(i int, v relate.View, w, h int) *relate.Plane {
	return picprint.DetailOf(a.open[i], v, w, h)
}
func (a *album) Each(n int, do func(int)) int {
	if a.stop {
		return n
	}
	for k := range n {
		do(k)
	}
	return 0
}

func (a *album) opened(name string, o imaging.Opened) {
	p := picprint.Of(o, true)
	p.Picture.Marks = p.Marks
	a.files = append(a.files, relate.File{ID: name, Path: name, Bytes: 1000, Content: fmt.Sprintf("%064x", len(a.files)+1), Picture: &p.Picture})
	a.open, a.ras = append(a.open, o), append(a.ras, p.Raster)
}

func (a *album) add(name string, b []byte) {
	a.t.Helper()
	path := filepath.Join(a.t.TempDir(), "x")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		a.t.Fatal(err)
	}
	o, err := imaging.Open(context.Background(), path, picprint.Limits)
	if err != nil {
		a.t.Fatal(err)
	}
	a.opened(name, o)
}

func (a *album) compare() relate.Result {
	a.t.Helper()
	r, err := relate.With(context.Background(), a.files, relate.Options{Sight: a, Crops: true})
	if err != nil {
		a.t.Fatal(err)
	}
	return r
}

// photo has detail of every size, edges and the noise of one exposure.
func photo(w, h int, scene, exposure uint64, noise float64) *image.NRGBA {
	r := rand.New(rand.NewPCG(scene, 7))
	type wave struct{ x, y, at, by float64 }
	var waves []wave
	for k := range 14 {
		f := math.Pow(1.45, float64(k)) * 2
		waves = append(waves, wave{f * (r.Float64()*2 - 1), f * (r.Float64()*2 - 1), 7 * r.Float64(), 70 / math.Pow(1.2, float64(k))})
	}
	type box struct{ x, y, w, h, by float64 }
	var boxes []box
	for range 45 {
		boxes = append(boxes, box{r.Float64(), r.Float64(), .02 + .14*r.Float64(), .02 + .14*r.Float64(), 120*r.Float64() - 60})
	}
	n := rand.New(rand.NewPCG(scene, exposure))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			u, v := float64(x)/float64(w), float64(y)/float64(h)
			s := 128.0
			for _, k := range waves {
				s += k.by * .5 * math.Sin(k.x*u+k.y*v+k.at)
			}
			for _, b := range boxes {
				if u >= b.x && u < b.x+b.w && v >= b.y && v < b.y+b.h {
					s += b.by
				}
			}
			s += noise * n.NormFloat64()
			c := func(v float64) uint8 { return uint8(max(0, min(255, v))) }
			m.SetNRGBA(x, y, color.NRGBA{c(s), c(s*.85 + 12), c(200 - s*.6), 255})
		}
	}
	return m
}

// page is a sheet of words. A changed word is one line of a revision.
func page(w, h int, text uint64, changed int) *image.NRGBA {
	r := rand.New(rand.NewPCG(text, 3))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
	word := 0
	for y := h / 12; y < h*11/12; y += 22 {
		for x := w / 10; x < w*8/10; {
			letters := 3 + r.IntN(7)
			shapes := r.Uint64()
			if word == changed {
				shapes = ^shapes
			}
			for l := range letters {
				for j := range 10 {
					for i := range 6 {
						if shapes>>((l*13+j/2*3+i/2)%64)&1 == 1 {
							m.Set(x+l*8+i, y+j, color.Black)
						}
					}
				}
			}
			x += letters*8 + 9
			word++
		}
	}
	return m
}

func jpg(m image.Image, q int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: q})
	return b.Bytes()
}

func pngOf(m image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, m)
	return b.Bytes()
}

func scaled(m *image.NRGBA, w, h int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var s [3]int
			n := 0
			for j := y * m.Rect.Dy() / h; j < max(y*m.Rect.Dy()/h+1, (y+1)*m.Rect.Dy()/h); j++ {
				for i := x * m.Rect.Dx() / w; i < max(x*m.Rect.Dx()/w+1, (x+1)*m.Rect.Dx()/w); i++ {
					c := m.NRGBAAt(i, j)
					s[0], s[1], s[2], n = s[0]+int(c.R), s[1]+int(c.G), s[2]+int(c.B), n+1
				}
			}
			out.SetNRGBA(x, y, color.NRGBA{uint8(s[0] / n), uint8(s[1] / n), uint8(s[2] / n), 255})
		}
	}
	return out
}

func rotated(m *image.NRGBA) *image.NRGBA {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := range h {
		for x := range w {
			out.SetNRGBA(h-1-y, x, m.NRGBAAt(x, y))
		}
	}
	return out
}

func part(m *image.NRGBA, r image.Rectangle) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Rect, m, r.Min, draw.Src)
	return out
}

// groups tells the groups by look as "first: member=reading".
func looks(r relate.Result) []string {
	var out []string
	for _, g := range r.Pictures {
		if g.Same == "look" {
			out = append(out, g.Reading.What+": "+strings.Join(g.Files, " "))
		}
	}
	return out
}

func only(t *testing.T, r relate.Result, typ relate.Type) relate.Relation {
	t.Helper()
	var out []relate.Relation
	for _, x := range r.Relations {
		if x.Type == typ {
			out = append(out, x)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d relations of type %s, groups %v, relations %+v", len(out), typ, looks(r), r.Relations)
	}
	return out[0]
}

func TestEqualPixelsAreProvenAndLikenessIsNot(t *testing.T) {
	t.Parallel()
	m := photo(640, 480, 1, 1, 3)
	var other bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&other, m)
	a := &album{t: t}
	a.add("a.png", pngOf(m))
	a.add("b.png", other.Bytes())
	a.add("c.jpg", jpg(m, 95))
	a.add("d.png", pngOf(photo(640, 480, 2, 1, 3)))
	r := a.compare()
	if len(r.Pictures) != 2 {
		t.Fatalf("%+v", r.Pictures)
	}
	p, l := r.Pictures[0], r.Pictures[1]
	if p.Same != "pixels" || p.Strength != relate.Proven || !slices.Equal(p.Files, []string{"a.png", "b.png"}) || p.Reading != nil {
		t.Errorf("%+v", p)
	}
	if l.Same != "look" || l.Strength != relate.Possible || !slices.Equal(l.Files, []string{"a.png", "c.jpg"}) || l.Reading.What != "saved-again" || l.Reading.Strength != relate.Possible {
		t.Errorf("%+v", l)
	}
	if len(r.Relations) != 0 {
		t.Errorf("%+v", r.Relations)
	}
}

func TestEqualHashesAreNoProof(t *testing.T) {
	t.Parallel()
	m := photo(640, 480, 1, 1, 0)
	n := image.NewNRGBA(m.Rect)
	copy(n.Pix, m.Pix)
	n.Pix[4*(200*640+300)] ^= 1 // one step of one channel of one pixel
	a := &album{t: t}
	a.add("a.png", pngOf(m))
	a.add("b.png", pngOf(n))
	if *a.files[0].Picture.Looks != *a.files[1].Picture.Looks {
		t.Fatal("the hashes should be equal")
	}
	r := a.compare()
	if len(r.Pictures) != 1 || r.Pictures[0].Same != "look" || r.Pictures[0].Strength != relate.Possible {
		t.Fatalf("%+v", r.Pictures)
	}
}

func TestResizedAndTurnedCopies(t *testing.T) {
	t.Parallel()
	m := photo(800, 600, 3, 1, 4)
	a := &album{t: t}
	a.add("small.jpg", jpg(scaled(m, 400, 300), 80))
	a.add("large.jpg", jpg(m, 90))
	a.add("turned.jpg", jpg(rotated(m), 85))
	r := a.compare()
	if got := looks(r); !slices.Equal(got, []string{"saved-again: large.jpg small.jpg turned.jpg"}) && !slices.Equal(got, []string{"saved-again: large.jpg turned.jpg small.jpg"}) {
		t.Fatalf("%v", got)
	}
	for _, x := range r.Pictures[0].Members {
		want := map[string]string{"small.jpg": "resized", "turned.jpg": "turned by 90 degrees"}[x.File]
		if !slices.Equal(x.Overlap.Changes, []string{want}) {
			t.Errorf("%s: %v", x.File, x.Overlap.Changes)
		}
	}
}

func TestTwoExposuresAreNoCopies(t *testing.T) {
	t.Parallel()
	a := &album{t: t}
	a.add("one.jpg", jpg(photo(900, 700, 4, 1, 7), 92))
	a.add("two.jpg", jpg(photo(900, 700, 4, 2, 7), 92))
	r := a.compare()
	if x := only(t, r, relate.LooksLike); x.Reading.What != "separate-shots" || x.Reading.Strength != relate.Insufficient || x.Strength != relate.Insufficient || len(r.Pictures) != 0 {
		t.Fatalf("%v %+v", looks(r), x.Reading)
	}
}

func TestRevisionsOfAPageAreNoCopies(t *testing.T) {
	t.Parallel()
	a := &album{t: t}
	a.add("scan.png", pngOf(page(850, 1100, 5, -1)))
	a.add("scan.jpg", jpg(page(850, 1100, 5, -1), 80))
	a.add("changed.png", pngOf(page(850, 1100, 5, 90)))
	r := a.compare()
	if got := looks(r); !slices.Equal(got, []string{"same-page: scan.jpg scan.png"}) {
		t.Fatalf("%v", got)
	}
	if why := strings.Join(r.Pictures[0].Reading.Because, " "); !strings.Contains(why, "revision") {
		t.Errorf("does not say that the revision is open: %s", why)
	}
	if x := only(t, r, relate.LooksLike); x.Reading.What != "same-layout" || x.Reading.Strength != relate.Insufficient || x.Strength != relate.Insufficient {
		t.Errorf("%+v", x.Reading)
	}
}

// Whether a place was edited, or something moved in front of a camera that did
// not, cannot be seen, so neither is claimed.
func TestPageComparedBelowItsSizeSaysWhatCanBeMissed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		w, h int
		told bool
	}{{850, 1010, false}, {1240, 1754, true}} {
		a := &album{t: t}
		m := page(c.w, c.h, 5, -1)
		a.add("scan.png", pngOf(m))
		a.add("scan.jpg", jpg(m, 80))
		r := a.compare()
		if len(r.Pictures) != 1 || r.Pictures[0].Reading.What != "same-page" {
			t.Fatalf("%d: %v", c.h, looks(r))
		}
		said := false
		for _, x := range r.Pictures[0].Members {
			said = said || slices.ContainsFunc(x.Notes, func(n string) bool { return strings.Contains(n, "a changed word or number may not be visible") })
		}
		if said != c.told {
			t.Errorf("%dx%d: told %v, want %v: %+v", c.w, c.h, said, c.told, r.Pictures[0])
		}
	}
}

func TestPlaceThatDiffersIsFound(t *testing.T) {
	t.Parallel()
	m := photo(900, 700, 6, 1, 6)
	e := image.NewNRGBA(m.Rect)
	copy(e.Pix, m.Pix)
	draw.Draw(e, image.Rect(300, 210, 440, 330), photo(140, 120, 77, 1, 6), image.Point{}, draw.Src)
	a := &album{t: t}
	a.add("before.jpg", jpg(m, 92))
	a.add("after.jpg", jpg(e, 92))
	r := a.compare()
	x := only(t, r, relate.LooksLike)
	if x.Reading.What != "one-place" || x.Reading.Strength != relate.Insufficient || len(r.Pictures) != 0 || !strings.Contains(strings.Join(x.Reading.Because, " "), "moved") {
		t.Fatalf("%+v", x.Reading)
	}
	if w := x.Picture.Where; w == nil || w[0] > 300./900 || w[1] > 210./700 || w[2] < 440./900 || w[3] < 330./700 || w[2]-w[0] > .3 || w[3]-w[1] > .35 {
		t.Errorf("%v", x.Picture.Where)
	}
}

func TestDamagedPictureIsComparedAsFarAsItWasRead(t *testing.T) {
	t.Parallel()
	b := jpg(photo(800, 600, 8, 1, 5), 90)
	a := &album{t: t}
	a.add("whole.jpg", b)
	a.add("cut.jpg", b[:len(b)*55/100])
	a.add("other.jpg", jpg(photo(800, 600, 9, 1, 5), 90))
	x := only(t, a.compare(), relate.LooksLike)
	if x.From != "cut.jpg" || x.To != "whole.jpg" || x.Reading.What != "damaged-picture" || x.Picture.Seen < .4 || x.Picture.Seen > .7 {
		t.Fatalf("%+v %+v", x, x.Picture)
	}
}

// After a lost block a decoder goes on with wrong rows, and may not notice.
func TestDamagedPictureWithWrongRowsBelow(t *testing.T) {
	t.Parallel()
	m := photo(800, 600, 8, 1, 5)
	wrong := image.NewNRGBA(m.Rect)
	copy(wrong.Pix, m.Pix)
	draw.Draw(wrong, image.Rect(0, 380, 800, 600), photo(800, 220, 55, 1, 5), image.Point{}, draw.Src)
	a := &album{t: t}
	a.add("whole.jpg", jpg(m, 90))
	for name, rows := range map[string]int{"all": 600, "some": 560} {
		b := &album{t: t, files: slices.Clone(a.files), open: slices.Clone(a.open), ras: slices.Clone(a.ras)}
		b.opened("hole.jpg", imaging.Opened{Picture: wrong.SubImage(image.Rect(0, 0, 800, rows)), ImageAnalysis: evidence.ImageAnalysis{Format: "jpeg", Status: evidence.ImagePartial, Problem: "truncated or damaged", Observed: &evidence.ImageObserved{Width: 800, Height: 600, Orientation: 1, Frames: 1}}})
		x := only(t, b.compare(), relate.LooksLike)
		if x.From != "hole.jpg" || x.Reading.What != "damaged-picture" || x.Picture.Seen < .5 || x.Picture.Seen > 380./600 {
			t.Errorf("%s: %+v %+v", name, x.Reading, x.Picture)
		}
	}
}

// Of a progressive file that was cut off, all rows are known, but not sharply.
func TestDamagedPictureThatIsOnlyCoarse(t *testing.T) {
	t.Parallel()
	m := photo(800, 600, 8, 1, 5)
	coarse := scaled(scaled(m, 100, 75), 800, 600)
	a := &album{t: t}
	a.add("whole.jpg", jpg(m, 90))
	a.add("other.jpg", jpg(photo(800, 600, 9, 1, 5), 90))
	a.opened("coarse.jpg", imaging.Opened{Picture: coarse, ImageAnalysis: evidence.ImageAnalysis{Format: "jpeg", Status: evidence.ImagePartial, Problem: "truncated or damaged", Observed: &evidence.ImageObserved{Width: 800, Height: 600, Orientation: 1, Frames: 1}}})
	x := only(t, a.compare(), relate.LooksLike)
	if x.From != "coarse.jpg" || x.To != "whole.jpg" || x.Reading.What != "damaged-picture" || x.Picture.At > 200 {
		t.Fatalf("%+v %+v", x.Reading, x.Picture)
	}
}

func TestPartOfAPicture(t *testing.T) {
	t.Parallel()
	m := photo(1000, 800, 10, 1, 4)
	a := &album{t: t}
	a.add("whole.jpg", jpg(m, 90))
	a.add("part.jpg", jpg(part(m, image.Rect(200, 160, 900, 720)), 85))
	a.add("other.jpg", jpg(photo(1000, 800, 11, 1, 4), 90))
	x := only(t, a.compare(), relate.ShowsPart)
	if x.From != "part.jpg" || x.To != "whole.jpg" || x.Reading.What != "cropped" || x.Reading.Strength != relate.Possible {
		t.Fatalf("%+v", x)
	}
	for i, want := range []float64{.2, .2, .9, .9} {
		if math.Abs(x.Picture.Part[i]-want) > .02 {
			t.Errorf("%v", *x.Picture.Part)
		}
	}
}

func TestSmallCopyOfSeveralPagesNamesAll(t *testing.T) {
	t.Parallel()
	a := &album{t: t}
	a.add("first.png", pngOf(page(850, 1100, 5, -1)))
	a.add("second.png", pngOf(page(850, 1100, 5, 90)))
	a.add("tiny.jpg", jpg(scaled(page(850, 1100, 5, -1), 85, 110), 80))
	r := a.compare()
	for _, x := range r.Relations {
		if x.From == "tiny.jpg" || x.To == "tiny.jpg" {
			if x.Strength != relate.Insufficient || !slices.Equal(x.Candidates, []string{"first.png", "second.png"}) || x.To != "" {
				t.Errorf("%+v", x)
			}
			return
		}
	}
	t.Fatalf("%v %+v", looks(r), r.Relations)
}

func TestUnrelatedPicturesAreNotRelated(t *testing.T) {
	t.Parallel()
	a := &album{t: t}
	for k := range 24 {
		a.add(fmt.Sprintf("p%02d.jpg", k), jpg(photo(480, 360, uint64(100+k), 1, 4), 88))
	}
	for k := range 6 {
		a.add(fmt.Sprintf("t%02d.png", k), pngOf(page(600, 800, uint64(200+k), -1)))
	}
	if r := a.compare(); len(r.Pictures)+len(r.Relations) != 0 {
		t.Fatalf("%v %+v", looks(r), r.Relations)
	}
}

func TestPictureResultsDoNotDependOnOrder(t *testing.T) {
	t.Parallel()
	m := photo(700, 500, 12, 1, 4)
	a := &album{t: t}
	a.add("a.jpg", jpg(m, 90))
	a.add("b.jpg", jpg(scaled(m, 350, 250), 80))
	a.add("c.png", pngOf(m))
	a.add("d.jpg", jpg(photo(700, 500, 13, 1, 4), 80))
	a.add("e.jpg", jpg(part(m, image.Rect(0, 0, 600, 420)), 85))
	want := fmt.Sprintf("%+v", brief(a.compare()))
	for _, order := range [][]int{{4, 3, 2, 1, 0}, {2, 0, 4, 1, 3}} {
		b := &album{t: t}
		for _, i := range order {
			b.files, b.open, b.ras = append(b.files, a.files[i]), append(b.open, a.open[i]), append(b.ras, a.ras[i])
		}
		if got := fmt.Sprintf("%+v", brief(b.compare())); got != want {
			t.Errorf("%v\n%s\n%s", order, got, want)
		}
	}
}

func brief(r relate.Result) (out []string) {
	for _, g := range r.Pictures {
		out = append(out, g.Same+strings.Join(g.Files, " "))
	}
	for _, x := range r.Relations {
		out = append(out, fmt.Sprint(x.Type, x.From, x.To, x.Reading.What, x.Picture.Part))
	}
	return out
}

func TestPicturesThatALimitLeftOutAreCounted(t *testing.T) {
	t.Parallel()
	m := photo(700, 500, 12, 1, 4)
	a := &album{t: t, stop: true}
	a.add("a.png", pngOf(m))
	a.add("b.jpg", jpg(m, 90))
	r := a.compare()
	if s := r.Summary.Pictures; s.Skipped == 0 || len(r.Pictures)+len(r.Relations) != 0 {
		t.Fatalf("%+v %+v %+v", s, r.Pictures, r.Relations)
	}
}

// Two unrelated forms can have their lines at the same places.
func TestOneGridDoesNotMakeOneForm(t *testing.T) {
	sheet := func(text uint64) *image.NRGBA {
		m := page(850, 1100, text, -1)
		draw.Draw(m, image.Rect(400, 0, 850, 1100), image.White, image.Point{}, draw.Src)
		for y := 80; y < 1050; y += 22 {
			draw.Draw(m, image.Rect(60, y+13, 790, y+15), image.Black, image.Point{}, draw.Src)
		}
		return m
	}
	a := &album{t: t}
	a.add("a.png", pngOf(sheet(41)))
	a.add("b.png", pngOf(sheet(42)))
	if r := a.compare(); len(r.Pictures)+len(r.Relations) != 0 {
		t.Fatalf("%v %+v", looks(r), r.Relations[0].Reading)
	}
}

// The largest copy of a group may be a turned one. What is damaged or cut out
// is compared with one that is upright.
func TestTurnedCopyDoesNotHideAGroup(t *testing.T) {
	m := photo(800, 600, 8, 1, 5)
	b := jpg(m, 90)
	a := &album{t: t}
	a.add("a-turned.jpg", jpg(rotated(m), 90)) // first of the same size
	a.add("b-whole.jpg", b)
	a.add("cut.jpg", b[:len(b)*55/100])
	a.add("part.jpg", jpg(part(m, image.Rect(160, 90, 720, 520)), 88))
	r := a.compare()
	if x := only(t, r, relate.LooksLike); x.From != "cut.jpg" || x.To != "b-whole.jpg" || x.Reading.What != "damaged-picture" {
		t.Errorf("%+v", x)
	}
	if x := only(t, r, relate.ShowsPart); x.From != "part.jpg" || x.To != "b-whole.jpg" {
		t.Errorf("%+v", x)
	}
}

func TestFewColoursAreNoChangedPlace(t *testing.T) {
	m := photo(900, 700, 6, 1, 6)
	e := image.NewNRGBA(m.Rect)
	copy(e.Pix, m.Pix)
	draw.Draw(e, image.Rect(300, 210, 440, 330), photo(140, 120, 77, 1, 6), image.Point{}, draw.Src)
	a := &album{t: t}
	a.add("before.jpg", jpg(m, 92))
	a.add("after.gif", jpg(e, 92))
	a.files[1].Picture.Format = "gif" // which has 256 colours, so spots differ without an edit
	if x := only(t, a.compare(), relate.LooksLike); x.Reading.What != "changed" {
		t.Errorf("%+v", x.Reading)
	}
}
