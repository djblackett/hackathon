package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// escalateCommand is an experiment for reviewers and evaluation. It previews
// what a local language model would change and can change nothing itself.
func escalateCommand() *cli.Command {
	return &cli.Command{
		Name:      "escalate",
		Usage:     "experimental: show which files of a \"suggest --json\" report could gain from a local model, and with --look show their pictures to one; renames nothing",
		ArgsUsage: "<report.json, or - for standard input>",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "model", Usage: "ask this model, installed in Ollama on this computer; without it no model is used"},
			&cli.StringFlag{Name: "policy", Usage: "which files to ask about: never, always, unnamed, vague, doubt, combined (default) or picture (default with --look)"},
			&cli.StringFlag{Name: "task", Usage: "with --model or --look: select (default), refine, summarise or generate (default with --look)"},
			&cli.IntFlag{Name: "detail", Value: int(reason.Evidence), Usage: "with --model, how much to show it: 1 names, 2 evidence, 3 selected lines, 4 text"},
			&cli.BoolFlag{Name: "json", Usage: "print verdicts and answers as JSON; treat as private"},
			&cli.BoolFlag{Name: "setup", Usage: "explain which files --look needs, and stop"},
			&cli.BoolFlag{Name: "look", Usage: "show pictures to an optional vision-language model that this program runs itself, without network access"},
			&cli.StringFlag{Name: "vlm-dir", Usage: "with --look, folder with the runtime and the models (default " + vlm.DefaultDir() + ")"},
			&cli.StringFlag{Name: "vlm-model", Usage: "with --look, one of the models that --setup lists (default: the first)"},
			&cli.StringFlag{Name: "device", Value: "gpu", Usage: "with --look, gpu or cpu; the processor is about four times slower and never chosen automatically"},
			&cli.StringFlag{Name: "hint", Usage: "with --look, what to tell the model besides the picture: nothing (default), labels, text, all, names or problem"},
			&cli.StringFlag{Name: "journal", Usage: "with --look, keep answers in this file, and take known ones from it when run again; private"},
			&cli.IntFlag{Name: "max-pictures", Usage: "with --look, ask about this many pictures at most (0 for all)"},
			&cli.DurationFlag{Name: "budget", Usage: "with --look, ask nothing new after this time, such as 10m (0 for no limit)"},
			&cli.IntFlag{Name: "keep-free", Value: 4096, Usage: "with --look, megabytes of memory to leave for other programs; the model is stopped when less is free"},
		},
		Action: func(c *cli.Context) error {
			if c.Bool("setup") {
				dir := c.String("vlm-dir")
				if dir == "" {
					dir = vlm.DefaultDir()
				}
				fmt.Fprint(os.Stdout, vlm.Setup(dir))
				return nil
			}
			if c.NArg() != 1 {
				return errors.New("escalate requires one report from \"recovername suggest --json\"")
			}
			scan := app.EscalateScan{Detail: reason.Detail(c.Int("detail"))}
			var err error
			if p := c.String("policy"); p != "" {
				if scan.Policy, err = reason.ParsePolicy(p); err != nil {
					return err
				}
			}
			if t := c.String("task"); t != "" {
				if scan.Task, err = reason.ParseTask(t); err != nil {
					return err
				}
			}
			if scan.Detail < reason.Names || scan.Detail > reason.Content {
				return errors.New("--detail must be 1-4")
			}
			looking := c.Bool("look")
			switch {
			case looking && (c.IsSet("model") || c.IsSet("detail")):
				return errors.New("--look cannot be combined with --model or --detail")
			case c.String("model") == "" && (c.IsSet("detail") || c.IsSet("task") && !looking):
				return errors.New("--task and --detail require --model")
			case c.Int("max-pictures") < 0 || c.Duration("budget") < 0:
				return errors.New("limits must not be negative")
			case !looking && scan.Policy == reason.Picture:
				return errors.New("the policy picture requires --look")
			}
			for _, name := range []string{"vlm-dir", "vlm-model", "device", "hint", "journal", "max-pictures", "budget", "keep-free"} {
				if c.IsSet(name) && !looking {
					return fmt.Errorf("--%s requires --look", name)
				}
			}
			hint, err := reason.ParseHint(c.String("hint"))
			if err != nil {
				return err
			}
			files, goal, err := readSuggestions(c.Args().First())
			if err != nil {
				return err
			}
			scan.Goal = goal
			ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
			defer stop()
			if model := c.String("model"); model != "" {
				local, err := ai.NewLocal(ctx, os.Getenv("OLLAMA_HOST"), model)
				if err != nil {
					return err
				}
				scan.Model = local
			}
			var server *vlm.Server
			if looking && scan.Policy != reason.Never {
				journal, err := vlm.OpenJournal(c.String("journal"))
				if err != nil {
					return err
				}
				defer journal.Close()
				server, err = vlm.Config{Dir: c.String("vlm-dir"), Model: c.String("vlm-model"), Device: c.String("device"), Keep: c.Int("keep-free"), Command: vlmCommand, Free: vlmFree}.Open(ctx)
				if err != nil {
					// The names from the report are still worth showing.
					if errors.Is(err, vlm.ErrNotInstalled) {
						err = fmt.Errorf("%w (see \"recovername escalate --setup\")", err)
					}
					scan.Look = &app.Looking{Model: unavailable{err}, Pictures: unavailable{err}, Hint: hint}
				} else {
					defer server.Close()
					eyes := vlm.NewPreparer(server.Side())
					defer eyes.Close()
					model := &vlm.Remembering{Model: server, Journal: journal, Settings: server.Settings()}
					scan.Look = &app.Looking{Model: model, Pictures: eyes, Hint: hint, Limit: c.Int("max-pictures"), Budget: c.Duration("budget"), Reused: func() int { return model.Reused }}
				}
				if n := journal.Answers(); n > 0 {
					fmt.Fprintf(os.Stderr, "journal: %d answers known, %d requests were cut off earlier\n", n, journal.Pending())
				}
			} else if looking {
				scan.Look = &app.Looking{Hint: hint}
			}
			r, err := app.Escalate(ctx, files, scan)
			if err != nil {
				if looking && c.String("journal") != "" {
					return fmt.Errorf("%w; finished answers are kept, run the same command to go on", err)
				}
				return err
			}
			if server != nil {
				st := server.Stats()
				r.Worker = &st
			}
			return listEscalations(os.Stdout, r, c.Bool("json"))
		},
	}
}

