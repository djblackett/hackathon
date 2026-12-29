package doctext

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/ledongthuc/pdf"

	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

func TestMain(m *testing.M) {
	WorkerMain()
	os.Exit(m.Run())
}

var key = bytes.Repeat([]byte{7}, 32)

func read(t *testing.T, data []byte) textprint.Document {
	t.Helper()
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return Read(t.Context(), p, Defaults)
}

func words(d textprint.Document) string { return strings.Join(textprint.Words(d), " ") }

func expect(t *testing.T, what string, d textprint.Document, outcome relate.Outcome, want string) {
	t.Helper()
	if got := words(d); d.Outcome != outcome || got != want {
		t.Errorf("%s: %s (%s)\n got %q\nwant %q", what, d.Outcome, d.Why, got, want)
	}
}

// The files in testdata were written from survey.md by pandoc, and the PDF by
// ReportLab, so other programs decided how each format stores the text.
func TestOneTextInSeveralFormatsGivesTheSameWords(t *testing.T) {
	survey := func(ext string) textprint.Document {
		return Read(t.Context(), "testdata/survey."+ext, Defaults)
	}
	want := words(survey("docx"))
	for _, s := range []string{"3.42 m which is not above the limit of 3.50 m", "fs-2291 two wellknown floats", "€ 4,250.00 a third", "unbelievable", "weir 1.07 2.35", "last calibrated in 2025"} {
		if !strings.Contains(want, s) {
			t.Errorf("the text lacks %q: %s", s, want)
		}
	}
	for _, ext := range []string{"odt", "rtf", "html", "md"} {
		d := survey(ext)
		if d.Format != ext || d.Class != textprint.Prose {
			t.Errorf("%s: read as %s, %s", ext, d.Format, d.Class)
		}
		expect(t, ext, d, relate.Whole, want)
	}
	// These store the mark of the footnote, or a title page, as text.
	for ext, extra := range map[string][2]string{"pdf": {"before use 1 un", "before use un"}, "epub": {"river river survey", "river survey"}} {
		expect(t, ext, survey(ext), relate.Whole, strings.Replace(want, extra[1], extra[0], 1))
	}
	if d := survey("pdf"); d.Pages != 2 || len(d.Running) != 1 || d.Running[0] != "Survey Office - internal" {
		t.Errorf("pdf: %d pages, running %q", d.Pages, d.Running)
	}
}

func TestAPageNumberIsNoRunningText(t *testing.T) {
	b, err := os.ReadFile("testdata/survey.odt") // its footer is a page number
	if err != nil {
		t.Fatal(err)
	}
	if d := read(t, b); len(d.Running) != 0 || len(d.Blocks) == 0 {
		t.Errorf("running %q", d.Running)
	}
}

func TestLinesOfEveryPageAreApart(t *testing.T) {
	var pages []string
	for i := range 4 {
		pages = append(pages, fmt.Sprintf("Quarterly Review\nchapter %c begins\nand goes on %c\n%d", 'a'+i, 'a'+i, i+1))
	}
	d := read(t, []byte(strings.Join(pages, "\f")))
	expect(t, "pages", d, relate.Whole, "chapter a begins and goes on a chapter b begins and goes on b chapter c begins and goes on c chapter d begins and goes on d")
	if len(d.Running) != 1 || d.Pages != 4 {
		t.Errorf("running %q on %d pages", d.Running, d.Pages)
	}
	// A number that is not the number of its page stays.
	d = read(t, []byte("one line here\n1999\ftwo lines here\nPage 2 of 2"))
	expect(t, "numbers", d, relate.Whole, "one line here 1999 two lines here")
}

const ns = `xmlns:w="w" xmlns:a="a" xmlns:r="r" xmlns:mc="mc" xmlns:text="text" xmlns:table="table" xmlns:office="office" xmlns:draw="draw"`

func docx(body string, more ...partstest.Entry) []byte {
	return partstest.Zip(append([]partstest.Entry{partstest.E("word/document.xml", []byte("<w:document "+ns+"><w:body>"+body+"</w:body></w:document>"))}, more...)...)
}

