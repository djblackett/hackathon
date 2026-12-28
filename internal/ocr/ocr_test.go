package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func TestMain(m *testing.M) {
	WorkerMain()
	if len(os.Args) == 2 && os.Args[1] == "--fake-engine" {
		fakeProgram()
	}
	os.Exit(m.Run())
}

const sentence = "the committee reviewed the drainage survey and approved a revised schedule"

// page draws a title and body lines, black on white.
func page(t *testing.T, title string, lines int) Raster {
	t.Helper()
	const w, h = 1500, 2100
	r := Raster{w, h, bytes.Repeat([]byte{255}, w*h)}
	write := func(s string, size float64, y int) {
		m := image.NewGray(image.Rect(0, 0, 7*len(s)+2, 14))
		draw.Draw(m, m.Rect, image.White, image.Point{}, draw.Src)
		(&font.Drawer{Dst: m, Src: image.Black, Face: basicfont.Face7x13, Dot: fixed.P(1, 11)}).DrawString(s)
		l := newSheet(Raster{m.Rect.Dx(), 14, m.Pix}).scale(size)
		for row := range l.H {
			copy(r.Pix[(y+row)*w+60:(y+row+1)*w], l.Pix[row*l.W:][:l.W])
		}
	}
	write(title, 6, 90)
	for i := range lines {
		write(sentence, 2.6, 300+54*i)
	}
	return r
}

func save(t *testing.T, r Raster) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, r.gray()); err != nil {
		t.Fatal(err)
	}
	return write(t, "picture.png", b.Bytes())
}

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeEngine answers with one result per call and repeats the last one.
type fakeEngine struct {
	answers [][]Token
	err     error
	seen    []Raster
	scene   bool
	wait    bool
}

func (*fakeEngine) Name() string  { return "fake" }
func (f *fakeEngine) Scene() bool { return f.scene }
func (*fakeEngine) Close()        {}
func (f *fakeEngine) Read(ctx context.Context, _ time.Duration, r Raster) ([]Token, error) {
	f.seen = append(f.seen, r)
	if f.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.err != nil || len(f.answers) == 0 {
		return nil, f.err
	}
	return f.answers[min(len(f.seen), len(f.answers))-1], nil
}

// tokens lays out lines of text. A leading "#" makes a line twice as tall.
func tokens(confidence float64, lines ...string) (out []Token) {
	y := 10.0
	for i, l := range lines {
		h := 20.0
		if s, ok := strings.CutPrefix(l, "#"); ok {
			l, h = s, 40
		}
		x := 10.0
		for _, w := range strings.Fields(l) {
			out = append(out, Token{Text: w, Confidence: confidence, X0: x, Y0: y, X1: x + 10*float64(len(w)), Y1: y + h*extent(w), Line: i})
			x += 10*float64(len(w)) + 10
		}
		y += 2 * h
	}
	return out
}

func read(t *testing.T, e Engine, path string, change ...func(*Reader)) Result {
	t.Helper()
	r := NewReader(Options{Engine: e, Timeout: 30 * time.Second})
	defer r.Close()
	for _, c := range change {
		c(r)
	}
	res, ok := r.Read(t.Context(), path)
	if !ok {
		t.Fatalf("%s was not relevant", path)
	}
	return res
}

