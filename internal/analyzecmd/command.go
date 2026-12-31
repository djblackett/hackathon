// Package analyzecmd holds the commands analyze and relate. Both programs offer
// the same ones.
package analyzecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// Incomplete is the error of a run that a limit, an interruption or a broken
// part cut short. Its report is valid.
type Incomplete struct{ Why []string }

func (e Incomplete) Error() string {
	return "the analysis is incomplete: " + strings.Join(e.Why, "; ")
}

// ExitCode is 3 for an incomplete run, so that a script can tell it from a
// failed one, which is 1.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.As(err, new(Incomplete)) {
		return 3
	}
	return 1
}

// Stand-ins for the optional programs and for the memory of the computer.
var (
	visionCommand, vlmCommand []string
	free                      func(context.Context) resources.Free
)

// UseForTests replaces the picture models, on a computer with plenty of
// memory, until the returned function runs.
func UseForTests(vision, describe []string) (restore func()) {
	visionCommand, vlmCommand = vision, describe
	free = func(context.Context) resources.Free {
		return resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}
	}
	return func() { visionCommand, vlmCommand, free = nil, nil, nil }
}

const describeText = `Files go through stages: format and stored content, damage and copies,
labels from a small picture model, text recognition, and with some profiles
descriptions from a local vision-language model. A stage runs only where the
evidence so far calls for it, and only if its optional part is installed.

  fast      no generative model; one reading attempt per picture or page
  balanced  a second attempt where the first was unreliable; describes
            pictures without a good name
  deep      more pages; reads difficult pages once more by other means; also
            describes photos that were only labelled, and damaged pictures

The profile decides how much work is done. --goal, --no-categories and
--propose decide which names are acceptable. Every name is a proposal: this
command renames nothing, uses no network and downloads nothing.

The exit status is 0 for a complete run, 1 for an error, and 3 for a valid but
incomplete report.`

// Command returns the analyze command.
func Command() *cli.Command {
	return &cli.Command{
		Name:        "analyze",
		Usage:       "propose names with a chosen amount of local analysis: fast, balanced or deep; renames nothing",
		ArgsUsage:   "<file or directory>...",
		Description: describeText,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "profile", Value: string(app.Fast), Usage: "how much work: fast, balanced or deep"},
			&cli.StringFlag{Name: "goal", Value: string(naming.GoalRecovery), Usage: "how specific names from the file should be: recovery, descriptive or specific"},
			&cli.BoolFlag{Name: "no-categories", Usage: "propose nothing rather than a broad name such as \"castle\""},
			&cli.StringFlag{Name: "propose", Value: string(app.ProposeGuesses), Usage: "guesses also offers names from picture models, marked; supported wants the file's own words"},
			&cli.StringSliceFlag{Name: "require", Usage: "refuse to start without this part: ocr, pages, ocr2, labels or describe"},
			&cli.BoolFlag{Name: "check", Usage: "report which parts are available and how much work there may be, and stop"},

			&cli.DurationFlag{Name: "budget", Usage: "start nothing new after this time, such as 30m (0 for no limit)"},
			&cli.DurationFlag{Name: "file-time", Usage: "time for all optional stages of one file (default by profile: 20s, 1m, 3m)"},
			&cli.IntFlag{Name: "max-pictures", Usage: "pictures to describe at most (default by profile: 0, 500, 5000)"},
			&cli.IntFlag{Name: "pages", Usage: "pages recognised per document, 1-12 (default by profile: 3, 3, 8)"},
			&cli.IntFlag{Name: "tries", Usage: "recognition attempts per picture or page (default by profile: 1, 2, 2)"},
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "files handled in parallel (1-32); models always get one request at a time"},
			&cli.IntFlag{Name: "keep-free", Value: 4096, Usage: "megabytes of memory to leave to other programs; labels and reading go on down to a quarter of it"},
			&cli.IntFlag{Name: "keep-gpu-free", Usage: "megabytes of graphics memory to leave as well"},

			&cli.StringFlag{Name: "device", Value: "cpu", Usage: "where the vision-language model runs: cpu, or gpu; there is no automatic change"},
			&cli.StringFlag{Name: "vision-dir", Usage: "folder with the small picture model (default " + vision.DefaultDir() + ")"},
			&cli.StringFlag{Name: "vlm-dir", Usage: "folder with the vision-language model (default " + vlm.DefaultDir() + ")"},
			&cli.StringFlag{Name: "ocr-command", Usage: "with the profile deep, a second local recognition program for text that Tesseract cannot read"},
			&cli.StringFlag{Name: "lang", Usage: "Tesseract languages (default eng+fra, limited to those installed)"},

			&cli.StringFlag{Name: "journal", Usage: "keep finished work in this file, and go on from it when run again; private"},
			&cli.StringFlag{Name: "report", Usage: "write the full report to this new file as JSON; private"},
			&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON instead of a list; private"},
			&cli.BoolFlag{Name: "reuse-copies", Usage: "find equal files first and open only one of them; the names stay the same"},
			&cli.BoolFlag{Name: "recover-damaged", Usage: "also read single parts of PDF, Office, OpenDocument and ZIP files that are too damaged to open; such names are always for review"},
			&cli.BoolFlag{Name: "evidence", Usage: "include all extracted text and evidence in the report"},
			&cli.BoolFlag{Name: "quiet", Usage: "show no progress"},
			&cli.IntFlag{Name: "name-bytes", Value: 80, Usage: "name limit without extension (1-80 bytes)"},
			&cli.BoolFlag{Name: "ascii-names", Usage: "restrict names to ASCII"},
		},
		Action: run,
	}
}

