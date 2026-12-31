package extractors

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writePDF makes an intact document of one page. Fonts and forms are
// objects from 5 on.
func writePDF(t *testing.T, content string, fonts ...string) string {
	t.Helper()
	return writePage(t, "", content, fonts...)
}

// writePage also states something about the page, such as a visible part.
func writePage(t *testing.T, page, content string, fonts ...string) string {
	t.Helper()
	names, forms := "", ""
	for i, f := range fonts {
		if strings.Contains(f, "/Subtype/Form") {
			forms += fmt.Sprintf("/X%d %d 0 R", i+1, 5+i)
		} else {
			names += fmt.Sprintf("/F%d %d 0 R", i+1, 5+i)
		}
	}
	objects := append([]string{
		"<</Type/Catalog/Pages 2 0 R>>",
		"<</Type/Pages/Kids[3 0 R]/Count 1>>",
		"<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]" + page + "/Contents 4 0 R/Resources<</Font<<" + names + ">>/XObject<<" + forms + ">>>>>>",
		fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(content), content),
	}, fonts...)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	at := make([]int, len(objects))
	for i, o := range objects {
		at[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, n := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, start)
	path := filepath.Join(t.TempDir(), "f.pdf")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// evenFont gives every letter of Latin text a width of half its size.
var evenFont = "<</Type/Font/Subtype/TrueType/BaseFont/Arial/Encoding/WinAnsiEncoding/FirstChar 32/LastChar 255/Widths[" + strings.Repeat("500 ", 224) + "]>>"

func firstLine(t *testing.T, path string) string {
	t.Helper()
	info, err := pdfExtractor{}.ExtractInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Observations.Blocks) == 0 {
		t.Fatalf("no lines were read: %+v", info)
	}
	return info.Observations.Blocks[0].Text
}

func TestPDFWordsWrittenInPieces(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		// Typesetters switch to another font for one accented letter.
		{"one letter by itself", "BT /F1 20 Tf 72 700 Td [(Le fran)] TJ [(\xe7)] TJ [(ais)] TJ ET", "Le français"},
		{"pieces that are placed one by one", "BT /F1 20 Tf 72 700 Td [(significance o)] TJ 140 0 Td [(f)] TJ ET", "significance of"},
		{"words that are placed one by one", "BT /F1 20 Tf 72 700 Td [(critical)] TJ 86 0 Td [(success)] TJ ET", "critical success"},
		{"a space of its own", "BT /F1 20 Tf 72 700 Td [(critical)] TJ [( )] TJ [(success)] TJ ET", "critical success"},
		{"a meaningful hyphen", "BT /F1 20 Tf 72 700 Td [(COVID)] TJ [(-)] TJ [(19)] TJ ET", "COVID-19"},
		{"an identifier beside a word", "BT /F1 20 Tf 72 700 Td [(Report)] TJ 66 0 Td [(AB)] TJ [(-1207)] TJ ET", "Report AB-1207"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := firstLine(t, writePDF(t, c.content, evenFont)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestPDFLettersThatTheLibraryCannotPlace(t *testing.T) {
	table := "/CIDInit /ProcSet findresource begin begincmap 1 begincodespacerange <0000> <FFFF> endcodespacerange 1 beginbfrange <0020> <007E> <0020> endbfrange endcmap"
	composite := "<</Type/Font/Subtype/Type0/BaseFont/ABCDEF+Lost/Encoding/Identity-H/ToUnicode 6 0 R/DescendantFonts[<</Type/Font/Subtype/CIDFontType2/DW 500>>]>>"
	hex := func(s string) string {
		out := ""
		for _, r := range s {
			out += fmt.Sprintf("%04X", r)
		}
		return "<" + out + ">"
	}
	content := "BT /F1 20 Tf 72 700 Td " + hex("Harbour sa") + " Tj 100 0 Td " + hex("fety review") + " Tj ET"
	path := writePDF(t, content, composite, fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(table), table))
	if got := firstLine(t, path); got != "Harbour safety review" {
		t.Errorf("got %q", got)
	}
}

func TestPDFTextInsideAForm(t *testing.T) {
	inner := "BT /F1 20 Tf 72 700 Td (Harbour safety review) Tj ET"
	form := fmt.Sprintf("<</Type/XObject/Subtype/Form/BBox[0 0 612 792]/Resources<</Font<</F1 5 0 R>>>>/Length %d>>\nstream\n%s\nendstream", len(inner), inner)
	if got := firstLine(t, writePDF(t, "q /X2 Do Q", evenFont, form)); got != "Harbour safety review" {
		t.Errorf("got %q", got)
	}
}

// Half of a scanned or typeset double page is often only hidden.
func TestPDFTextOutsideTheVisiblePage(t *testing.T) {
	content := "BT /F1 30 Tf 20 700 Td (End of the previous article) Tj ET BT /F1 14 Tf 320 600 Td (Tides of the inner harbour) Tj ET"
	if got := firstLine(t, writePage(t, "/CropBox[306 0 612 792]", content, evenFont)); got != "Tides of the inner harbour" {
		t.Errorf("%q", got)
	}
	info, err := pdfExtractor{}.ExtractInfo(writePage(t, "/CropBox[306 0 612 792]", content, evenFont))
	if err != nil || strings.Contains(info.RawContent, "previous article") {
		t.Errorf("%v %q", err, info.RawContent)
	}
	// Printers' marks aside, most pages show everything.
	if got := firstLine(t, writePage(t, "/CropBox[10 10 602 782]", content, evenFont)); got != "End of the previous article" {
		t.Errorf("%q", got)
	}
}

// Damage in the text of a page must stay visible, whatever else can be read.
func TestPDFDamagedPageIsNotCalledWhole(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	// The first font has letters without widths, so the other reader is asked.
	fmt.Fprintf(w, "BT /F1 20 Tf 72 700 Td (Harbour Survey) Tj ET ")
	for i := range 400 {
		fmt.Fprintf(w, "BT /F1 10 Tf 72 %d Td (Line %d of the survey) Tj ET ", 690-i, i*7919%1000)
	}
	_ = w.Close()
	b := z.Bytes()
	clear(b[len(b)/2 : len(b)/2+300])
	path := writePage(t, "", "", "<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>")
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	file = bytes.Replace(file, []byte("<</Length 0>>\nstream\n"), fmt.Appendf(nil, "<</Length %d/Filter/FlateDecode>>\nstream\n%s", len(b), b), 1)
	at := bytes.LastIndex(file, []byte("xref\n0"))
	file = file[:at]
	// Objects behind the text have moved, so the list has to be written anew.
	list := "xref\n0 6\n0000000000 65535 f \n"
	for i := range 5 {
		list += fmt.Sprintf("%010d 00000 n \n", bytes.Index(file, fmt.Appendf(nil, "%d 0 obj", i+1)))
	}
	file = append(file, list+fmt.Sprintf("trailer\n<</Size 6/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", at)...)
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := pdfExtractor{}.ExtractInfo(path)
	if err != nil || info.Observations.Status != "partial" {
		t.Errorf("%v %+v", err, info.Observations)
	}
}
