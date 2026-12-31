package engine

import (
	"context"
	"fmt"
	"os"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
)

// PlanRequest asks for a proposed order. Nothing applies it.
type PlanRequest struct {
	Workspace    Workspace
	AcceptedOnly bool       // let only accepted collections suggest folders
	Verify       app.Verify // size or checksum
	Workers      int
	Replace      bool // an existing plan, with all edits of a person
	Tell         func(stage app.Stage, done, total int)
}

// Planned is a plan with what a person wants to know first.
type Planned struct {
	Plan     collect.Plan           `json:"plan"`
	Folders  map[string]int         `json:"folders"` // files placed in each
	Actions  map[collect.Action]int `json:"actions"`
	Reviewed int                    `json:"reviewed"` // places that follow from an accepted collection
	Collided int                    `json:"collided"` // filenames that got a number
	Changed  int                    `json:"changed"`  // files that changed since the scan
	Stale    []collect.Stale        `json:"stale,omitempty"`
}

func checkable(how app.Verify, workers int) error {
	if how != app.VerifySize && how != app.VerifyChecksum {
		return SettingError{"verify", fmt.Sprintf("must be size or checksum here, not %q", how)}
	}
	if workers < 1 || workers > 32 {
		return SettingError{"workers", "must be 1-32"}
	}
	return nil
}

// PreparePlan proposes a folder and a name for every file and writes plan.json.
func PreparePlan(ctx context.Context, q PlanRequest) (out Planned, err error) {
	if err := checkable(q.Verify, q.Workers); err != nil {
		return out, err
	}
	w := q.Workspace
	r, err := w.OpenReview()
	if err != nil {
		return out, err
	}
	if _, err := os.Lstat(w.File(app.PlanFile)); err == nil && !q.Replace {
		return out, fmt.Errorf("the plan %q, which may hold edits: %w", w.File(app.PlanFile), ErrExists)
	}
	report := r.v.Report
	gone, err := app.Changed(ctx, report.Files, q.Verify, q.Workers, q.Tell)
	if err != nil {
		return out, err
	}
	v := collect.Look(report, r.b, gone)
	out = Planned{Plan: app.NewPlan(v, q.AcceptedOnly), Folders: map[string]int{}, Actions: map[collect.Action]int{}, Changed: len(gone), Stale: v.Stale}
	if wrong, _ := collect.Check(&out.Plan, report); len(wrong) > 0 {
		return out, fmt.Errorf("the plan would not be valid, so it was not written: %q: %s", wrong[0].Source, wrong[0].Why)
	}
	for _, x := range out.Plan.Items {
		out.Actions[x.Action]++
		if x.Action == collect.Place {
			out.Folders[x.Folder]++
		}
		if x.Reviewed {
			out.Reviewed++
		}
		if x.Collided != "" {
			out.Collided++
		}
	}
	return out, w.Write(app.PlanFile, out.Plan, q.Replace)
}

// Verdict is the result of checking a plan. A plan without anything wrong or
// open gives every file one place.
type Verdict struct {
	Files int               `json:"files"`
	Wrong []collect.Problem `json:"wrong,omitempty"`
	Open  []collect.Problem `json:"open,omitempty"` // a person still has to choose
}

// PlanCheck asks whether an edited plan still fits the files.
type PlanCheck struct {
	Workspace Workspace
	Path      string // of the plan, or empty for that of the workspace
	Output    string // also look whether places exist already under this folder
	Verify    app.Verify
	Workers   int
	Tell      func(stage app.Stage, done, total int)
}

// CheckPlan reads a plan and changes nothing.
func CheckPlan(ctx context.Context, q PlanCheck) (out Verdict, err error) {
	if err := checkable(q.Verify, q.Workers); err != nil {
		return out, err
	}
	report, err := q.Workspace.Collections()
	if err != nil {
		return out, err
	}
	if q.Path == "" {
		q.Path = q.Workspace.File(app.PlanFile)
	}
	p, err := app.ReadPlan(q.Path)
	if err != nil {
		return out, err
	}
	out.Files = len(p.Items)
	out.Wrong, out.Open = collect.Check(p, report)
	gone, err := app.Changed(ctx, report.Files, q.Verify, q.Workers, q.Tell)
	if err != nil {
		return out, err
	}
	for _, x := range p.Items {
		if why := gone[x.ID]; why != "" && x.Action != collect.Keep {
			out.Wrong = append(out.Wrong, collect.Problem{Source: x.Source, Why: why})
		}
	}
	if q.Output != "" && len(out.Wrong) == 0 {
		out.Wrong = app.CheckOutput(p, q.Output)
	}
	return out, nil
}