// settings reads the flags of analyze into the configuration of the engine.
func settings(c *cli.Context) (*engine.Engine, engine.Config) {
	x := engine.Defaults()
	p, j := &x.Preferences, &x.Job
	p.Profile, p.Goal, p.Propose, p.Categories = app.Profile(c.String("profile")), naming.Goal(c.String("goal")), app.Propose(c.String("propose")), !c.Bool("no-categories")
	p.NameBytes, p.ASCII, p.Languages, p.Device = c.Int("name-bytes"), c.Bool("ascii-names"), c.String("lang"), c.String("device")
	p.Workers, p.KeepFree, p.KeepGPU = c.Int("workers"), c.Int("keep-free"), c.Int("keep-gpu-free")
	j.Budget, j.RecoverDamaged = c.Duration("budget"), c.Bool("recover-damaged")
	if c.IsSet("file-time") {
		d := c.Duration("file-time")
		j.FileTime = &d
	}
	for name, at := range map[string]**int{"pages": &j.Pages, "tries": &j.Tries, "max-pictures": &j.Pictures} {
		if c.IsSet(name) {
			n := c.Int(name)
			*at = &n
		}
	}
	for _, part := range c.StringSlice("require") {
		j.Require = append(j.Require, app.Part(part))
	}
	m := engine.Models{Vision: c.String("vision-dir"), VLM: c.String("vlm-dir"), OCR: c.String("ocr-command")}
	return engine.New(m.Substitute(visionCommand, vlmCommand, free)), x
}

// flagNames say which flag sets what the engine calls otherwise.
var flagNames = map[string]string{"nameBytes": "name-bytes", "keepFree": "keep-free", "keepGpuFree": "keep-gpu-free", "pictures": "max-pictures", "ocrCommand": "ocr-command", "workspace": "dir"}

// flagged turns a wrong setting into a message about its flag.
func flagged(err error) error {
	var s engine.SettingError
	if !errors.As(err, &s) {
		return err
	}
	name := s.Setting
	if other := flagNames[name]; other != "" {
		name = other
	}
	return fmt.Errorf("--%s %s", name, s.Why)
}

// unused names flags that change nothing with the chosen profile.
func unused(c *cli.Context) error {
	e, err := app.Profile(c.String("profile")).Effort()
	if err != nil || e.Describe != reason.Never {
		return err
	}
	for _, name := range []string{"max-pictures", "device", "vlm-dir", "keep-gpu-free"} {
		if c.IsSet(name) {
			return fmt.Errorf("--%s has no use with the profile %s, which describes no pictures", name, c.String("profile"))
		}
	}
	return nil
}

func scanOf(c *cli.Context) (app.AnalyzeScan, error) {
	if err := unused(c); err != nil {
		return app.AnalyzeScan{}, err
	}
	e, x := settings(c)
	s, err := e.Analysis(x)
	s.Plan, s.Evidence, s.Reuse = c.Bool("check"), c.Bool("evidence"), c.Bool("reuse-copies")
	return s, flagged(err)
}

