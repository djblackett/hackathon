package naming

import (
	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
)

type sample = extractors.TextSample

func clientInput(format, body string, samples ...sample) Input {
	return FromClient(extractors.ExtractedFileInfo{
		DetectedType: format, RawContent: body, TextSamples: samples,
		Observations: &evidence.Observations{Format: format, Basis: "content", Status: "text"},
	}, false)
}

func top(t *testing.T, in Input) (Result, Proposal) {
	t.Helper()
	r := Unify(in, 80, false)
	if len(r.Pool) == 0 {
		t.Fatalf("empty pool: %+v", in.Facts)
	}
	return r, r.Pool[0]
}

func hasSupport(p Proposal, producer string) bool {
	return slices.ContainsFunc(p.Support, func(f evidence.Fact) bool { return f.Producer == producer })
}

// The three causes behind the five empty M2 pools in the M3b pilot.
func TestRecoversEmptyPools(t *testing.T) {
	blocks := []evidence.Block{
		{Page: 1, Line: 1, FontSize: 11, Y: 716, Text: "Article\ufffd"},
		{Page: 1, Line: 2, FontSize: 22, Y: 686, Text: "River memory: implicações\ufffd"},
		{Page: 1, Line: 3, FontSize: 22, Y: 660, Text: "for the northern fishing\ufffd"},
		{Page: 1, Line: 4, FontSize: 22, Y: 634, Text: "villages\ufffd"},
		{Page: 1, Line: 5, FontSize: 10, Y: 600, Text: "Ana Example\ufffd"},
	}
	pdf := clientInput("pdf", "Article\ufffd\nRiver memory: implicações\ufffd\nfor the northern fishing\ufffd\nvillages\ufffd\nAna Example\ufffd")
	pdf = FromClient(extractors.ExtractedFileInfo{DetectedType: "pdf", RawContent: pdf.Body,
		Observations: &evidence.Observations{Format: "pdf", Status: "no-text", Blocks: blocks}}, false)

	license := "// Copyright 2009 The Example Authors. All rights reserved.\n// Use of this source code is governed by a BSD-style\n// license that can be found in the LICENSE file.\n\n"
	header := "Department Family,Entity,Date of Payment,Expense Type,Expense Area,Supplier,Transaction Number,Total Amount Paid"
	for _, tc := range []struct {
		name string
		in   Input
		want string
	}{
		{"decoder artefacts", pdf, "river-memory-implicações-for-the-northern-fishing-villages"},
		{"commented source", clientInput("text", license+"// Package tides predicts harbour water levels.\n"+strings.Repeat("// More detail.\n", 20)+"package tides\n\nfunc Predict() {}\n"), "tides-predicts-harbour-water-levels"},
		{"wide table", clientInput("csv", header+"\nA,B,C\n", sample{Source: "csv-headers", Text: strings.ReplaceAll(header, ",", " ")}), "department-family-entity-date-of-payment-expense-type-expense-area-supplier"},
	} {
		if old := tc.in.Document.Candidates(80, false); len(old) != 0 {
			t.Errorf("%s: fixture no longer reproduces the empty M2 pool: %v", tc.name, old[0])
		}
		r, p := top(t, tc.in)
		if p.Base != tc.want || p.Class != Informative || r.Action == "accept" {
			t.Errorf("%s: %s %s %s", tc.name, p.Base, p.Class, r.Action)
		}
	}
}

func TestLostCharactersStayRejected(t *testing.T) {
	in := clientInput("pdf", "Q\ufffdart\ufffdrly b\ufffddget review")
	if r := Unify(in, 80, false); len(r.Pool) != 0 || r.Identity != Unidentified {
		t.Fatalf("undecodable words became a name: %+v", r.Pool)
	}
}

func TestSplitRunsRejoin(t *testing.T) {
	in := FromClient(extractors.ExtractedFileInfo{DetectedType: "pdf", RawContent: "x", Observations: &evidence.Observations{Format: "pdf", Status: "no-text", Blocks: []evidence.Block{
		{Page: 1, Line: 1, FontSize: 17, Y: 673, Text: "Exact Reading and W"},
		{Page: 1, Line: 2, FontSize: 17, Y: 673, Text: "riting\ufffd"},
		{Page: 1, Line: 3, FontSize: 17, Y: 650, Text: "in Tidal Pools\ufffd"},
	}}}, false)
	if _, p := top(t, in); p.Base != "exact-reading-and-writing-in-tidal-pools" {
		t.Fatal(p.Base)
	}
}

