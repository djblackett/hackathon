package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const (
	collectionsNote = "These collections are proposals. Being listed together is no evidence that files belong together beyond the stated reason. No file was changed, moved or deleted. This report holds paths, checksums and titles, so treat it as private."
	bookNote        = "What a person decided about collections. Accepting one approves the grouping only: nothing is deleted, moved, renamed or named because of it. Private."
	planNote        = "A proposal for a new order, not the original one. Nothing applies it: no file is moved, copied, renamed or deleted. You may change action (place, choose or keep), folder and filename; then run collections check. Private."
)

// CollectScan configures Collect.
type CollectScan struct {
	Analyses  []string // reports of analyze
	Relations string   // a report of relate
	Combined  string   // a report of combine, for names of files that have none
	Verify    Verify
	Workers   int
	Options   collect.Options
	Tell      func(stage Stage, done, total int)
}

// Collect groups the files of finished reports. It repeats no analysis and
// writes nothing.
func Collect(ctx context.Context, c CollectScan) (collect.Report, error) {
	out := collect.Report{Schema: collect.ReportSchema, Note: collectionsNote, Rules: collect.Version, Transactions: c.Options.Transactions, Identifying: c.Options.Identifying}
	switch {
	case len(c.Analyses) == 0 || c.Relations == "":
		return out, errors.New("a report of analyze and one of relate are needed")
	case c.Workers < 1 || c.Workers > 32:
		return out, errors.New("workers must be 1-32")
	case !slices.Contains([]Verify{VerifyNone, VerifySize, VerifyChecksum}, c.Verify):
		return out, fmt.Errorf("files can be verified by none, size or checksum, not %q", c.Verify)
	}
	s := &combiner{CombineScan: CombineScan{Analyses: c.Analyses, Verify: c.Verify, Workers: c.Workers}, byID: map[string]int{}}
	unread, err := s.loadAll()
	if err != nil {
		return out, err
	}
	r, err := readRelations(c.Relations)
	if err != nil {
		return out, err
	}
	s.match(&r)
	borrowed := map[string]string{}
	if c.Combined != "" {
		if borrowed, err = borrowedNames(c.Combined); err != nil {
			return out, err
		}
	}
	files := make([]collect.File, 0, len(s.files))
	for i := range s.files {
		f := &s.files[i]
		if n := len(files); n > 0 && files[n-1].ID == f.ID { // another analysis of the same file
			files[n-1].Names = append(files[n-1].Names, ownNames(&f.Analyzed)...)
			files[n-1].Guarded = files[n-1].Guarded || len(f.Withheld) > 0
			if files[n-1].Filename == "" {
				files[n-1].Filename = f.Proposal.Filename
			}
			continue
		}
		x := collect.File{ID: f.ID, Path: f.Path, Bytes: f.Bytes, SHA256: f.SHA256, Filename: f.Proposal.Filename, Area: area(f.Format, f.Extension), Names: ownNames(&f.Analyzed), Guarded: len(f.Withheld) > 0,
			Table: slices.Contains([]string{"csv", "tsv"}, strings.TrimPrefix(f.Extension, "."))}
		for _, q := range f.Stages {
			if q.Did == DidLimit {
				x.Undone = fmt.Sprintf("the stage %q did not run, %s", q.Stage, q.Why)
			}
		}
		if f.Exported != nil {
			x.Exported = f.Exported.Kind
		}
		files = append(files, x)
		if f.gone != "" {
			files[len(files)-1].Undone = f.gone
		}
	}
	for i := range files {
		if files[i].Filename == "" && borrowed[files[i].ID] != "" {
			files[i].Filename, files[i].Borrowed = borrowed[files[i].ID], true
		}
	}
	gone, err := Changed(ctx, files, c.Verify, c.Workers, c.Tell)
	if err != nil {
		return out, err
	}
	for i := range s.files {
		if f := &s.files[i]; f.gone != "" {
			gone[f.ID] = f.gone
		}
	}
	out.Left = unread
	kept := files[:0]
	for _, f := range files {
		if why := gone[f.ID]; why != "" {
			out.Left = append(out.Left, relate.Gap{File: f.Path, Why: why})
			continue
		}
		kept = append(kept, f)
	}
	out.Files = slices.Clip(kept)
	if n := len(out.Left) - len(unread); n > 0 {
		s.out.Incomplete = append(s.out.Incomplete, fmt.Sprintf("%d files changed since the analysis or cannot be read, and were left out", n))
	}
	if len(unread) > 0 {
		s.out.Incomplete = append(s.out.Incomplete, fmt.Sprintf("%d files could not be analysed, so they are in no collection and no plan", len(unread)))
	}
	out.Result = collect.Build(out.Files, r.Result, c.Options)
	out.Incomplete = s.out.Incomplete
	out.Complete = len(out.Incomplete) == 0
	return out, nil
}