func run(c *cli.Context) error {
	if c.NArg() == 0 {
		return errors.New("analyze requires a file or directory")
	}
	for _, a := range c.Args().Slice() {
		if _, err := os.Lstat(a); err != nil && strings.HasPrefix(a, "-") {
			return fmt.Errorf("put the option %s before the files", a)
		}
	}
	s, err := scanOf(c)
	if err != nil {
		return err
	}
	if err := newReport(c); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	journal, err := vlm.OpenJournal(c.String("journal"))
	if err != nil {
		return err
	}
	defer journal.Close()
	s.Journal = journal
	bar := &progress{out: os.Stderr}
	if !c.Bool("quiet") {
		s.Tell = bar.tell
	}
	r, err := app.Analyze(ctx, c.Args().Slice(), s)
	if r.Schema == "" { // nothing was started
		return err
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	if err := deliver(c, r, func(w io.Writer) error { return list(w, r) }); err != nil {
		return err
	}
	switch {
	case ctx.Err() != nil && r.Estimate != nil:
		return Incomplete{[]string{app.CauseCancelled.String()}}
	case r.Estimate == nil && !r.Complete:
		why := r.Incomplete
		if c.String("journal") != "" {
			why = append(why, "finished work is in the journal, so run the same command to go on")
		}
		return Incomplete{why}
	}
	return nil
}

func partLines(out *printer, all []app.Component) {
	for _, x := range all {
		out.f("part %-8s %s: %s", x.Part, x.State, x.Detail)
		if x.Device != "" {
			out.f(" on %s", x.Device)
		}
		if x.Help != "" {
			out.f(" (%s)", x.Help)
		}
		out.f("\n")
	}
}

func list(w io.Writer, r app.Analysis) error {
	out := &printer{w: w}
	partLines(out, r.Components)
	if e := r.Estimate; e != nil {
		out.f("files=%d contents=%d pictures=%d documents=%d unreadable=%d\n", e.Files, e.Contents, e.Pictures, e.Documents, e.Failed)
		out.f("at most %d pictures to label, %d files to read and %d pictures to describe; usually far fewer\n", e.AtMost[app.StageLabel], e.AtMost[app.StageRead], e.AtMost[app.StageDescribe])
		return out.err
	}
	paths := map[string]string{}
	for _, f := range r.Files {
		paths[f.ID] = f.Path
		p := f.Proposal
		out.f("%q\n", f.Path)
		if p.Name == "" {
			out.f("  keep the current name: %s\n", p.Abstain)
		} else {
			out.f("  propose=%s level=%s basis=%s review=%s", p.Filename, p.Level, p.Basis, p.Review)
			if p.Shares > 0 {
				out.f(" shared-with=%d", p.Shares)
			}
			out.f("\n")
			if p.Check != "" && p.Review == app.CareCheck {
				out.f("  check: %s\n", p.Check)
			}
		}
		out.f("  evidence=%s: %s\n", f.Finding, f.FindingWhy)
		if f.SameAs != "" {
			out.f("  same content as %q\n", paths[f.SameAs])
		}
		if x := f.Exported; x != nil {
			out.f("  exported by recover from %q, so it is no separate find\n", x.Source)
		}
		if f.Damage != "" {
			out.f("  damage: %s\n", f.Damage)
		}
		if f.NotRead != "" {
			out.f("  not read completely: %s\n", f.NotRead)
		}
		if x := f.Recovered; x != nil {
			out.f("  recovered=%s format=%s lines=%d parts=%d whole=%d checked=%d: %s\n", x.Outcome, x.Format, x.Lines, x.Parts, x.Whole, x.Checked, x.Why)
			for _, s := range x.Limits {
				out.f("    note: %s\n", s)
			}
		}
		for _, a := range p.Alternatives {
			out.f("  alternative=%s level=%s basis=%s\n", a.Name, a.Level, a.Basis)
		}
		for _, s := range f.Stages {
			switch s.Did {
			case app.DidLimit, app.DidMiss, app.DidFail:
				out.f("  %s %s: %s\n", s.Stage, s.Did, s.Why)
			}
		}
	}
	for _, g := range r.Similar {
		out.f("similar pictures:")
		for _, id := range g {
			out.f(" %q", paths[id])
		}
		out.f("\n")
	}
	t := r.Summary
	out.f("\nprofile=%s files=%d named=%d unnamed=%d failed=%d not-examined=%d\n", r.Profile, t.Files, t.Named, t.Unnamed, t.Failed, t.Files-t.Examined)
	out.f("levels: specific=%d descriptive=%d category=%d unidentified=%d\n", t.Levels["specific"], t.Levels["descriptive"], t.Levels["category"], t.Levels["unidentified"])
	out.f("review: confirm=%d check=%d\n", t.Review[app.CareConfirm], t.Review[app.CareCheck])
	for _, s := range []app.Stage{app.StageRecover, app.StageLabel, app.StageRead, app.StageReread, app.StageDescribe} {
		x, ok := t.Stages[s]
		if !ok {
			continue
		}
		out.f("%s: wanted=%d", s, x.Wanted)
		for _, d := range []app.Did{app.DidRun, app.DidRetry, app.DidReuse, app.DidAbandon, app.DidFail, app.DidMiss, app.DidLimit, app.DidSkip} {
			if n := x.Did[d]; n > 0 {
				out.f(" %s=%d", d, n)
			}
		}
		out.f(" seconds=%.1f\n", x.Seconds)
	}
	if m := r.Model; m != nil && m.Starts > 0 {
		out.f("model=%s device=%q offline=%t loaded in %.1f s, at most %d MB\n", m.Model, m.Device, m.Offline, float64(m.LoadMS)/1000, m.PeakMB)
	}
	for _, why := range r.Incomplete {
		out.f("incomplete: %s\n", why)
	}
	out.f("%.1f s. %s\n", float64(r.Millis)/1000, r.Note)
	return out.err
}

type printer struct {
	w   io.Writer
	err error
}

func (p *printer) f(format string, a ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format, a...)
	}
}
