package naming

import (
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
)

func recognised(text string, role evidence.Role) evidence.Fact {
	return evidence.Fact{Producer: "ocr:fake page 1", Role: role, Origin: evidence.OriginInferred, Text: text, Reliability: .8}
}

func firstBase(in Input) string {
	r := Unify(in, 80, false)
	if len(r.Pool) == 0 {
		return ""
	}
	return r.Pool[0].Base
}

func TestUnreadableStoredTextNamesNothing(t *testing.T) {
	garbled := "Wkh frpplwwhh uhylhzhg wkh gudlqdjh vxuyhb"
	facts := []evidence.Fact{recognised("Harbour Safety Review", evidence.RoleTitle)}
	r := &evidence.Reading{UnreadableText: true}
	ev := evidence.FileEvidence{DetectedMIME: "application/pdf", TextPreview: garbled, TextSignals: []string{garbled}, Facts: facts, Reading: r,
		Observations: &evidence.Observations{Format: "pdf", Blocks: []evidence.Block{{Page: 1, Text: garbled, FontSize: 20}}}}
	info := extractors.ExtractedFileInfo{DetectedType: "pdf", RawContent: garbled, Facts: facts, Observations: ev.Observations}
	for name, in := range map[string]Input{"recovery": FromRecovery(ev), "client": FromClientReading(info, false, r)} {
		if got := firstBase(in); got != "harbour-safety-review" {
			t.Errorf("%s: %q", name, got)
		}
		for _, f := range in.Facts {
			if strings.Contains(f.Text, "frpplwwhh") {
				t.Errorf("%s kept %+v", name, f)
			}
		}
	}
	if len(ev.Observations.Blocks) != 1 {
		t.Error("the caller's evidence was changed")
	}
}

func TestScannedCoverOutranksTheProseBehindIt(t *testing.T) {
	prose := "Contractors will replace the damaged pump before the end of the season\nThe treasurer explained the pump forecast and the season forecast"
	ev := evidence.FileEvidence{DetectedMIME: "application/pdf", TextPreview: prose, Facts: []evidence.Fact{recognised("Harbour Safety Review", evidence.RoleTitle)}}
	if got := firstBase(FromRecovery(ev)); got == "harbour-safety-review" {
		t.Fatal("the test no longer shows the problem")
	}
	ev.Reading = &evidence.Reading{TextFrom: 2}
	in := FromRecovery(ev)
	if got := firstBase(in); got != "harbour-safety-review" {
		t.Fatalf("%q", got)
	}
	if r := Unify(in, 80, false); r.Action == "accept" {
		t.Fatal("a recognised name was accepted without review")
	}
}
