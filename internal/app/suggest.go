package app

import (
	"context"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// Suggestion is one file with its fused name.
type Suggestion struct {
	evidence.FileEvidence
	Name       naming.Fused       `json:"name"`
	Unresolved *naming.Unresolved `json:"unresolved,omitempty"`
	// Steps lists the recognition that ran, in order.
	Steps  []naming.Step `json:"steps,omitempty"`
	Millis int64         `json:"millis"` // spent on this file, waiting for a shared model included
}

// SuggestScan configures Suggest. Steps without a configuration never run.
type SuggestScan struct {
	Vision  *vision.Config
	OCR     *ocr.Config
	Goal    naming.Goal
	Always  bool // run every step that applies, whatever is known already
	Workers int
	Limit   int
	ASCII   bool
}

// SuggestReport holds one entry per input, in path order. Nothing in it
// depends on the number of workers except times.
type SuggestReport struct {
	Files   []Suggestion   `json:"files"`
	Goal    naming.Goal    `json:"goal"`
	Ran     map[string]int `json:"ran"` // files per step
	Runtime string         `json:"runtime,omitempty"`
	Device  string         `json:"device,omitempty"`
	Note    string         `json:"note,omitempty"`
	Batches int            `json:"batches,omitempty"`
	Millis  int64          `json:"millis"`
}

// Suggest names files from local evidence. It starts with what can be decoded
// and asks for recognition only while a better name seems possible, cheapest
// step first. It only reads. Analyze does the same with limits and profiles.
func Suggest(ctx context.Context, roots []string, c SuggestScan) (SuggestReport, error) {
	start := time.Now()
	p, err := newPipeline(ctx, roots, c.Workers, nil)
	if err != nil {
		return SuggestReport{}, err
	}
	// A missing part is reported before any work.
	if c.Vision != nil && len(c.Vision.Command) == 0 {
		if _, err := vision.Installed(c.Vision.Dir); err != nil {
			return SuggestReport{}, err
		}
	}
	if c.OCR != nil {
		r, err := c.OCR.Open(ctx)
		if err != nil {
			return SuggestReport{}, err
		}
		r.Close()
	}
	p.vision, p.ocr, p.always = c.Vision, c.OCR, c.Always
	p.fuse = naming.FuseOptions{Goal: c.Goal, Limit: c.Limit, ASCII: c.ASCII, Mentions: vision.Mentions}
	p.open(ctx)
	for _, stage := range []func(context.Context) error{p.label, p.read} {
		if err := stage(ctx); err != nil {
			return SuggestReport{}, err
		}
	}
	out := SuggestReport{Files: make([]Suggestion, len(p.files)), Goal: c.Goal, Ran: map[string]int{}, Runtime: p.runtime, Device: p.device, Note: p.note, Batches: p.batches}
	named := map[string]int{}
	for i := range p.files {
		p.name(&p.files[i])
		out.Files[i] = p.files[i].Suggestion
		if name := out.Files[i].Name.Suggested; name != "" {
			named[name]++
		}
	}
	for i := range out.Files {
		f := &out.Files[i]
		f.Name.Shares = max(0, named[f.Name.Suggested]-1)
		for _, step := range f.Steps {
			out.Ran[string(step)]++
		}
	}
	out.Millis = time.Since(start).Milliseconds()
	return out, ctx.Err()
}
