package relate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

var key = make([]byte, 32)

// say is n words that no other seed has.
func say(seed string, n int) string {
	r := rand.New(rand.NewPCG(uint64(len(seed)), hash(seed)))
	var b strings.Builder
	for i := range n {
		for range 2 + r.IntN(3) {
			b.WriteByte("bcdfghklmnprstvw"[r.IntN(16)])
			b.WriteByte("aeiou"[r.IntN(5)])
		}
		if i%12 == 11 {
			b.WriteString(".")
		}
		b.WriteByte(' ')
	}
	return b.String()
}

func hash(s string) uint64 {
	h := uint64(14695981039346656037)
	for _, c := range []byte(s) {
		h = (h ^ uint64(c)) * 1099511628211
	}
	return h
}

func file(name, text string, change ...func(*textprint.Document)) relate.File {
	d := textprint.Document{Format: "txt", Class: textprint.Prose, Blocks: []textprint.Block{{Text: text}}}
	if _, ext, ok := strings.Cut(name, "."); ok {
		d.Format = ext
	}
	for _, c := range change {
		c(&d)
	}
	t := textprint.Sign(d, key)
	return relate.File{ID: name, Path: name, Name: name, Bytes: int64(len(text)) + 1, Content: fmt.Sprintf("%016x%048x", hash(name+text), 0), Text: &t}
}

func recognised(d *textprint.Document) { d.Recognised = true }
func cutShort(d *textprint.Document) {
	d.Outcome, d.Why = relate.Limited, "the limit of text for one file was reached"
}
func table(d *textprint.Document) { d.Class = textprint.Table }