func TestDeduplicationKeepsSupport(t *testing.T) {
	in := clientInput("office", "Harbour Dredging Plan\nThe harbour dredging plan covers silt.",
		sample{Source: "office-title", Text: "The Harbour Dredging Plan"},
		sample{Source: "office-heading", Text: "Harbour Dredging Plan"})
	r, p := top(t, in)
	for _, other := range r.Pool[1:] {
		if nameKey(other.Base) == nameKey(p.Base) {
			t.Errorf("duplicate survived: %s / %s", p.Base, other.Base)
		}
	}
	var origins []evidence.Origin
	for _, f := range p.Support {
		origins = append(origins, f.Origin)
	}
	if !slices.Contains(origins, evidence.OriginEmbedded) || !slices.Contains(origins, evidence.OriginExtracted) || p.Features["corroborated"] != 1 {
		t.Fatalf("lost support: %+v", p)
	}
	if len(p.Variants) == 0 {
		t.Fatal("alternative spelling not recorded")
	}
}

// M1 heuristics read the same text. Agreement with them is not a second witness.
func TestRecoveryIsNotCorroboration(t *testing.T) {
	_, p := top(t, clientInput("text", "Quarterly kelp harvest summary\n"))
	if !hasSupport(p, "recovery") || p.Features["corroborated"] != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestStaleTitleConflict(t *testing.T) {
	in := clientInput("office", "Coastal Erosion Survey\nCoastal erosion survey findings for the northern shore\n",
		sample{Source: "office-title", Text: "Draft Minutes Archive"},
		sample{Source: "office-heading", Text: "Coastal Erosion Survey"})
	r, p := top(t, in)
	if p.Base != "coastal-erosion-survey" || r.Action == "accept" {
		t.Fatalf("%s %s", p.Base, r.Action)
	}
	i := slices.IndexFunc(r.Pool, func(p Proposal) bool { return p.Base == "draft-minutes-archive" })
	if i < 0 || len(r.Pool[i].Conflicts) == 0 {
		t.Fatalf("conflict not reported: %+v", r.Pool)
	}
}

func TestGenericIsNotInformative(t *testing.T) {
	for _, body := range []string{
		"// Copyright 2009 The Example Authors. All rights reserved.\n",
		"Volume 1 Issue 4 Pages 12387 - 12413 ISSN 3155\n",
		"Invoice\n",
		"April 2012\n",
	} {
		r, p := top(t, clientInput("text", body))
		if p.Class != Generic || r.Identity != Generic || r.Name != "low" || r.Action == "accept" {
			t.Errorf("%q: %s %+v", body, p.Class, r.Assessment)
		}
	}
	r, p := top(t, clientInput("text", "Copyright 2009 The Example Authors\nMarine Survey Handbook\n"))
	if p.Base != "marine-survey-handbook" || r.Identity != Informative {
		t.Errorf("boilerplate outranked a subject: %s", p.Base)
	}
}

func TestUnidentified(t *testing.T) {
	in := FromRecovery(evidence.FileEvidence{
		Path: "/recovered/Secret Budget 2024.doc", DetectedMIME: "application/msword",
		Metadata: map[string]string{
			"File:FileName": "Secret Budget Forecast", "File:Directory": "Finance Department Archive", "SourceFile": "Secret Budget Forecast",
			"File:FileModifyDate": "2020:01:02 03:04:05", "original_extension": ".doc",
			"SummaryInformation:Title": `C:\MICROSOFT OFFICE\TEMPLATES\NORMAL`,
		},
		Observations: &evidence.Observations{Format: "office", Status: "properties-only"},
	})
	if r := Unify(in, 80, false); len(r.Pool) != 0 || r.Identity != Unidentified || r.Action != "extract" {
		t.Fatalf("%+v", r)
	}
	for _, body := range []string{"Normal.dotm2638474829Microsoft Office Word04011false", "Confidential\nPage 1 of 1\n", "Untitled Document"} {
		if r := Unify(clientInput("text", body), 80, false); r.Identity != Unidentified {
			t.Errorf("%q named %s", body, r.Pool[0].Base)
		}
	}
}

func TestFilesystemFactsNeverName(t *testing.T) {
	in := clientInput("unknown", "")
	in.Facts = append(in.Facts, evidence.Fact{Producer: "x", Role: evidence.RoleTitle, Origin: evidence.OriginFilesystem, Text: "Recovered Budget Report"})
	if r := Unify(in, 80, false); len(r.Pool) != 0 {
		t.Fatal(r.Pool[0].Base)
	}
}

// Stands in for OCR, vision or collection analysis without engine changes.
func TestFutureProducer(t *testing.T) {
	ev := evidence.Merge(evidence.FileEvidence{DetectedMIME: "image/webp"}, evidence.PartialEvidence{Source: "vision", Evidence: evidence.FileEvidence{Facts: []evidence.Fact{
		{Producer: "vision", Role: evidence.RoleEntity, Origin: evidence.OriginInferred, Text: "red fishing boat", Reliability: .7},
		{Producer: "vision", Role: evidence.RoleLabel, Origin: evidence.OriginInferred, Text: "outdoor photograph", Reliability: .9},
	}}})
	r, p := top(t, FromRecovery(ev))
	if p.Base != "red-fishing-boat" || !hasSupport(p, "vision") || r.Action == "accept" || r.Name != "low" {
		t.Fatalf("%s %+v", p.Base, r.Assessment)
	}
	if last := r.Pool[len(r.Pool)-1]; last.Base != "outdoor-photograph" || last.Class != Generic {
		t.Fatalf("a label is not a subject: %+v", last)
	}
	ev.Facts = append(ev.Facts, evidence.Fact{Producer: "ocr", Role: evidence.RoleHeading, Origin: evidence.OriginInferred, Text: "Harbour Regatta Programme", Reliability: .9})
	if _, p := top(t, FromRecovery(ev)); p.Base != "harbour-regatta-programme" {
		t.Fatal(p.Base)
	}
}

func TestQualifiers(t *testing.T) {
	_, p := top(t, clientInput("text", "Invoice\nInvoice number: AB-4471\nDate: 2025-03-20\n"))
	if p.Base != "invoice-ab-4471" || p.Class != Informative || !slices.ContainsFunc(p.Support, func(f evidence.Fact) bool { return f.Role == evidence.RoleIdentifier }) {
		t.Fatalf("%s %+v", p.Base, p.Support)
	}
	// An unlabelled date could be anything. It must not be attached.
	_, p = top(t, clientInput("text", "Kelp Harvest Summary\nUpdated by the crew after 2019-04-01 storms\n"))
	if strings.Contains(p.Base, "2019") {
		t.Fatal(p.Base)
	}
}

func TestStructuredFormats(t *testing.T) {
	for _, tc := range []struct{ format, body, want string }{
		{"json", `{"id":7,"date":"2021-01-06T14:00:46","title":{"rendered":"Local Elections &#8211; May 2021"},"links":{"curies":[{"name":"wp"}]}}`, "local-elections-may-2021"},
		{"json", `{"info":{"_postman_id":"6413c15d","name":"Tide Table Service"},"item":[{"name":"Log in"}`, "tide-table-service"},
		{"yaml", "BEGIN:VCALENDAR\r\r\nPRODID:x\r\r\nBEGIN:VEVENT\r\r\nSUMMARY: Reading Buddies Meetup. \r\r\nDTSTART:20160929T124433Z\r\r\nEND:VEVENT\r\r\n", "reading-buddies-meetup"},
	} {
		if _, p := top(t, clientInput(tc.format, tc.body)); p.Base != tc.want {
			t.Errorf("%s: %s", tc.format, p.Base)
		}
	}
	page := `<html><head><title>Old Pier Closure - Notices - Example Town</title></head><body><h1>Old Pier Closure</h1><p>Old Pier Closure dates</p></body></html>`
	_, p := top(t, FromRecovery(evidence.FileEvidence{DetectedMIME: "text/html", TextPreview: page, Observations: &evidence.Observations{Format: "html", Status: "text"}}))
	if p.Base != "old-pier-closure" || p.Features["corroborated"] != 1 {
		t.Errorf("html: %s %+v", p.Base, p.Features)
	}
}

func TestBoundedAndRepeatable(t *testing.T) {
	in := clientInput("text", strings.Repeat("A long line about harbour maintenance and winter storms\n", 9000))
	for range 500 {
		in.Facts = append(in.Facts, evidence.Fact{Producer: "x", Role: evidence.RoleHeading, Origin: evidence.OriginInferred, Text: strings.Repeat("wave ", 900)})
	}
	a, b := Unify(in, 40, true), Unify(in, 40, true)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("unstable order")
	}
	for _, p := range a.Pool {
		if len(p.Base) > 40 || len(p.Support) > maxFacts {
			t.Fatalf("%d %d", len(p.Base), len(p.Support))
		}
		for _, f := range p.Support {
			if len(f.Text) > maxFactBytes {
				t.Fatal("unbounded excerpt")
			}
		}
	}
}

