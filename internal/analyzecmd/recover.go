package analyzecmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const recoverText = `Looks for parts that survive in damaged PDF, ZIP, Office and OpenDocument files:
pictures, files inside them and readable text. By default it only shows what it
found. It repairs nothing, and never changes a source.

  recover FOLDER                   show what could be taken out
  recover --output NEW FOLDER      write it to the new folder NEW

NEW must not exist yet and must lie outside the folder that is searched. Every
damaged file gets a folder of its own in it, with manifest.json, which says for
each part where it comes from, how it was read, what confirms it and what may be
missing. A folder without a manifest was not finished. recover-report.json covers the whole
run, with everything that was left out.

  complete      it agrees with a checksum stored in the source
  unconfirmed   both ends are there, and nothing in the file confirms the rest
  partial       something is known or likely to be missing

Pictures in PDF files have no checksum. They are decoded as a check, but a picture
that was partly overwritten can still be decoded, so look at it before you rely on it.

Only whole parts are written, as they were stored. A part that contradicts its
checksum is listed and never written. Text is the exception: recovered-text.txt is
made from the letters that could be read, with marks added, and is no original.

A checksum shows that a part is as it was stored. It does not show who made it, or
that it is safe: check exported files for harmful content before you open them.
Programs lose their file extension.

Files that seem healthy are left alone. --every searches all documents and archives.
Encrypted parts stay closed.

The exit status is 0 for a complete run, 1 for an error, and 3 if something could
not be searched or written. The report says what.`

// RecoverCommand returns the recover command.
func RecoverCommand() *cli.Command {
	return &cli.Command{
		Name:        "recover",
		Usage:       "show parts that survive in damaged files, and write them to a new folder on request",
		ArgsUsage:   "<file or folder>...",
		Description: recoverText,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "output", Usage: "write the parts to this new folder; without it nothing is written"},
			&cli.StringFlag{Name: "kinds", Value: strings.Join(app.Kinds[:3], ","), Usage: "what to take out: " + strings.Join(app.Kinds, ", ") + " (components are inner files of Office documents)"},
			&cli.BoolFlag{Name: "every", Usage: "also search documents and archives that seem healthy"},
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "files searched in parallel (1-32)"},
			&cli.StringFlag{Name: "report", Usage: "write the full report to this new file as JSON; private"},
			&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON instead of a list; private"},
			&cli.BoolFlag{Name: "all", Usage: "list every part, and files that could not be searched"},
			&cli.BoolFlag{Name: "quiet", Usage: "show no progress"},
		},
		Action: runRecover,
	}
}

func runRecover(c *cli.Context) error {
	if c.NArg() == 0 {
		return errors.New("recover requires at least one file or folder")
	}
	if c.IsSet("output") && c.String("output") == "" {
		return errors.New("--output needs the name of a new folder")
	}
	report := c.String("report")
	if report != "" {
		if _, err := os.Lstat(report); err == nil {
			return fmt.Errorf("the report %q exists already", report)
		}
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := app.RecoverScan{Output: c.String("output"), Every: c.Bool("every"), Workers: c.Int("workers")}
	for _, k := range strings.Split(c.String("kinds"), ",") {
		s.Kinds = append(s.Kinds, strings.TrimSpace(k))
	}
	if !c.Bool("quiet") {
		s.Tell = (&progress{out: os.Stderr}).tell
	}
	r, err := app.Recover(ctx, c.Args().Slice(), s)
	if err != nil {
		return err
	}
	if report != "" {
		b, err := json.MarshalIndent(r, "", " ")
		if err != nil {
			return err
		}
		if err := utils.PrivateWrite(report, append(b, '\n'), false); err != nil {
			return err
		}
	}
	if c.Bool("json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", " ")
		err = enc.Encode(r)
	} else {
		err = listRescue(os.Stdout, r, c.Bool("all"))
	}
	if err != nil {
		return err
	}
	if !r.Complete {
		return Incomplete{r.Incomplete}
	}
	return nil
}

var integrityText = map[evidence.Integrity]string{
	evidence.IntegrityDecoded:    "it can be decoded, which is no proof that it is intact",
	evidence.IntegrityStructure:  "only its beginning and end were checked",
	evidence.IntegrityPartly:     "it can't be decoded completely",
	evidence.IntegrityUnverified: "nothing confirms it",
}

func listRescue(w io.Writer, r app.Rescue, all bool) error {
	out := &printer{w: w}
	const some = 10
	for _, s := range r.Sources {
		out.f("%q\n  searched because %s\n  %s: %s\n", s.Path, s.Asked, s.Outcome, s.Why)
		if len(s.Copies) > 0 {
			out.f("  %d more files have the same content\n", len(s.Copies))
		}
		if len(s.Lost) > 0 {
			out.f("  lost: %s\n", strings.Join(s.Lost, ", "))
		}
		if len(s.Artifacts) > 0 {
			out.f("  folder %s\n", s.Folder)
		}
		for i, a := range s.Artifacts {
			if i >= some && !all && a.State != app.ArtifactFailed {
				continue
			}
			out.f("    %s  [%s, %s, %d bytes]", a.File, a.Kind, a.Completeness, a.Bytes)
			if a.State != app.ArtifactPlanned {
				out.f(" %s", a.State)
			}
			out.f("\n")
			if a.Why != "" {
				out.f("      %s\n", a.Why)
			}
			if a.Part != "" {
				out.f("      from %q, bytes %d to %d, %s", a.Part, a.From, a.To, a.Procedure)
				if a.Expected != "" {
					out.f("; agrees with %s", a.Expected)
				} else if said := integrityText[a.Integrity]; said != "" {
					out.f("; %s", said)
				}
				out.f("\n")
			}
			if a.Inside != "" {
				out.f("      it stands inside the damaged part %q and belongs to a file in there\n", a.Inside)
			}
			if a.Old {
				out.f("      an older version: the source holds a later one\n")
			}
			if all {
				for _, x := range a.Limits {
					out.f("      note: %s\n", x)
				}
			}
		}
		if n := len(s.Artifacts) - some; n > 0 && !all {
			out.f("    and %d more; --all lists them\n", n)
		}
		for _, l := range s.Left {
			out.f("  left out: %d, %s\n", l.Count, l.Why)
			if all {
				for _, id := range l.Parts {
					out.f("    %q\n", id)
				}
			}
		}
	}
	if all {
		for _, u := range r.Unsearched {
			out.f("not searched %q: %s\n", u.Path, u.Why)
		}
	}
	t := r.Tally
	out.f("\n%d files: %d seem healthy or are of another kind, %d damaged contents were searched, %d files gave nothing to search\n", t.Files, t.Healthy, t.Searched, len(r.Unsearched))
	if r.Output == "" {
		out.f("%d parts with %d bytes could be taken out. Nothing was written; --output NEW writes them to a new folder.\n", t.Artifacts, t.Bytes)
	} else {
		out.f("%d of %d parts were written to %q\n", t.Written, t.Artifacts, r.Output)
	}
	for _, why := range r.Incomplete {
		out.f("incomplete: %s\n", why)
	}
	out.f("%s\n", r.Note)
	return out.err
}
