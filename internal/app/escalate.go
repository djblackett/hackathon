package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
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
	Look   *Looking // shows pictures to a model instead of asking about text
}

// Looking configures questions about pictures.
type Looking struct {
	Model    Asker
	Pictures interface {
		Prepare(ctx context.Context, path string) ([]byte, error)
	}
	Hint   reason.Hint
	Limit  int                             // pictures to ask about at most, 0 for all
	Budget time.Duration                   // no new question after this time, 0 for no limit
	Reused func() int                      // answers that needed no model so far, may be nil
	Each   func(path string) time.Duration // for one picture, nil for the model's own limit
	Tell   func(done, total int)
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
	Category string         `json:"category,omitempty"` // from the small picture model
	Reused   bool           `json:"reused,omitempty"`   // the answer was known already

	late bool // the time for one picture ran out
}

// EscalateReport is a preview for a person. Nothing reads it back.
type EscalateReport struct {
	Files   []Escalation  `json:"files"`
	Policy  reason.Policy `json:"policy"`
	Wanted  int           `json:"wanted"`
	Asked   int           `json:"asked"`
	Refused int           `json:"refused"` // answers that failed the checks, or none came
	Millis  int64         `json:"millis"`
	// Stopped says why some wanted files were not asked about. The answers that
	// did come are valid.
	Stopped string     `json:"stopped,omitempty"`
	Cause   Cause      `json:"cause,omitempty"` // of Stopped, when it was a limit
	Worker  *vlm.Stats `json:"worker,omitempty"`
}

// Escalate decides which files could gain from a language model, from evidence
// that Suggest has already gathered. With a Model it asks about those, one at
// a time. It reads and writes no files.
func Escalate(ctx context.Context, files []evidence.FileEvidence, c EscalateScan) (EscalateReport, error) {
	start := time.Now()
	if c.Policy == "" {
		c.Policy = reason.Combined
		if c.Look != nil {
			c.Policy = reason.Picture
		}
	}
	if c.Task == "" {
		c.Task = reason.Select
		if c.Look != nil {
			c.Task = reason.Generate
		}
	}
	if c.Detail == 0 {
		c.Detail = reason.Evidence
	}
	out := EscalateReport{Policy: c.Policy, Files: make([]Escalation, len(files))}
	var looks []showing
	for i, ev := range files {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		seen := naming.See(ev)
		fused := naming.Fuse(seen, naming.FuseOptions{Goal: c.Goal, Mentions: vision.Mentions})
		e := Escalation{Path: ev.Path, Current: fused.Suggested, Verdict: reason.Triage(seen, fused)}
		if ev.Visual != nil {
			e.Category = ev.Visual.Description
		}
		if c.Look != nil {
			e.Wanted, e.Reason = c.Policy.Looks(seen, fused)
		} else {
			e.Wanted, e.Reason = c.Policy.Asks(seen, fused)
		}
		if e.Wanted {
			out.Wanted++
			if c.Look != nil {
				looks = append(looks, showing{i, seen, fused, ev.SizeBytes})
			} else if c.Model != nil {
				asked, refused := e.ask(ctx, seen, fused, c)
				out.Asked += asked
				out.Refused += refused
			}
		}
		out.Files[i] = e
	}
	if c.Look != nil {
		if err := out.look(ctx, looks, c); err != nil {
			return out, err
		}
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

type showing struct {
	at    int
	seen  naming.Seen
	fused naming.Fused
	size  int64
}

// look asks about pictures, one at a time. Pictures without any name go first,
// so that a limit is spent where most can be gained. When the model fails for
// good, the rest keep their names and the report says so.
func (r *EscalateReport) look(ctx context.Context, looks []showing, c EscalateScan) error {
	start := time.Now()
	slices.SortStableFunc(looks, func(a, b showing) int { return min(1, len(a.fused.Suggested)) - min(1, len(b.fused.Suggested)) })
	for n, l := range looks {
		e := &r.Files[l.at]
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case r.Stopped != "":
		case c.Look.Limit > 0 && r.Asked >= c.Look.Limit:
			r.Cause = CausePictures
			r.Stopped = fmt.Sprintf("the limit of %d pictures was reached with %d left", c.Look.Limit, len(looks)-n)
		case c.Look.Budget > 0 && time.Since(start) >= c.Look.Budget:
			r.Cause = CauseTime
			r.Stopped = fmt.Sprintf("the time limit was reached with %d pictures left", len(looks)-n)
		default:
			err := e.look(ctx, l, c, r)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if c.Look.Tell != nil {
				c.Look.Tell(n+1, len(looks))
			}
			if err != nil {
				if errors.Is(err, vlm.ErrShort) {
					r.Cause = CauseMemory
				}
				r.Stopped = fmt.Sprintf("%v; %d pictures left", err, len(looks)-n)
			}
		}
		if r.Stopped != "" {
			e.Problem = "not asked"
		}
	}
	return ctx.Err()
}

// look returns an error only when asking about other pictures is pointless.
func (e *Escalation) look(ctx context.Context, l showing, c EscalateScan, r *EscalateReport) (stop error) {
	q, err := reason.BuildLook(l.seen, l.fused, c.Task, c.Look.Hint)
	if err != nil {
		if errors.Is(err, reason.ErrNothingToAsk) {
			e.Reason += ", but " + err.Error()
			return nil
		}
		return err
	}
	if st, err := os.Stat(e.Path); err != nil || l.size > 0 && st.Size() != l.size {
		e.Problem = "the file is missing or has changed since the report was made"
		return nil
	}
	start := time.Now()
	if whole := ctx; c.Look.Each != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Look.Each(e.Path))
		defer cancel()
		defer func() {
			if stop != nil && ctx.Err() != nil && whole.Err() == nil {
				// This picture took too long. Others may not.
				stop, e.Problem, e.late, e.Millis = nil, CauseFileTime.String(), true, time.Since(start).Milliseconds()
			}
		}()
	}
	picture, err := c.Look.Pictures.Prepare(ctx, e.Path)
	if err != nil {
		e.Problem = err.Error()
		return ctx.Err()
	}
	e.Withheld = q.Withheld
	before := 0
	if c.Look.Reused != nil {
		before = c.Look.Reused()
	}
	reply, err := c.Look.Model.Ask(ctx, ai.Prompt{System: q.System, User: q.Prompt, Schema: q.Schema, Images: [][]byte{picture}})
	e.Millis, e.Tokens = time.Since(start).Milliseconds(), reply.In+reply.Out
	e.Reused = c.Look.Reused != nil && c.Look.Reused() > before
	var lasting vlm.Lasting
	if err != nil && !errors.As(err, &lasting) {
		return err
	}
	r.Asked++
	var a reason.Answer
	if err == nil {
		a, err = q.Check(reply.Text)
	}
	if err != nil {
		e.Problem = err.Error()
		r.Refused++
		return nil
	}
	e.Answer = &a
	return nil
}
