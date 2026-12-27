package naming

import (
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"strings"
	"testing"
)

func TestPhrase(t *testing.T) {
	for _, tc := range []struct {
		s, want string
		limit   int
		ascii   bool
	}{
		{"The Art of Café", "the-art-of-café", 0, false},
		{"München / Öl", "munchen-ol", 0, true},
		{"東京 調査", "東京", 7, false},
		{"../CON", "", 80, false},
		{"a:b?c", "a-b-c", 80, false},
		{"First longword", "first", 6, false},
	} {
		if got := Base(tc.s, tc.limit, tc.ascii); got != tc.want {
			t.Errorf("%s => %s", tc.s, got)
		}
	}
}

func TestLayoutAndStaleTitle(t *testing.T) {
	d := Document{Body: "The Role of Water in Soil\nSoil water content", Samples: []extractors.TextSample{{Source: "office-title", Text: "Business Model"}}, Observations: &evidence.Observations{Blocks: []evidence.Block{
		{Page: 1, Line: 1, Y: 80, FontSize: 20, Text: "The Role of Water"},
		{Page: 1, Line: 2, Y: 55, FontSize: 20, Text: "in Soil"},
	}}}
	ranked := Rank(d, d.Candidates(80, false))
	if ranked[0].Base != "the-role-of-water-in-soil" || ranked[len(ranked)-1].Features["conflict"] != 1 {
		t.Fatal(ranked)
	}
}

func BenchmarkNames(b *testing.B) {
	d := Document{Body: strings.Repeat("Project: The Price of Energy\nEnergy usage rose in April\n", 160)}
	b.ReportAllocs()
	for b.Loop() {
		Rank(d, d.Candidates(80, false))
	}
}

func TestActions(t *testing.T) {
	for _, tc := range []struct {
		doc  Document
		want string
	}{
		{Document{Format: "unknown"}, "abstain"},
		{Document{Format: "pdf"}, "ocr"},
		{Document{Format: "pdf", Failed: true}, "extract"},
		{Document{Format: "text", Body: "Subject: Harbour Transit"}, "accept"},
		{Document{Format: "text", OCR: "poor", Body: "Subject: Harbour Transit"}, "review"},
		{Document{Format: "text", Body: "Topic of the week and today we will see how to make a drawing with a giant pile of paper"}, "consider-llm"},
	} {
		d := tc.doc
		a := Assess(d, Rank(d, d.Candidates(80, false)), true)
		if a.Action != tc.want {
			t.Errorf("%+v expected %s", a, tc.want)
		}
	}
}

func TestDependentTitles(t *testing.T) {
	d := Document{Format: "html"}
	for _, source := range []string{"html-title", "html-og-title", "html-h1"} {
		d.Samples = append(d.Samples, extractors.TextSample{Source: source, Text: "Weekly Schedule"})
	}
	if a := Assess(d, Rank(d, d.Candidates(80, false)), false); a.Action == "accept" {
		t.Fatal(a)
	}
}

func TestInvalidCalendar(t *testing.T) {
	d := Document{Body: "Invoice 2024-02-31"}
	if len(d.Candidates(80, false)) != 0 {
		t.Fatal("invalid date")
	}
}