func texts(t testing.TB, files ...relate.File) relate.Result {
	t.Helper()
	r, err := relate.Relate(context.Background(), files)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// told is every statement about texts, one line each.
func told(r relate.Result) (out []string) {
	reading := func(x *relate.Reading) string {
		if x == nil {
			return ""
		}
		return " / " + x.What + " " + string(x.Strength)
	}
	for _, g := range r.Texts {
		out = append(out, string(g.Strength)+" same "+g.Same+": "+strings.Join(g.Files, " ")+reading(g.Reading))
	}
	for _, g := range r.Templates {
		out = append(out, "template: "+strings.Join(g.Files, " ")+reading(&g.Reading))
	}
	for _, g := range r.Passages {
		out = append(out, string(g.Strength)+" passage: "+strings.Join(g.Files, " ")+reading(&g.Reading))
	}
	for _, x := range r.Relations {
		to := x.To
		if x.Undirected {
			to += " (both ways)"
		}
		out = append(out, string(x.Strength)+" "+x.From+" "+string(x.Type)+" "+to+reading(x.Reading))
	}
	return out
}

func expect(t *testing.T, what string, r relate.Result, want ...string) {
	t.Helper()
	if got := told(r); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestEqualTextIsAGroupAndNamesTheScheme(t *testing.T) {
	text := say("a", 200)
	r := texts(t, file("a.docx", text), file("b.pdf", strings.ReplaceAll(text, " ", "\n")), file("c.txt", say("b", 200)))
	expect(t, "formats", r, "proven same characters: a.docx b.pdf / converted possible")
	g := r.Texts[0]
	if g.Words != 200 || !slices.Equal(g.Formats, []string{"docx", "pdf"}) || r.Limits[relate.SameText] == "" {
		t.Errorf("%+v", g)
	}
	r = texts(t, file("a.docx", text), file("b.pdf", strings.ToUpper(text)))
	expect(t, "words", r, "proven same words: a.docx b.pdf / converted possible")
	// Saved twice in one format: the fact is stated and nothing is read into it.
	r = texts(t, file("a.docx", text), file("b.docx", text+" "))
	expect(t, "one format", r, "proven same characters: a.docx b.docx")
}

func TestEqualTextWithOtherHeadersIsNotCalledAConversion(t *testing.T) {
	text := say("a", 200)
	head := func(s string) func(*textprint.Document) {
		return func(d *textprint.Document) { d.Running = []string{s} }
	}
	r := texts(t, file("a.docx", text, head("Draft")), file("b.pdf", text, head("Final")))
	expect(t, "headers", r, "proven same characters: a.docx b.pdf")
	if len(r.Texts[0].Conflicts) != 1 {
		t.Errorf("conflicts %q", r.Texts[0].Conflicts)
	}
}

func TestRecognisedOrIncompleteTextIsNeverProvenEqual(t *testing.T) {
	text := say("a", 200)
	expect(t, "recognised", texts(t, file("a.txt", text), file("b.pdf", text, recognised)), "possible b.pdf same-text a.txt (both ways)")
	expect(t, "both recognised", texts(t, file("a.png", text, recognised), file("b.pdf", text, recognised)), "possible b.pdf same-text a.png (both ways)")
	expect(t, "incomplete", texts(t, file("a.txt", text), file("b.pdf", text, cutShort)), "possible b.pdf same-text a.txt (both ways)")
}

func TestFewWordsSayNothing(t *testing.T) {
	r := texts(t, file("a.txt", "To be done"), file("b.docx", "to be done"))
	expect(t, "short", r)
	if r.Summary.Texts == nil || r.Summary.Texts.Outcomes[relate.Short] != 2 {
		t.Errorf("%+v", r.Summary.Texts)
	}
}

func TestAChangedParagraphMayBeARevision(t *testing.T) {
	begin, end := say("a", 400), say("z", 400)
	r := texts(t, file("a.docx", begin+say("m", 60)+end), file("b.docx", begin+say("n", 70)+end))
	expect(t, "revision", r, "proven a.docx overlaps-text b.docx (both ways) / revised possible")
	x := r.Relations[0].Text
	if x == nil || x.From < .91 || x.From > .95 || x.To < .91 || x.To > .95 || !x.SameOrder || x.Estimated {
		t.Errorf("%+v", x)
	}
	if because := strings.Join(r.Relations[0].Reading.Because, " "); !strings.Contains(because, "later") {
		t.Errorf("nothing about the order of the two: %q", because)
	}
}

func TestNearlyEqualTextInOtherFormatsMayBeAConversion(t *testing.T) {
	text := say("a", 300) + "on 2026-01-05 for 1,234.50 to Ada Fenwick. "
	expect(t, "a repeated title", texts(t, file("a.docx", text), file("b.epub", "River Survey "+text)), "proven a.docx overlaps-text b.epub (both ways) / converted possible")
	expect(t, "one format", texts(t, file("a.txt", text), file("b.txt", "River Survey "+text)), "proven a.txt overlaps-text b.txt (both ways) / revised possible")
	expect(t, "another amount", texts(t, file("a.docx", text), file("b.epub", strings.Replace(text, "1,234.50", "1,284.50", 1))), "proven a.docx overlaps-text b.epub (both ways) / unclear insufficient")
}

func TestSmallEditsAreNoConversion(t *testing.T) {
	text, w := say("a", 300), strings.Fields(say("b", 3))
	expect(t, "three words changed", texts(t, file("a.docx", text), file("b.odt", swap(text, w, 60))), "proven a.docx overlaps-text b.odt (both ways) / revised possible")
}

func TestHalfTheTextIsTooLittleForARevision(t *testing.T) {
	r := texts(t, file("a.txt", say("a", 60)+say("shared", 120)), file("b.txt", say("b", 60)+say("shared", 120)))
	expect(t, "two thirds", r, "proven a.txt overlaps-text b.txt (both ways) / unclear insufficient")
}

// swap puts other words into a text, one at each multiple of every.
func swap(text string, with []string, every int) string {
	all := strings.Fields(text)
	for i, w := range with {
		all[(i+1)*every] = w
	}
	return strings.Join(all, " ")
}

func TestANoticeInManyTextsIsOnePassage(t *testing.T) {
	notice := say("notice", 90)
	var files []relate.File
	var names []string
	for i := range 9 {
		names = append(names, "f"+strconv.Itoa(i)+".txt")
		files = append(files, file(names[i], say("own"+strconv.Itoa(i), 60+40*i)+notice+say("end"+strconv.Itoa(i), 50)))
	}
	files = append(files, file("other.txt", say("other", 300)))
	r := texts(t, files...)
	expect(t, "notice", r, "proven passage: "+strings.Join(names, " ")+" / quotation possible")
	if p := r.Passages[0]; p.Words < 85 || p.Words > 95 {
		t.Errorf("%d words", p.Words)
	}
	// Two of them that have more in common are still related.
	files[1] = file(names[1], say("own0", 60)+notice+say("end1", 50))
	if got := told(texts(t, files...)); len(got) != 2 || !strings.HasPrefix(got[1], "proven f0.txt overlaps-text f1.txt") {
		t.Errorf("%q", got)
	}
	// Four texts are few enough to be told apart.
	if got := told(texts(t, files[4:8]...)); len(got) != 6 {
		t.Errorf("%q", got)
	}
}

func TestAPassageInLongAndShortTextsIsToldOnce(t *testing.T) {
	notice := say("notice", 400)
	var files []relate.File
	for i := range 8 {
		files = append(files, file("f"+strconv.Itoa(i), say("own"+strconv.Itoa(i), 100+i%2*9000)+notice))
	}
	r := texts(t, files...)
	if len(r.Passages) != 1 || len(r.Passages[0].Files) != 8 || r.Passages[0].Words < 250 || r.Passages[0].Words > 600 || r.Passages[0].Strength != relate.Likely {
		t.Errorf("%+v", r.Passages)
	}
}

func TestMovedSectionsAreSaid(t *testing.T) {
	a, b, c := say("a", 300), say("b", 300), say("c", 300)
	r := texts(t, file("x.txt", a+b+c), file("y.txt", c+a+b))
	expect(t, "moved", r, "proven x.txt overlaps-text y.txt (both ways) / revised possible")
	if x := r.Relations[0].Text; x.SameOrder || x.From < .98 {
		t.Errorf("%+v", x)
	}
}

func TestAPartOfALongerTextIsDirected(t *testing.T) {
	a, b, c := say("a", 300), say("b", 300), say("c", 600)
	r := texts(t, file("whole.pdf", a+b+c), file("chapter.txt", b))
	expect(t, "part", r, "proven chapter.txt text-within whole.pdf / part-of possible")
	x := r.Relations[0]
	if x.Text.From < .98 || x.Text.To < .2 || x.Text.To > .3 || x.Text.In[0] < .2 || x.Text.In[1] > .55 {
		t.Errorf("%+v", x.Text)
	}
	if words := strings.Join(append(x.Reading.Because, r.Limits[relate.TextWithin]), " "); !strings.Contains(words, "cut off") {
		t.Errorf("the other explanations are missing: %q", words)
	}
}

func TestAQuotedPassageIsNotAVersion(t *testing.T) {
	quote := say("q", 90)
	r := texts(t, file("a.txt", say("a", 700)+quote+say("b", 300)), file("b.txt", say("c", 500)+quote+say("d", 700)))
	expect(t, "quote", r, "proven a.txt shares-passage b.txt (both ways) / quotation possible")
	if n := r.Relations[0].Text.Longest; n < 80 || n > 100 {
		t.Errorf("%d words", n)
	}
	expect(t, "a common phrase", texts(t, file("a.txt", say("a", 700)+say("q", 15)), file("b.txt", say("q", 15)+say("d", 700))))
}

// invoice fills in one form.
func invoice(n int) string {
	r := rand.New(rand.NewPCG(uint64(n), 5))
	return fmt.Sprintf(`Northwind Traders, 12 Harbour Road, Leith EH6 7AB. Telephone 0131 555 0199. VAT number GB 123 4567 89.
Invoice number: INV-%d. Date of issue: %d March 2026. Due date: %d April 2026. Customer: %s %s. Order reference: PO-%d.
%s Quantity ordered: %d. Unit price: $%d.50. Net amount: $%d.00. Total amount payable: $%d.20.
Please pay within thirty days to account 11223344, sort code 80-22-60. %s`,
		1000+n, 1+r.IntN(28), 1+r.IntN(28), []string{"Ada", "Ben", "Cleo", "Dov"}[n%4], strings.Fields(strings.ToUpper(say("name"+strconv.Itoa(n), 1)))[0], r.IntN(90000), say("intro", 60), r.IntN(90), r.IntN(900), r.IntN(9000), r.IntN(9000), say("terms", 200))
}

func TestInvoicesOfOneSupplierShareATemplateAndNothingElse(t *testing.T) {
	r := texts(t, file("a.pdf", invoice(1)), file("b.pdf", invoice(2)))
	expect(t, "two", r, "proven a.pdf overlaps-text b.pdf (both ways) / same-template possible")
	if x := r.Relations[0].Text; x.Differ < 4 || x.From < .7 {
		t.Errorf("%+v", x)
	}
	var few, many []relate.File
	for i := range 60 {
		f := file("f"+strconv.Itoa(100+i)+".pdf", invoice(i))
		if many = append(many, f); i < 5 {
			few = append(few, f)
		}
	}
	for n, files := range map[int][]relate.File{5: few, 60: many} {
		r = texts(t, files...)
		if len(r.Templates) != 1 || len(r.Templates[0].Files) != n || len(r.Relations) != 0 || r.Templates[0].Reading.Strength != relate.Possible {
			t.Errorf("%d invoices: %q", n, told(r))
		}
	}
}

func TestACorrectedInvoiceIsFoundAmongMany(t *testing.T) {
	var files []relate.File
	for i := range 60 {
		files = append(files, file("f"+strconv.Itoa(100+i)+".pdf", invoice(i)+say("note"+strconv.Itoa(i), 40)))
	}
	files = append(files, file("g.pdf", invoice(7)+say("note7", 40)+" Corrected copy, sent by post today."))
	r := texts(t, files...)
	if len(r.Templates) != 1 || len(r.Templates[0].Files) != 61 || len(r.Relations) != 1 || r.Relations[0].From != "f107.pdf" || r.Relations[0].To != "g.pdf" || r.Relations[0].Reading.What != "revised" {
		t.Errorf("%q", told(r))
	}
}

func TestTwoFamiliesStayApart(t *testing.T) {
	var files []relate.File
	for i := range 30 {
		files = append(files, file("i"+strconv.Itoa(100+i), invoice(i)), file("s"+strconv.Itoa(100+i), strings.ReplaceAll(invoice(i), say("terms", 200), say("other", 200))+say("third", 300)))
	}
	r := texts(t, files...)
	if len(r.Templates) != 2 || len(r.Templates[0].Files) != 30 || len(r.Templates[1].Files) != 30 {
		t.Errorf("%d families: %.300q", len(r.Templates), told(r))
	}
}

func TestSomethingBetweenRevisionAndTemplateIsUnclear(t *testing.T) {
	line := func(n, v int) string { return fmt.Sprintf("%s amount %d. ", say("l"+strconv.Itoa(n), 14), v) }
	var a, b strings.Builder
	for i := range 12 {
		a.WriteString(line(i, 100+i))
		v := 100 + i
		if i%6 == 0 {
			v = 900 + i
		}
		b.WriteString(line(i, v))
	}
	expect(t, "unclear", texts(t, file("a.txt", a.String()), file("b.txt", b.String())), "proven a.txt overlaps-text b.txt (both ways) / unclear insufficient")
}

func TestRecognisedTextLowersEveryStrength(t *testing.T) {
	begin, end := say("a", 400), say("z", 400)
	r := texts(t, file("a.docx", begin+say("m", 60)+end), file("b.png", begin+say("n", 70)+end, recognised))
	expect(t, "recognised", r, "possible a.docx overlaps-text b.png (both ways) / revised possible")
	if len(r.Relations[0].Limits) == 0 {
		t.Error("nothing is said about the recognition")
	}
}

func TestLongTextsGiveEstimates(t *testing.T) {
	begin, end := say("a", 9000), say("z", 9000)
	r := texts(t, file("a.docx", begin+say("m", 2000)+end), file("b.docx", begin+say("n", 2000)+end))
	if len(r.Relations) != 1 || !r.Relations[0].Text.Estimated || r.Relations[0].Strength == relate.Proven {
		t.Fatalf("%q", told(r))
	}
	if x := r.Relations[0].Text; x.From < .85 || x.From > .95 {
		t.Errorf("%+v", x)
	}
}

func TestOnlyTheClosestVersionsAreListed(t *testing.T) {
	var files []relate.File
	for i := range 18 {
		text := ""
		for part := range 18 { // neighbours have the most in common
			if part < i {
				text += say("new"+strconv.Itoa(part), 20)
			} else {
				text += say("old"+strconv.Itoa(part), 20)
			}
		}
		files = append(files, file(strconv.Itoa(100+i), text))
	}
	r := texts(t, files...)
	of := map[string]int{}
	for _, x := range r.Relations {
		of[x.From]++
		of[x.To]++
	}
	s := r.Summary.Texts
	if len(r.Relations) > 18*5 || s.Further == 0 || s.Unlisted != 0 {
		t.Errorf("%d relations, %d further, %d unlisted", len(r.Relations), s.Further, s.Unlisted)
	}
	for i := range 17 {
		if !slices.ContainsFunc(r.Relations, func(x relate.Relation) bool { return x.From == files[i].ID && x.To == files[i+1].ID }) {
			t.Errorf("%s and the next version are not listed", files[i].ID)
		}
	}
	for _, f := range files {
		if of[f.ID] < 5 {
			t.Errorf("%s has %d relations", f.ID, of[f.ID])
		}
	}
}

func TestSmallSamplesAreOnlyPossible(t *testing.T) {
	for _, x := range []struct {
		most int
		want relate.Strength
	}{{600, relate.Likely}, {100, relate.Possible}, {40, relate.Possible}} {
		a, b := file("a.txt", say("shared", 900)+say("a", 200)), file("b.txt", say("shared", 900)+say("b", 200))
		a.Text.Thin(x.most)
		b.Text.Thin(x.most)
		if r := texts(t, a, b); len(r.Relations) != 1 || r.Relations[0].Strength != x.want {
			t.Errorf("%d fingerprints: %q", x.most, told(r))
		}
	}
}

func TestTablesAreNotComparedWithProse(t *testing.T) {
	text := say("a", 300)
	expect(t, "classes", texts(t, file("a.txt", text+say("b", 30)), file("b.csv", text+say("c", 30), table)))
	expect(t, "equal", texts(t, file("a.txt", text), file("b.csv", text, table)), "proven same characters: a.txt b.csv / converted possible")
}

func TestSignaturesOfOtherRulesAreNotCompared(t *testing.T) {
	text := say("a", 200)
	old := file("c.txt", text)
	old.Text.Scheme = "text-0"
	other := file("d.txt", text)
	other.Text.Key = "another"
	r := texts(t, file("a.txt", text), file("b.docx", text), old, other)
	expect(t, "schemes", r, "proven same characters: a.txt b.docx / converted possible")
	if len(r.Unread) != 2 || !strings.Contains(r.Unread[0].Why, "other rules") {
		t.Errorf("%+v", r.Unread)
	}
}

func TestUncertainRelationsDoNotChain(t *testing.T) {
	a, b, c, d := say("a", 300), say("b", 300), say("c", 300), say("d", 300)
	r := texts(t, file("1.txt", a+b), file("2.txt", b+c), file("3.txt", c+d))
	for _, x := range r.Relations {
		if x.From == "1.txt" && x.To == "3.txt" {
			t.Errorf("a relation was passed on: %+v", x)
		}
	}
	if len(r.Texts)+len(r.Templates) != 0 {
		t.Errorf("%q", told(r))
	}
}

func TestThinnedSignaturesStillAgree(t *testing.T) {
	begin := say("a", 900)
	f, g := file("a.txt", begin+say("b", 100)), file("b.txt", begin+say("c", 100))
	f.Text.Thin(128)
	g.Text.Thin(200)
	if len(f.Text.Prints) > 128 || len(f.Text.Prints) < 40 || len(f.Text.At) != len(f.Text.Prints) {
		t.Fatalf("%d fingerprints", len(f.Text.Prints))
	}
	r := texts(t, f, g)
	if len(r.Relations) != 1 || !r.Relations[0].Text.Estimated || r.Relations[0].Text.From < .8 {
		t.Errorf("%q", told(r))
	}
}

func TestTextResultsAreRepeatableAndHoldNoSignatures(t *testing.T) {
	var files []relate.File
	for i := range 40 {
		files = append(files, file("i"+strconv.Itoa(100+i), invoice(i)), file("p"+strconv.Itoa(100+i), say("p"+strconv.Itoa(i/2), 300)+say(strconv.Itoa(i), 40)))
	}
	first, _ := json.Marshal(texts(t, files...))
	for range 5 {
		if again, _ := json.Marshal(texts(t, files...)); string(first) != string(again) {
			t.Fatal("two runs differ")
		}
	}
	for _, f := range files[:4] {
		for _, secret := range []string{f.Text.Same, f.Text.Strict, f.Text.Key, strconv.FormatUint(f.Text.Prints[0], 10)} {
			if strings.Contains(string(first), secret) {
				t.Errorf("the result holds %q", secret)
			}
		}
	}
}

// The index must find what comparing every pair finds, down to its thresholds.
func TestIndexAgreesWithAllPairs(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	var files []relate.File
	for i := range 120 {
		text := ""
		for range 2 + r.IntN(5) {
			text += say("part"+strconv.Itoa(r.IntN(260)), 60+r.IntN(2)*80)
		}
		files = append(files, file(strconv.Itoa(1000+i), text))
	}
	got := map[string]bool{}
	all, of, further := texts(t, files...), map[string]int{}, 0
	for _, x := range all.Relations {
		got[x.From+" "+x.To], got[x.To+" "+x.From] = true, true
		of[x.From]++
		of[x.To]++
	}
	for _, g := range all.Passages {
		for _, a := range g.Files {
			for _, b := range g.Files {
				got[a+" "+b] = true
			}
		}
	}
	expected := 0
	for i := range files {
		for j := range i {
			alone := texts(t, files[j], files[i])
			if len(alone.Relations) == 0 {
				continue
			}
			expected++
			if got[files[i].ID+" "+files[j].ID] {
				continue
			}
			// Only a pair whose texts both have closer counterparts may be left out.
			if further++; of[files[i].ID] < 5 || of[files[j].ID] < 5 {
				t.Errorf("missed %s and %s: %q", files[i].ID, files[j].ID, told(alone))
			}
		}
	}
	if further > all.Summary.Texts.Further {
		t.Errorf("%d pairs are not listed, and %d are counted", further, all.Summary.Texts.Further)
	}
	if expected < 50 {
		t.Errorf("only %d pairs to find", expected)
	}
}

func TestSignaturesFitTheMemoryLimit(t *testing.T) {
	for _, x := range []struct{ mb, files, most, read int }{{512, 1000, 2048, 1000}, {512, 100_000, 104, 100_000}, {64, 1_000_000, 32, 28630}} {
		most, read := relate.TextSize(int64(x.mb)<<20, x.files)
		if most != x.most || read != x.read {
			t.Errorf("%d MB for %d files: %d fingerprints for %d files, want %d for %d", x.mb, x.files, most, read, x.most, x.read)
		}
	}
}
