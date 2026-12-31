package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

const damagedBody = "The harbour board met in the morning and agreed that the old pier has to be closed for repairs before the end of the season."

// paper builds a PDF of one page. It returns the whole file and its length
// without the closing table.
func paper(titles ...string) (whole []byte, content int) {
	var b bytes.Buffer
	var at []int
	object := func(s string) { at = append(at, b.Len()); fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), s) }
	b.WriteString("%PDF-1.4\n")
	object("<</Type/Catalog/Pages 2 0 R>>")
	object("<</Type/Pages/Count 1/Kids[3 0 R]>>")
	object("<</Type/Page/Parent 2 0 R/MediaBox[0 0 600 800]/Contents 4 0 R/Resources<</Font<</F 5 0 R>>>>>>")
	stream := func(title string) string {
		s := fmt.Sprintf("BT /F 24 Tf 50 700 Td (%s) Tj ET BT /F 11 Tf 50 650 Td (%s) Tj ET", title, damagedBody)
		return fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(s), s)
	}
	object(stream(titles[0]))
	object("<</Type/Font/Subtype/TrueType/BaseFont/Arial/Encoding/WinAnsiEncoding>>")
	for _, t := range titles[1:] { // saved again with another text
		at[3] = b.Len()
		fmt.Fprintf(&b, "4 0 obj\n%s\nendobj\n", stream(t))
	}
	content = b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, content)
	return b.Bytes(), content
}

func damagedScan(t *testing.T, on bool, files map[string][]byte) map[string]Analyzed {
	t.Helper()
	dir := t.TempDir()
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	effort, _ := Fast.Effort()
	r, err := Analyze(t.Context(), []string{dir}, AnalyzeScan{Profile: Fast, Effort: effort, Naming: Naming{Goal: naming.GoalRecovery, Categories: true}, Workers: 2, Free: func(context.Context) resources.Free {
		return resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}
	}, Recover: on, Evidence: true})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Analyzed{}
	for _, f := range r.Files {
		out[filepath.Base(f.Path)] = f
	}
	for n, b := range files {
		if now, err := os.ReadFile(filepath.Join(dir, n)); err != nil || !bytes.Equal(now, b) {
			t.Errorf("%s was changed", n)
		}
	}
	return out
}

func TestDamagedPDFGetsANameForReviewOnly(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	whole, content := paper("Harbour Safety Review")
	files := map[string][]byte{"cut.pdf": whole[:content], "copy.pdf": whole[:content], "whole.pdf": whole}
	off, on := damagedScan(t, false, files), damagedScan(t, true, files)
	if off["cut.pdf"].Proposal.Name != "" || off["cut.pdf"].Recovered != nil {
		t.Errorf("recovery ran without being asked for: %+v", off["cut.pdf"].Proposal)
	}
	for _, n := range []string{"cut.pdf", "copy.pdf"} {
		f := on[n]
		if f.Proposal.Name != "harbour-safety-review" || f.Proposal.Review != CareCheck || f.Proposal.Confidence != naming.Low || f.Damage == "" {
			t.Errorf("%s: %+v damage %q", n, f.Proposal, f.Damage)
		}
		if f.Recovered == nil || f.Recovered.Outcome != evidence.RecoveredSome || len(f.Recovered.Lost) == 0 || f.Recovered.Lines == 0 {
			t.Errorf("%s: %+v", n, f.Recovered)
		}
		if !strings.Contains(fmt.Sprint(f.Proposal.Support), "object 4 0") {
			t.Errorf("the support does not say where the name stands: %q", f.Proposal.Support)
		}
	}
	// A healthy file is not even looked at.
	a, b := off["whole.pdf"], on["whole.pdf"]
	a.ID, b.ID, a.Path, b.Path, a.Millis, b.Millis, a.Evidence, b.Evidence = "", "", "", "", 0, 0, nil, nil
	for i := range a.Stages {
		a.Stages[i].Millis = 0
	}
	for i := range b.Stages {
		b.Stages[i].Millis = 0
	}
	a.Proposal.Shares, b.Proposal.Shares = 0, 0 // the damaged ones now share the name
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if !bytes.Equal(x, y) {
		t.Errorf("a healthy file changed:\n%s\n%s", x, y)
	}
}

func TestReplacedTextNamesNothing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	whole, content := paper("Draft Budget for Dismissals", "Harbour Safety Review")
	f := damagedScan(t, true, map[string][]byte{"cut.pdf": whole[:content]})["cut.pdf"]
	if f.Proposal.Name != "harbour-safety-review" {
		t.Errorf("%+v", f.Proposal)
	}
	for _, a := range f.Proposal.Alternatives {
		if strings.Contains(a.Name, "draft") {
			t.Errorf("replaced text is offered: %+v", a)
		}
	}
	if f.Recovered.Old == 0 {
		t.Errorf("the replaced text is not counted: %+v", f.Recovered)
	}
}

