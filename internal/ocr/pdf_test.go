package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// document builds a small PDF. "" is an empty page, "scan" shows a picture
// without text, and anything else is stored text, one line per newline.
func document(t *testing.T, pages ...string) string {
	t.Helper()
	var b bytes.Buffer
	var at []int
	object := func(s string) { at = append(at, b.Len()); fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), s) }
	b.WriteString("%PDF-1.4\n")
	object("<</Type/Catalog/Pages 2 0 R>>")
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 5+2*i)
	}
	object(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", len(pages), kids.String()))
	object("<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>")
	object("<</Type/XObject/Subtype/Image/Width 1/Height 1/ColorSpace/DeviceGray/BitsPerComponent 8/Length 1>>stream\nx\nendstream")
	for i, p := range pages {
		content, extra := "", ""
		switch p {
		case "":
		case "scan":
			content, extra = "q 600 0 0 800 0 0 cm /I Do Q", "/XObject<</I 4 0 R>>"
		default:
			for j, l := range strings.Split(p, "\n") {
				content += fmt.Sprintf("BT /F 12 Tf 50 %d Td (%s) Tj ET\n", 760-20*j, l)
			}
		}
		object(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 600 800]/Contents %d 0 R/Resources<</Font<</F 3 0 R>>%s>>>>", 6+2*i, extra))
		object(fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(content), content))
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return write(t, "document.pdf", b.Bytes())
}

func TestPagesChosenForRecognition(t *testing.T) {
	full := page(t, "Harbour Safety Review", 20).PGM()
	white := Raster{850, 1100, bytes.Repeat([]byte{255}, 850*1100)}.PGM()
	native := "Quarterly Garden Accounts\n" + sentence + "\n" + sentence
	garbled := strings.Repeat("wkh frpplwwhh uhylhzhg wkh gudlqdjh vxuyhb dqg dssuryhg wkh vfkhgxoh\n", 4)
	titled := tokens(.95, "#Harbour Safety Review", sentence, sentence)
	body := tokens(.95, slices.Repeat([]string{sentence}, 10)...)
	many := slices.Repeat([]string{"scan"}, 30)

	for _, c := range []struct {
		name    string
		pages   []string
		answers [][]Token
		blank   []int // pages that render white
		read    []int // pages that reach the engine
		outcome evidence.ReadOutcome
		garbled bool
	}{
		{name: "native text", pages: []string{native, native, "scan"}, answers: [][]Token{titled}, read: []int{3}, outcome: evidence.ReadText},
		{name: "native only", pages: []string{native, native}, outcome: evidence.ReadSkipped},
		{name: "scan stops at a heading", pages: many, answers: [][]Token{titled}, read: []int{1}, outcome: evidence.ReadText},
		{name: "blank pages come first", pages: many, answers: [][]Token{titled}, blank: []int{1, 2, 3, 4}, read: []int{5}, outcome: evidence.ReadText},
		{name: "two full pages are enough", pages: many, answers: [][]Token{body}, read: []int{1, 2}, outcome: evidence.ReadText},
		{name: "never more than three pages", pages: many, answers: [][]Token{nil}, read: []int{1, 2, 3}, outcome: evidence.ReadSkipped},
		{name: "scanned cover", pages: []string{"scan", native, native}, answers: [][]Token{titled}, read: []int{1}, outcome: evidence.ReadText},
		{name: "unreadable layer", pages: []string{garbled, garbled}, answers: [][]Token{titled}, read: []int{1}, outcome: evidence.ReadText, garbled: true},
		{name: "late text", pages: append(slices.Repeat([]string{""}, 9), native), outcome: evidence.ReadSkipped},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := &fakeEngine{answers: c.answers}
			var rendered int
			res := read(t, e, document(t, c.pages...), func(r *Reader) {
				r.render = func(_ context.Context, _ time.Duration, _ string, n int) ([]byte, error) {
					rendered++
					if slices.Contains(c.blank, n) {
						return white, nil
					}
					return full, nil
				}
			})
			var got []int
			for _, s := range res.Reading.Steps {
				if s.Action == "read" {
					got = append(got, s.Page)
				}
			}
			if !slices.Equal(got, c.read) || rendered > renderPages || res.Reading.UnreadableText != c.garbled || res.Reading.Pages != len(c.pages) {
				t.Fatalf("read=%v rendered=%d %+v", got, rendered, res.Reading)
			}
			if c.name != "never more than three pages" && res.Reading.Outcome != c.outcome {
				t.Fatalf("%+v", res.Reading)
			}
			if c.name == "late text" && !slices.ContainsFunc(res.Facts, func(f evidence.Fact) bool {
				return f.Text == "Quarterly Garden Accounts" && f.Producer == "pdf-text page 10" && f.Origin == evidence.OriginExtracted
			}) {
				t.Fatalf("%+v", res.Facts)
			}
		})
	}
}

