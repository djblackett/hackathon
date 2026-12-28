package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

type sameBytes struct{}

func (sameBytes) Prepare(_ context.Context, path string) ([]byte, error) { return os.ReadFile(path) }

// script answers in turn, with an error where there is one.
type script struct {
	errs  []error
	takes time.Duration
	asked []ai.Prompt
}

func (s *script) Ask(_ context.Context, p ai.Prompt) (ai.Reply, error) {
	time.Sleep(s.takes)
	n := len(s.asked)
	s.asked = append(s.asked, p)
	if n < len(s.errs) && s.errs[n] != nil {
		return ai.Reply{}, s.errs[n]
	}
	return ai.Reply{Text: `{"name":"red kite"}`, In: 200, Out: 8}, nil
}

// album holds a named scan, two plain categories and a picture without a name.
func album(t *testing.T) []evidence.FileEvidence {
	t.Helper()
	dir := t.TempDir()
	seen := func(name, label string) evidence.FileEvidence {
		v := &evidence.Visual{Producer: "vision", Outcome: evidence.ReadText, Description: label, Certainty: .95}
		if label != "" {
			v.Inferences = []evidence.Inference{{Kind: evidence.InferScene, Label: label, Score: .95}}
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		return evidence.FileEvidence{Path: path, SizeBytes: int64(len(name)), DetectedMIME: "image/png", Visual: v}
	}
	return []evidence.FileEvidence{page("scan.png", "Harbour dredging survey"), seen("a.png", "castle"), seen("b.png", "beach"), seen("c.png", "")}
}

func TestLookAsksAboutUnnamedPicturesFirst(t *testing.T) {
	m := &script{}
	r, err := Escalate(t.Context(), album(t), EscalateScan{Look: &Looking{Model: m, Pictures: sameBytes{}}})
	if err != nil || r.Policy != reason.Picture || r.Wanted != 3 || r.Asked != 3 || r.Stopped != "" {
		t.Fatalf("%+v, %v", r, err)
	}
	if string(m.asked[0].Images[0]) != "c.png" {
		t.Error("the picture without a name was not the first")
	}
	for _, p := range m.asked {
		if strings.Contains(p.User+p.System, ".png") {
			t.Error("the model was told a path")
		}
	}
	if f := r.Files[0]; f.Wanted || f.Answer != nil {
		t.Errorf("%+v", f)
	}
	if f := r.Files[1]; f.Current != "castle" || f.Category != "castle" || f.Answer.Name != "red-kite" || len(f.Answer.Unverified) != 2 {
		t.Errorf("%+v %+v", f, f.Answer)
	}
}

func TestLookStopsInOrderAndKeepsEveryName(t *testing.T) {
	for name, c := range map[string]struct {
		look    Looking
		errs    []error
		takes   time.Duration
		asked   int
		answers int
		stopped string
	}{
		"limit":        {look: Looking{Limit: 2}, asked: 2, answers: 2, stopped: "limit of 2 pictures"},
		"budget":       {look: Looking{Budget: 50 * time.Millisecond}, takes: 100 * time.Millisecond, asked: 1, answers: 1, stopped: "time limit"},
		"short":        {errs: []error{nil, vlm.ErrShort}, asked: 1, answers: 1, stopped: "too little memory"},
		"gone":         {errs: []error{vlm.ErrGone}, stopped: "keeps failing"},
		"one bad case": {errs: []error{vlm.TimedOut}, asked: 3, answers: 2},
	} {
		c.look.Model, c.look.Pictures = &script{errs: c.errs, takes: c.takes}, sameBytes{}
		r, err := Escalate(t.Context(), album(t), EscalateScan{Look: &c.look})
		if err != nil || r.Asked != c.asked || !strings.Contains(r.Stopped, c.stopped) || (r.Stopped == "") != (c.stopped == "") {
			t.Errorf("%s: asked %d, stopped %q, %v", name, r.Asked, r.Stopped, err)
		}
		answers := 0
		for i, want := range []string{"harbour-dredging-survey", "castle", "beach", ""} {
			f := r.Files[i]
			if f.Current != want {
				t.Errorf("%s: %q lost its name", name, f.Path)
			}
			if f.Answer != nil {
				answers++
			} else if f.Wanted && f.Problem == "" {
				t.Errorf("%s: %q has no answer and no reason", name, f.Path)
			}
		}
		if answers != c.answers {
			t.Errorf("%s: %d answers", name, answers)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Escalate(ctx, album(t), EscalateScan{Look: &Looking{Model: &script{}, Pictures: sameBytes{}}}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestLookNoticesFilesThatChanged(t *testing.T) {
	files := album(t)
	if err := os.WriteFile(files[1].Path, []byte("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[2].Path); err != nil {
		t.Fatal(err)
	}
	m := &script{}
	r, err := Escalate(t.Context(), files, EscalateScan{Look: &Looking{Model: m, Pictures: sameBytes{}}})
	if err != nil || r.Asked != 1 || !strings.Contains(r.Files[1].Problem, "changed") || !strings.Contains(r.Files[2].Problem, "missing") {
		t.Errorf("%+v %v", r, err)
	}
}
