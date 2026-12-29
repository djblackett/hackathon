package analyzecmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

const relateText = `Finds files with the same content and, with --inspect, files that also occur
inside documents and archives, and files that state something checkable about
another one, such as checksum lists and XMP sidecars.

With --damaged it also finds files that are the beginning of a longer one, and
files of 64 KB or more that hold many equal parts. Whether that means a cut-off
copy, a damaged copy or a fragment is a reading of those bytes, shown apart from
them and never as proven.

Give files or folders, or --from with a report of analyze. A report already
holds the checksums, so without --inspect no file is opened.

  proven        equal checksums
  likely        a stored id fits exactly one file, and nothing speaks against it
  possible      only a stored name fits, or something speaks against it
  insufficient  several files fit equally well

Equal content does not say which file is the original. This command deletes,
moves and renames nothing, and uses no model and no network.

The exit status is 0 for a complete run, 1 for an error, and 3 for a valid but
incomplete report.`

// RelateCommand returns the relate command.
func RelateCommand() *cli.Command {
	d := parts.Defaults
	return &cli.Command{
		Name:        "relate",
		Usage:       "find copies, embedded copies and companions among files; changes nothing",
		ArgsUsage:   "<file or directory>...",
		Description: relateText,
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "from", Usage: "use the checksums in this report of analyze instead of reading files"},
			&cli.BoolFlag{Name: "inspect", Usage: "look inside files for embedded copies and statements about other files"},
			&cli.BoolFlag{Name: "damaged", Usage: "also find cut-off copies, damaged copies and fragments; reads every larger file"},
			&cli.IntFlag{Name: "max-entries", Value: d.Entries, Usage: "with --inspect, components compared per file"},
			&cli.IntFlag{Name: "max-expand", Value: int(d.Total >> 20), Usage: "with --inspect, megabytes that one file may expand to"},
			&cli.DurationFlag{Name: "file-time", Value: d.Time, Usage: "with --inspect, time for one file"},
			&cli.DurationFlag{Name: "budget", Usage: "start nothing new after this time, such as 30m (0 for no limit)"},
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "files read in parallel (1-32)"},
			&cli.StringFlag{Name: "journal", Usage: "keep what was found inside files in this file for later runs; private, and may be the journal of analyze"},
			&cli.StringFlag{Name: "report", Usage: "write the full report to this new file as JSON; private"},
			&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON instead of a list; private"},
			&cli.BoolFlag{Name: "digests", Usage: "include checksums in the report; they let others recognise a file that they also have"},
			&cli.BoolFlag{Name: "all", Usage: "list every file of large groups"},
			&cli.BoolFlag{Name: "quiet", Usage: "show no progress"},
		},
		Action: runRelate,
	}
}

func runRelate(c *cli.Context) error {
	if c.NArg() == 0 && !c.IsSet("from") {
		return errors.New("relate requires a file or directory, or --from")
	}
	for _, a := range c.Args().Slice() {
		if _, err := os.Lstat(a); err != nil && strings.HasPrefix(a, "-") {
			return fmt.Errorf("put the option %s before the files", a)
		}
	}
	s := app.RelateScan{Reports: c.StringSlice("from"), Inspect: c.Bool("inspect"), Damaged: c.Bool("damaged"), Limits: parts.Defaults, Workers: c.Int("workers"), Budget: c.Duration("budget"), Digests: c.Bool("digests")}
	for _, name := range []string{"max-entries", "max-expand", "file-time", "journal"} {
		if c.IsSet(name) && !s.Inspect {
			return fmt.Errorf("--%s has no use without --inspect", name)
		}
	}
	s.Limits.Entries, s.Limits.Total, s.Limits.Time = c.Int("max-entries"), int64(c.Int("max-expand"))<<20, c.Duration("file-time")
	report := c.String("report")
	if report != "" {
		if _, err := os.Lstat(report); err == nil {
			return fmt.Errorf("the report %q exists already", report)
		}
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if s.Inspect {
		journal, err := vlm.OpenJournal(c.String("journal"))
		if err != nil {
			return err
		}
		defer journal.Close()
		s.Journal = journal
	}
	bar := &progress{out: os.Stderr}
	if !c.Bool("quiet") {
		s.Tell = bar.tell
	}
	r, err := app.Relate(ctx, c.Args().Slice(), s)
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
		err = listRelations(os.Stdout, r, c.Bool("all"))
	}
	if err != nil {
		return err
	}
	if !r.Complete {
		return Incomplete{r.Incomplete}
	}
	return nil
}

func size(n int64) string {
	units := []string{"bytes", "KB", "MB", "GB", "TB"}
	f, u := float64(n), 0
	for f >= 1000 && u < len(units)-1 {
		f, u = f/1000, u+1
	}
	if u == 0 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[u])
}

var phrases = map[relate.Type]string{
	relate.Holds: "holds", relate.Lists: "states the checksum of", relate.Describes: "describes", relate.PreviewOf: "is a preview of",
	relate.DerivedFrom: "says it was made from", relate.Mentions: "refers by name to",
	relate.PrefixOf: "is the beginning of", relate.PaddedOf: "is, apart from zeros at its end, the beginning of", relate.SharesSegments: "shares parts with",
}

var readingNames = map[string]string{"cut-off": "a cut-off copy", "damaged-copy": "a damaged copy", "fragment": "a fragment", "related": "possibly related"}

