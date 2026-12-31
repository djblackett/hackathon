package analyzecmd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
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
	decide := func(name, usage string, do engine.Do) *cli.Command {
		return &cli.Command{Name: name, Usage: usage, ArgsUsage: "ID...", Flags: []cli.Flag{dirFlag()}, Action: func(c *cli.Context) error {
			return change(c, -1, engine.Change{Do: do})
		}}
	}
	// edit is about one collection, and some of its members or its name.
	edit := func(do engine.Do) cli.ActionFunc {
		return func(c *cli.Context) error { return change(c, 1, engine.Change{Do: do, Name: c.String("name")}) }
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
			decide("accept", "say that these files belong together as stated", engine.DoAccept),
			decide("reject", "say that they do not", engine.DoReject),
			decide("leave", "leave it open on purpose", engine.DoLeave),
			decide("reviewed", "mark as looked at, without a decision", engine.DoReviewed),
			{Name: "rename", Usage: "give a collection a name", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), &cli.StringFlag{Name: "name", Required: true, Usage: "the name, also used for its folder"}}, Action: edit(engine.DoRename)},
			{Name: "remove", Usage: "take members out", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members}, Action: edit(engine.DoRemove)},
			{Name: "split", Usage: "move members into a collection of their own", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members, &cli.StringFlag{Name: "name", Usage: "name of the new one"}}, Action: edit(engine.DoSplit)},
			{Name: "prefer", Usage: "choose the member to open first; the others are kept", ArgsUsage: "ID", Flags: []cli.Flag{dirFlag(), members}, Action: edit(engine.DoPrefer)},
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

func teller(c *cli.Context) func(app.Stage, int, int) {
	if c.Bool("quiet") {
		return nil
	}
	return (&progress{out: os.Stderr}).tell
}

func experiments(c *cli.Context) engine.Experiments {
	return engine.Experiments{Transactions: c.Bool("transactions"), Identifying: c.Bool("identifying")}
}

func workspace(c *cli.Context) engine.Workspace { return engine.At(c.String("dir")) }

func collectScan(c *cli.Context) error {
	if c.NArg() == 0 {
		return errors.New("collections scan requires a file or directory")
	}
	for _, a := range c.Args().Slice() {
		if _, err := os.Lstat(a); err != nil && strings.HasPrefix(a, "-") {
			return fmt.Errorf("put the option %s before the files", a)
		}
	}
	if err := unused(c); err != nil {
		return err
	}
	e, x := settings(c)
	x.Job.ComparePictures, x.Experiments = !c.Bool("no-pictures"), experiments(c)
	w := workspace(c)
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	t, err := e.Scan(ctx, engine.Request{Workspace: w, Roots: c.Args().Slice(), Config: x, Replace: c.Bool("again")})
	switch {
	case errors.Is(err, engine.ErrExists):
		return fmt.Errorf("%q holds a scan already; use --again to replace it, or another --dir", w.Dir)
	case errors.Is(err, engine.ErrBusy):
		return fmt.Errorf("another scan is working in %q", w.Dir)
	case err != nil:
		return flagged(err)
	}
	return grouped(c, w, t)
}

