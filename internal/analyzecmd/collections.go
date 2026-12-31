package analyzecmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

const collectionsText = `Shows which files seem to belong together, keeps what you decide about them,
and writes a plan with folders and names that you can edit. No file is moved,
copied, renamed or deleted, and nothing applies the plan.

  collections scan ./recovered      analyse and relate the files, and group them
  collections list                  what was found
  collections show ID               one collection, with the evidence
  collections review                go through them one after the other
  collections plan                  write plan.json with a place for every file
  collections check                 test plan.json after you edited it

Everything is kept in one private folder, "recovery-review" unless --dir says
otherwise. An ID can be shortened as long as it is clear. Put options before the
ID, as in "collections remove --members 2,3 ID".

Each collection has one stated reason, and a file can be in several. Nothing
leads from one kind of collection to another. Material that many files share,
such as logos, forms and licence texts, is listed apart and connects nothing.
Accepting a collection approves the grouping and nothing else.

Decisions are in decisions.json. They stop counting when a file or a relation
behind them changes, and list says so.

The exit status is 0, 1 for an error, and 3 for a valid result that is
incomplete, or a plan that still needs a decision.`

const defaultReview = "recovery-review"

func dirFlag() cli.Flag {
	return &cli.StringFlag{Name: "dir", Value: defaultReview, Usage: "the private folder with reports, decisions and plan"}
}

