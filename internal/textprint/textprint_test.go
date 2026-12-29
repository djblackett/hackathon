package textprint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

var key = bytes.Repeat([]byte{7}, 32)

func doc(blocks ...string) Document {
	d := Document{Format: "txt", Class: Prose, Outcome: relate.Whole}
	for _, b := range blocks {
		d.Blocks = append(d.Blocks, Block{Text: b})
	}
	return d
}

func words(blocks ...string) string { return strings.Join(Words(doc(blocks...)), " ") }

func TestStrictNormalisationKeepsWhatCanMatter(t *testing.T) {
	for _, x := range []struct{ a, b string }{
		{"one  two\u00a0three", "one two\nthree"},
		{"caf\u00e9", "cafe\u0301"},
		{"the \ufb01rst of\ufb01ce", "the first office"},
		{"“quoted” and ‘so’", `"quoted" and 'so'`},
		{"infor\u00admation \u200bhere", "information here"},
		{"wait…", "wait..."},
		{"a well-\nknown name", "a well-known name"},
		{"漢字\n仮名", "漢字仮名"},
	} {
		if a, b := Strict(doc(x.a)), Strict(doc(x.b)); a != b {
			t.Errorf("%q and %q differ: %q, %q", x.a, x.b, a, b)
		}
	}
	for _, x := range []struct{ a, b string }{
		{"Paid 1,000.00", "Paid 10,000.0"},
		{"we do agree", "we do not agree"},
		{"10²", "102"},
		{"Smith", "smith"},
		{"yes, sir", "yes sir"},
		{"a - b", "a – b"},
		{"now here", "nowhere"},
	} {
		if a, b := Strict(doc(x.a)), Strict(doc(x.b)); a == b {
			t.Errorf("%q and %q became equal", x.a, x.b)
		}
	}
}

func TestWordsIgnoreFormAndKeepMeaning(t *testing.T) {
	for _, x := range []struct{ in, want string }{
		{"The QUICK, brown fox!", "the quick brown fox"},
		{"infor-\nmation is state-of-the-art", "information is stateoftheart"},
		{"Total: $1,234.50 (12%)", "total $ 1,234.50 12 %"},
		{"INV-2026-001 of 2026-01-05", "inv-2026-001 of 2026-01-05"},
		{"pages 10–20", "pages 10-20"},
		{"at −5 °C, not 5", "at -5 c not 5"},
		{"He doesn’t; don't", "he doesn't don't"},
		{"10² ways", "10 ^2 ways"},
		{"漢字です", "漢 字 で す"},
		{"Größe naïve", "größe naïve"},
	} {
		if got := words(x.in); got != x.want {
			t.Errorf("%q: %q, want %q", x.in, got, x.want)
		}
	}
}

// A number at the start of a line is dropped only when it counts lines.
func TestOnlyCountingListMarkersAreDropped(t *testing.T) {
	if got := words("Steps", "1. Mix", "2. Stir", "3) Bake"); got != "steps mix stir bake" {
		t.Errorf("%q", got)
	}
	for _, lines := range [][]string{{"He paid", "500. Then he left"}, {"In all", "1. That is it"}, {"Take", "2. cups"}} {
		if got := words(lines...); !strings.ContainsAny(got, "0125") {
			t.Errorf("%q lost its number: %q", lines, got)
		}
	}
}

// prose is n different words.
func prose(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "word%c%c%c%c ", 'a'+i%26, 'a'+i/26%26, 'a'+i/676%26, 'a'+i/17576%26)
	}
	return b.String()
}

func TestSignaturesAreEqualForEqualText(t *testing.T) {
	a := Sign(doc("The Annual Report", "Costs rose by 5 percent."), key)
	b := Sign(doc("The Annual Report Costs rose\nby 5 percent."), key)
	c := Sign(doc("the annual report. costs rose, by 5 percent"), key)
	if a.Strict != b.Strict || a.Same != b.Same || a.Same != c.Same || a.Strict == c.Strict {
		t.Errorf("a %+v\nb %+v\nc %+v", a, b, c)
	}
	if a.Words != 8 || a.Scheme != Scheme || a.Format != "txt" {
		t.Errorf("%+v", a)
	}
}

func TestSignaturesDependOnTheKey(t *testing.T) {
	a, b := Sign(doc(prose(50)), key), Sign(doc(prose(50)), bytes.Repeat([]byte{8}, 32))
	if a.Key == b.Key || a.Same == b.Same || a.Strict == b.Strict {
		t.Error("another key gives the same values")
	}
	for _, h := range a.Prints {
		if slices.Contains(b.Prints, h) {
			t.Error("another key gives a common fingerprint")
		}
	}
}

func TestSignaturesHoldNoText(t *testing.T) {
	b, _ := json.Marshal(Sign(doc("Invoice No: 4711 for Agnes Zimmermann", prose(100)), key))
	for _, s := range []string{"4711", "agnes", "Agnes", "Zimmermann", "wordaa"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("the signature holds %q", s)
		}
	}
}

