package naming

import (
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// A long line that is only shown in part says nothing about the file itself.
func TestClippedTextIsNotMissingFromTheFile(t *testing.T) {
	long := "Harbour Water Quality Survey " + strings.Repeat("with samples from several stations along the northern coast ", 12)
	ev := evidence.FileEvidence{DetectedMIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Metadata: map[string]string{}, TextPreview: long, TextSignals: []string{long[:500]},
		Observations: &evidence.Observations{Format: "office", Subtype: "docx", Status: "text", Truncated: true, Limit: "only the first 2 MB of large parts were read"}}
	r := Fuse(See(ev), FuseOptions{Goal: GoalRecovery})
	if len(r.Names) == 0 {
		t.Fatal("no name")
	}
	if slices.Contains(r.Names[0].Conflicts, missingPart) || !slices.Contains(r.Names[0].Conflicts, clippedText) {
		t.Errorf("%q", r.Names[0].Conflicts)
	}
	if u := Escalate(See(ev), r); u != nil && (u.Gap == GapDamage || u.Gap == GapConflict) {
		t.Errorf("%+v", u)
	}
	ev.Observations.Status = "partial"
	if r := Fuse(See(ev), FuseOptions{Goal: GoalRecovery}); !slices.Contains(r.Names[0].Conflicts, missingPart) {
		t.Errorf("damage is not mentioned: %q", r.Names[0].Conflicts)
	}
}
