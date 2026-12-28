package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
)

type fakeModel struct {
	reply string
	err   error
	asked []ai.Prompt
}

func (m *fakeModel) Ask(_ context.Context, p ai.Prompt) (ai.Reply, error) {
	m.asked = append(m.asked, p)
	return ai.Reply{Text: m.reply, In: 100, Out: 5}, m.err
}

func page(path string, headings ...string) evidence.FileEvidence {
	r := &evidence.Reading{Outcome: evidence.ReadText}
	for i, h := range headings {
		n := len(strings.Fields(h))
		r.Words, r.Trusted = r.Words+n, r.Trusted+n
		r.Regions = append(r.Regions, evidence.TextRegion{Order: i, Text: h, Trusted: 1})
		if i < 2 {
			r.Layout = append(r.Layout, evidence.Item{Fact: evidence.Fact{Producer: "ocr:test", Role: evidence.RoleHeading, Origin: evidence.OriginInferred, Text: h, Reliability: .95}, Channel: evidence.ChannelRecognised, Strength: evidence.Fair, Method: "test"})
		}
	}
	return evidence.FileEvidence{Path: path, DetectedMIME: "image/png", Reading: r, Visual: &evidence.Visual{Outcome: evidence.ReadText}}
}

func mixed() []evidence.FileEvidence {
	return []evidence.FileEvidence{
		page("a.png", "Exact location of amendment", "Harbour dredging survey", "The channel was measured at forty points by two boats"),
		{Path: "b.png", DetectedMIME: "image/png", Visual: &evidence.Visual{Producer: "vision", Outcome: evidence.ReadText, Description: "castle", Certainty: .95, Inferences: []evidence.Inference{{Kind: evidence.InferScene, Label: "castle", Score: .95}}}},
		{Path: "c.bin"},
	}
}

func TestEscalateWithoutAModelOnlyExplains(t *testing.T) {
	r, err := Escalate(t.Context(), mixed(), EscalateScan{})
	if err != nil || len(r.Files) != 3 || r.Wanted != 1 || r.Asked != 0 {
		t.Fatalf("%+v, %v", r, err)
	}
	for i, want := range []reason.Outcome{reason.MayHelp, reason.MayHelp, reason.Insufficient} {
		if f := r.Files[i]; f.Verdict.Outcome != want || f.Reason == "" || f.Answer != nil {
			t.Errorf("%+v", f)
		}
	}
}

func TestEscalateAsksOnlySelectedFilesAndKeepsTheCurrentName(t *testing.T) {
	m := &fakeModel{reply: `{"choice":"c2"}`}
	r, err := Escalate(t.Context(), mixed(), EscalateScan{Model: m})
	if err != nil || len(m.asked) != 1 || r.Asked != 1 {
		t.Fatalf("%+v, %v", r, err)
	}
	f := r.Files[0]
	if f.Answer == nil || f.Answer.Name == "" || f.Answer.Name == f.Current || f.Current != "exact-location-of-amendment" {
		t.Errorf("%+v", f)
	}
	if strings.Contains(m.asked[0].User+m.asked[0].System, "a.png") {
		t.Error("the model was told a path")
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "untrusted") {
		t.Error("requests must not be saved in the report")
	}
}

func TestEscalateSurvivesABadModel(t *testing.T) {
	for _, m := range []*fakeModel{{err: errors.New("gone")}, {reply: `{"choice":"../../etc/passwd"}`}, {reply: "rm -rf /"}} {
		r, err := Escalate(t.Context(), mixed(), EscalateScan{Model: m})
		if err != nil || r.Files[0].Problem == "" || r.Files[0].Answer != nil || r.Files[0].Current == "" || r.Refused != 1 {
			t.Errorf("%+v, %v", r.Files[0], err)
		}
		if strings.Contains(r.Files[0].Problem, "passwd") || strings.Contains(r.Files[0].Problem, "rm -rf") {
			t.Error("a refused answer was repeated")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Escalate(ctx, mixed(), EscalateScan{Model: &fakeModel{}}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}
