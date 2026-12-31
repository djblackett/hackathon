package salvage

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// draft writes a PDF object by object, so that tests can leave parts out.
type draft struct{ bytes.Buffer }

func newDraft() *draft { d := &draft{}; d.WriteString("%PDF-1.4\n"); return d }

func (d *draft) object(n int, body string) *draft {
	fmt.Fprintf(d, "%d 0 obj\n%s\nendobj\n", n, body)
	return d
}

func packed(s string) string {
	var b bytes.Buffer
	z := zlib.NewWriter(&b)
	_, _ = z.Write([]byte(s))
	_ = z.Close()
	return b.String()
}

func (d *draft) stream(n int, dict, data string) *draft {
	return d.object(n, fmt.Sprintf("<<%s/Length %d>>\nstream\n%s\nendstream", dict, len(data), data))
}

const prose = "The harbour board met in the morning and agreed that the old pier has to be closed for repairs before the end of the season."

// page writes a page with a heading and a body in a font without any table.
func (d *draft) page(n int, title, font string) *draft {
	d.stream(n+1, "/Filter/FlateDecode", packed(fmt.Sprintf("BT /F1 24 Tf 72 700 Td (%s) Tj ET BT /F1 11 Tf 72 660 Td (%s) Tj ET", title, prose)))
	return d.object(n, fmt.Sprintf("<</Type/Page/Parent 2 0 R/Contents %d 0 R/Resources<</Font<</F1 %s>>>>>>", n+1, font))
}

const plainFont = "<</Type/Font/Subtype/TrueType/BaseFont/Arial/Encoding/WinAnsiEncoding>>"

func salvage(t *testing.T, b []byte) evidence.Recovered {
	t.Helper()
	r := find(t.Context(), b, Defaults)
	for _, p := range r.Parts {
		if p.From < 0 || p.To < p.From || p.To > int64(len(b)) {
			t.Errorf("%s lies outside the file: %d to %d of %d", p.ID, p.From, p.To, len(b))
		}
	}
	return r
}

func words(r evidence.Recovered) string {
	var out []string
	for _, x := range r.Text {
		out = append(out, x.Text)
	}
	return strings.Join(out, "\n")
}

func TestTextOfAPDFWithoutItsEnd(t *testing.T) {
	d := newDraft().page(10, "Harbour Safety Review", plainFont).page(20, "Second Chapter", plainFont)
	r := salvage(t, d.Bytes())
	if r.Outcome != evidence.RecoveredSome || r.Format != "pdf" {
		t.Fatalf("%+v", r)
	}
	if got := words(r); !strings.HasPrefix(got, "Harbour Safety Review\n") || !strings.Contains(got, prose) || !strings.Contains(got, "Second Chapter") {
		t.Errorf("text %q", got)
	}
	first := r.Text[0]
	if first.Page != 1 || first.Size != 24 || first.Letters != evidence.LettersStated || first.Cut || first.Part != "object 11 0" {
		t.Errorf("%+v", first)
	}
	if len(r.Lost) == 0 {
		t.Error("nothing is said to be missing")
	}
}

func TestStreamThatBreaksOffIsMarked(t *testing.T) {
	long := strings.Repeat("BT /F1 11 Tf 72 600 Td ("+prose+") Tj ET\n", 40)
	d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 "+plainFont+">>>>>>")
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 24 Tf 72 700 Td (Harbour Safety Review) Tj ET\n"+long))
	b := d.Bytes()[:d.Len()-60]
	r := salvage(t, b)
	if len(r.Text) == 0 || r.Text[0].Text != "Harbour Safety Review" || !r.Text[0].Cut {
		t.Fatalf("%+v", r.Text)
	}
	for _, p := range r.Parts {
		if p.ID == "object 11 0" && (p.Whole || p.Check == evidence.CheckSum) {
			t.Errorf("a broken stream passes for whole: %+v", p)
		}
	}
}