func collectBuild(c *cli.Context) error {
	if c.NArg() > 0 {
		return fmt.Errorf("build reads reports and takes no files; what is %q?", c.Args().First())
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := workspace(c)
	t, err := engine.New(engine.Models{}).Group(ctx, engine.Rebuild{Workspace: w, Analyses: c.StringSlice("from"), Relations: c.String("relations"), Combined: c.String("combined"),
		Verify: app.Verify(c.String("verify")), Workers: c.Int("workers"), ASCII: c.Bool("ascii-names"), Experiments: experiments(c)})
	if err != nil {
		return err
	}
	return grouped(c, w, t)
}

// grouped shows the progress of a job and then its collections.
func grouped(c *cli.Context, w engine.Workspace, t engine.Task[collect.Report]) error {
	follow(c, t.Job)
	report, err := t.Result()
	if errors.Is(err, engine.ErrCancelled) {
		return errors.New("cancelled. Finished work is in the journal, so run the same command to go on. Earlier reports and decisions were not changed")
	}
	if err != nil {
		return err
	}
	r, err := w.OpenReview()
	if err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	summarize(out, r)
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

func summarize(out *printer, r *engine.Review) {
	v, p := r.View(), r.Progress()
	s := v.Report.Summary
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
	out.f("decisions: accepted=%d rejected=%d left-open=%d reviewed=%d to-review=%d\n", p.Accepted, p.Rejected, p.Left, p.Reviewed, p.Open)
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

func filter(c *cli.Context, r *engine.Review) ([]*collect.Item, error) {
	q := engine.CollectionQuery{Strength: c.String("strength"), State: c.String("state"), Doubtful: c.Bool("doubtful")}
	for _, k := range c.StringSlice("kind") {
		q.Kinds = append(q.Kinds, collect.Kind(k))
	}
	out, err := r.Items(q)
	return out, flagged(err)
}

// page returns the part of a list to show.
func page[T any](c *cli.Context, all []T) (from int, some []T, err error) {
	limit, n := c.Int("limit"), c.Int("page")
	if n < 1 {
		return 0, nil, errors.New("--page must be at least 1")
	}
	p, err := engine.Cut(all, engine.Window{Offset: min(n-1, len(all)) * max(limit, 0), Limit: limit})
	return p.Offset, p.Items, flagged(err)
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
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	v := r.View()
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
		all, err := filter(c, r)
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
		summarize(out, r)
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
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	v := r.View()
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

// change records one decision about the given collections.
func change(c *cli.Context, most int, x engine.Change) error {
	ids := c.Args().Slice()
	if len(ids) == 0 || most > 0 && len(ids) > most {
		return errors.New("an ID is needed; put options before it")
	}
	for _, id := range ids {
		if strings.HasPrefix(id, "-") {
			return fmt.Errorf("put the option %s before the ID", id)
		}
	}
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	switch x.Do {
	case engine.DoRemove, engine.DoSplit, engine.DoPrefer:
		i, err := r.View().Find(ids[0])
		if err != nil {
			return err
		}
		if x.Members, err = numbered(i, c.String("members")); err != nil {
			return err
		}
	}
	out := &printer{w: os.Stdout}
	if err := decide(out, r, ids, x); err != nil {
		return err
	}
	for _, id := range ids {
		if i, err := r.View().Find(id); err == nil {
			line(out, i)
		}
	}
	return out.err
}

func decide(out *printer, r *engine.Review, ids []string, x engine.Change) error {
	dropped, err := r.Decide(ids, x)
	for _, id := range dropped {
		out.f("the earlier decision about %s was about other files or relations, so it was dropped\n", id)
	}
	return flagged(err)
}

func collectMerge(c *cli.Context) error {
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	id, err := r.Merge(c.Args().Slice(), c.String("name"))
	if err != nil {
		return err
	}
	out := &printer{w: os.Stdout}
	if i, err := r.View().Find(id); err == nil {
		line(out, i)
	}
	return out.err
}

func collectReset(c *cli.Context) error {
	if c.NArg() == 0 {
		return errors.New("an ID is needed")
	}
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	return r.Reset(c.Args().Slice())
}

const reviewHelp = `  a accept   r reject   l leave open   s skip   q quit
  n NAME     give it a name          x 2,5-7   take members out
  p 3        open this one first     d         show all members
`

func collectReview(c *cli.Context) error {
	r, err := workspace(c).OpenReview()
	if err != nil {
		return err
	}
	if !c.IsSet("state") {
		if err := c.Set("state", "open"); err != nil {
			return err
		}
	}
	todo, err := filter(c, r)
	if err != nil {
		return err
	}
	return review(r, todo, os.Stdin, os.Stdout)
}

// review asks about one collection after the other, and keeps every answer at
// once.
func review(r *engine.Review, todo []*collect.Item, in io.Reader, w io.Writer) error {
	out, lines := &printer{w: w}, bufio.NewScanner(in)
	out.f("%d collections to look at. Accepting one changes no file.\n%s", len(todo), reviewHelp)
	decided := 0
next:
	for n, t := range todo {
		i, err := r.View().Find(t.ID)
		if err != nil {
			return err
		}
		show := func(most int) {
			out.f("\n%d of %d\n", n+1, len(todo))
			some := i.Members[:min(len(i.Members), most)]
			detail(out, r.View(), i, 0, some)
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
			var x engine.Change
			switch cmd {
			case "a":
				x.Do = engine.DoAccept
			case "r":
				x.Do = engine.DoReject
			case "l":
				x.Do = engine.DoLeave
			case "n":
				x.Do, x.Name = engine.DoRename, arg
			case "x", "p":
				x.Do = map[string]engine.Do{"x": engine.DoRemove, "p": engine.DoPrefer}[cmd]
				if x.Members, err = numbered(i, arg); err != nil {
					out.f("%s\n", err)
					continue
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
			if err := decide(out, r, []string{i.ID}, x); err != nil {
				out.f("%s\n", err)
				continue
			}
			if slices.Contains([]engine.Do{engine.DoAccept, engine.DoReject, engine.DoLeave}, x.Do) {
				decided++
				continue next
			}
			if i, err = r.View().Find(i.ID); err != nil {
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

func collectPlan(c *cli.Context) error {
	if c.NArg() > 0 {
		return errors.New("plan takes no arguments")
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	w := workspace(c)
	p, err := engine.PreparePlan(ctx, engine.PlanRequest{Workspace: w, AcceptedOnly: c.Bool("accepted-only"), Verify: app.Verify(c.String("verify")), Workers: c.Int("workers"), Replace: c.Bool("again"), Tell: teller(c)})
	if errors.Is(err, engine.ErrExists) {
		return fmt.Errorf("%q exists already and may hold your edits; use --again to replace it", w.File(app.PlanFile))
	}
	if err != nil {
		return flagged(err)
	}
	out := &printer{w: os.Stdout}
	names := slices.Sorted(maps.Keys(p.Folders))
	for _, n := range names[:min(len(names), 60)] {
		out.f("%5d  %s/\n", p.Folders[n], n)
	}
	if len(names) > 60 {
		out.f("       and %d more folders\n", len(names)-60)
	}
	for _, x := range p.Stale {
		out.f("a decision no longer counts (%s %s): %s\n", x.Collection, x.State, x.Why)
	}
	out.f("%d files: %d with a place, %d for you to choose, %d stay where they are\n", len(p.Plan.Items), p.Actions[collect.Place], p.Actions[collect.Choose], p.Actions[collect.Keep])
	out.f("%d places follow from an accepted collection, %d filenames got a number because they were taken\n", p.Reviewed, p.Collided)
	left := len(p.Plan.Left)
	if left > 0 {
		out.f("%d files are not in the plan, because they changed or could not be read\n", left)
	}
	out.f("written to %q. %s\n", w.File(app.PlanFile), p.Plan.Note)
	if out.err != nil {
		return out.err
	}
	if n := p.Actions[collect.Choose]; n > 0 || p.Changed > 0 || left > 0 {
		return Incomplete{[]string{fmt.Sprintf("%d files need a folder from you, %d changed, %d are not in the plan", n, p.Changed, left)}}
	}
	return nil
}

func collectCheck(c *cli.Context) error {
	if c.NArg() > 0 {
		return errors.New("check takes no arguments; name another plan with --plan")
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	v, err := engine.CheckPlan(ctx, engine.PlanCheck{Workspace: workspace(c), Path: c.String("plan"), Output: c.String("output"), Verify: app.Verify(c.String("verify")), Workers: c.Int("workers"), Tell: teller(c)})
	if err != nil {
		return flagged(err)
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
	tell("wrong", v.Wrong)
	tell("open", v.Open)
	if out.err != nil {
		return out.err
	}
	if len(v.Wrong) > 0 {
		return fmt.Errorf("the plan is not valid: %d problems", len(v.Wrong))
	}
	if len(v.Open) > 0 {
		return Incomplete{[]string{fmt.Sprintf("%d files still need a folder", len(v.Open))}}
	}
	out.f("the plan is valid: %d files, each with one place or left where it is. Nothing was applied\n", v.Files)
	return out.err
}