func TestWordDocuments(t *testing.T) {
	p := func(s string) string { return "<w:p>" + s + "</w:p>" }
	r := func(s string) string { return "<w:r><w:t>" + s + "</w:t></w:r>" }
	d := read(t, docx(p(r("Kept ")+"<w:del>"+r("gone")+"</w:del><w:ins>"+r("new")+"</w:ins>")+
		p("<mc:AlternateContent><mc:Choice>"+p(r("Boxed"))+"</mc:Choice><mc:Fallback>"+p(r("Boxed"))+"</mc:Fallback></mc:AlternateContent>"+r("After")),
		partstest.E("word/header1.xml", []byte("<w:hdr "+ns+">"+p(r("Draft 7"))+"</w:hdr>"))))
	expect(t, "docx", d, relate.Whole, "kept new boxed after")
	if len(d.Running) != 1 || d.Running[0] != "Draft 7" {
		t.Errorf("running %q", d.Running)
	}
	whole := docx(p(r(strings.Repeat("Some words of a long text. ", 3000))))
	if d := read(t, whole[:len(whole)/2]); d.Outcome != relate.Unsupported && d.Outcome != relate.Damaged {
		t.Errorf("half a document: %s", d.Outcome)
	}
	expect(t, "broken XML", read(t, docx(p(r("First"))+"<w:p><w:r><w:t>Second</w:oops")), relate.Damaged, "first")
	if d := read(t, partstest.Locked(partstest.E("word/document.xml", []byte("<w/>")))); d.Outcome != relate.Encrypted {
		t.Errorf("locked: %s %s", d.Outcome, d.Why)
	}
}

func TestTablesGiveTheirCellsInRows(t *testing.T) {
	x := read(t, partstest.Zip(
		partstest.E("xl/workbook.xml", []byte(`<workbook `+ns+`><sheets><sheet name="B" r:id="r2"/><sheet name="A" r:id="r1"/></sheets></workbook>`)),
		partstest.E("xl/_rels/workbook.xml.rels", []byte(`<R><Relationship Id="r1" Target="worksheets/sheet1.xml"/><Relationship Id="r2" Target="/xl/worksheets/sheet2.xml"/></R>`)),
		partstest.E("xl/sharedStrings.xml", []byte(`<sst><si><t>Item</t></si><si><r><t>Pri</t></r><r><t>ce</t></r></si></sst>`)),
		partstest.E("xl/worksheets/sheet1.xml", []byte(`<s><row><c t="inlineStr"><is><t>last</t></is></c></row></s>`)),
		partstest.E("xl/worksheets/sheet2.xml", []byte(`<s><row><c t="s"><v>0</v></c><c t="s"><v>1</v></c></row><row><c t="str"><f>A1</f><v>nail</v></c><c><v>0.10000000000000001</v></c></row></s>`))))
	expect(t, "xlsx", x, relate.Whole, "item price nail 0.1 last")
	c := read(t, []byte("Item;Price\nnail;0.1\nlast;\n"))
	expect(t, "csv", c, relate.Whole, "item price nail 0.1 last")
	o := read(t, partstest.Zip(partstest.E("mimetype", []byte("application/vnd.oasis.opendocument.spreadsheet")),
		partstest.E("content.xml", []byte(`<office:d `+ns+`><table:table><table:table-row><table:table-cell><text:p>Item</text:p></table:table-cell><table:table-cell><text:p>Price</text:p></table:table-cell></table:table-row></table:table></office:d>`))))
	expect(t, "ods", o, relate.Whole, "item price")
	for _, d := range []textprint.Document{x, c, o} {
		if d.Class != textprint.Table {
			t.Errorf("%s is no table", d.Format)
		}
	}
}