func TestLettersAreNeverGuessed(t *testing.T) {
	shifted := func(s string) string { // like a font that numbers its letters itself
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return 'a' + (r-'a'+3)%26
			}
			return r
		}, s)
	}
	content := func(s string) string {
		return packed("BT /F1 11 Tf 72 700 Td (" + s + ") Tj ET")
	}
	for _, c := range []struct {
		name, font, text string
		want             evidence.Letters // empty: no text
	}{
		{"stated", plainFont, prose, evidence.LettersStated},
		{"the font is lost", "77 0 R", prose, evidence.LettersAssumed},
		{"the font is lost and the codes are its own", "77 0 R", shifted(prose), ""},
		{"glyph numbers without a table", "<</Type/Font/Subtype/Type0/BaseFont/AAAAAA+Arial/Encoding/Identity-H>>", prose, ""},
		{"glyph names that mean nothing", "<</Type/Font/Subtype/Type3/Encoding<</Differences[32/a1/a2/a3/a4/a5/a6/a7]>>>>", "!\"#$%&", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 "+c.font+">>>>>>")
			r := salvage(t, d.stream(11, "/Filter/FlateDecode", content(c.text)).Bytes())
			switch {
			case c.want == "" && len(r.Text) > 0:
				t.Errorf("read as %q", words(r))
			case c.want != "" && (len(r.Text) != 1 || r.Text[0].Letters != c.want || r.Text[0].Text != c.text):
				t.Errorf("%+v", r.Text)
			}
		})
	}
}

func TestLetterTableAndSpacing(t *testing.T) {
	table := "/CIDInit /ProcSet findresource begin begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange 2 beginbfchar <0003> <0020> <0010> <00660069> endbfchar 2 beginbfrange <0024> <003D> <0041> <0044> <0046> [<0061> <0062> <00E9>] endbfrange endcmap"
	d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 12 0 R>>>>>>")
	d.object(12, "<</Type/Font/Subtype/Type0/Encoding/Identity-H/ToUnicode 13 0 R/DescendantFonts[<</W[36[600 600]]/DW 500>>]>>")
	d.stream(13, "/Filter/FlateDecode", packed(table))
	d.stream(11, "", "BT /F1 10 Tf 1 0 0 1 72 700 Tm [<0024> -20 <0025> -900 <0044>] TJ <00450046> Tj <0010> Tj <0003> Tj <0026> Tj ET")
	r := salvage(t, d.Bytes())
	if len(r.Text) != 1 || r.Text[0].Text != "AB abéfi C" {
		t.Errorf("%+v", r.Text)
	}
}

func TestLaterVersionsReplaceEarlierOnes(t *testing.T) {
	d := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 1/Kids[10 0 R]>>").page(10, "Draft of the Old Plan", plainFont)
	d.WriteString("xref\n0 0\ntrailer<</Root 1 0 R>>\nstartxref\n0\n%%EOF\n")
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 24 Tf 72 700 Td (Final Harbour Plan) Tj ET BT /F1 11 Tf 72 660 Td ("+prose+") Tj ET"))
	r := salvage(t, d.Bytes())
	if r.Text[0].Text != "Final Harbour Plan" || r.Text[0].Old {
		t.Fatalf("%+v", r.Text[0])
	}
	old := false
	for _, x := range r.Text {
		old = old || x.Text == "Draft of the Old Plan" && x.Old
		if strings.HasPrefix(x.Text, "Draft") && !x.Old {
			t.Errorf("replaced text passes for current: %+v", x)
		}
	}
	if !old {
		t.Error("the earlier text is not reported")
	}
	if !strings.Contains(strings.Join(r.Limits, " "), "earlier") {
		t.Errorf("limits %q", r.Limits)
	}
}

func TestTextWithoutAPageHasNoPageNumber(t *testing.T) {
	d := newDraft().stream(11, "/Filter/FlateDecode", packed("BT /F1 24 Tf 72 700 Td ("+prose+") Tj ET"))
	r := salvage(t, d.Bytes())
	if len(r.Text) != 1 || r.Text[0].Page != 0 || r.Text[0].Letters != evidence.LettersAssumed {
		t.Fatalf("%+v", r.Text)
	}
}

