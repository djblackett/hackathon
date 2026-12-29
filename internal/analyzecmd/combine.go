package analyzecmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const combineText = `Takes finished reports of analyze and relate, and shows names that a file could
get from what related files say. It analyses nothing again, uses no model and no
network, and renames nothing.

  analyze --report names.json FOLDER
  relate --from names.json --versions --stated --damaged --crops --report relations.json
  combine --from names.json --relations relations.json

Evidence is borrowed, never a file name. What may cross depends on the relation:

  the same bytes    all that the content of the other file says
  the same pixels   what the picture shows, and no stored date, place or author
  the same words    titles and subjects from the text
  anything less     only a marked alternative, such as "...-possible-fragment"

Numbers, dates, people and organisations never cross an uncertain relation. A file's own name always
stays in the report, and nothing uncertain comes before it. Documents that share
a form, a number or a passage lend each other nothing. A borrowed name is never
lent on, and the same evidence that arrives twice counts once.

  proposed      rests on a complete equality; still for a person to check
  alternative   uncertain, or contradicted by something
  not offered   considered, with the reason

--stated in relate is needed to tell versions with one name apart. Without
--relations only equal checksums are used. Give --from more than once to combine
analyses of one collection that were made with different settings.

By default files are looked up and their size is compared with the reports.
--verify checksum also reads the files whose names are concerned.

The exit status is 0 for a complete run, 1 for an error, and 3 for a valid report
that rests on incomplete ones or leaves out files that changed.`

// CombineCommand returns the combine command.
func CombineCommand() *cli.Command {
	return &cli.Command{
		Name:        "combine",
		Usage:       "propose names from what related files say, from reports of analyze and relate; changes nothing",
		ArgsUsage:   " ",
		Description: combineText,
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "from", Usage: "a report of analyze; may be given more than once"},
			&cli.StringFlag{Name: "relations", Usage: "the report of relate --from for the same files"},
			&cli.BoolFlag{Name: "verified-only", Usage: "leave out all names that rest on an uncertain relation"},
			&cli.StringFlag{Name: "verify", Value: string(app.VerifySize), Usage: "how to check that files are still the same: none, size or checksum"},
			&cli.IntFlag{Name: "name-bytes", Value: 80, Usage: "the most bytes in a name without its extension (1-80)"},
			&cli.BoolFlag{Name: "ascii-names", Usage: "use only ASCII letters in names"},
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "files checked in parallel (1-32)"},
			&cli.StringFlag{Name: "report", Usage: "write the full report to this new file as JSON; private"},
			&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON instead of a list; private"},
			&cli.BoolFlag{Name: "all", Usage: "also list files for which nothing is offered"},
			&cli.BoolFlag{Name: "quiet", Usage: "show no progress"},
		},
		Action: runCombine,
	}
}

func runCombine(c *cli.Context) error {
	if c.NArg() > 0 {
		return fmt.Errorf("combine reads reports and takes no files; what is %q?", c.Args().First())
	}
	if !c.IsSet("from") {
		return errors.New("combine requires --from with a report of analyze")
	}
	report := c.String("report")
	if report != "" {
		if _, err := os.Lstat(report); err == nil {
			return fmt.Errorf("the report %q exists already", report)
		}
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := app.CombineScan{Analyses: c.StringSlice("from"), Relations: c.String("relations"), Limit: c.Int("name-bytes"), ASCII: c.Bool("ascii-names"),
		VerifiedOnly: c.Bool("verified-only"), Verify: app.Verify(c.String("verify")), Workers: c.Int("workers")}
	if !c.Bool("quiet") {
		s.Tell = (&progress{out: os.Stderr}).tell
	}
	r, err := app.Combine(ctx, s)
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
		err = listCombination(os.Stdout, r, c.Bool("all"))
	}
	if err != nil {
		return err
	}
	if !r.Complete {
		return Incomplete{r.Incomplete}
	}
	return nil
}

// linkNames say how the source is related to the file.
var linkNames = map[string]string{
	string(relate.SameContent): "a file with the same bytes", string(relate.SamePixels): "a picture with the same pixels", string(relate.SameText): "a document with the same words",
}