func listRelations(w io.Writer, r app.Relations, all bool) error {
	out := &printer{w: w}
	paths := map[string]string{}
	for _, f := range r.Files {
		paths[f.ID] = f.Path
	}
	copies := func(id string) string {
		if id == "" {
			return ""
		}
		return " (" + id + ")"
	}
	for _, g := range r.Copies {
		out.f("%s: %d files with the same %s\n", g.ID, len(g.Files), size(g.Bytes))
		out.f("  look at %q, %s\n", paths[g.Look], g.LookWhy)
		shown := 0
		for _, id := range g.Files {
			if id == g.Look {
				continue
			}
			if shown++; shown > 9 && !all {
				out.f("  and %d more; --all lists them\n", len(g.Files)-shown)
				break
			}
			out.f("  same as %q\n", paths[id])
		}
		for _, l := range g.Linked {
			out.f("  one file with %d paths:", len(l))
			for _, id := range l[:min(len(l), 10)] {
				out.f(" %q", paths[id])
			}
			out.f("\n")
		}
		for _, n := range g.Notes {
			out.f("  note: %s\n", n)
		}
	}
	for _, x := range r.Relations {
		if x.To != "" {
			out.f("%q%s %s %q%s [%s]\n", paths[x.From], copies(x.FromCopies), phrases[x.Type], paths[x.To], copies(x.ToCopies), x.Strength)
		} else {
			which := "one of %d files"
			switch x.Type {
			case relate.PrefixOf, relate.PaddedOf:
				which = "%d different files"
			case relate.SharesSegments:
				which = "%d files about equally"
			}
			out.f("%q%s %s "+which+" [%s]\n", paths[x.From], copies(x.FromCopies), phrases[x.Type], x.Fits, x.Strength)
			for _, id := range x.Candidates {
				out.f("  perhaps %q\n", paths[id])
			}
		}
		for _, e := range x.Evidence {
			out.f("  %s, at %s", e.What, e.At)
			if e.More > 0 {
				out.f(" and %d more places", e.More)
			}
			if e.Name != "" {
				out.f(", stored name %q", e.Name)
			}
			out.f("\n")
		}
		for _, c := range x.Conflicts {
			out.f("  against it: %s\n", c)
		}
		if x.Reading != nil {
			out.f("  read as %s [%s]:", readingNames[x.Reading.What], x.Reading.Strength)
			out.f(" %s\n", strings.Join(x.Reading.Because, "; "))
		}
		for _, l := range x.Limits {
			out.f("  note: %s\n", l)
		}
	}
	for _, x := range r.Shared {
		out.f("%d files hold the same component of %s, which is no file here [proven]\n", len(x.In), size(x.Bytes))
		for i, p := range x.In {
			if i == 10 && !all {
				out.f("  and %d more; --all lists them\n", len(x.In)-i)
				break
			}
			out.f("  %q%s at %s\n", paths[p.File], copies(p.Copies), p.At)
		}
	}
	gaps := func(title string, all []relate.Gap) {
		for _, g := range all {
			what := title
			if g.Outcome != "" {
				what = string(g.Outcome)
			}
			out.f("%q: %s", paths[g.File], what)
			if g.Why != "" {
				out.f(", %s", g.Why)
			}
			keys := make([]string, 0, len(g.Skipped))
			for k := range g.Skipped {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				out.f("; %s: %d", k, g.Skipped[k])
			}
			out.f("\n")
		}
	}
	gaps("not compared", r.Unread)
	gaps("not looked into completely", r.Partly)

	t := r.Summary
	out.f("\nfiles=%d unique=%d empty=%d not-compared=%d\n", t.Files, t.Unique, t.Empty, t.Unread)
	out.f("copies: groups=%d files=%d, %s beyond one copy each\n", t.Groups, t.Instances, size(t.Spare))
	if t.Reclaimable != nil {
		out.f("storage: %d paths share theirs; without them %s are stored more than once. How much a file system would free can differ\n", t.Linked, size(*t.Reclaimable))
	}
	if t.Looked > 0 {
		out.f("looked into %d different contents, with %d components\n", t.Looked, t.Parts)
	}
	for _, k := range []relate.Type{relate.Holds, relate.Lists, relate.Describes, relate.PreviewOf, relate.DerivedFrom, relate.Mentions, relate.PrefixOf, relate.PaddedOf, relate.SharesSegments} {
		if len(t.Relations[k]) == 0 && t.Unmatched[k] == 0 {
			continue
		}
		out.f("%s:", k)
		for _, s := range []relate.Strength{relate.Proven, relate.Likely, relate.Possible, relate.Insufficient} {
			if n := t.Relations[k][s]; n > 0 {
				out.f(" %s=%d", s, n)
			}
		}
		out.f(" without-a-file-here=%d\n", t.Unmatched[k])
	}
	if len(t.Readings) > 0 {
		out.f("readings:")
		for _, s := range []relate.Strength{relate.Likely, relate.Possible, relate.Insufficient} {
			out.f(" %s=%d", s, t.Readings[s])
		}
		out.f("\n")
	}
	for _, x := range r.NotLooked {
		out.f("not looked for: %s\n", x)
	}
	for _, why := range r.Incomplete {
		out.f("incomplete: %s\n", why)
	}
	out.f("%.1f s. %s\n", float64(r.Millis)/1000, r.Note)
	return out.err
}