func TestPageOrder(t *testing.T) {
	kids := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 2/Kids[20 0 R 10 0 R]>>")
	r := salvage(t, kids.page(10, "Stands Second", plainFont).page(20, "Stands First", plainFont).Bytes())
	if r.Text[0].Text != "Stands First" || r.Text[0].Page != 1 {
		t.Errorf("the stated order was not used: %+v", r.Text[0])
	}
	r = salvage(t, newDraft().page(10, "Written First", plainFont).page(20, "Written Second", plainFont).Bytes())
	if r.Text[0].Text != "Written First" || !strings.Contains(strings.Join(r.Limits, " "), "order") {
		t.Errorf("%+v %q", r.Text[0], r.Limits)
	}
	// The first page is stated and lost, so no other may pass for it.
	lost := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 2/Kids[20 0 R 10 0 R]>>")
	r = salvage(t, lost.page(10, "Stands Second", plainFont).Bytes())
	if r.Text[0].Page != 2 {
		t.Errorf("%+v", r.Text[0])
	}
}

func TestObjectsInsideAnObjectStream(t *testing.T) {
	page := "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 12 0 R>>>>>>"
	head := fmt.Sprintf("10 0 12 %d ", len(page)+1)
	inner := head + page + " " + plainFont
	d := newDraft().stream(5, fmt.Sprintf("/Type/ObjStm/N 2/First %d/Filter/FlateDecode", len(head)), packed(inner))
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 24 Tf 72 700 Td ("+prose+") Tj ET"))
	r := salvage(t, d.Bytes())
	if len(r.Text) != 1 || r.Text[0].Page != 1 || r.Text[0].Letters != evidence.LettersStated {
		t.Fatalf("%+v", r.Text)
	}
}

func TestStoredTitleAndEmbeddedParts(t *testing.T) {
	jpeg := "\xff\xd8\xff\xe0\x00\x04ab\xff\xd9"
	d := newDraft().object(3, "<</Title(Harbour \\101nnual Report)/Producer(X)>>")
	d.stream(4, "/Type/XObject/Subtype/Image/Width 640/Height 480/Filter/DCTDecode", jpeg)
	d.stream(5, "/Type/XObject/Subtype/Image/Width 640/Height 480/Filter/DCTDecode", jpeg[:8])
	d.stream(6, "/Type/EmbeddedFile/Params<</CheckSum<900150983cd24fb0d6963f7d28e17f72>>>", "abc")
	d.stream(7, "/Type/EmbeddedFile/Params<</CheckSum<900150983cd24fb0d6963f7d28e17f72>>>", "abd")
	r := salvage(t, d.Bytes())
	if len(r.Text) != 1 || r.Text[0].Role != evidence.RoleTitle || r.Text[0].Text != "Harbour Annual Report" {
		t.Errorf("%+v", r.Text)
	}
	got := map[string]string{}
	for _, p := range r.Parts {
		got[p.ID] = fmt.Sprintf("%s %s %s %t", p.Kind, p.Format, p.Check, p.Whole)
	}
	for id, want := range map[string]string{"object 4 0": "picture jpeg structure true", "object 5 0": "picture jpeg none false", "object 6 0": "file  checksum true", "object 7 0": "file  mismatch false"} {
		if got[id] != want {
			t.Errorf("%s is %q, not %q", id, got[id], want)
		}
	}
}

func TestEncryptedPDFStaysClosed(t *testing.T) {
	d := newDraft().page(10, "Harbour Safety Review", plainFont).object(9, "<</Filter/Standard/V 2/R 3/O(aaaa)/U(bbbb)/P -44>>")
	if r := salvage(t, d.Bytes()); r.Outcome != evidence.RecoveredLocked || len(r.Text)+len(r.Parts) > 0 {
		t.Errorf("%+v", r)
	}
}

func TestMarksInsideDataAreNoObjects(t *testing.T) {
	inside := "x\n50 0 obj\n<</Title(Not a Title)/Producer(X)>>\nendobj\n"
	d := newDraft().stream(4, "/Type/XObject/Subtype/Image", inside).object(5, "(51 0 obj <</Title(Nor This)/Producer(X)>> endobj)")
	if r := salvage(t, d.Bytes()); len(r.Text) > 0 {
		t.Errorf("%+v", r.Text)
	}
}