func TestRenderingFailure(t *testing.T) {
	broken := func(r *Reader) {
		r.render = func(context.Context, time.Duration, string, int) ([]byte, error) {
			return nil, errors.New("page could not be rendered")
		}
	}
	if res := read(t, &fakeEngine{}, document(t, "scan"), broken); res.Reading.Outcome != evidence.ReadFailed || res.Reading.Reason != "page could not be rendered" {
		t.Fatalf("%+v", res.Reading)
	}
	junk := func(r *Reader) {
		r.render = func(context.Context, time.Duration, string, int) ([]byte, error) { return []byte("not a raster"), nil }
	}
	if res := read(t, &fakeEngine{}, document(t, "scan"), junk); len(res.Facts) != 0 || res.Reading.Outcome == evidence.ReadText {
		t.Fatalf("%+v", res.Reading)
	}
}

// fakeProgram stands in for an engine in another process. The picture's width
// selects its behaviour.
func fakeProgram() {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var j struct {
			Width, Height int
			Pixels        string
		}
		if in.Decode(&j) != nil {
			os.Exit(0)
		}
		if b, err := base64.StdEncoding.DecodeString(j.Pixels); err != nil || len(b) != j.Width*j.Height {
			os.Exit(3)
		}
		switch j.Width {
		case 1:
			os.Exit(4)
		case 2:
			fmt.Println("this is not JSON")
		case 3:
			time.Sleep(time.Minute)
		case 4:
			out.Encode(map[string]string{"error": "model missing"})
		default:
			out.Encode(map[string]any{"engine": "demo one", "lines": []any{map[string]any{"text": "Harbour Safety", "conf": 7, "box": []int{0, 0, 50, 10}}, map[string]any{"text": "bad", "conf": 1, "box": []int{9, 9, 1, 1}}}})
		}
	}
}

func TestEngineProgramProtocol(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorker([]string{exe, "--fake-engine"})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	ask := func(width int) ([]Token, error) {
		return w.Read(t.Context(), 2*time.Second, Raster{width, 5, make([]byte, 5*width)})
	}
	for bad := 1; bad <= 4; bad++ {
		if got, err := ask(bad); err == nil {
			t.Fatalf("width %d gave %v", bad, got)
		}
		// The next picture gets a fresh program.
		got, err := ask(60)
		if err != nil || len(got) != 1 || got[0].Confidence != 1 || got[0].X1 != 50 || w.Name() != "demo-one" {
			t.Fatalf("after %d: %v %v %q", bad, got, err, w.Name())
		}
	}
	if _, err := NewWorker(nil); err == nil {
		t.Fatal("empty command was accepted")
	}
}

func TestSettings(t *testing.T) {
	ok := Config{Pages: 3, Timeout: time.Minute, Command: []string{"engine"}}
	for _, change := range []func(*Config){func(c *Config) { c.Pages = 0 }, func(c *Config) { c.Pages = 13 }, func(c *Config) { c.Timeout = 0 }, func(c *Config) { c.Timeout = 2 * time.Hour }} {
		c := ok
		change(&c)
		if _, err := c.Open(t.Context()); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	r, err := ok.Open(t.Context())
	// The program backs up Tesseract, or stands alone without it.
	if err != nil || r.o.Scene == nil && !r.o.Engine.Scene() {
		t.Fatal(err)
	}
	r.Close()
}

// This is the only test that needs real programs.
func TestInstalledTesseract(t *testing.T) {
	e, err := NewTesseract(t.Context(), "eng")
	if err != nil {
		t.Skip(err)
	}
	if got := read(t, e, save(t, page(t, "Harbour Safety Review", 8))); !slices.Contains(roles(got.Facts)[evidence.RoleTitle], "Harbour Safety Review") {
		t.Fatalf("%+v %+v", got.Reading, got.Facts)
	}
	if _, err := NewTesseract(t.Context(), "zzz"); err == nil {
		t.Fatal("a missing language was accepted")
	}
}