// CollectionsCommand returns the collections command.
func CollectionsCommand() *cli.Command {
	members := &cli.StringFlag{Name: "members", Usage: "numbers from collections show, such as 2,5-7"}
	filters := []cli.Flag{
		&cli.StringSliceFlag{Name: "kind", Usage: "only this kind, such as versions or damaged; may be given more than once"},
		&cli.StringFlag{Name: "strength", Usage: "only this strength: proven, likely or possible"},
		&cli.StringFlag{Name: "state", Usage: "only open, accepted, rejected, left or reviewed"},
		&cli.BoolFlag{Name: "doubtful", Usage: "only those with a contradiction or an undecided member"},
	}
	options := []cli.Flag{
		&cli.BoolFlag{Name: "transactions", Usage: "also suggest transactions from order, invoice and delivery numbers; tested on made-up papers only"},
		&cli.BoolFlag{Name: "identifying", Usage: "allow numbers and titles that may name a person or organisation in names of collections"},
	}
	decide := func(name, usage string, s collect.State) *cli.Command {
		return &cli.Command{Name: name, Usage: usage, ArgsUsage: "ID...", Flags: []cli.Flag{dirFlag()}, Action: func(c *cli.Context) error {
			return change(c, -1, func(*collect.View, *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
				return collect.Decide(s), nil
			})
		}}
	}
	return &cli.Command{
		Name:        "collections",
		Usage:       "review files that seem to belong together, and plan folders for them; changes nothing",
		Description: collectionsText,
		Subcommands: []*cli.Command{
			{Name: "scan", Usage: "analyse, relate and group the files of a folder; the usual start", ArgsUsage: "<file or directory>...", Flags: scanFlags(options), Action: collectScan},
			{Name: "build", Usage: "group files from finished reports of analyze and relate", ArgsUsage: " ", Flags: append([]cli.Flag{dirFlag(),
				&cli.StringSliceFlag{Name: "from", Usage: "a report of analyze (default names.json in --dir)"},
				&cli.StringFlag{Name: "relations", Usage: "the report of relate --from for the same files (default relations.json in --dir)"},
				&cli.StringFlag{Name: "combined", Usage: "a report of combine, for names of files without their own (default combined.json in --dir, if there)"},
				&cli.StringFlag{Name: "verify", Value: string(app.VerifySize), Usage: "how to check that files are still the same: none, size or checksum"},
				&cli.IntFlag{Name: "workers", Value: 4, Usage: "files checked in parallel (1-32)"},
				&cli.BoolFlag{Name: "quiet", Usage: "show no progress"}}, options...), Action: collectBuild},
			{Name: "list", Usage: "list collections, or files without one", ArgsUsage: " ", Flags: append([]cli.Flag{dirFlag(),
				&cli.BoolFlag{Name: "unassigned", Usage: "list files that are in no collection"},
				&cli.BoolFlag{Name: "undecided", Usage: "list files that fit several others equally well"},
				&cli.BoolFlag{Name: "common", Usage: "list material that many files share"},
				&cli.IntFlag{Name: "limit", Value: 40, Usage: "entries on a page (1-10000)"},
				&cli.IntFlag{Name: "page", Value: 1, Usage: "which page"},
				&cli.BoolFlag{Name: "json", Usage: "print as JSON; private"}}, filters...), Action: collectList},
			{Name: "show", Usage: "show members, names, evidence and order of a collection", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(),
				&cli.IntFlag{Name: "limit", Value: 40, Usage: "members on a page (1-10000)"}, &cli.IntFlag{Name: "page", Value: 1, Usage: "which page"}}, Action: collectShow},
			{Name: "review", Usage: "go through open collections and decide", ArgsUsage: " ", Flags: append([]cli.Flag{dirFlag()}, filters...), Action: collectReview},
			decide("accept", "say that these files belong together as stated", collect.Accepted),
			decide("reject", "say that they do not", collect.Rejected),
			decide("leave", "leave it open on purpose", collect.Left),
			{Name: "reviewed", Usage: "mark as looked at, without a decision", ArgsUsage: "ID...", Flags: []cli.Flag{dirFlag()}, Action: func(c *cli.Context) error {
				return change(c, -1, func(*collect.View, *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					return func(_ *collect.Item, d *collect.Decision) error { d.Reviewed = true; return nil }, nil
				})
			}},
			{Name: "rename", Usage: "give a collection a name", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), &cli.StringFlag{Name: "name", Required: true, Usage: "the name, also used for its folder"}}, Action: func(c *cli.Context) error {
				return change(c, 1, func(*collect.View, *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					return collect.Rename(c.String("name")), nil
				})
			}},
			{Name: "remove", Usage: "take members out", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members}, Action: func(c *cli.Context) error {
				return change(c, 1, func(v *collect.View, x *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					files, err := numbered(x, c.String("members"))
					return collect.Remove(files), err
				})
			}},
			{Name: "split", Usage: "move members into a collection of their own", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members, &cli.StringFlag{Name: "name", Usage: "name of the new one"}}, Action: func(c *cli.Context) error {
				return change(c, 1, func(v *collect.View, x *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					files, err := numbered(x, c.String("members"))
					return collect.Split(files, c.String("name")), err
				})
			}},
			{Name: "prefer", Usage: "choose the member to open first; the others are kept", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members}, Action: func(c *cli.Context) error {
				return change(c, 1, func(v *collect.View, x *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					files, err := numbered(x, c.String("members"))
					if err == nil && len(files) != 1 {
						err = errors.New("prefer needs one member")
					}
					if err != nil {
						return nil, err
					}
					return collect.Prefer(files[0]), nil
				})
			}},
			{Name: "merge", Usage: "put collections together, such as those of one project", ArgsUsage: "ID ID...", Flags: []cli.Flag{dirFlag(), &cli.StringFlag{Name: "name", Usage: "name of the new one"}}, Action: collectMerge},
			{Name: "reset", Usage: "forget decisions", ArgsUsage: "ID...", Flags: []cli.Flag{dirFlag()}, Action: collectReset},
			{Name: "plan", Usage: "write plan.json with a proposed folder and name for every file", ArgsUsage: " ", Flags: []cli.Flag{dirFlag(),
				&cli.BoolFlag{Name: "accepted-only", Usage: "let only accepted collections suggest folders"},
				&cli.StringFlag{Name: "verify", Value: string(app.VerifyChecksum), Usage: "how to check that files are still the same: size or checksum"},
				&cli.IntFlag{Name: "workers", Value: 4, Usage: "files checked in parallel (1-32)"},
				&cli.BoolFlag{Name: "again", Usage: "replace plan.json, with all edits in it"},
				&cli.BoolFlag{Name: "quiet", Usage: "show no progress"}}, Action: collectPlan},
			{Name: "check", Usage: "test an edited plan; applies nothing", ArgsUsage: " ", Flags: []cli.Flag{dirFlag(),
				&cli.StringFlag{Name: "plan", Usage: "the plan (default plan.json in --dir)"},
				&cli.StringFlag{Name: "output", Usage: "also look whether places exist already under this folder"},
				&cli.StringFlag{Name: "verify", Value: string(app.VerifyChecksum), Usage: "how to check that files are still the same: size or checksum"},
				&cli.IntFlag{Name: "workers", Value: 4, Usage: "files checked in parallel (1-32)"},
				&cli.BoolFlag{Name: "quiet", Usage: "show no progress"}}, Action: collectCheck},
		},
	}
}

// ---- making collections