func TestInputsAreNotMutated(t *testing.T) {
	in := clientInput("office", "Harbour Plan Review\n", sample{Source: "office-title", Text: "Harbour Plan Review"})
	facts := slices.Clone(in.Facts)
	Unify(in, 80, false)
	if !reflect.DeepEqual(facts, in.Facts) {
		t.Fatal("facts changed")
	}
}

func TestExplainUnified(t *testing.T) {
	var out bytes.Buffer
	ExplainUnified(&out, clientInput("office", "Coastal Erosion Survey\nErosion survey findings\n",
		sample{Source: "office-heading", Text: "Coastal Erosion Survey"},
		sample{Source: "office-title", Text: "Weekly\x1b[31m Meals"},
		sample{Source: "office-subject", Text: "Weekly Meals Archive"}), 80, false)
	for _, want := range []string{"identity=informative", "coastal-erosion-survey", "office-heading", "extracted", "conflict"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.ContainsRune(out.String(), '\x1b') {
		t.Error("terminal escape passed through")
	}
}

func BenchmarkUnified(b *testing.B) {
	text := strings.Repeat("Project: The Price of Energy\nEnergy usage rose in April\n", 160)
	b.ReportAllocs()
	for b.Loop() {
		Unify(clientInput("text", text), 80, false) // producing the facts is part of the cost
	}
}

func TestSourceNames(t *testing.T) {
	license := "// Copyright 2009 The Example Authors. All rights reserved.\n// license that can be found in the LICENSE file.\n\n"
	for _, tc := range []struct {
		name, body, want string
		class            NameClass
	}{
		{"struct fields are not labels", license + "package tar\n\nfunc read(name string) {\n\thdr.Name = name\n\tName := hdr.Name\n\tname = other.Name\n}\n", "tar", Generic},
		{"block comment", "/*\nPackage flag implements command-line flag parsing.\n\nUsage\n\nDefine flags using these functions\nThis declares an integer flag\nAnd so on for a while\n*/\npackage flag\n", "flag-implements-command-line-flag-parsing", Informative},
		{"directives are not documentation", license + "//go:generate go run gen_variants.go\n\npackage sort\n\ntype Interface interface {}\n", "sort-interface", Informative},
		{"file note keeps its package", license + "// Type conversions for Scan.\n\npackage sql\n\nfunc convert() {}\n", "sql-type-conversions-for-scan", Informative},
		{"declaration", license + "package zip\n\nimport (\n\t\"bufio\"\n\t\"encoding/binary\"\n)\n\n// A Reader serves content from an archive.\ntype Reader struct {\n}\n", "zip-reader", Informative},
		{"java class", "package org.example.tides;\n\nimport java.util.List;\n\npublic class HarbourTideTable {\n}\n", "harbour-tide-table", Informative},
		{"labelled comment", "// module: Tunnel Support\nuse std::io;\nfn main() {}\n", "tunnel-support", Informative},
	} {
		r, p := top(t, clientInput("text", tc.body))
		if p.Base != tc.want || p.Class != tc.class {
			t.Errorf("%s: %s %s", tc.name, p.Base, p.Class)
		}
		for _, p := range r.Pool {
			if hasSupport(p, "recovery") {
				t.Errorf("%s: code read as prose: %s", tc.name, p.Base)
			}
		}
	}
}

func TestPDFTitleVariants(t *testing.T) {
	line := func(size, y float64, text string) evidence.Block {
		return evidence.Block{Page: 1, FontSize: size, Y: y, Text: text}
	}
	build := func(title string, blocks ...evidence.Block) Input {
		var body []string
		for i := range blocks {
			blocks[i].Line = i + 1
			body = append(body, blocks[i].Text)
		}
		return FromClient(extractors.ExtractedFileInfo{DetectedType: "pdf", RawContent: strings.Join(body, "\n"), Metadata: map[string]string{"pdf:Title": title},
			Observations: &evidence.Observations{Format: "pdf", Status: "text", Blocks: blocks}}, false)
	}
	for _, tc := range []struct {
		name string
		in   Input
		want string
	}{
		{"ligatures", build("Affine Cycles: Exact Cut Defects", line(17, 700, "Aﬀine Cycles:"), line(17, 680, "Exact Cut Defects"), line(10, 600, "An aﬀine map")), "affine-cycles-exact-cut-defects"},
		{"constant line-end letter", build("", line(17, 700, "Strong Tidal BoundsΩ"), line(12, 660, "Ana ExampleΩ"), line(12, 640, "December 2026Ω"), line(10, 600, "AbstractΩ"), line(10, 580, "We study tidesΩ"), line(10, 560, "and boundsΩ")), "strong-tidal-bounds"},
		{"ohm sign line ends", build("", line(17, 700, "Zero Tidal Flows\u2126"), line(12, 660, "Ana Example\u2126"), line(10, 600, "Abstract\u2126"), line(10, 580, "Plain text")), "zero-tidal-flows"},
		{"spaced hyphen is not a clause", build("", line(14, 750, "PREDICTING TEACHERS’ RETENTION INTENTIONS THROUGH"), line(14, 732, "WORK - LIFE FULFILLMENT, WORKPLACE ACCEPTANCE, AND JOB SATISFACTION"), line(10, 600, "Some text")), "predicting-teachers-retention-intentions-through-work-life-fulfillment-workplace"},
		{"author below title", build("", line(23, 700, "Additional effects of the preparation"), line(10, 660, "I. Example"), line(8, 100, "I. Example wrote this. I. Example")), "additional-effects-of-the-preparation"},
	} {
		if r, p := top(t, tc.in); p.Base != tc.want {
			t.Errorf("%s: %s", tc.name, p.Base)
		} else if len(r.Pool) > 1 && r.Pool[1].Rank > p.Rank-.5 {
			t.Errorf("%s: %s nearly displaced it", tc.name, r.Pool[1].Base)
		}
	}
	if r := Unify(build("", line(12, 700, "O R N I")), 80, false); len(r.Pool) != 0 {
		t.Error("letter-spaced text became", r.Pool[0].Base)
	}
}

func TestMarkupIsNotProse(t *testing.T) {
	in := clientInput("html", "Experience\nhtml{scrollbar-color:var(--light) 600 200}", sample{Source: "html-title", Text: "Experience"})
	for _, p := range Unify(in, 80, false).Pool {
		if strings.Contains(p.Base, "scrollbar") {
			t.Fatal(p.Base)
		}
	}
	_, p := top(t, clientInput("yaml", "BEGIN:VCALENDAR\nBEGIN:VEVENT\nSUMMARY:Coastal Walk Planning\nEND:VEVENT", sample{Source: "yaml-title-field", Text: "Siblings are welcome to bring lunch"}))
	if p.Base != "coastal-walk-planning" {
		t.Fatal(p.Base)
	}
}

// Recovery signals can be copies of a stored title.
func TestTitleCannotCorroborateItself(t *testing.T) {
	_, p := top(t, FromRecovery(evidence.FileEvidence{
		DetectedMIME: "application/msword", Metadata: map[string]string{"SummaryInformation:Title": "Harbour Dredging Plan"},
		TextSignals: []string{"Harbour Dredging Plan"}, Observations: &evidence.Observations{Format: "office", Status: "properties-only"},
	}))
	if p.Base != "harbour-dredging-plan" || p.Features["corroborated"] != 0 {
		t.Fatalf("%s %v", p.Base, p.Features)
	}
}

func TestLineEndLetters(t *testing.T) {
	if got := lineEnds("titleΩ\nnameΩ\nshortΩ\nbody text\nmore textΩ\nlast\n1\nend"); got != "\ufffdΩ" {
		t.Errorf("%q", got)
	}
	// Ordinary Greek prose ends many lines with the same letter.
	if got := lineEnds("ο λόγος\nτης πόλης\nένα νησί\nτο κύμα\nη θάλασσα\nστο λιμάνι\nτους"); got != "\ufffd" {
		t.Errorf("%q", got)
	}
}

func TestPackageClauseIsSource(t *testing.T) {
	body := "// Package charts provides harbour charts.\npackage charts\n\nvar names = map[string]rune{\n" + strings.Repeat("\t\"alpha\": 'a', // first\n", 40)
	if _, p := top(t, clientInput("text", body)); p.Base != "charts-provides-harbour-charts" {
		t.Fatal(p.Base)
	}
}

func TestVisibleTitleBeatsRunningText(t *testing.T) {
	blocks := []evidence.Block{
		{Page: 1, Line: 1, FontSize: 5, Y: 39, Text: "JOURNAL OF COASTAL STUDIES"},
		{Page: 1, Line: 2, FontSize: 23, Y: 700, Text: "Mooring failures in winter"},
		{Page: 1, Line: 3, FontSize: 10, Y: 600, Text: "Coastal studies of failures"},
	}
	in := FromClient(extractors.ExtractedFileInfo{DetectedType: "pdf", RawContent: "JOURNAL OF COASTAL STUDIES\nMooring failures in winter\nCoastal studies of failures\njournal of coastal studies",
		Observations: &evidence.Observations{Format: "pdf", Status: "text", Blocks: blocks}}, false)
	r, p := top(t, in)
	if p.Base != "mooring-failures-in-winter" || p.Rank-r.Pool[1].Rank < .5 {
		t.Fatalf("%s then %s", p.Base, r.Pool[1].Base)
	}
}

func TestHeuristicIsLastResort(t *testing.T) {
	prose := "The council operates a policy for vehicles and the council reviews that policy whenever vehicles or the wider council fleet change in size.\n"
	r, p := top(t, clientInput("text", "Vehicles\n"+strings.Repeat(prose, 11)+"Winter vehicle inspection\n"))
	if p.Base != "winter-vehicle-inspection" || !slices.ContainsFunc(r.Pool, func(p Proposal) bool { return hasSupport(p, "recovery") }) {
		t.Fatalf("%s %d", p.Base, len(r.Pool))
	}
	r, p = top(t, clientInput("text", prose))
	if p.Source != "recovery" || r.Name != "low" {
		t.Fatalf("%s %s", p.Base, r.Name)
	}
}

// The client summarises a picture as text. That summary is not its subject.
func TestPictureDimensionsNeverNameAFile(t *testing.T) {
	for _, text := range []string{"png image 1024x1024", "jpeg image 640x480", "gif image 12x9", "webp image 1232x816"} {
		info := extractors.NewExtractedFileInfo("f0001", "image", text)
		info.Observations = &evidence.Observations{Format: "image", Status: "weak"}
		if r := Unify(FromClient(info, false), 80, false); len(r.Pool) != 0 || r.Identity != Unidentified {
			t.Errorf("%q named a file: %+v", text, r.Pool)
		}
	}
	info := extractors.NewExtractedFileInfo("f0001", "text", "Best image 4x5 prints of 2019")
	if r := Unify(FromClient(info, false), 80, false); len(r.Pool) == 0 {
		t.Error("ordinary text was rejected")
	}
}
