package analyzecmd

import (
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
	"strings"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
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

With --text it compares the words of documents, whatever format they are stored
in: the same text saved twice, a text that is part of another, texts that have
much in common, and forms that were filled in more than once. How much is equal
is counted. What that means is a reading, and never more than possible. No text
and no signature is written to a report. With --journal, signatures are kept in
that file for later runs, and deleting it removes them.

With --versions it also says which documents seem to be versions of one another,
and which came first where the documents themselves state it. Names, times of the
file system and length are never used for that. It also finds pages that were
taken out of a document and, for pictures that analyze has read with the same
--journal, the document they show. With --references it links documents that name
an invoice, order, report or project number to those that have it. Both turn on
--text. Numbers and organisations are never written to a report. --stated adds the
version or date that each document gives for itself, which combine can use.

Numbers are compared as hashes and forgotten at the end. --keep-ids KEYFILE keeps
the hashes in the journal for later runs, with stated versions and dates, and their
key in a separate file.
Whoever has both can test guesses, and short numbers are easy to guess. A number
that may belong to a person or an account is left out of these. The signatures
that --text keeps in a journal cover all words, so treat every journal as
private. --forget-ids removes the hashes of numbers; to remove the signatures as
well, delete the journal.

With --pictures it compares what pictures show. Files whose decoded pixels are all
equal at full size are named as such, and that is proven. All else rests on
reduced pictures: one picture saved again, resized or turned, pictures that differ
in one place, a damaged copy, versions of one page, and two photographs that only
look the same. That is never more than possible, because a second photograph from the
same spot, or another revision of a page, can look like a copy. --crops also finds
pictures that are part of another. Reduced pictures are held in memory and are
never written to a report or journal. With --journal, hashes of pictures are kept
for later runs. The system may still write memory to its swap file or to a crash
dump.

Give files or folders, or --from with a report of analyze. A report already
holds the checksums, so without --inspect, --damaged, --text, --versions,
--references and --pictures no file is opened.

  proven        equal checksums, or equal parts or pixels that were all compared
  likely        a stored id fits exactly one file, and nothing speaks against it;
                or a share was estimated from a sample of a long text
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
			&cli.BoolFlag{Name: "text", Usage: "also compare the text of documents; reads every document"},
			&cli.BoolFlag{Name: "versions", Usage: "also find versions of documents and their order, and pages and pictures of documents; includes --text"},
			&cli.BoolFlag{Name: "stated", Usage: "with --versions, put the version and date that each document states about itself into the report; combine can add them to names"},
			&cli.BoolFlag{Name: "references", Usage: "also find documents that share or refer to invoice, order, report and project numbers; includes --text"},
			&cli.StringFlag{Name: "keep-ids", Usage: "with --versions or --references and --journal, keep hashes of these numbers for later runs, with their key in this separate file, which is made if needed"},
			&cli.BoolFlag{Name: "forget-ids", Usage: "remove all hashes of numbers from the --journal and do nothing else"},
			&cli.BoolFlag{Name: "pictures", Usage: "also find pictures that were saved again, resized, turned, changed in one place or damaged; decodes every picture"},
			&cli.BoolFlag{Name: "crops", Usage: "also find pictures that are part of another; includes --pictures"},
			&cli.IntFlag{Name: "max-text", Value: int(doctext.Defaults.Text >> 20), Usage: "with --text, megabytes of text read from one document"},
			&cli.IntFlag{Name: "memory", Value: app.DefaultMemory, Usage: "with --damaged, --text or --pictures, megabytes for what is kept of the files (64-65536), and the program itself needs up to about 256 more, and decoders of pictures more; less is used when the computer has little left"},
			&cli.IntFlag{Name: "max-entries", Value: d.Entries, Usage: "with --inspect, components compared per file"},
			&cli.IntFlag{Name: "max-expand", Value: int(d.Total >> 20), Usage: "with --inspect, megabytes that one file may expand to"},
			&cli.DurationFlag{Name: "file-time", Value: d.Time, Usage: "with --inspect or --text, time for one file"},
			&cli.DurationFlag{Name: "budget", Usage: "start nothing new after this time, such as 30m (0 for no limit)"},
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "files read in parallel (1-32)"},
			&cli.StringFlag{Name: "journal", Usage: "keep what was found inside files, and with --text signatures of texts, in this file for later runs; private, and may be the journal of analyze"},
			&cli.StringFlag{Name: "report", Usage: "write the full report to this new file as JSON; private"},
			&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON instead of a list; private"},
			&cli.BoolFlag{Name: "digests", Usage: "include checksums in the report; they let others recognise a file that they also have"},
			&cli.BoolFlag{Name: "all", Usage: "list every file of large groups"},
			&cli.BoolFlag{Name: "quiet", Usage: "show no progress"},
		},
		Action: runRelate,
	}
}