func TestPreparedBoxesReturnToTheStoredPicture(t *testing.T) {
	const w, h = 300, 200
	mark := [4]float64{40, 30, 90, 50} // dark block in the stored picture
	r := Raster{w, h, bytes.Repeat([]byte{255}, w*h)}
	for y := 30; y < 50; y++ {
		for x := 40; x < 90; x++ {
			r.Pix[y*w+x] = 0
		}
	}
	steps := map[string]func(sheet) sheet{
		"none": func(s sheet) sheet { return s }, "quarter": func(s sheet) sheet { return s.turn(1) }, "half": func(s sheet) sheet { return s.turn(2) },
		"three quarters": func(s sheet) sheet { return s.turn(3) }, "larger": func(s sheet) sheet { return s.scale(2) }, "smaller": func(s sheet) sheet { return s.scale(.5) },
		"rotate": func(s sheet) sheet { return s.rotate(6) }, "all": func(s sheet) sheet { return s.turn(1).rotate(-4).scale(1.7).turn(2) },
	}
	for o := 1; o <= 8; o++ {
		steps[fmt.Sprintf("orientation %d", o)] = func(s sheet) sheet { return s.orient(o) }
	}
	for name, step := range steps {
		s := step(newSheet(r))
		if !s.valid() {
			t.Fatalf("%s: invalid raster", name)
		}
		var dark []float64
		x0, y0, x1, y1 := math.Inf(1), math.Inf(1), 0.0, 0.0
		for i, v := range s.Pix {
			if v < 100 {
				x, y := float64(i%s.W), float64(i/s.W)
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
				dark = append(dark, 1)
			}
		}
		if len(dark) == 0 {
			t.Fatalf("%s: lost the mark", name)
		}
		got := s.back.box(x0, y0, x1, y1)
		// A rotated box grows, but its centre must stay in place.
		cx, cy := (got[0]+got[2])/2*w, (got[1]+got[3])/2*h
		if math.Abs(cx-(mark[0]+mark[2])/2) > 2.5 || math.Abs(cy-(mark[1]+mark[3])/2) > 2.5 {
			t.Errorf("%s: centre %.1f,%.1f from %v", name, cx, cy, got)
		}
	}
}

func TestResampleKeepsFlatTones(t *testing.T) {
	r := Raster{61, 47, bytes.Repeat([]byte{180}, 61*47)}
	for _, f := range []float64{.1, .5, 1.3, 3} {
		s := newSheet(r).scale(f)
		if !s.valid() || slices.Min(s.Pix) < 179 || slices.Max(s.Pix) > 181 {
			t.Fatalf("factor %v: %d-%d", f, slices.Min(s.Pix), slices.Max(s.Pix))
		}
	}
	if s := (sheet{Raster: Raster{3000, 10, make([]byte, 30000)}}).scale(5); s.W != maxSide {
		t.Fatalf("scaling escaped the limit: %d", s.W)
	}
}