// scanFlags are those of analyze that make sense for a whole workflow.
func scanFlags(options []cli.Flag) []cli.Flag {
	out := []cli.Flag{dirFlag(), &cli.BoolFlag{Name: "again", Usage: "replace the reports of an earlier scan; decisions stay as far as they still fit"},
		&cli.BoolFlag{Name: "no-pictures", Usage: "do not compare what pictures show, which takes the most time"}}
	drop := []string{"journal", "report", "json", "evidence", "check", "reuse-copies"}
	for _, f := range Command().Flags {
		if !slices.Contains(drop, f.Names()[0]) {
			out = append(out, f)
		}
	}
	return append(out, options...)
}

func options(c *cli.Context) collect.Options {
	return collect.Options{Transactions: c.Bool("transactions"), Identifying: c.Bool("identifying"), ASCII: c.Bool("ascii-names")}
}

func teller(c *cli.Context) func(app.Stage, int, int) {
	if c.Bool("quiet") {
		return nil
	}
	return (&progress{out: os.Stderr}).tell
}

// apart makes sure that a later scan does not analyse the reports.
func apart(dir string, roots []string) error {
	d, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, r := range roots {
		if rel, err := filepath.Rel(r, d); err == nil && filepath.IsLocal(rel) {
			return fmt.Errorf("the folder for the review, %q, is inside the files to analyse; choose another with --dir", dir)
		}
	}
	return nil
}

func collectScan(c *cli.Context) error {
	if c.NArg() == 0 {
		return errors.New("collections scan requires a file or directory")
	}
	var roots []string
	for _, a := range c.Args().Slice() {
		if _, err := os.Lstat(a); err != nil {
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("put the option %s before the files", a)
			}
			return err
		}
		// The review can go on from another folder.
		r, err := filepath.Abs(a)
		if err != nil {
			return err
		}
		roots = append(roots, r)
	}
	a, err := scanOf(c)
	if err != nil {
		return err
	}
	r, again := app.Review{Dir: c.String("dir")}, c.Bool("again")
	if err := apart(r.Dir, roots); err != nil {
		return err
	}
	if _, err := os.Lstat(r.File(app.CollectionsFile)); err == nil && !again {
		return fmt.Errorf("%q holds a scan already; use --again to replace it, or another --dir", r.Dir)
	}
	if err := r.Make(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// What was finished before an interruption is not done again.
	journal, err := vlm.OpenJournal(r.File("journal"))
	if err != nil {
		return err
	}
	defer journal.Close()
	tell := teller(c)
	a.Journal, a.Tell, a.Reuse = journal, tell, true
	names, err := app.Analyze(ctx, roots, a)
	if err != nil {
		return err
	}
	if err := r.Write(app.NamesFile, names, true); err != nil {
		return err
	}
	names = app.Analysis{} // it is read back from its report

	debug.SetMemoryLimit(int64(app.DefaultMemory+256) << 20) // as relate does
	s := app.RelateScan{Reports: []string{r.File(app.NamesFile)}, Inspect: true, Damaged: true, Text: true, Versions: true, References: true, Stated: true,
		Pictures: !c.Bool("no-pictures"), Crops: !c.Bool("no-pictures"), Limits: parts.Defaults, TextLimits: doctext.Defaults, Workers: a.Workers, Budget: a.Budget, Memory: app.DefaultMemory, Journal: journal, Tell: tell}
	relations, err := app.Relate(ctx, nil, s)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return err
	}
	if err := r.Write(app.RelationsFile, relations, true); err != nil {
		return err
	}
	relations = app.Relations{}
	combined, err := app.Combine(ctx, app.CombineScan{Analyses: []string{r.File(app.NamesFile)}, Relations: r.File(app.RelationsFile), Limit: a.Limit, ASCII: a.ASCII, Verify: app.VerifySize, Workers: a.Workers, Tell: tell})
	if err != nil {
		return err
	}
	if err := r.Write(app.CombinedFileIn, combined, true); err != nil {
		return err
	}
	return collectFrom(ctx, r, app.CollectScan{Analyses: []string{r.File(app.NamesFile)}, Relations: r.File(app.RelationsFile), Combined: r.File(app.CombinedFileIn), Verify: app.VerifySize, Workers: a.Workers, Options: options(c), Tell: tell})
}