func TestLongTextsAreSampledEvenly(t *testing.T) {
	s := Sign(doc(prose(40000)), key)
	if len(s.Prints) > MostPrints || len(s.Prints) < MostPrints/3 || s.Level == 0 {
		t.Fatalf("%d fingerprints at level %d", len(s.Prints), s.Level)
	}
	if !slices.IsSorted(s.Prints) || len(s.At) != len(s.Prints) {
		t.Error("fingerprints are not in order")
	}
	half := 0
	for _, at := range s.At {
		if at < 1<<15 {
			half++
		}
	}
	if half < len(s.At)/3 || half > len(s.At)*2/3 {
		t.Errorf("%d of %d lie in the first half", half, len(s.At))
	}
	if short := Sign(doc(prose(500)), key); short.Level != 0 {
		t.Errorf("a short text is sampled at level %d", short.Level)
	}
}

func TestDetailsAreValuesAtNamedPlaces(t *testing.T) {
	sign := func(s string) relate.Text { return Sign(doc(s), key) }
	a, b := sign("The invoice number 4711 was sent"), sign("the invoice number 4712 was sent")
	if len(a.Details) != 1 || len(b.Details) != 1 || a.Details[0].Slot != b.Details[0].Slot || a.Details[0].Value == b.Details[0].Value {
		t.Errorf("a %+v, b %+v", a.Details, b.Details)
	}
	a, b = sign("Full name: Agnes Miller"), sign("Full name: Peter Falk")
	if len(a.Details) != 1 || a.Details[0].Slot != b.Details[0].Slot || a.Details[0].Value == b.Details[0].Value {
		t.Errorf("names: a %+v, b %+v", a.Details, b.Details)
	}
}

func TestDetailsDoNotDependOnLineEnds(t *testing.T) {
	text := "The survey was led by Ada Fenwick of the River Office in Ashford and by Peter Falk. It cost 1,200 in May 2026."
	wrapped := Document{}
	for _, w := range strings.Fields(text) {
		wrapped.Blocks = append(wrapped.Blocks, Block{Text: w})
	}
	a, b := Sign(doc(text), key), Sign(wrapped, key)
	if len(a.Details) < 5 || !slices.Equal(a.Details, b.Details) {
		t.Errorf("%d and %d details, not the same", len(a.Details), len(b.Details))
	}
}

func TestRunningLinesAreApart(t *testing.T) {
	d := doc("Body of the report")
	d.Running = []string{"Draft 3", "Page 1"}
	s, plain := Sign(d, key), Sign(doc("Body of the report"), key)
	if s.Same != plain.Same || len(s.Running) != 2 || len(plain.Running) != 0 {
		t.Errorf("%+v", s)
	}
}

func TestSignaturesSurviveTheJournal(t *testing.T) {
	a := Sign(doc(prose(3000), "Total 55.20"), key)
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back relate.Text
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(back); !bytes.Equal(b, again) || !slices.Equal(a.Prints, back.Prints) || !slices.Equal(a.At, back.At) {
		t.Error("the signature changed on its way through the journal")
	}
	if len(b) > 36<<10 {
		t.Errorf("%d bytes", len(b))
	}
}

func TestGarbledTextIsNotSigned(t *testing.T) {
	for _, s := range []string{strings.Repeat("\ufffd\ufffd a ", 50), strings.Repeat("H e l l o ", 40), strings.Repeat("\ue001\ue002\ue003 ", 50)} {
		if got := Sign(doc(s), key); got.Outcome != relate.Garbled || len(got.Prints) != 0 || got.Same != "" {
			t.Errorf("%.12q: %+v", s, got)
		}
	}
	if got := Sign(doc(prose(40)+strings.Repeat("\ufffd ", 20)), key); got.Outcome != relate.Partly || got.Same == "" {
		t.Errorf("a few unreadable characters: %s", got.Outcome)
	}
	if got := Sign(doc(""), key); got.Outcome != relate.Plain {
		t.Errorf("no text: %+v", got.Outcome)
	}
}

func FuzzSign(f *testing.F) {
	f.Add("a-\nb 1. x", "2. y – 5²")
	f.Fuzz(func(t *testing.T, a, b string) {
		s := Sign(doc(a, b), key)
		if len(s.Prints) != len(s.At) || len(s.Prints) > MostPrints || len(s.Details) > MostDetails {
			t.Errorf("%+v", s)
		}
		if again := Sign(doc(a, b), key); again.Same != s.Same || !slices.Equal(again.Prints, s.Prints) {
			t.Error("not repeatable")
		}
	})
}

// Text is handled here, so nothing in this package may reach a file or a wire.
func TestTouchesNothingOutside(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pkgs {
		for name, f := range p.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			for _, i := range f.Imports {
				for _, bad := range []string{`"os`, `"net`, `"io/ioutil`, `"syscall`, `"log`} {
					if strings.HasPrefix(i.Path.Value, bad) {
						t.Errorf("%s imports %s", name, i.Path.Value)
					}
				}
			}
		}
	}
}
