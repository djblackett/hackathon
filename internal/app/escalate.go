package app

import (
	"context"
	"errors"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// Asker is a local model. ai.Local implements it.
type Asker interface {
	Ask(context.Context, ai.Prompt) (ai.Reply, error)
}

// EscalateScan configures Escalate. Without a Model, nothing is asked.
type EscalateScan struct {
	Model  Asker
	Policy reason.Policy
	Task   reason.Task
	Detail reason.Detail
	Goal   naming.Goal
}

// Escalation is one file with the verdict on asking a model, and the checked
// answer if one was asked. The current name stands whatever the model says.
type Escalation struct {
	Path     string         `json:"path"`
	Current  string         `json:"current,omitempty"`
	Verdict  reason.Verdict `json:"verdict"`
	Wanted   bool           `json:"wanted"` // by the policy
	Reason   string         `json:"reason"`
	Withheld []string       `json:"withheld,omitempty"` // from the request, without the text
	Answer   *reason.Answer `json:"answer,omitempty"`
	Problem  string         `json:"problem,omitempty"`
	Tokens   int            `json:"tokens,omitempty"`
	Millis   int64          `json:"millis,omitempty"`
}

// EscalateReport is a preview for a person. Nothing reads it back.
type EscalateReport struct {
	Files   []Escalation  `json:"files"`
	Policy  reason.Policy `json:"policy"`
	Wanted  int           `json:"wanted"`
	Asked   int           `json:"asked"`
	Refused int           `json:"refused"` // answers that failed the checks, or none came
	Millis  int64         `json:"millis"`
}

// Escalate decides which files could gain from a language model, from evidence
// that Suggest has already gathered. With a Model it asks about those, one at
// a time. It reads and writes no files.
func Escalate(ctx context.Context, files []evidence.FileEvidence, c EscalateScan) (EscalateReport, error) {
	start := time.Now()
	if c.Policy == "" {
		c.Policy = reason.Combined
	}
	if c.Task == "" {
		c.Task = reason.Select
	}
	if c.Detail == 0 {
		c.Detail = reason.Evidence
	}
	out := EscalateReport{Policy: c.Policy, Files: make([]Escalation, len(files))}
	for i, ev := range files {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		seen := naming.See(ev)
		fused := naming.Fuse(seen, naming.FuseOptions{Goal: c.Goal, Mentions: vision.Mentions})
		e := Escalation{Path: ev.Path, Current: fused.Suggested, Verdict: reason.Triage(seen, fused)}
		e.Wanted, e.Reason = c.Policy.Asks(seen, fused)
		if e.Wanted {
			out.Wanted++
			if c.Model != nil {
				asked, refused := e.ask(ctx, seen, fused, c)
				out.Asked += asked
				out.Refused += refused
			}
		}
		out.Files[i] = e
	}
	out.Millis = time.Since(start).Milliseconds()
	return out, ctx.Err()
}

func (e *Escalation) ask(ctx context.Context, s naming.Seen, r naming.Fused, c EscalateScan) (asked, refused int) {
	q, err := reason.Build(s, r, c.Task, c.Detail)
	if err != nil {
		if errors.Is(err, reason.ErrNothingToAsk) {
			e.Reason += ", but " + err.Error()
		} else {
			e.Problem = err.Error()
		}
		return 0, 0
	}
	e.Withheld = q.Withheld
	start := time.Now()
	reply, err := c.Model.Ask(ctx, ai.Prompt{System: q.System, User: q.Prompt, Schema: q.Schema})
	e.Millis, e.Tokens = time.Since(start).Milliseconds(), reply.In+reply.Out
	var a reason.Answer
	if err == nil {
		a, err = q.Check(reply.Text)
	}
	if err != nil {
		e.Problem = err.Error()
		return 1, 1
	}
	e.Answer = &a
	return 1, 0
}