// Small capitals are written as letters of two sizes, each placed by itself.
func TestWordsWhoseLetterWidthsAreLost(t *testing.T) {
	d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 77 0 R>>>>>>")
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 20 Tf 72 700 Td (W) Tj 18.9 0 Td (ith) Tj 26.7 0 Td (the) Tj 33.4 0 Td (will) Tj 33.3 0 Td (of) Tj ET BT /F1 11 Tf 72 660 Td ("+prose+") Tj ET"))
	if r := salvage(t, d.Bytes()); r.Text[0].Text != "With the will of" {
		t.Errorf("%q", r.Text[0].Text)
	}
}

// The later version is broken, but it shows that the earlier one was replaced.
func TestBrokenLaterVersionStillReplaces(t *testing.T) {
	d := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 1/Kids[10 0 R]>>").page(10, "Draft of the Old Plan", plainFont)
	d.WriteString("trailer<</Root 1 0 R>>\n%%EOF\n11 0 obj\n<</Length 90/Filter ((((")
	r := salvage(t, d.Bytes())
	if !r.Outdated {
		t.Error("nothing says that the text may be outdated")
	}
	for _, x := range r.Text {
		if !x.Old {
			t.Errorf("replaced text passes for current: %+v", x)
		}
	}
}

func TestPageWithMostlyUnreadableLettersIsReported(t *testing.T) {
	d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 77 0 R/F2 "+plainFont+">>>>>>")
	odd := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return 'a' + (r-'a'+3)%26
		}
		return r
	}, prose)
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 11 Tf 72 700 Td ("+odd+") Tj ET BT /F2 9 Tf 72 600 Td (Printed on recycled paper) Tj ET"))
	d.page(20, "Second Chapter", plainFont)
	r := salvage(t, d.Bytes())
	if len(r.Unclear) != 1 || r.Unclear[0] != 1 {
		t.Errorf("unclear pages %v in %+v", r.Unclear, r.Text)
	}
}

// Older TeX files print the accent first and the letter over it.
func TestAccentUnderItsLetter(t *testing.T) {
	d := newDraft().object(10, "<</Type/Page/Contents 11 0 R/Resources<</Font<</F1 <</Type/Font/Subtype/Type1/BaseFont/CMR10/FirstChar 0/Widths["+strings.Repeat("500 ", 256)+"]/Encoding<</Differences[19/acute]>>>>>>>>>>")
	d.stream(11, "/Filter/FlateDecode", packed("BT /F1 20 Tf 72 700 Td [(num)-28(\x13)500(erique a)-400(\x13)-400(e)] TJ ET"))
	if r := salvage(t, d.Bytes()); len(r.Text) != 1 || r.Text[0].Text != "numérique a \u0301 e" {
		t.Errorf("%+q", words(r))
	}
}

// A double page can be cut to one half. The other half stays in the file, but
// no reader sees it.
func TestTextOutsideThePageBelongsToNoPage(t *testing.T) {
	d := newDraft().object(1, "<</Type/Catalog/Pages 2 0 R>>").object(2, "<</Type/Pages/Count 1/Kids[10 0 R]/MediaBox[0 0 800 600]>>")
	d.object(10, "<</Type/Page/Parent 2 0 R/CropBox[400 0 800 600]/Contents 11 0 R/Resources<</Font<</F1 "+plainFont+">>>>>>")
	d.stream(11, "", "BT /F1 9 Tf 50 500 Td (Left Half) Tj ET BT /F1 9 Tf 450 500 Td (Right Half) Tj ET")
	r := salvage(t, d.Bytes())
	got := map[string]int{}
	for _, x := range r.Text {
		got[x.Text] = x.Page
	}
	if len(got) != 2 || got["Left Half"] != 0 || got["Right Half"] != 1 {
		t.Errorf("%v", got)
	}
}