func TestSlidesFollowTheOrderOfThePresentation(t *testing.T) {
	slide := func(s string) []byte {
		return []byte("<p " + ns + "><a:p><a:r><a:t>" + s + "</a:t></a:r></a:p></p>")
	}
	d := read(t, partstest.Zip(
		partstest.E("ppt/presentation.xml", []byte(`<p `+ns+`><sldIdLst><sldId id="256" r:id="r2"/><sldId id="257" r:id="r1"/></sldIdLst></p>`)),
		partstest.E("ppt/_rels/presentation.xml.rels", []byte(`<R><Relationship Id="r1" Target="slides/slide1.xml"/><Relationship Id="r2" Target="slides/slide2.xml"/></R>`)),
		partstest.E("ppt/slides/slide1.xml", slide("Second")), partstest.E("ppt/slides/slide2.xml", slide("First"))))
	expect(t, "pptx", d, relate.Whole, "first second")
	if d.Class != textprint.Slides || d.Pages != 2 {
		t.Errorf("%s with %d pages", d.Class, d.Pages)
	}
}

func TestRichText(t *testing.T) {
	d := read(t, []byte(`{\rtf1\ansi\ansicpg1251\uc1{\fonttbl{\f0 Arial;}}{\info{\title Secret}}{\header Office copy\par}\'cf\'f0 caf\u233?s {\b bo}ld{\*\unknown x}\par Next\~one{\footnote A note.} ends.\par}`))
	expect(t, "rtf", d, relate.Whole, "пр cafés bold next one ends a note")
	if len(d.Running) != 1 {
		t.Errorf("running %q", d.Running)
	}
	expect(t, "cut", read(t, []byte(`{\rtf1\ansi One line\par and {\b a`)), relate.Damaged, "one line and a")
}

func TestWebPagesKeepNavigationApart(t *testing.T) {
	d := read(t, []byte(`<html><head><title>T</title><style>x</style></head><body><nav>Home <a>Shop</a></nav><h1>Big
news</h1><p>It is <b>bo</b>ld<br>and<sup>2</sup></p><ul><li>one</li><li>two</li></ul><script>var a</script><footer>Copyright 2026</footer></body></html>`))
	expect(t, "html", d, relate.Whole, "big news it is bold and2 one two")
	if len(d.Running) != 2 {
		t.Errorf("running %q", d.Running)
	}
	if d := read(t, []byte("<html>"+strings.Repeat("<div>", 20000)+"deep")); d.Outcome == relate.Whole {
		t.Errorf("deep nesting: %s", d.Outcome)
	}
}

func TestMarkdown(t *testing.T) {
	d := read(t, []byte("# Title #\n\nSee [the page](http://a.b/c) and `code_x`; 2*3*4 stays, *a* and __b__ go, un*believ*able.[^1]\n\n> - quoted\n\n[^1]: A note.\n[ref]: http://x.y\n"))
	expect(t, "markdown", d, relate.Whole, "title see the page and code_x 2 3 4 stays a and b go unbelievable quoted a note")
}

func TestWhatIsNoDocumentIsSaid(t *testing.T) {
	for name, data := range map[string]string{"json": `{"a": 1}`, "zip": string(partstest.Zip(partstest.E("a", []byte("b")))), "mail": "From: a\nSubject: b\nMIME-Version: 1.0\nContent-Transfer-Encoding: base64\n\nAAAA\n"} {
		if d := read(t, []byte(data)); d.Outcome != relate.Unsupported || len(d.Blocks) != 0 {
			t.Errorf("%s: %+v", name, d)
		}
	}
	expect(t, "a form is a text", read(t, []byte("Name: Ada\nTown: Ely\nAge: 30\n")), relate.Whole, "name ada town ely age 30")
}