// These replace the model server and the measured memory in tests.
var (
	vlmCommand []string
	vlmFree    func(context.Context) resources.Free
)

// unavailable stands in for a model that could not be opened, so that the
// report still lists every file with its current name.
type unavailable struct{ why error }

func (u unavailable) Ask(context.Context, ai.Prompt) (ai.Reply, error) { return ai.Reply{}, u.why }
func (u unavailable) Prepare(context.Context, string) ([]byte, error)  { return nil, nil }

func readSuggestions(path string) ([]evidence.FileEvidence, naming.Goal, error) {
	in := io.Reader(os.Stdin)
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, "", err
		}
		defer f.Close()
		in = f
	}
	var report struct {
		Files []evidence.FileEvidence
		Goal  string
	}
	if err := json.NewDecoder(in).Decode(&report); err != nil {
		return nil, "", errors.New("this is not a report from \"recovername suggest --json\"")
	}
	goal, err := naming.ParseGoal(report.Goal)
	return report.Files, goal, err
}

func listEscalations(out io.Writer, r app.EscalateReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		return enc.Encode(r)
	}
	outcomes := map[reason.Outcome]int{}
	for _, f := range r.Files {
		outcomes[f.Verdict.Outcome]++
		current := f.Current
		if current == "" {
			current = "none"
		}
		fmt.Fprintf(out, "%q\n  current=%s case=%s outcome=%s needs=%s\n  ask=%t: %s\n", f.Path, current, f.Verdict.Case, f.Verdict.Outcome, f.Verdict.Need, f.Wanted, f.Reason)
		if f.Category != "" {
			fmt.Fprintf(out, "  category from the small picture model: %s\n", f.Category)
		}
		for _, w := range f.Withheld {
			fmt.Fprintf(out, "  withheld from the model: %s\n", w)
		}
		if f.Problem != "" {
			fmt.Fprintf(out, "  %s; the current name stands\n", f.Problem)
		}
		if a := f.Answer; a != nil {
			switch {
			case a.Name == "":
				fmt.Fprintln(out, "  model=none: it found no better name")
			case a.Name == f.Current:
				fmt.Fprintln(out, "  model agrees with the current name")
			default:
				fmt.Fprintf(out, "  model=%s (%s, from %v); a suggestion to check, not a correction\n", a.Name, a.Decision, a.Evidence)
			}
			if len(a.Unverified) > 0 {
				fmt.Fprintf(out, "    only the model claims to see: %v\n", a.Unverified)
			}
			if len(a.Unsure) > 0 {
				fmt.Fprintf(out, "    spelled differently in the file: %v\n", a.Unsure)
			}
		}
	}
	if r.Stopped != "" {
		fmt.Fprintf(out, "stopped early: %s\n", r.Stopped)
	}
	if w := r.Worker; w != nil {
		fmt.Fprintf(out, "model=%s device=%q offline=%t loaded in %.1f s, at most %d MB, replaced %d times\n", w.Model, w.Device, w.Offline, float64(w.LoadMS)/1000, w.PeakMB, w.Recycled+w.Crashes)
	}
	fmt.Fprintf(out, "files=%d policy=%s outcomes=%v wanted=%d asked=%d refused=%d\n", len(r.Files), r.Policy, outcomes, r.Wanted, r.Asked, r.Refused)
	if r.Asked == 0 {
		fmt.Fprintln(out, "no model was used")
	}
	return nil
}