func TestSupportedPolicyRefusesRecoveredNames(t *testing.T) {
	u := &unit{Suggestion: Suggestion{FileEvidence: evidence.FileEvidence{Observations: &evidence.Observations{Format: "pdf", Status: "partial"}}}}
	u.takeRecovered(evidence.Recovered{Format: "pdf", Outcome: evidence.RecoveredSome, Text: []evidence.RecoveredText{{Text: "Harbour Safety Review", Page: 1, Size: 24, Part: "object 4 0", Letters: evidence.LettersStated}, {Text: damagedBody, Page: 1, Size: 11, Part: "object 4 0", Letters: evidence.LettersStated}}})
	u.Name = naming.Fuse(naming.See(u.FileEvidence), naming.FuseOptions{})
	if p := propose(u, nil, Naming{Categories: true}, 80, false); p.Name == "" || p.Review != CareCheck {
		t.Fatalf("%+v", p)
	}
	if p := propose(u, nil, Naming{Categories: true, Propose: ProposeSupported}, 80, false); p.Name != "" {
		t.Errorf("%+v", p)
	}
}

func TestPageThatIsMostlyUnreadableNamesNothing(t *testing.T) {
	r := evidence.Recovered{Format: "pdf", Outcome: evidence.RecoveredSome, Unclear: []int{1}, Text: []evidence.RecoveredText{{Text: "Printed on Recycled Paper", Page: 1, Size: 9}, {Text: damagedBody, Page: 2, Size: 9}}}
	if f := recoveredFacts(r); len(f) > 0 {
		t.Errorf("%+v", f)
	}
}

func TestStoredTitleMayBeOutdated(t *testing.T) {
	r := evidence.Recovered{Format: "pdf", Outcome: evidence.RecoveredSome, Outdated: true, Text: []evidence.RecoveredText{{Text: "Repairs of the Harbour Pier", Role: evidence.RoleTitle}, {Text: damagedBody, Page: 2, Size: 9}}}
	if f := recoveredFacts(r); len(f) > 0 {
		t.Errorf("%+v", f)
	}
}

func recoveredName(lines ...evidence.RecoveredText) string {
	u := &unit{Suggestion: Suggestion{FileEvidence: evidence.FileEvidence{Observations: &evidence.Observations{Format: "pdf", Status: "partial"}}}}
	for i := range lines {
		lines[i].Part, lines[i].Letters = "object 4 0", evidence.LettersStated
	}
	u.takeRecovered(evidence.Recovered{Format: "pdf", Outcome: evidence.RecoveredSome, Text: lines})
	u.Name = naming.Fuse(naming.See(u.FileEvidence), naming.FuseOptions{})
	return propose(u, nil, Naming{Categories: true}, 80, false).Name
}

// Programs store the title of a template or the name of their own file, and in
// a damaged file nothing else may be left to contradict it.
func TestStoredTitleNeedsTheTextOfADamagedFile(t *testing.T) {
	stored := func(s string) evidence.RecoveredText {
		return evidence.RecoveredText{Text: s, Role: evidence.RoleTitle}
	}
	body := evidence.RecoveredText{Text: damagedBody, Page: 3, Size: 11}
	if n := recoveredName(stored("Paper Word Template in A4 Page Size"), body); n != "" {
		t.Errorf("a template's title became %q", n)
	}
	if n := recoveredName(stored("Presentación de PowerPoint")); n != "" {
		t.Errorf("a title without any text became %q", n)
	}
	if n := recoveredName(stored("Repairs of the Old Harbour Pier"), body); n != "repairs-of-the-old-harbour-pier" {
		t.Errorf("a title that the text bears out gave %q", n)
	}
}

func TestRunningHeaderIsNoTitle(t *testing.T) {
	header := func(page int) evidence.RecoveredText {
		return evidence.RecoveredText{Text: "International Journal of Harbour Research", Page: page, Size: 14, Y: 780}
	}
	body := evidence.RecoveredText{Text: damagedBody, Page: 1, Size: 11, Y: 600}
	title := evidence.RecoveredText{Text: "Closing the Old Pier", Page: 1, Size: 13, Y: 700}
	if n := recoveredName(header(1), title, body, header(2), header(3)); n != "closing-the-old-pier" {
		t.Errorf("got %q", n)
	}
	big := evidence.RecoveredText{Text: "Closing the Old Pier", Page: 1, Size: 20, Y: 700}
	small := func(page int) evidence.RecoveredText {
		return evidence.RecoveredText{Text: "Closing the Old Pier", Page: page, Size: 9, Y: 780}
	}
	if n := recoveredName(big, body, small(2), small(3)); n != "closing-the-old-pier" {
		t.Errorf("a title that later pages repeat in small letters gave %q", n)
	}
}