func TestLimits(t *testing.T) {
	p := filepath.Join(t.TempDir(), "long.txt")
	if err := os.WriteFile(p, []byte(strings.Repeat("a line of words\n", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	d := Read(t.Context(), p, Limits{Text: 1000, Time: time.Minute})
	if d.Outcome != relate.Limited || len(d.Blocks) == 0 || len(d.Blocks) > 70 {
		t.Errorf("%s with %d lines", d.Outcome, len(d.Blocks))
	}
	d = Read(t.Context(), p, Limits{Text: 1 << 20, Time: time.Nanosecond})
	if d.Outcome != relate.Limited || !strings.Contains(d.Why, "time") {
		t.Errorf("%s %s", d.Outcome, d.Why)
	}
	bomb := docx("<w:p><w:r><w:t>" + strings.Repeat("a ", 40<<20) + "</w:t></w:r></w:p>")
	if d := read(t, bomb); d.Outcome != relate.Limited {
		t.Errorf("a document that expands: %s %s", d.Outcome, d.Why)
	}
}

func TestTheReaderHandsOutSignaturesOnly(t *testing.T) {
	r := NewReader()
	defer r.Close()
	got, err := r.Sign(t.Context(), "testdata/survey.docx", Defaults, key)
	if err != nil || got.Outcome != relate.Whole || got.Words < 100 || got.Same == "" {
		t.Fatalf("%+v, %v", got, err)
	}
	again, _ := r.Sign(t.Context(), "testdata/survey.odt", Defaults, key)
	if again.Same != got.Same {
		t.Error("two formats of one text differ")
	}
	gone, err := r.Sign(t.Context(), "testdata/none", Defaults, key)
	if err != nil || gone.Outcome != relate.Failed {
		t.Errorf("%+v, %v", gone, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Sign(ctx, "testdata/survey.docx", Defaults, key); err == nil {
		t.Error("cancellation was ignored")
	}
}

func TestEndsOfTextOperatorsAreNoLostLetters(t *testing.T) {
	b, err := os.ReadFile("testdata/typeset.pdf")
	if err != nil {
		t.Fatal(err)
	}
	d := read(t, b)
	expect(t, "typeset", d, relate.Whole, "typeset notice the office of the harbour master opens at 08:30 on 4 may 2026 boats longer than 12 m need a permit and every permitid is checked at the gate finding a flat efficient waffle is difficult first second")
	if s := textprint.Strict(d); strings.ContainsRune(s, unicode.ReplacementChar) {
		t.Errorf("%q", s)
	}
	// One more than there are operators is a letter that was lost.
	of := func(s string) (out []pdf.Text) {
		for _, r := range s {
			out = append(out, pdf.Text{S: string(r)})
		}
		return out
	}
	for _, x := range []struct {
		text string
		ends int
		left int
	}{{"ab\ufffdcd\ufffd", 2, 0}, {"ab\ufffdcd\ufffd", 1, 2}, {"\ufffd\ufffd\ufffd\ufffd", 1, 4}, {"abc", 1, 0}} {
		left := 0
		for _, g := range withoutEnds(of(x.text), func() int { return x.ends }) {
			if g.S == "\ufffd" {
				left++
			}
		}
		if left != x.left {
			t.Errorf("%q with %d ends: %d left, want %d", x.text, x.ends, left, x.left)
		}
	}
}

func TestLettersWithoutWidths(t *testing.T) {
	place := func(font, text string, step func(r rune) float64) (out []pdf.Text) {
		x := 100.0
		for _, r := range text {
			if r != '|' {
				out = append(out, pdf.Text{Font: font, FontSize: 10, X: x, Y: 500, S: string(r)})
			}
			x += step(r)
		}
		return out
	}
	// Each letter is placed, and spaces are stored as letters.
	each := place("A", "WiMi one", func(r rune) float64 { return map[rune]float64{'W': 9.4, 'M': 8.9, 'i': 2.8}[r] + 1 })
	// Only words are placed. A small step corrects the distance of two letters.
	runs := place("B", "these.are|words", func(r rune) float64 { return map[rune]float64{'|': 2.7, '.': .3}[r] })
	for _, x := range []struct {
		letters []pdf.Text
		want    string
	}{{each, "WiMi one"}, {runs, "these.are words"}} {
		if got := assemble(x.letters); len(got) != 1 || got[0].text != x.want {
			t.Errorf("%+v, want %q", got, x.want)
		}
	}
}

func FuzzRead(f *testing.F) {
	for _, name := range []string{"rtf", "html", "md", "pdf", "docx"} {
		b, err := os.ReadFile("testdata/survey." + name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<16 {
			return
		}
		p := filepath.Join(t.TempDir(), "file")
		if os.WriteFile(p, data, 0o600) != nil {
			t.Skip()
		}
		textprint.Sign(Read(t.Context(), p, Limits{Text: 1 << 16, Time: 2 * time.Second}), key)
	})
}