func collectBuild(c *cli.Context) error {
	if c.NArg() > 0 {
		return fmt.Errorf("build reads reports and takes no files; what is %q?", c.Args().First())
	}
	r := app.Review{Dir: c.String("dir")}
	s := app.CollectScan{Analyses: c.StringSlice("from"), Relations: c.String("relations"), Combined: c.String("combined"), Verify: app.Verify(c.String("verify")), Workers: c.Int("workers"), Options: options(c), Tell: teller(c)}
	if len(s.Analyses) == 0 {
		s.Analyses = []string{r.File(app.NamesFile)}
	}
	if s.Relations == "" {
		s.Relations = r.File(app.RelationsFile)
	}
	if s.Combined == "" && !c.IsSet("from") {
		if _, err := os.Lstat(r.File(app.CombinedFileIn)); err == nil {
			s.Combined = r.File(app.CombinedFileIn)
		}
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return collectFrom(ctx, r, s)
}

func collectFrom(ctx context.Context, r app.Review, s app.CollectScan) error {
	report, err := app.Collect(ctx, s)
	if err != nil {
		return err
	}
	if err := r.Make(); err != nil {
		return err
	}
	// Collections follow from the reports alone, so they can be replaced.
	if err := r.Write(app.CollectionsFile, report, true); err != nil {
		return err
	}
	b, err := r.Book()
	if err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	summarize(out, collect.Look(&report, b, nil))
	out.f("next: collections list, collections show ID, or collections review\n")
	if out.err != nil {
		return out.err
	}
	if !report.Complete {
		return Incomplete{report.Incomplete}
	}
	return nil
}

// ---- looking at them

func open(c *cli.Context) (app.Review, *collect.Book, *collect.View, error) {
	r := app.Review{Dir: c.String("dir")}
	report, err := r.Collections()
	if err != nil {
		return r, nil, nil, err
	}
	b, err := r.Book()
	if err != nil {
		return r, nil, nil, err
	}
	return r, b, collect.Look(report, b, nil), nil
}

func summarize(out *printer, v *collect.View) {
	s := v.Report.Summary
	states, reviewed, open := map[collect.State]int{}, 0, 0
	for _, i := range v.Items {
		states[i.State]++
		if i.Reviewed {
			reviewed++
		}
		if i.State == collect.Undecided && !i.Reviewed && i.Into == "" {
			open++
		}
	}
	out.f("%d files with %d different contents, %d collections\n", s.Files, s.Contents, len(v.Report.Collections))
	for _, k := range collect.Kinds {
		if n := s.Collections[k]; n > 0 {
			out.f("  %-17s %5d  %s\n", k, n, k.Why())
		}
	}
	out.f("  %d have a title; the others go by their id\n", s.Named)
	out.f("  %d files are in no collection, %d in several, %d fit several others and joined none\n", len(v.Unassigned()), s.Several, s.Undecided)
	if n := len(v.Report.Common); n > 0 {
		out.f("  %d kinds of common material connect nothing; list --common shows them\n", n)
	}
	out.f("decisions: accepted=%d rejected=%d left-open=%d reviewed=%d to-review=%d\n", states[collect.Accepted], states[collect.Rejected], states[collect.Left], reviewed, open)
	for _, x := range v.Stale {
		out.f("a decision no longer counts (%s %s): %s\n", x.Collection, x.State, x.Why)
	}
	for _, g := range v.Report.Left[:min(len(v.Report.Left), 10)] {
		out.f("left out %q: %s\n", g.File, g.Why)
	}
	for _, why := range v.Report.Incomplete {
		out.f("incomplete: %s\n", why)
	}
}

func filter(c *cli.Context, v *collect.View) ([]*collect.Item, error) {
	kinds, sure, state := c.StringSlice("kind"), c.String("strength"), c.String("state")
	for _, k := range kinds {
		if k != string(collect.Manual) && !slices.Contains(collect.Kinds, collect.Kind(k)) {
			return nil, fmt.Errorf("there is no kind %q; there are manual, %s", k, strings.Trim(fmt.Sprint(collect.Kinds), "[]"))
		}
	}
	if sure != "" && !slices.Contains([]string{"proven", "likely", "possible"}, sure) {
		return nil, fmt.Errorf("the strength can be proven, likely or possible, not %q", sure)
	}
	if state != "" && !slices.Contains([]string{"open", "accepted", "rejected", "left", "reviewed"}, state) {
		return nil, fmt.Errorf("the state can be open, accepted, rejected, left or reviewed, not %q", state)
	}
	var out []*collect.Item
	for _, i := range v.Items {
		doubt := len(i.Conflicts) > 0 || slices.ContainsFunc(i.Members, func(m collect.Member) bool { return m.Undecided || len(m.Against) > 0 })
		switch {
		case len(kinds) > 0 && !slices.Contains(kinds, string(i.Kind)),
			sure != "" && string(i.Strength) != sure,
			state == "open" && (i.State != collect.Undecided || i.Reviewed || i.Into != ""),
			state == "reviewed" && !i.Reviewed,
			state != "" && state != "open" && state != "reviewed" && string(i.State) != state,
			c.Bool("doubtful") && !doubt:
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

// page returns the part of a list to show and tells what is left.
func page[T any](c *cli.Context, all []T) (from int, some []T, err error) {
	limit, n := c.Int("limit"), c.Int("page")
	if limit < 1 || limit > 10000 || n < 1 {
		return 0, nil, errors.New("--limit must be 1-10000 and --page at least 1")
	}
	from = min(len(all), min(n-1, len(all))*limit)
	return from, all[from:min(len(all), from+limit)], nil
}

func more(out *printer, from, shown, all int) {
	if from+shown < all || from > 0 {
		out.f("%d to %d of %d; --page and --limit show others\n", min(from+1, all), from+shown, all)
	}
}

func collectList(c *cli.Context) error {
	if c.NArg() > 0 {
		return fmt.Errorf("list takes no arguments; put options first, and use show for %q", c.Args().First())
	}
	_, _, v, err := open(c)
	if err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	path := func(id string) string { return v.File(id).Path }
	print := func(x any) error {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		return e.Encode(x)
	}
	switch {
	case c.Bool("unassigned"):
		all := v.Unassigned()
		from, some, err := page(c, all)
		if err != nil {
			return err
		}
		if c.Bool("json") {
			return print(some)
		}
		for _, f := range some {
			out.f("%q%s\n", f.Path, proposed(f))
		}
		more(out, from, len(some), len(all))
		out.f("%d files are in no collection\n", len(all))
	case c.Bool("undecided"):
		all := v.Report.Open
		from, some, err := page(c, all)
		if err != nil {
			return err
		}
		if c.Bool("json") {
			return print(some)
		}
		for _, o := range some {
			out.f("%q fits %d others, as %s: %s\n", path(o.File), o.Fits, o.How, o.Why)
			for _, id := range o.Candidates {
				out.f("  perhaps %q\n", path(id))
			}
			for _, id := range o.Collections {
				out.f("  see %s\n", id)
			}
		}
		more(out, from, len(some), len(all))
	case c.Bool("common"):
		all := v.Report.Common
		from, some, err := page(c, all)
		if err != nil {
			return err
		}
		if c.Bool("json") {
			return print(some)
		}
		for _, x := range some {
			out.f("%s: %s\n", x.What, x.Why)
			for _, id := range x.Files {
				out.f("  %q\n", path(id))
			}
			if n := x.Count - len(x.Files); n > 0 {
				out.f("  and %d more\n", n)
			}
		}
		more(out, from, len(some), len(all))
	default:
		all, err := filter(c, v)
		if err != nil {
			return err
		}
		from, some, err := page(c, all)
		if err != nil {
			return err
		}
		if c.Bool("json") {
			return print(some)
		}
		for _, i := range some {
			line(out, i)
		}
		more(out, from, len(some), len(all))
		summarize(out, v)
	}
	return out.err
}

func status(i *collect.Item) string {
	s := string(i.State)
	switch {
	case i.Into != "":
		s = "part of " + i.Into
	case s == "" && i.Reviewed:
		s = "reviewed"
	case s == "":
		s = "open"
	}
	if i.Edited {
		s += ", edited"
	}
	return s
}

func line(out *printer, i *collect.Item) {
	name := ""
	if !i.Neutral {
		name = "  " + strconv.Quote(i.Name)
	}
	mark := ""
	if len(i.Review) > 0 {
		mark = "  ! " + strings.Join(i.Review, "; ")
	}
	out.f("%s%s  %d files  [%s, %s]%s\n", i.ID, name, i.Files, i.Strength, status(i), mark)
}

func proposed(f *collect.File) string {
	switch {
	case f.Filename == "":
		return "  no name proposed"
	case f.Borrowed:
		return fmt.Sprintf("  proposed: %q, from a related file", f.Filename)
	}
	return fmt.Sprintf("  proposed: %q", f.Filename)
}

func detail(out *printer, v *collect.View, i *collect.Item, from int, members []collect.Member) {
	path := func(id string) string { return v.File(id).Path }
	line(out, i)
	if i.Kind.Why() != "" {
		out.f("why: %s\n", i.Kind.Why())
	}
	if i.Kind.Limit() != "" {
		out.f("but: %s\n", i.Kind.Limit())
	}
	out.f("name: %s\n", i.NameWhy)
	for _, t := range i.OtherName {
		out.f("  perhaps %q, from %d: %s\n", t.Name, t.Sources, t.Why)
	}
	for _, e := range i.Evidence {
		out.f("evidence: %s\n", e)
	}
	for _, x := range i.Conflicts {
		out.f("against it: %s\n", x)
	}
	if look := i.Prefer; look != "" {
		out.f("open first: %q, your choice\n", path(look))
	} else if i.Look != "" {
		out.f("open first: %q\n", path(i.Look))
	}
	for n, m := range members {
		f := v.File(m.File)
		out.f("%3d %q%s\n", from+n+1, f.Path, proposed(f))
		if m.How == "center" {
			out.f("      the others were compared with this one\n")
		} else if m.How != "" {
			how := cmpName(m.How)
			out.f("      %s [%s]\n", how, m.Strength)
		}
		if m.States != "" {
			out.f("      states: %s\n", m.States)
		}
		for _, e := range m.Evidence {
			out.f("      because %s\n", e)
		}
		for _, e := range m.Against {
			out.f("      against it: %s\n", e)
		}
		for _, e := range m.Notes {
			out.f("      note: %s\n", e)
		}
		if m.Undecided {
			out.f("      undecided: it fits another collection of this kind as well\n")
		}
		if m.Also > 0 {
			out.f("      also in %d other collections\n", m.Also)
		}
		if m.Copies > 0 {
			out.f("      with %d more copies\n", m.Copies)
		}
	}
	if i.Kind == collect.Versions {
		out.f("order: %s\n", map[string]string{"complete": "stated for all", "partial": "stated for some", "none": "not stated", "": "not looked for"}[i.Order])
		for n, s := range i.Steps {
			if n == 40 {
				out.f("  and %d more steps, in %s\n", len(i.Steps)-n, app.CollectionsFile)
				break
			}
			out.f("  %q is earlier than %q: %s\n", path(s.Earlier), path(s.Later), strings.Join(s.Because, "; "))
		}
	}
}

func cmpName(how string) string {
	if s := readingNames[how]; s != "" {
		return "read as " + s
	}
	if s := phrases[relate.Type(how)]; s != "" {
		return "it " + s + " the first one"
	}
	return how
}

func collectShow(c *cli.Context) error {
	if c.NArg() != 1 {
		return errors.New("show requires one ID; put options before it")
	}
	_, _, v, err := open(c)
	if err != nil {
		return err
	}
	i, err := v.Find(c.Args().First())
	if err != nil {
		return err
	}
	from, some, err := page(c, i.Members)
	if err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	detail(out, v, i, from, some)
	more(out, from, len(some), len(i.Members))
	return out.err
}

// ---- deciding

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// numbered reads a list such as 2,5-7 against the members as shown.
func numbered(x *collect.Item, list string) ([]string, error) {
	var out []string
	for _, p := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		a, b, isRange := strings.Cut(p, "-")
		if !isRange {
			b = a
		}
		from, err := strconv.Atoi(a)
		to, err2 := strconv.Atoi(b)
		if err != nil || err2 != nil || from < 1 || to < from || to > len(x.Members) {
			return nil, fmt.Errorf("%q is no member; %s has the numbers 1 to %d", p, x.ID, len(x.Members))
		}
		for n := from; n <= to; n++ {
			if id := x.Members[n-1].File; !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("--members is needed, with numbers from collections show")
	}
	return out, nil
}

type editor func(*collect.View, *collect.Item) (func(*collect.Item, *collect.Decision) error, error)

func change(c *cli.Context, most int, how editor) error {
	ids := c.Args().Slice()
	if len(ids) == 0 || most > 0 && len(ids) > most {
		return errors.New("an ID is needed; put options before it")
	}
	r, b, v, err := open(c)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if strings.HasPrefix(id, "-") {
			return fmt.Errorf("put the option %s before the ID", id)
		}
		if err := edit(v, b, id, how, os.Stdout); err != nil {
			return err // nothing was written yet
		}
	}
	if err := r.Keep(b); err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	v = collect.Look(v.Report, b, nil)
	for _, id := range ids {
		if i, err := v.Find(id); err == nil {
			line(out, i)
		}
	}
	return out.err
}

func edit(v *collect.View, b *collect.Book, id string, how editor, w io.Writer) error {
	x, err := v.Find(id)
	if err != nil {
		return err
	}
	f, err := how(v, x)
	if err != nil {
		return err
	}
	dropped, err := v.Edit(b, x.ID, now(), f)
	if dropped {
		fmt.Fprintf(w, "the earlier decision about %s was about other files or relations, so it was dropped\n", x.ID)
	}
	return err
}

func collectMerge(c *cli.Context) error {
	r, b, v, err := open(c)
	if err != nil {
		return err
	}
	id, err := v.Merge(b, c.Args().Slice(), c.String("name"), now())
	if err != nil {
		return err
	}
	if err := r.Keep(b); err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	if i, err := collect.Look(v.Report, b, nil).Find(id); err == nil {
		line(out, i)
	}
	return out.err
}

func collectReset(c *cli.Context) error {
	r, b, v, err := open(c)
	if err != nil {
		return err
	}
	if c.NArg() == 0 {
		return errors.New("an ID is needed")
	}
	for _, id := range c.Args().Slice() {
		// A decision about something that is not found any more has its full id.
		if x, err := v.Find(id); err == nil {
			id = x.ID
		}
		if !b.Reset(id) {
			return fmt.Errorf("there is no decision about %q", id)
		}
	}
	return r.Keep(b)
}

const reviewHelp = `  a accept   r reject   l leave open   s skip   q quit
  n NAME     give it a name          x 2,5-7   take members out
  p 3        open this one first     d         show all members
`

func collectReview(c *cli.Context) error {
	r, b, v, err := open(c)
	if err != nil {
		return err
	}
	if !c.IsSet("state") {
		if err := c.Set("state", "open"); err != nil {
			return err
		}
	}
	todo, err := filter(c, v)
	if err != nil {
		return err
	}
	return review(r, b, v, todo, os.Stdin, os.Stdout)
}

// review asks about one collection after the other, and keeps every answer at
// once.
func review(r app.Review, b *collect.Book, v *collect.View, todo []*collect.Item, in io.Reader, w io.Writer) error {
	out, lines := &printer{w: w}, bufio.NewScanner(in)
	out.f("%d collections to look at. Accepting one changes no file.\n%s", len(todo), reviewHelp)
	decided := 0
next:
	for n, t := range todo {
		i, err := v.Find(t.ID)
		if err != nil {
			return err
		}
		show := func(most int) {
			out.f("\n%d of %d\n", n+1, len(todo))
			some := i.Members[:min(len(i.Members), most)]
			detail(out, v, i, 0, some)
			if rest := len(i.Members) - len(some); rest > 0 {
				out.f("and %d more members; d shows them\n", rest)
			}
		}
		show(12)
		for {
			out.f("> ")
			if out.err != nil {
				return out.err
			}
			if !lines.Scan() {
				out.f("\n")
				break next
			}
			cmd, arg, _ := strings.Cut(strings.TrimSpace(lines.Text()), " ")
			arg = strings.TrimSpace(arg)
			var how editor
			just := func(f func(*collect.Item, *collect.Decision) error) editor {
				return func(*collect.View, *collect.Item) (func(*collect.Item, *collect.Decision) error, error) {
					return f, nil
				}
			}
			done := false
			switch cmd {
			case "a":
				how, done = just(collect.Decide(collect.Accepted)), true
			case "r":
				how, done = just(collect.Decide(collect.Rejected)), true
			case "l":
				how, done = just(collect.Decide(collect.Left)), true
			case "n":
				how = just(collect.Rename(arg))
			case "x", "p":
				files, err := numbered(i, arg)
				if err == nil && cmd == "p" && len(files) != 1 {
					err = errors.New("p needs one number")
				}
				if err != nil {
					out.f("%s\n", err)
					continue
				}
				if how = just(collect.Remove(files)); cmd == "p" {
					how = just(collect.Prefer(files[0]))
				}
			case "d":
				show(len(i.Members))
				continue
			case "s":
				continue next
			case "q":
				break next
			default:
				out.f("%s", reviewHelp)
				continue
			}
			if err := edit(v, b, i.ID, how, w); err != nil {
				out.f("%s\n", err)
				continue
			}
			if err := r.Keep(b); err != nil {
				return err
			}
			v = collect.Look(v.Report, b, nil)
			if done {
				decided++
				continue next
			}
			if i, err = v.Find(i.ID); err != nil {
				return err
			}
			line(out, i)
		}
	}
	out.f("%d decided. Next: collections plan\n", decided)
	if err := lines.Err(); err != nil {
		return err
	}
	return out.err
}

// ---- the plan

func verifyFlag(c *cli.Context) (app.Verify, error) {
	how := app.Verify(c.String("verify"))
	if how != app.VerifySize && how != app.VerifyChecksum {
		return how, fmt.Errorf("files can be verified by size or checksum here, not %q", how)
	}
	if n := c.Int("workers"); n < 1 || n > 32 {
		return how, errors.New("workers must be 1-32")
	}
	return how, nil
}

func collectPlan(c *cli.Context) error {
	if c.NArg() > 0 {
		return errors.New("plan takes no arguments")
	}
	how, err := verifyFlag(c)
	if err != nil {
		return err
	}
	r, b, v, err := open(c)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(r.File(app.PlanFile)); err == nil && !c.Bool("again") {
		return fmt.Errorf("%q exists already and may hold your edits; use --again to replace it", r.File(app.PlanFile))
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	gone, err := app.Changed(ctx, v.Report.Files, how, c.Int("workers"), teller(c))
	if err != nil {
		return err
	}
	v = collect.Look(v.Report, b, gone)
	p := app.NewPlan(v, c.Bool("accepted-only"))
	if wrong, _ := collect.Check(&p, v.Report); len(wrong) > 0 {
		return fmt.Errorf("the plan would not be valid, so it was not written: %q: %s", wrong[0].Source, wrong[0].Why)
	}
	if err := r.Write(app.PlanFile, p, c.Bool("again")); err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	folders, actions, reviewed, collided := map[string]int{}, map[collect.Action]int{}, 0, 0
	for _, x := range p.Items {
		actions[x.Action]++
		if x.Action == collect.Place {
			folders[x.Folder]++
		}
		if x.Reviewed {
			reviewed++
		}
		if x.Collided != "" {
			collided++
		}
	}
	names := slices.Sorted(maps.Keys(folders))
	for _, n := range names[:min(len(names), 60)] {
		out.f("%5d  %s/\n", folders[n], n)
	}
	if len(names) > 60 {
		out.f("       and %d more folders\n", len(names)-60)
	}
	for _, x := range v.Stale {
		out.f("a decision no longer counts (%s %s): %s\n", x.Collection, x.State, x.Why)
	}
	out.f("%d files: %d with a place, %d for you to choose, %d stay where they are\n", len(p.Items), actions[collect.Place], actions[collect.Choose], actions[collect.Keep])
	out.f("%d places follow from an accepted collection, %d filenames got a number because they were taken\n", reviewed, collided)
	if len(p.Left) > 0 {
		out.f("%d files are not in the plan, because they changed or could not be read\n", len(p.Left))
	}
	out.f("written to %q. %s\n", r.File(app.PlanFile), p.Note)
	if out.err != nil {
		return out.err
	}
	if n := actions[collect.Choose]; n > 0 || len(gone) > 0 || len(p.Left) > 0 {
		return Incomplete{[]string{fmt.Sprintf("%d files need a folder from you, %d changed, %d are not in the plan", n, len(gone), len(p.Left))}}
	}
	return nil
}

func collectCheck(c *cli.Context) error {
	if c.NArg() > 0 {
		return errors.New("check takes no arguments; name another plan with --plan")
	}
	how, err := verifyFlag(c)
	if err != nil {
		return err
	}
	r := app.Review{Dir: c.String("dir")}
	report, err := r.Collections()
	if err != nil {
		return err
	}
	file := c.String("plan")
	if file == "" {
		file = r.File(app.PlanFile)
	}
	p, err := app.ReadPlan(file)
	if err != nil {
		return err
	}
	wrong, open := collect.Check(p, report)
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	gone, err := app.Changed(ctx, report.Files, how, c.Int("workers"), teller(c))
	if err != nil {
		return err
	}
	for _, x := range p.Items {
		if why := gone[x.ID]; why != "" && x.Action != collect.Keep {
			wrong = append(wrong, collect.Problem{Source: x.Source, Why: why})
		}
	}
	if dir := c.String("output"); dir != "" && len(wrong) == 0 {
		wrong = app.CheckOutput(p, dir)
	}
	out := &printer{w: os.Stdout}
	tell := func(title string, all []collect.Problem) {
		for n, x := range all {
			if n == 40 {
				out.f("%s: and %d more\n", title, len(all)-n)
				break
			}
			out.f("%s: %q: %s\n", title, x.Source, x.Why)
		}
	}
	tell("wrong", wrong)
	tell("open", open)
	if out.err != nil {
		return out.err
	}
	if len(wrong) > 0 {
		return fmt.Errorf("the plan is not valid: %d problems", len(wrong))
	}
	if len(open) > 0 {
		return Incomplete{[]string{fmt.Sprintf("%d files still need a folder", len(open))}}
	}
	out.f("the plan is valid: %d files, each with one place or left where it is. Nothing was applied\n", len(p.Items))
	return out.err
}
