package salvage

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func photo(t *testing.T) []byte {
	t.Helper()
	r := rand.New(rand.NewPCG(7, 7))
	m := image.NewRGBA(image.Rect(0, 0, 160, 120))
	for y := range 120 {
		for x := range 160 {
			m.Set(x, y, color.RGBA{uint8(x + r.IntN(40)), uint8(y + r.IntN(40)), uint8(r.IntN(200)), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A right beginning and end say nothing about what is between them.
func TestIntegrityOfPictures(t *testing.T) {
	whole := photo(t)
	short := append(bytes.Clone(whole[:len(whole)/2]), 0xff, 0xd9)
	l := Defaults
	l.Pixels = 1 << 24
	for _, c := range []struct {
		name string
		data []byte
		l    Limits
		want evidence.Integrity
	}{
		{"intact", whole, l, evidence.IntegrityDecoded},
		{"its middle is missing", short, l, evidence.IntegrityPartly},
		{"not decoded", whole, Defaults, evidence.IntegrityStructure},
		{"no picture data", []byte("\xff\xd8\xff\xda\x00\x02abc\xff\xd9"), l, evidence.IntegrityPartly},
		{"larger than allowed", whole, func() Limits { x := l; x.Pixels = 100; return x }(), evidence.IntegrityStructure},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newDraft().stream(4, "/Type/XObject/Subtype/Image/Width 160/Height 120/Filter/DCTDecode", string(c.data)).Bytes()
			p := find(t.Context(), b, c.l).Parts[0]
			if p.Integrity != c.want || p.Check == evidence.CheckSum {
				t.Errorf("%+v", p)
			}
		})
	}
}

// What stands in an archive inside a damaged entry isn't a part of the
// document around it.
func TestEntryInsideNamesItsHolder(t *testing.T) {
	inner := new(box).add(member{name: "xl/workbook.xml", data: prose}).whole()
	b := new(box).add(member{name: "ppt/presentation.xml", data: prose})
	b.add(member{name: "ppt/embeddings/costs.xlsx", data: string(inner), stored: true})
	all := b.Bytes()
	cut := all[:len(all)-20] // the workbook breaks off, its entry survives
	got := partsByID(salvage(t, cut))
	p, ok := got["xl/workbook.xml"]
	if !ok || p.Inside != "ppt/embeddings/costs.xlsx" || !p.Whole || p.Integrity != evidence.IntegritySum {
		t.Fatalf("%+v", got)
	}
	if o := got["ppt/presentation.xml"]; o.Inside != "" {
		t.Errorf("%+v", o)
	}
	if o := got["ppt/embeddings/costs.xlsx"]; o.Integrity != evidence.IntegrityPartly {
		t.Errorf("%+v", o)
	}
}

// Four names of M7 came from the hidden half of a double page.
func TestVisiblePartOfThePage(t *testing.T) {
	text := "BT /F1 30 Tf 50 500 Td (Hidden Half) Tj ET BT /F1 9 Tf 450 500 Td (Visible Half) Tj ET"
	font := "/Resources<</Font<</F1 " + plainFont + ">>>>"
	for name, c := range map[string]struct{ tree, page string }{
		"inherited":            {"/MediaBox[0 0 800 600]/CropBox[400 0 800 600]", ""},
		"corners swapped":      {"/MediaBox[0 0 800 600]", "/CropBox[800 600 400 0]"},
		"larger than the page": {"", "/MediaBox[400 0 800 600]/CropBox[0 0 2000 2000]"},
		"no crop":              {"", "/MediaBox[400 0 800 600]"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 1/Kids[10 0 R]"+c.tree+">>")
			d.object(10, "<</Type/Page/Parent 2 0 R"+c.page+"/Contents 11 0 R"+font+">>").stream(11, "", text)
			for _, x := range salvage(t, d.Bytes()).Text {
				if want := map[bool]int{true: 1}[strings.HasPrefix(x.Text, "Visible")]; x.Page != want {
					t.Errorf("%q on page %d", x.Text, x.Page)
				}
			}
		})
	}
}