func TestScreeningSeparatesTextFromTexture(t *testing.T) {
	if p := screen(shrink(page(t, "Harbour Safety Review", 12), 1024)); p.Shapes < 200 || p.Lines < 10 {
		t.Fatalf("text page: %+v", p)
	}
	noise := Raster{800, 600, make([]byte, 480000)}
	random := rand.New(rand.NewSource(1))
	for i := range noise.Pix {
		noise.Pix[i] = uint8(random.Intn(256))
	}
	smooth := Raster{800, 600, make([]byte, 480000)}
	for i := range smooth.Pix {
		smooth.Pix[i] = uint8(i % 800 / 4)
	}
	for name, r := range map[string]Raster{"noise": noise, "gradient": smooth, "tiny": {4, 4, make([]byte, 16)}} {
		if p := screen(r); p.Shapes >= photoShapes {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestPreparationRespondsToTheDefect(t *testing.T) {
	clean := newSheet(page(t, "Harbour Safety Review", 20))
	speckled := sheet{Raster{clean.W, clean.H, slices.Clone(clean.Pix)}, clean.back}
	random := rand.New(rand.NewSource(2))
	for range len(speckled.Pix) / 40 {
		speckled.Pix[random.Intn(len(speckled.Pix))] = uint8(255 * random.Intn(2))
	}
	shaded := sheet{Raster{clean.W, clean.H, slices.Clone(clean.Pix)}, clean.back}
	for i, v := range shaded.Pix {
		shaded.Pix[i] = uint8(int(v) * (255 - 170*(i%clean.W)/clean.W) / 255)
	}
	for _, c := range []struct {
		name string
		s    sheet
		want []string
	}{
		{"clean", clean, nil},
		{"tilted", clean.rotate(-3), []string{"straighten"}},
		{"sideways", clean.turn(3), []string{"turn 90"}},
		{"speckled", speckled, []string{"despeckle"}},
		{"shaded", shaded, []string{"flatten"}},
		{"small", clean.scale(.45), []string{"enlarge"}},
	} {
		var a answer
		a.fill(c.s, true, job{})
		if a.Skip != "" || len(a.Recipe) != len(c.want) || !a.Raster.valid() {
			t.Errorf("%s: skip=%q recipe=%v", c.name, a.Skip, a.Recipe)
			continue
		}
		for i, w := range c.want {
			if !strings.HasPrefix(a.Recipe[i], w) {
				t.Errorf("%s: recipe=%v", c.name, a.Recipe)
			}
		}
	}
	if d := clean.rotate(-3).skew(); math.Abs(d-3) > .5 {
		t.Errorf("skew=%v", d)
	}
}

func TestTrustedWords(t *testing.T) {
	for w, want := range map[string]bool{"Harbour": true, "l'étude": true, "(final)": true, "Müller": true, "well-known": true, "Москва": true,
		"xzrtk": false, "ab": false, "a|b=c": false, "2024": false, "": false, "ho}use": false} {
		if got := trusted(w, .9); got != want {
			t.Errorf("%q: %v", w, got)
		}
	}
	if trusted("Harbour", .79) {
		t.Error("low confidence was trusted")
	}
}

func TestStoredTextThatDoesNotMatchThePage(t *testing.T) {
	english := strings.Repeat(sentence+" ", 4)
	shift := func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return 'a' + (r-'a'+3)%26
		}
		return r
	}
	for text, want := range map[string]bool{
		english: true, "": true, "Invoice 2024": true,
		strings.Map(shift, english):                  false,
		strings.Repeat("\x01\x02\x03 \x04\x05 ", 30): false,
		strings.Repeat("Протокол заседания комитета по дренажу ", 6):       true,
		strings.Repeat("les membres du comité ont examiné le rapport ", 4): true,
	} {
		if got := plausible(text); got != want {
			t.Errorf("%.40q: %v", text, got)
		}
	}
}

func TestDates(t *testing.T) {
	for text, want := range map[string]string{
		"Date: 2021-03-09": "2021-03-09", "25/12/2019": "2019-12-25", "12/25/2019": "2019-12-25", "07/07/2020": "2020-07-07",
		"3 février 2018": "2018-02-03", "March 4th, 2016": "2016-03-04", "1er mai 2012": "2012-05-01",
		"04/05/2019": "", "2021-02-30": "", "31 foo 2020": "", "99/99/2020": "", "1.2.345": "", "18-03-18": "",
	} {
		if got := day(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func roles(facts []evidence.Fact) map[evidence.Role][]string {
	out := map[evidence.Role][]string{}
	for _, f := range facts {
		out[f.Role] = append(out[f.Role], f.Text)
	}
	return out
}

func TestFactsDescribeADocument(t *testing.T) {
	got := roles(facts(assemble(tokens(.95, "Maple Harbour Trading Ltd", "TAX INVOICE", "Invoice No: MH-20418", "Date: 25/12/2019", "Qty Description Price Total", "2 lantern 14.00")), "fake", 0, false))
	if !slices.Contains(got[evidence.RoleTitle], "Maple Harbour Trading Ltd invoice 2019-12-25") || !slices.Contains(got[evidence.RoleIdentifier], "MH-20418") ||
		!slices.Contains(got[evidence.RoleDate], "2019-12-25") || !slices.Contains(got[evidence.RoleLabel], "invoice") {
		t.Fatalf("%v", got)
	}
	for _, f := range facts(assemble(tokens(.95, "#Harbour Safety Review", sentence, sentence)), "fake", 2, true) {
		if f.Origin != evidence.OriginInferred || !f.Partial || f.Producer != "ocr:fake page 2" {
			t.Fatalf("%+v", f)
		}
	}
}

func TestPrivateAndIncidentalTextStaysOut(t *testing.T) {
	secrets := []string{"Card number: 4111 1111 1111 1111", "Password: tulip-garden", "Patient: Jane Example 1980", "jane@example.com", "Tel 902 555 0100", "Account no. 5512", "Total $41.90", "Thank you please come again", "Copyright Example Media", "Qty Description Amount"}
	lines := append([]string{"#Harbour Safety Review"}, secrets...)
	for _, f := range facts(assemble(tokens(.95, lines...)), "fake", 0, false) {
		for _, s := range secrets {
			if strings.Contains(f.Text, s) || strings.Contains(f.Text, "4111") || strings.Contains(f.Text, "5512") {
				t.Errorf("%q became a %s", f.Text, f.Role)
			}
		}
	}
	// A private word is fine in a title that carries no value.
	if got := roles(facts(assemble(tokens(.95, "#Patient Safety Review", sentence, sentence)), "fake", 0, false)); !slices.Contains(got[evidence.RoleTitle], "Patient Safety Review") {
		t.Fatalf("%v", got)
	}
}

func TestPicturesWithoutTextNeverReachTheEngine(t *testing.T) {
	e := &fakeEngine{}
	res := read(t, e, save(t, Raster{600, 400, bytes.Repeat([]byte{200}, 240000)}))
	if len(e.seen) != 0 || res.Reading.Outcome != evidence.ReadSkipped || !strings.Contains(res.Reading.Reason, "screening") || len(res.Facts) != 0 {
		t.Fatalf("calls=%d %+v", len(e.seen), res.Reading)
	}
}

func TestPictureIsReadAndExplained(t *testing.T) {
	e := &fakeEngine{answers: [][]Token{tokens(.95, "#Harbour Safety Review", sentence, sentence)}}
	res := read(t, e, save(t, page(t, "Harbour Safety Review", 20)))
	if len(e.seen) != 1 || res.Reading.Outcome != evidence.ReadText || res.Reading.Language != "en" || len(res.Reading.Regions) != 3 || res.Reading.Regions[0].Prominence < 1.5 {
		t.Fatalf("calls=%d %+v", len(e.seen), res.Reading)
	}
	if got := roles(res.Facts); !slices.Contains(got[evidence.RoleTitle], "Harbour Safety Review") {
		t.Fatalf("%v", got)
	}
	var b bytes.Buffer
	Describe(&b, res.Reading)
	if !strings.Contains(b.String(), "ocr: read") || !strings.Contains(b.String(), "Harbour Safety Review") {
		t.Fatal(b.String())
	}
}

func TestUpsideDownPageIsRetried(t *testing.T) {
	garbage := tokens(.3, strings.Repeat("xq ", 40))
	e := &fakeEngine{answers: [][]Token{garbage, tokens(.95, "#Harbour Safety Review", sentence)}}
	res := read(t, e, save(t, page(t, "Harbour Safety Review", 20)))
	s := res.Reading.Steps
	if len(e.seen) != 2 || len(s) != 2 || s[1].Action != "retry" || !slices.Contains(s[1].Prepare, "turn 180") || res.Reading.Outcome != evidence.ReadText {
		t.Fatalf("calls=%d %+v", len(e.seen), s)
	}
	// The first line of the turned page is at the bottom of the stored one.
	if box := res.Reading.Regions[0].Box; box[1] < .5 {
		t.Fatalf("box=%v", box)
	}
	e = &fakeEngine{answers: [][]Token{garbage}}
	if res := read(t, e, save(t, page(t, "Harbour Safety Review", 20))); res.Reading.Outcome != evidence.ReadAbandoned || len(res.Facts) != 0 {
		t.Fatalf("%+v", res.Reading)
	}
}

func TestEngineProblemsAreContained(t *testing.T) {
	path := save(t, page(t, "Harbour Safety Review", 20))
	if res := read(t, &fakeEngine{err: errors.New("broken")}, path); res.Reading.Outcome != evidence.ReadFailed || res.Reading.Reason == "" {
		t.Fatalf("%+v", res.Reading)
	}
	start := time.Now()
	res := read(t, &fakeEngine{wait: true}, path, func(r *Reader) { r.o.Timeout = 2 * time.Second })
	if res.Reading.Outcome != evidence.ReadFailed || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v after %v", res.Reading, time.Since(start))
	}
	r := NewReader(Options{Timeout: 30 * time.Second})
	defer r.Close()
	if res, _ := r.Read(t.Context(), path); res.Reading.Outcome != evidence.ReadFailed || !strings.Contains(res.Reading.Reason, "no recognition engine") {
		t.Fatalf("%+v", res.Reading)
	}
}

func TestSecondEngineReadsWhatTheFirstCannot(t *testing.T) {
	path := save(t, page(t, "Harbour Safety Review", 20))
	sign := [][]Token{tokens(.95, "#Harbour Safety Review")}
	second := func(e Engine) func(*Reader) { return func(r *Reader) { r.o.Scene = e } }

	good, spare := &fakeEngine{answers: [][]Token{tokens(.95, "#Harbour Safety Review", sentence)}}, &fakeEngine{scene: true, answers: sign}
	if res := read(t, good, path, second(spare)); len(spare.seen) != 0 || res.Reading.Outcome != evidence.ReadText {
		t.Fatalf("second engine ran %d times", len(spare.seen))
	}
	for name, first := range map[string]*fakeEngine{"empty": {answers: [][]Token{nil}}, "broken": {err: errors.New("broken")}} {
		spare = &fakeEngine{scene: true, answers: sign}
		res := read(t, first, path, second(spare))
		if len(spare.seen) != 1 || res.Reading.Outcome != evidence.ReadText || len(res.Facts) == 0 {
			t.Errorf("%s: calls=%d %+v", name, len(spare.seen), res.Reading)
		}
	}
	// A failing second engine must not hide the first one's result.
	weak := &fakeEngine{answers: [][]Token{tokens(.95, "Harbour Review")}}
	if res := read(t, weak, path, second(&fakeEngine{scene: true, err: errors.New("broken")})); res.Reading.Outcome != evidence.ReadText || res.Reading.Trusted != 2 {
		t.Errorf("%+v", res.Reading)
	}
}

func TestDamagedAndForeignInput(t *testing.T) {
	r := NewReader(Options{Engine: &fakeEngine{}, Timeout: 30 * time.Second})
	defer r.Close()
	if _, ok := r.Read(t.Context(), write(t, "note.txt", []byte("plain words"))); ok {
		t.Fatal("text was treated as a picture")
	}
	whole, err := os.ReadFile(save(t, page(t, "Harbour Safety Review", 3)))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"cut.png": whole[:60], "bad.pdf": []byte("%PDF-1.4\nnonsense")} {
		res, ok := r.Read(t.Context(), write(t, name, data))
		if !ok || res.Reading.Outcome != evidence.ReadFailed || len(res.Facts) != 0 {
			t.Errorf("%s: %+v", name, res.Reading)
		}
	}
	// The same worker must still serve the next file.
	if res, ok := r.Read(t.Context(), save(t, Raster{100, 100, make([]byte, 10000)})); !ok || res.Reading.Outcome != evidence.ReadSkipped {
		t.Fatalf("%+v", res.Reading)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if res, _ := r.Read(ctx, save(t, page(t, "Harbour", 3))); res.Reading.Outcome != evidence.ReadFailed {
		t.Fatalf("%+v", res.Reading)
	}
}

func TestPageRasterParsing(t *testing.T) {
	r := page(t, "Harbour", 1)
	if got, err := parsePGM(r.PGM()); err != nil || got.W != r.W || !bytes.Equal(got.Pix, r.Pix) {
		t.Fatalf("%v", err)
	}
	for _, bad := range []string{"", "P5\n", "P6\n1 1\n255\nabc", "P5\n2 2\n255\nabc", "P5\n99999 99999\n255\n", "P5\n-1 -1\n255\na", "P5\n1 1\n65535\naa"} {
		if _, err := parsePGM([]byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestAttemptsCanBeLimited(t *testing.T) {
	garbage := tokens(.3, strings.Repeat("xq ", 40))
	path := save(t, page(t, "Harbour Safety Review", 20))
	e := &fakeEngine{answers: [][]Token{garbage, tokens(.95, "#Harbour Safety Review", sentence)}}
	if res := read(t, e, path, func(r *Reader) { r.o.Tries = 1 }); len(e.seen) != 1 || res.Reading.Outcome != evidence.ReadAbandoned {
		t.Errorf("%d attempts: %+v", len(e.seen), res.Reading)
	}
	if _, err := (Config{Pages: 1, Tries: -1, Timeout: time.Minute, Command: []string{"x"}}).Open(t.Context()); err == nil {
		t.Error("a negative number of attempts was accepted")
	}
}

func TestIdentityCoversWhatChangesAReading(t *testing.T) {
	r := NewReader(Options{Engine: &fakeEngine{}, Timeout: time.Minute, Pages: 3})
	defer r.Close()
	base := Config{Pages: 3, Tries: 2}
	seen := map[string]bool{base.Identity(r): true}
	for _, c := range []Config{{Pages: 1, Tries: 2}, {Pages: 3, Tries: 1}, {Pages: 3, Tries: 2, Command: []string{"x"}}, {Pages: 3, Tries: 2, Policy: Policy{Always: true}}} {
		if id := c.Identity(r); seen[id] {
			t.Errorf("%+v shares %s", c, id)
		} else {
			seen[id] = true
		}
	}
}