// loadAll is load, which also tells the files that no analysis could read.
func (s *combiner) loadAll() (unread []relate.Gap, err error) {
	s.lost = map[string]string{}
	if err := s.load(); err != nil {
		return nil, err
	}
	for _, f := range s.files {
		delete(s.lost, f.Path)
	}
	for p, why := range s.lost {
		unread = append(unread, relate.Gap{File: p, Why: why})
	}
	slices.SortFunc(unread, func(a, b relate.Gap) int { return strings.Compare(a.File, b.File) })
	return unread, nil
}

// Changed compares files with what a report says about them and returns what
// is wrong, by id.
func Changed(ctx context.Context, files []collect.File, how Verify, workers int, tell func(Stage, int, int)) (map[string]string, error) {
	out := map[string]string{}
	if how == VerifyNone {
		return out, ctx.Err()
	}
	problems, which := make([]string, len(files)), make([]int, len(files))
	for i := range which {
		which[i] = i
	}
	pool := &pipeline{workers: workers, tell: tell, gate: &gate{}}
	pool.each(ctx, StageVerify, which, false, func() (func(int), func()) {
		return func(i int) { problems[i] = how.look(ctx, files[i].Path, files[i].Bytes, files[i].SHA256) }, func() {}
	})
	for i, why := range problems {
		if why != "" {
			out[files[i].ID] = why
		}
	}
	return out, ctx.Err()
}

// area is a broad kind of content, for a folder.
func area(mime, ext string) string {
	mime, _, _ = strings.Cut(mime, ";")
	ext = strings.TrimPrefix(ext, ".")
	switch top, _, _ := strings.Cut(mime, "/"); {
	case top == "image", top == "audio", top == "video":
		return map[string]string{"image": "images", "audio": "audio", "video": "video"}[top]
	case slices.Contains([]string{"zip", "gz", "tar", "tar.gz", "tgz", "7z", "rar", "xz", "bz2", "zst"}, ext):
		return "archives"
	case slices.Contains([]string{"csv", "tsv", "json", "xml", "yaml", "yml", "sqlite", "db", "xlsx", "xls", "ods"}, ext):
		return "data"
	case top == "text", slices.Contains([]string{"pdf", "docx", "doc", "odt", "rtf", "pptx", "ppt", "odp", "epub", "html", "txt", "md", "eml"}, ext):
		return "documents"
	}
	return "other"
}

// borrowedNames reads the first offered name of each file. A report of combine
// can be large, so its files are read one at a time.
func borrowedNames(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fail := fmt.Errorf("%q is not a report of combine in the form %s", path, CombinationSchema)
	out, schema := map[string]string{}, ""
	d := json.NewDecoder(bufio.NewReaderSize(f, 1<<16))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, fail
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, fail
		}
		switch key {
		case "schema":
			err = d.Decode(&schema)
		case "files":
			if t, e := d.Token(); e != nil || t != json.Delim('[') {
				return nil, fail
			}
			for d.More() {
				var x struct {
					ID       string `json:"id"`
					Borrowed []struct {
						Use, Filename string
					} `json:"borrowed"`
				}
				if err := d.Decode(&x); err != nil {
					return nil, fail
				}
				for _, b := range x.Borrowed {
					if b.Use != "rejected" && b.Filename != "" {
						out[x.ID] = b.Filename
						break
					}
				}
			}
			_, err = d.Token()
		default:
			var skip json.RawMessage
			err = d.Decode(&skip)
		}
		if err != nil {
			return nil, fail
		}
	}
	if schema != CombinationSchema {
		return nil, fail
	}
	return out, nil
}

