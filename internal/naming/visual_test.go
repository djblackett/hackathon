package naming

import (
	"math"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func TestVisualEvidenceOnlySuggests(t *testing.T) {
	found := []evidence.Inference{
		{Producer: "model", Kind: evidence.InferScene, Label: "harbour", Score: .99},
		{Producer: "model", Kind: evidence.InferObject, Label: "red fishing boat", Score: .9},
		{Producer: "model", Kind: evidence.InferObject, Label: "Red  fishing boat", Score: .8},
		{Producer: "model", Kind: evidence.InferObject, Label: "bicycle", Score: .2},
		{Producer: "model", Kind: evidence.InferObject, Label: "anchor", Score: math.NaN()},
		{Producer: "model", Kind: evidence.InferCategory, Label: "photo", Score: 1},
	}
	facts := evidence.VisualFacts(found, .5)
	if len(facts) != 2 {
		t.Fatalf("%+v", facts)
	}
	r := Unify(FromRecovery(evidence.FileEvidence{DetectedMIME: "image/jpeg", Facts: facts}), 80, false)
	if len(r.Pool) == 0 || r.Pool[0].Base != "red-fishing-boat" || r.Action == "accept" {
		t.Fatalf("%+v", r)
	}
	// Anything the picture itself says ranks above what a model saw in it.
	facts = append(facts, evidence.Fact{Producer: "image:xmp:title", Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: "Lunenburg Dory Races", Reliability: 1})
	if r := Unify(FromRecovery(evidence.FileEvidence{DetectedMIME: "image/jpeg", Facts: facts}), 80, false); r.Pool[0].Base != "lunenburg-dory-races" {
		t.Fatalf("%+v", r.Pool)
	}
}