func forgetIDs(c *cli.Context) error {
	path := c.String("journal")
	if path == "" || c.NArg() > 0 || c.IsSet("from") {
		return errors.New("--forget-ids needs --journal and no files")
	}
	if _, err := os.Stat(path); err != nil {
		return err // opening it would make one
	}
	j, err := vlm.OpenJournal(path)
	if err != nil {
		return err
	}
	defer j.Close()
	n, err := app.ForgetIDs(j)
	if err != nil {
		return err
	}
	fmt.Printf("removed the statements of %d documents from the journal. Backups and earlier copies of the file are not changed, and the key file can be deleted now\n", n)
	return nil
}

func runRelate(c *cli.Context) error {
	if c.Bool("forget-ids") {
		return forgetIDs(c)
	}
	if c.NArg() == 0 && !c.IsSet("from") {
		return errors.New("relate requires a file or directory, or --from")
	}
	for _, a := range c.Args().Slice() {
		if _, err := os.Lstat(a); err != nil && strings.HasPrefix(a, "-") {
			return fmt.Errorf("put the option %s before the files", a)
		}
	}
	s := app.RelateScan{Reports: c.StringSlice("from"), Inspect: c.Bool("inspect"), Damaged: c.Bool("damaged"), Limits: parts.Defaults, Workers: c.Int("workers"), Budget: c.Duration("budget"), Memory: c.Int("memory"), Text: c.Bool("text"), TextLimits: doctext.Limits{Text: int64(c.Int("max-text")) << 20, Time: c.Duration("file-time")}, Digests: c.Bool("digests"), Versions: c.Bool("versions"), References: c.Bool("references"), Stated: c.Bool("stated"), Pictures: c.Bool("pictures") || c.Bool("crops"), Crops: c.Bool("crops")}
	stated := s.Versions || s.References
	s.Text = s.Text || stated
	for _, x := range []struct {
		name string
		used bool
		with string
	}{
		{"max-entries", s.Inspect, "--inspect"}, {"max-expand", s.Inspect, "--inspect"}, {"file-time", s.Inspect || s.Text, "--inspect or --text"},
		{"journal", s.Inspect || s.Text || s.Pictures, "--inspect, --text or --pictures"}, {"max-text", s.Text, "--text"}, {"memory", s.Damaged || s.Text || s.Pictures, "--damaged, --text or --pictures"},
		{"stated", s.Versions, "--versions"}, {"keep-ids", stated, "--versions or --references"}, {"keep-ids", c.String("journal") != "", "--journal"},
	} {
		if c.IsSet(x.name) && !x.used {
			return fmt.Errorf("--%s has no use without %s", x.name, x.with)
		}
	}
	if s.Memory < 64 || s.Memory > 65536 {
		return errors.New("--memory must be 64-65536")
	}
	if s.Damaged || s.Text || s.Pictures {
		// The limit covers signatures and indexes. This makes the runtime collect
		// garbage sooner instead of growing past it.
		debug.SetMemoryLimit(int64(s.Memory+256) << 20)
	}
	s.Limits.Entries, s.Limits.Total, s.Limits.Time = c.Int("max-entries"), int64(c.Int("max-expand"))<<20, c.Duration("file-time")
	report := c.String("report")
	if report != "" {
		if _, err := os.Lstat(report); err == nil {
			return fmt.Errorf("the report %q exists already", report)
		}
	}
	if path := c.String("keep-ids"); path != "" {
		if a, err := filepath.Abs(path); err != nil {
			return err
		} else if b, err := filepath.Abs(c.String("journal")); err != nil || a == b {
			return errors.New("the key for --keep-ids must not be the journal")
		}
		var err error
		if s.IDKey, err = app.IDKey(path); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Without a journal the result has to follow from the files alone.
	if path := c.String("journal"); path != "" && (s.Inspect || s.Text || s.Pictures) {
		journal, err := vlm.OpenJournal(path)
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
	relate.SameText: "has the same words as", relate.TextWithin: "has nearly all of its text in", relate.OverlapsText: "has much text in common with", relate.SharesPassage: "shares a passage with",
	relate.PagesOf: "consists of pages of", relate.RefersTo: "names a number that belongs to", relate.SaysNewer: "says that it replaces", relate.SaysAmend: "says that it changes",
	relate.LooksLike: "looks much like", relate.ShowsPart: "shows a part of",
}

var readingNames = map[string]string{"cut-off": "a cut-off copy", "damaged-copy": "a damaged copy", "fragment": "a fragment", "related": "possibly related", "common-source": "perhaps from one file that is not here",
	"converted": "the same document in another format", "revised": "versions of one document", "part-of": "a part or an earlier form", "same-template": "one form filled in differently", "quotation": "a common passage", "unclear": "unclear",
	"other-document": "two different documents", "versions": "versions of one document", "extracted": "extracted pages", "picture-of": "a picture of this document", "same-transaction": "parts of one transaction", "same-project": "documents of one project", "same-subject": "documents about one product", "same-reference": "documents about the same thing", "same-id": "two documents with one number",
	"saved-again": "one picture, saved again", "same-page": "the same page, of whichever revision", "separate-shots": "perhaps two photographs of one scene", "same-layout": "pages much alike that differ in places", "one-place": "pictures that differ in one place, by an edit or a movement", "changed": "similar pictures that differ", "variant": "one picture in other colours", "damaged-picture": "a damaged copy", "cropped": "cut out of it, or built into it"}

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
	members := func(files []string, first string) {
		for i, id := range files {
			if i == 10 && !all {
				out.f("  and %d more; --all lists them\n", len(files)-i)
				break
			}
			out.f("  %s%q\n", first, paths[id])
		}
	}
	read := func(x *relate.Reading) {
		if x != nil {
			out.f("  read as %s [%s]: %s\n", readingNames[x.What], x.Strength, strings.Join(x.Because, "; "))
		}
	}
	for _, g := range r.Texts {
		out.f("%s: %d files with the same %s, %d words, as %s [%s]\n", g.ID, len(g.Files), g.Same, g.Words, strings.Join(g.Formats, ", "), g.Strength)
		members(g.Files, "")
		for _, c := range g.Conflicts {
			out.f("  against it: %s\n", c)
		}
		read(g.Reading)
	}
	for _, g := range r.Passages {
		out.f("%s: %d texts hold the same passage of about %d words [%s]\n", g.ID, len(g.Files), g.Words, g.Strength)
		members(g.Files, "")
		read(&g.Reading)
	}
	for _, g := range r.Templates {
		out.f("%s: %d documents of one form, with %.0f to %.0f %% of their text in common with the first\n", g.ID, len(g.Files), 100*g.Least, 100*g.Most)
		members(g.Files, "")
		read(&g.Reading)
	}
	for _, g := range r.Families {
		order := map[string]string{"complete": "in a stated order", "partial": "with a stated order for some", "none": "without a known order"}[g.Order]
		out.f("%s: %d documents, %s, %d of %d pairs\n", g.ID, len(g.Files), order, g.Ordered, g.Pairs)
		members(g.Files, "")
		for i, s := range g.Steps {
			if i == 10 && !all {
				out.f("  and %d more steps; --all lists them\n", len(g.Steps)-i)
				break
			}
			out.f("  %q is earlier than %q: %s\n", paths[s.Earlier], paths[s.Later], strings.Join(s.Because, "; "))
		}
		for i, v := range g.Stated {
			if i == 10 && !all {
				out.f("  and %d more stated versions; --all lists them\n", len(g.Stated)-i)
				break
			}
			out.f("  %q states %s\n", paths[v.File], strings.TrimSpace(v.Version+" "+v.Date))
		}
		for _, c := range g.Conflicts {
			out.f("  against it: %s\n", c)
		}
		read(&g.Reading)
	}
	for _, g := range r.SharedIDs {
		out.f("%s: %d documents with the same %s number [%s]\n", g.ID, len(g.Files), g.Type, g.Strength)
		members(g.Files, "")
		read(g.Reading)
	}
	for _, g := range r.Pictures {
		what := "look the same"
		if g.Same == "pixels" {
			what = "have the same pixels, at full size"
		}
		out.f("%s: %d pictures that %s [%s]\n", g.ID, len(g.Files), what, g.Strength)
		if g.Same == "pixels" {
			members(g.Files, "")
		} else {
			out.f("  compared with %q\n", paths[g.Files[0]])
		}
		for i, m := range g.Members {
			if i == 10 && !all {
				out.f("  and %d more; --all lists them\n", len(g.Members)-i)
				break
			}
			out.f("  %q, %s\n", paths[m.File], overlap(&m.Overlap))
			for _, n := range m.Notes {
				out.f("    %s\n", n)
			}
		}
		read(g.Reading)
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
			case relate.LooksLike:
				which = "%d pictures that differ"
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
		if t := x.Text; t != nil {
			about := ""
			if t.Estimated {
				about = "about "
			}
			out.f("  %s%.0f %% of the first text (%d words) and %.0f %% of the second (%d words) are equal, %d words in one stretch\n", about, 100*t.From, t.Words[0], 100*t.To, t.Words[1], t.Longest)
			if t.Equal+t.Differ > 0 {
				out.f("  of the numbers, dates and names at the same places, %d are equal and %d differ\n", t.Equal, t.Differ)
			}
		}
		if p := x.Picture; p != nil {
			out.f("  %s\n", overlap(p))
		}
		read(x.Reading)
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
	if r.PictureScan != nil {
		gaps("not decoded", r.PictureScan.Gaps)
	}

	t := r.Summary
	out.f("\nfiles=%d unique=%d empty=%d not-compared=%d\n", t.Files, t.Unique, t.Empty, t.Unread)
	out.f("copies: groups=%d files=%d, %s beyond one copy each\n", t.Groups, t.Instances, size(t.Spare))
	if t.Reclaimable != nil {
		out.f("storage: %d paths share theirs; without them %s are stored more than once. How much a file system would free can differ\n", t.Linked, size(*t.Reclaimable))
	}
	if t.Looked > 0 {
		out.f("looked into %d different contents, with %d components\n", t.Looked, t.Parts)
	}
	for _, k := range []relate.Type{relate.Holds, relate.Lists, relate.Describes, relate.PreviewOf, relate.DerivedFrom, relate.Mentions, relate.PrefixOf, relate.PaddedOf, relate.SharesSegments, relate.SameText, relate.TextWithin, relate.OverlapsText, relate.SharesPassage, relate.PagesOf, relate.RefersTo, relate.SaysNewer, relate.SaysAmend, relate.LooksLike, relate.ShowsPart} {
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
	if x := t.Texts; x != nil {
		out.f("texts: compared=%d same=%d forms=%d passages=%d pairs-checked=%d read=%d from-journal=%d recognised=%d\n", x.Compared, x.Same, x.Templates, x.Passages, x.Pairs, r.TextScan.Read, r.TextScan.Reused, r.TextScan.Recognised)
		left := map[string]int{}
		for _, g := range r.TextScan.Gaps {
			left[string(g.Outcome)+", "+g.Why]++
		}
		if n := x.Outcomes[relate.Short]; n > 0 {
			left["fewer than 20 words"] = n
		}
		for _, k := range slices.Sorted(maps.Keys(left)) {
			out.f("  %d not or not completely compared: %s\n", left[k], k)
		}
		if x.Common > 0 {
			out.f("  %d pairs are not listed, because all they share stands in several other texts too\n", x.Common)
		}
		if x.Further > 0 {
			out.f("  %d pairs are not listed, because both texts have closer counterparts that are\n", x.Further)
		}
		if r.TextScan.OtherRules > 0 {
			out.f("  %d signatures in the journal were made by other rules and not used\n", r.TextScan.OtherRules)
		}
		if r.TextScan.Sampled > 0 {
			out.f("  signatures were made smaller to fit the memory limit, so more shares are estimates\n")
		}
	}
	if v := t.Versions; v != nil {
		out.f("versions: families=%d", v.Families)
		for _, k := range []string{"complete", "partial", "none"} {
			out.f(" order-%s=%d", k, v.Orders[k])
		}
		out.f(" contradictory=%d\n", v.Contradictory)
	}
	if v := t.References; v != nil {
		out.f("references: documents-with-numbers=%d shared=%d to-documents-not-here=%d kept-apart=%d contradicting-themselves=%d\n", v.Documents, v.Groups, v.Unmatched, v.Apart, v.Rivals)
	}
	if f := r.FactScan; f != nil {
		out.f("statements: read=%d from-journal=%d written-to-journal=%d maybe-personal-and-never-kept=%d\n", f.Read, f.Reused, f.Kept, f.Withheld)
		if f.OtherRules > 0 {
			out.f("  %d records in the journal belong to another key or other rules and were not used\n", f.OtherRules)
		}
	}
	if p := t.Pictures; p != nil {
		x := r.PictureScan
		out.f("pictures: compared=%d same-pixels=%d same-look=%d pairs-checked=%d closer-looks=%d read=%d from-journal=%d read-again=%d\n", p.Pictures, p.Pixels, p.Looks, p.Rasters, p.Closeups, x.Read, x.Reused, x.Again)
		if p.Plain > 0 {
			out.f("  %d are too small or too plain, so only their pixels were compared\n", p.Plain)
		}
		if p.Further > 0 {
			out.f("  %d pairs are not listed, because the picture has closer counterparts that are\n", p.Further)
		}
	}
	if r.Memory != nil && r.Memory.Asked > 0 {
		out.f("memory: %d MB used as the limit instead of %d, because little is free\n", r.Memory.MB, r.Memory.Asked)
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

func overlap(o *relate.PictureOverlap) string {
	s := fmt.Sprintf("%d×%d", o.From[0], o.From[1])
	if o.From != o.To {
		s += fmt.Sprintf(" against %d×%d", o.To[0], o.To[1])
	}
	if len(o.Changes) > 0 {
		s += ", " + strings.Join(o.Changes, ", ")
	}
	box := func(b *[4]float64) string {
		return fmt.Sprintf("from %.0f %% to %.0f %% of the width and %.0f %% to %.0f %% of the height", 100*b[0], 100*b[2], 100*b[1], 100*b[3])
	}
	if o.Part != nil {
		s += ", " + box(o.Part)
	}
	if o.Where != nil {
		s += fmt.Sprintf(", %.0f %% differs, within %s", 100*o.Differs, box(o.Where))
	}
	if o.Seen > 0 {
		s += fmt.Sprintf(", %.0f %% of it compared", 100*o.Seen)
	}
	return s + fmt.Sprintf(", compared at %d pixels", o.At)
}
