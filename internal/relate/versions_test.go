package relate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/docfacts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

// stated is a file with its signature and facts, one block for each line.
func stated(name, text string, change ...func(*textprint.Document)) relate.File {
	lines := func(d *textprint.Document) {
		d.Blocks, d.Pages = nil, 1
		for l := range strings.Lines(text) {
			d.Blocks = append(d.Blocks, textprint.Block{Text: l, Page: 1})
		}
	}
	change = append([]func(*textprint.Document){lines}, change...)
	f := file(name, text, change...)
	d := textprint.Document{Format: "txt", Class: textprint.Prose, Outcome: relate.Whole}
	if _, ext, ok := strings.Cut(name, "."); ok {
		d.Format = ext
	}
	for _, c := range change {
		c(&d)
	}
	facts := docfacts.Read(d, key)
	f.Facts = &facts
	return f
}

func linked(t testing.TB, files ...relate.File) relate.Result {
	t.Helper()
	r, err := relate.With(context.Background(), files, relate.Options{Versions: true, References: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// readings is what is said about pairs, families, ids and references.
func readings(r relate.Result) (out []string) {
	for _, x := range r.Relations {
		line := x.From + " " + string(x.Type) + " " + x.To + strings.Join(x.Candidates, "|") + " " + string(x.Strength)
		if x.Reading != nil {
			line += " / " + x.Reading.What + " " + string(x.Reading.Strength)
		}
		out = append(out, line)
	}
	return out
}

func families(r relate.Result) (out []string) {
	for _, f := range r.Families {
		line := strings.Join(f.Files, " ") + ": " + f.Order
		for _, s := range f.Steps {
			line += " " + s.Earlier + "<" + s.Later
		}
		if len(f.Conflicts) > 0 {
			line += " !"
		}
		out = append(out, line)
	}
	return out
}

func check(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func body(seed string) string {
	var b strings.Builder
	for i := range 20 {
		b.WriteString(say(fmt.Sprint(seed, i), 24) + "\n")
	}
	return b.String()
}

func edited(text string, line int, with string) string {
	l := strings.SplitAfter(text, "\n")
	l[line] = say(with, 24) + "\n"
	return strings.Join(l, "")
}

func TestStatedRevisionsAreOrdered(t *testing.T) {
	b := body("manual")
	r := linked(t,
		stated("c.txt", "Pump Manual\nRevision 10\n"+edited(edited(b, 3, "x"), 7, "y")),
		stated("a.txt", "Pump Manual\nRevision 2\n"+b),
		stated("b.docx", "Pump Manual\nRevision 9\n"+edited(b, 3, "x")))
	check(t, "families", families(r), "c.txt a.txt b.docx: complete a.txt<b.docx b.docx<c.txt")
	if f := r.Families[0]; f.Reading.Strength != relate.Possible || f.Ordered != 3 || f.Pairs != 3 || len(f.Steps[0].Because) == 0 {
		t.Errorf("%+v", f)
	}
}

func TestWithoutStatementsAFamilyHasNoOrder(t *testing.T) {
	b := body("notes")
	longer := b + say("more", 60) + "\n"
	r := linked(t, stated("notes-final.txt", b), stated("notes.txt", edited(longer, 4, "z")))
	check(t, "families", families(r), "notes-final.txt notes.txt: none")
	// One date can be anything. A date and a state that agree are two reasons.
	b2 := edited(b, 4, "z")
	r = linked(t, stated("a.txt", "Notes\nDate: 5 March 2024\n"+b), stated("b.txt", "Notes\nDate: 9 April 2024\n"+b2))
	check(t, "one date", families(r), "a.txt b.txt: none")
	r = linked(t, stated("a.txt", "Notes\nDraft\nDate: 5 March 2024\n"+b), stated("b.txt", "Notes\nFinal\nDate: 9 April 2024\n"+b2))
	check(t, "two reasons", families(r), "a.txt b.txt: complete a.txt<b.txt")
}

func TestContradictionsGiveNoOrder(t *testing.T) {
	b := body("plan")
	r := linked(t,
		stated("a.txt", "Plan\nVersion 3\nDate: 5 March 2024\n"+b),
		stated("b.txt", "Plan\nVersion 2\nDate: 9 April 2024\n"+edited(b, 4, "z")))
	check(t, "families", families(r), "a.txt b.txt: none !")
	// Each pair is clear, and together they are impossible.
	r = linked(t,
		stated("a.txt", "Plan\nVersion 1\nThis document replaces draft 4.\n"+b),
		stated("b.txt", "Plan\nVersion 2\nEdition 1\n"+edited(b, 4, "z")),
		stated("c.txt", "Plan\nEdition 2\nDraft 4\n"+edited(b, 5, "y")))
	got := families(r)
	check(t, "a circle", got, "a.txt b.txt c.txt: none !")
}

func TestOnlySomePairsHaveAnOrder(t *testing.T) {
	b := body("guide")
	r := linked(t,
		stated("a.txt", "Guide\nVersion 1\n"+b),
		stated("b.txt", "Guide\n"+edited(b, 4, "z")),
		stated("c.txt", "Guide\nVersion 2\n"+edited(b, 5, "y")))
	check(t, "families", families(r), "a.txt b.txt c.txt: partial a.txt<c.txt")
	if f := r.Families[0]; f.Ordered != 1 || f.Pairs != 3 {
		t.Errorf("%+v", f)
	}
}

func TestADeclarationAndAnExactEarlierStateGiveOrder(t *testing.T) {
	b := body("report")
	r := linked(t,
		stated("a.txt", "Report\nReport number: SR-105\nThis report supersedes report SR-104.\n"+edited(b, 4, "z")),
		stated("b.txt", "Report\nReport number: SR-104\n"+b))
	check(t, "families", families(r), "a.txt b.txt: complete b.txt<a.txt")
	old, later := stated("x.pdf", b), stated("y.pdf", edited(b, 4, "z"))
	later.Facts.Earlier = []string{old.Content}
	check(t, "saved on top", families(linked(t, later, old)), "y.pdf x.pdf: complete x.pdf<y.pdf")
	old, later = stated("x.docx", b), stated("y.docx", edited(b, 4, "z"))
	old.Facts.Marks, later.Facts.Marks = []uint64{1, 5}, []uint64{1, 5, 9}
	check(t, "sessions", families(linked(t, later, old)), "y.docx x.docx: complete x.docx<y.docx")
	old.Facts.Marks = []uint64{1, 5, 7}
	check(t, "branches", families(linked(t, later, old)), "y.docx x.docx: none")
}

func TestAConversionIsNoVersion(t *testing.T) {
	b := "Upload 25 files\n" + body("table") + "Name Price Storage\n40 50 60\n"
	// The rows of a table come out in another order and two words are glued.
	other := "Upload 25 files\n40 50 60\nNamePrice Storage\n" + body("table")
	r := linked(t, stated("a.docx", b), stated("b.pdf", other))
	if got := readings(r); len(got) != 1 || !strings.HasSuffix(got[0], "/ converted possible") || len(r.Families) != 0 {
		t.Errorf("%q, %q", got, families(r))
	}
	// One changed figure is an edit, in any format, also one of one digit.
	for _, x := range [][2]string{{"25", "35"}, {"Upload", "Download"}} {
		r = linked(t, stated("a.docx", b), stated("b.pdf", strings.Replace(other, x[0], x[1], 1)))
		if got := readings(r); len(got) != 1 || strings.Contains(got[0], "converted") {
			t.Errorf("%q: %q", x, got)
		}
	}
	c := "Limit 5\nVersion 2\n" + body("small")
	r = linked(t, stated("a.docx", c), stated("b.pdf", strings.Replace(c, "Version 2", "Version 3", 1)))
	check(t, "next version in another format", families(r), "a.docx b.pdf: complete a.docx<b.pdf")
}

// One changed word is an edit, or something a format stores in its own way.
// Which of them it is cannot be told, and there was no way to be right often.
func TestAlmostAConversionIsUnclear(t *testing.T) {
	l := strings.SplitAfter(body("almost")+body("nearly")+body("quite"), "\n")
	other := slices.Clone(l)
	other[10] = strings.Replace(other[10], strings.Fields(other[10])[2], "never", 1)
	r := linked(t, stated("a.docx", strings.Join(l, "")), stated("b.odt", strings.Join(other, "")))
	if got := readings(r); len(got) != 1 || !strings.HasSuffix(got[0], "/ unclear insufficient") || len(r.Families) != 0 {
		t.Errorf("%q, %d families", got, len(r.Families))
	}
}

func TestAMovedSectionIsAnEdit(t *testing.T) {
	l := strings.SplitAfter(body("sections"), "\n")
	moved := strings.Join(slices.Concat(l[:4], l[8:14], l[4:8], l[14:]), "")
	for _, other := range []string{"b.pdf", "b.odt"} {
		r := linked(t, stated("a.docx", strings.Join(l, "")), stated(other, moved))
		if got := readings(r); len(got) != 1 || !strings.HasSuffix(got[0], "/ revised possible") {
			t.Errorf("%s: %q", other, got)
		}
	}
	// A PDF can store a short piece elsewhere, and no other format does.
	l[18] = "one short line of a table with ten words here\n"
	short := strings.Join(slices.Concat(l[:4], l[18:19], l[4:18], l[19:]), "")
	for other, want := range map[string]string{"b.pdf": "converted", "b.odt": "revised"} {
		r := linked(t, stated("a.docx", strings.Join(l, "")), stated(other, short))
		if got := readings(r); len(got) != 1 || !strings.HasSuffix(got[0], "/ "+want+" possible") {
			t.Errorf("%s: %q", other, got)
		}
	}
}

func TestDocumentsWithIDsOfTheirOwnAreNoVersions(t *testing.T) {
	b := body("terms")
	a := stated("a.txt", "Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0117\n"+b)
	r := linked(t, a, stated("b.txt", "Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0118\n"+b))
	if got := readings(r); len(got) != 1 || !strings.HasSuffix(got[0], "/ other-document possible") || len(r.Families) != 0 {
		t.Errorf("%q %q", got, families(r))
	}
	r = linked(t, a, stated("c.txt", "Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0117\nRevised\n"+edited(b, 4, "z")))
	check(t, "one id", families(r), "a.txt c.txt: none")
}

func TestAChangeOfHalfTheTextCountsWithTheSameID(t *testing.T) {
	b := body("long")
	e := b
	for i := range 7 {
		e = edited(e, i*2, fmt.Sprint("new", i))
	}
	r := linked(t, stated("a.txt", "Report\n"+b), stated("b.txt", "Report\n"+e))
	check(t, "without an id", families(r))
	r = linked(t, stated("a.txt", "Report\nReport number: SR-104\nRevision 1\n"+b), stated("b.txt", "Report\nReport number: SR-104\nRevision 2\n"+e))
	check(t, "with one", families(r), "a.txt b.txt: complete a.txt<b.txt")
}

func TestExtractedPages(t *testing.T) {
	page := func(p ...string) func(*textprint.Document) {
		return func(d *textprint.Document) { d.PageTexts, d.Pages = p, len(p) }
	}
	p := []string{"Head\n" + say("p1", 80), "Head\n" + say("p2", 80), "Head\n" + say("p3", 80), "Head\n" + say("p4", 80)}
	whole := stated("whole.pdf", strings.Join(p, "\n"), page(p...))
	r := linked(t, whole, stated("one.pdf", p[2], page(p[2])))
	if got := readings(r); !slices.Contains(got, "one.pdf pages-of whole.pdf proven / extracted possible") {
		t.Errorf("%q", got)
	}
	other := stated("other.pdf", strings.Join([]string{p[2], say("q", 90), say("s", 90)}, "\n"), page(p[2], say("q", 90), say("s", 90)))
	r = linked(t, whole, other, stated("one.pdf", p[2], page(p[2])))
	if got := readings(r); !slices.Contains(got, "one.pdf pages-of whole.pdf|other.pdf insufficient") {
		t.Errorf("two documents hold the page: %q", got)
	}
}

func TestEveryRelationHasItsLimits(t *testing.T) {
	r := linked(t, stated("a", body("a")))
	for _, k := range []relate.Type{relate.OverlapsText, relate.PagesOf, relate.RefersTo, relate.SaysNewer, relate.SaysAmend} {
		if r.Limits[k] == "" {
			t.Errorf("%s: no limits", k)
		}
	}
}

func TestAPictureOfADocument(t *testing.T) {
	doc := body("leaflet")
	shot := strings.Join(strings.SplitAfter(doc, "\n")[2:7], "")
	r := linked(t, stated("doc.docx", doc), stated("shot.png", shot, recognised))
	if got := readings(r); len(got) != 1 || got[0] != "shot.png text-within doc.docx possible / picture-of possible" {
		t.Errorf("%q", got)
	}
	r = linked(t, stated("doc.docx", doc), stated("next.docx", edited(doc, 15, "x")), stated("shot.png", shot, recognised))
	for _, g := range readings(r) {
		if strings.Contains(g, "shot.png") && !strings.HasSuffix(g, "/ unclear insufficient") {
			t.Errorf("two versions fit: %q", g)
		}
	}
	check(t, "a picture is no version", families(r), "doc.docx next.docx: none")
	r = linked(t, stated("doc.docx", "Annual report of the harbour\n"+doc), stated("shot.png", "Annual report of the harbour\n"+say("else", 90), recognised))
	check(t, "a common heading", readings(r))
}

func TestFamiliesDoNotChain(t *testing.T) {
	text := strings.SplitAfter(body("drift"), "\n")
	var files []relate.File
	for i := range 10 {
		for j := range 2 {
			text[2*i+j] = say(fmt.Sprint("drift", i, j), 24) + "\n"
		}
		files = append(files, stated(fmt.Sprintf("v%d.txt", i), strings.Join(text, "")))
	}
	r := linked(t, files...)
	if len(r.Families) < 2 {
		t.Errorf("texts without anything in common are one family: %q", families(r))
	}
}

func TestWithoutOptionsFactsChangeNothing(t *testing.T) {
	b := body("same")
	files := []relate.File{stated("a.txt", "Plan\nVersion 1\n"+b), stated("b.txt", "Plan\nVersion 2\n"+edited(b, 4, "z"))}
	with := texts(t, files...)
	for i := range files {
		files[i].Facts = nil
	}
	x, _ := json.Marshal(with)
	y, _ := json.Marshal(texts(t, files...))
	if string(x) != string(y) {
		t.Errorf("%s\n%s", x, y)
	}
}