// Review is a folder with the reports, the decisions and the plan of one
// collection of files. Decisions are kept apart from everything that was found.
type Review struct{ Dir string }

func (r Review) File(name string) string { return filepath.Join(r.Dir, name) }

const (
	NamesFile       = "names.json"
	RelationsFile   = "relations.json"
	CombinedFileIn  = "combined.json"
	CollectionsFile = "collections.json"
	DecisionsFile   = "decisions.json"
	PlanFile        = "plan.json"
)

// Make creates the folder for its owner only.
func (r Review) Make() error {
	if err := utils.CheckPath(r.Dir); err != nil {
		return err
	}
	return os.MkdirAll(r.Dir, 0o700)
}

// Collections reads what was found.
func (r Review) Collections() (*collect.Report, error) {
	var c collect.Report
	if err := readJSON(r.File(CollectionsFile), &c, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("there are no collections in %q; run collections scan or collections build first", r.Dir)
		}
		return nil, err
	}
	if c.Schema != collect.ReportSchema || c.Rules != collect.Version {
		return nil, fmt.Errorf("%q was made by other rules; run collections build again", r.File(CollectionsFile))
	}
	known := map[string]bool{}
	for _, f := range c.Files {
		known[f.ID] = true
	}
	for _, x := range c.Collections {
		if x == nil || len(x.Members) == 0 {
			return nil, fmt.Errorf("%q is damaged", r.File(CollectionsFile))
		}
		for _, m := range x.Members {
			if !known[m.File] {
				return nil, fmt.Errorf("%q is damaged: %s has an unknown member", r.File(CollectionsFile), x.ID)
			}
		}
	}
	for _, o := range c.Open {
		if !known[o.File] {
			return nil, fmt.Errorf("%q is damaged", r.File(CollectionsFile))
		}
	}
	return &c, nil
}

// Book reads the decisions, which may not exist yet.
func (r Review) Book() (*collect.Book, error) {
	b := collect.Book{Schema: collect.BookSchema, Note: bookNote}
	err := readJSON(r.File(DecisionsFile), &b, true)
	if errors.Is(err, os.ErrNotExist) {
		return &b, nil
	}
	if err != nil {
		return nil, err
	}
	if b.Schema != collect.BookSchema {
		return nil, fmt.Errorf("%q has the unknown form %q", r.File(DecisionsFile), b.Schema)
	}
	return &b, nil
}

// Keep replaces the decisions in one step.
func (r Review) Keep(b *collect.Book) error { return r.Write(DecisionsFile, b, true) }

// Write writes a private file. It replaces one only if replace says so.
func (r Review) Write(name string, v any, replace bool) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return utils.PrivateWrite(r.File(name), append(b, '\n'), replace)
}

// ReadPlan reads a plan that a person may have edited. A misspelt field is an
// error, because it would otherwise be ignored without a word.
func ReadPlan(path string) (*collect.Plan, error) {
	var p collect.Plan
	if err := readJSON(path, &p, true); err != nil {
		return nil, err
	}
	return &p, nil
}

// NewPlan proposes an order for all files of a view.
func NewPlan(v *collect.View, acceptedOnly bool) collect.Plan {
	p := collect.Organize(v, acceptedOnly)
	p.Note = planNote
	return p
}

// CheckOutput looks for places of a plan that exist already under a folder.
func CheckOutput(p *collect.Plan, dir string) (wrong []collect.Problem) {
	for _, x := range p.Items {
		if x.Action != collect.Place {
			continue
		}
		at := filepath.Join(dir, filepath.FromSlash(x.Folder), x.Filename)
		if err := utils.CheckDestination(at); err != nil {
			wrong = append(wrong, collect.Problem{Source: x.Source, Why: err.Error() + ": " + x.Folder + "/" + x.Filename})
		}
	}
	return wrong
}

func readJSON(path string, v any, strict bool) error {
	if err := utils.CheckPath(path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(bufio.NewReader(f))
	if strict {
		d.DisallowUnknownFields()
	}
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%q cannot be read: %w", path, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("%q has something after its end", path)
	}
	return nil
}