func listCombination(w io.Writer, r app.Combination, all bool) error {
	out := &printer{w: w}
	paths := map[string]string{}
	for _, f := range r.Files {
		paths[f.ID] = f.Path
	}
	for _, f := range r.Others {
		paths[f.ID] = f.Path
	}
	hidden := 0
	for _, f := range r.Files {
		if f.Review == app.CareNone && !all {
			hidden++
			continue
		}
		out.f("%q\n", f.Path)
		if f.Own.Name == "" {
			out.f("  by itself: no name\n")
		} else {
			out.f("  by itself: %s [%s, %s]\n", f.Own.Filename, f.Own.Level, f.Own.Confidence)
		}
		for _, b := range f.Borrowed {
			if b.Use == evidence.UseRejected {
				if all {
					out.f("  not offered: %s, from %q: %s\n", b.Name, paths[b.Source], b.Why)
				}
				continue
			}
			kind := linkNames[b.Relation]
			if kind == "" {
				kind = "and the two are read as: " + readingNames[b.Reading]
			}
			out.f("  %s: %s [%s]\n", b.Use, b.Filename, b.Strength)
			out.f("    from %q, %s\n", paths[b.Source], kind)
			var claims []string
			for _, x := range b.Claims {
				claims = append(claims, fmt.Sprintf("%s %q", x.Is, evidence.Clip(x.Text, 60)))
			}
			out.f("    borrowed: %s\n    %s\n", strings.Join(claims, ", "), b.Why)
			for _, x := range b.Conflicts {
				out.f("    against it: %s\n", x)
			}
			for _, x := range b.Limits {
				out.f("    note: %s\n", x)
			}
		}
		if a := f.Apart; a != nil {
			out.f("  to tell versions apart: %s\n    %s: %q\n", a.Filename, a.Why, a.Adds)
		}
		if f.Shares > 0 {
			out.f("  %d other contents here would get the same name\n", f.Shares)
		}
		for _, x := range f.Refused {
			out.f("  nothing from %s", x.Link)
			if x.Files > 1 {
				out.f(" (%d files)", x.Files)
			}
			out.f(": %s\n", x.Why)
		}
	}
	for _, g := range r.Left {
		out.f("left out %q: %s\n", paths[g.File], g.Why)
	}
	g := r.Gains
	out.f("\n%d files: %d without a name, %d with a general one, %d with a good one\n", g.Files, g.Unnamed, g.Generic, g.Good)
	out.f("  without a name: %d have a proposal now, %d only an uncertain alternative\n", g.UnnamedProposed, g.UnnamedAlternative)
	out.f("  with a general name: %d have a proposal now, %d only an uncertain alternative\n", g.GenericProposed, g.GenericAlternative)
	out.f("  with a good name: all kept, %d with something more to look at\n", g.GoodOffered)
	x := g.Relations
	if n := x.Decisions[borrow.Ambiguous]; n > 0 {
		out.f("  %d have names that contradict each other\n", n)
	}
	if x.Several > 0 {
		out.f("  %d fit several others equally well, so nothing was borrowed\n", x.Several)
	}
	if x.Contradicted > 0 {
		out.f("  %d were offered nothing from a relation, because they say something else themselves\n", x.Contradicted)
	}
	if g.FromPictures > 0 {
		out.f("  %d offered names rest on a picture model alone\n", g.FromPictures)
	}
	for _, what := range slices.Sorted(maps.Keys(x.Refused)) {
		if n := x.Refused[what]; n > 0 {
			out.f("  %d relations of the kind %s lend nothing\n", n, what)
		}
	}
	for _, s := range slices.Sorted(maps.Keys(g.Spared)) {
		out.f("  copies did not repeat %s for %d files, %.1f s\n", s, g.Spared[s].Files, float64(g.Spared[s].Millis)/1000)
	}
	if hidden > 0 {
		out.f("%d more files have relations and nothing to offer; --all lists them\n", hidden)
	}
	if g.NeedReview > 0 {
		out.f("%d files are for you to check\n", g.NeedReview)
	}
	for _, why := range r.Incomplete {
		out.f("incomplete: %s\n", why)
	}
	out.f("%s\n", r.Note)
	return out.err
}
