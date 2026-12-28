package main

import (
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
)

// escalateCommand is an experiment for reviewers and evaluation. It previews
// what a local language model would change and can change nothing itself.
func escalateCommand() *cli.Command {
	return &cli.Command{
		Name:      "escalate",
		Usage:     "experimental: show which files of a \"suggest --json\" report could gain from a local language model; writes nothing",
		ArgsUsage: "<report.json, or - for standard input>",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "model", Usage: "ask this model, installed in Ollama on this computer; without it no model is used"},
			&cli.StringFlag{Name: "policy", Value: string(reason.Combined), Usage: "which files to ask about: never, always, unnamed, vague, doubt or combined"},
			&cli.StringFlag{Name: "task", Value: string(reason.Select), Usage: "with --model: select, refine, summarise or generate"},
			&cli.IntFlag{Name: "detail", Value: int(reason.Evidence), Usage: "with --model, how much to show it: 1 names, 2 evidence, 3 selected lines, 4 text"},
			&cli.BoolFlag{Name: "json", Usage: "print verdicts and answers as JSON; treat as private"},
		},
		Action: func(c *cli.Context) error {
			if c.NArg() != 1 {
				return errors.New("escalate requires one report from \"recovername suggest --json\"")
			}
			scan := app.EscalateScan{Detail: reason.Detail(c.Int("detail"))}
			var err error
			if scan.Policy, err = reason.ParsePolicy(c.String("policy")); err != nil {
				return err
			}
			if scan.Task, err = reason.ParseTask(c.String("task")); err != nil {
				return err
			}
			if scan.Detail < reason.Names || scan.Detail > reason.Content {
				return errors.New("--detail must be 1-4")
			}
			if c.String("model") == "" && (c.IsSet("task") || c.IsSet("detail")) {
				return errors.New("--task and --detail require --model")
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
			r, err := app.Escalate(ctx, files, scan)
			if err != nil {
				return err
			}
			return listEscalations(os.Stdout, r, c.Bool("json"))
		},
	}
}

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
			if len(a.Unsure) > 0 {
				fmt.Fprintf(out, "    spelled differently in the file: %v\n", a.Unsure)
			}
		}
	}
	fmt.Fprintf(out, "files=%d policy=%s outcomes=%v wanted=%d asked=%d refused=%d\n", len(r.Files), r.Policy, outcomes, r.Wanted, r.Asked, r.Refused)
	if r.Asked == 0 {
		fmt.Fprintln(out, "no model was used")
	}
	return nil
}
