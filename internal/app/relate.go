package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/djblackett/bootdev-hackathon/internal/chunk"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// RelationsSchema changes when a field changes its meaning.
const RelationsSchema = "relations-1"

const (
	StageHash    Stage = "hash"    // checksums of files
	StageInspect Stage = "inspect" // checksums of components, and stored statements
)

const relationsNote = "This report only describes. No file was changed, moved or deleted, and nothing acts on it. It holds paths and stored names, so treat it as private."

// RelateScan configures Relate.
type RelateScan struct {
	// Reports are analysis reports whose checksums are used instead of files.
	Reports []string
	Inspect bool // look inside files, which opens every one of them
	Damaged bool // look for files that are the beginning of another
	Text    bool // compare the words of documents
	// Versions and References use what documents state about themselves and
	// about others. Both need Text.
	Versions   bool
	References bool
	Stated     bool // put the versions and dates that documents state into the report
	// Pictures compares what pictures show. Crops, which needs it, also looks
	// for pictures that are part of another.
	Pictures bool
	Crops    bool
	IDKey    []byte // keep these statements in the journal, hashed with this key
	Limits   parts.Limits
	// TextLimits bound the reading of one document.
	TextLimits doctext.Limits
	Workers    int
	Budget     time.Duration // for the whole run, 0 for no limit
	Journal    *vlm.Journal  // keeps signatures, may be nil
	Digests    bool          // put checksums into the report
	Memory     int           // megabytes for comparing files, 0 for DefaultMemory
	Tell       func(stage Stage, done, total int)

	Free func(context.Context) resources.Free // replaces the measurement, for tests
}

// Relations is the report of one run.
type Relations struct {
	Schema  string   `json:"schema"`
	Note    string   `json:"note"`
	Sources []Source `json:"sources"`
	// Versions name the rules and settings behind the result. Reports with other
	// values must not be compared by strength or number.
	Versions map[string]string `json:"versions"`

	Complete   bool     `json:"complete"`
	Incomplete []string `json:"incomplete,omitempty"`
	// NotLooked says what this run left out by choice, Unsupported what no run
	// can find yet.
	NotLooked   []string `json:"notLooked,omitempty"`
	Unsupported []string `json:"unsupported"`

	relate.Result
	// Files lists those that the result refers to.
	Files []RelatedFile `json:"files"`

	TextScan *TextScan `json:"textScan,omitempty"`
	FactScan *FactScan `json:"factScan,omitempty"`

	PictureScan *PictureScan `json:"pictureScan,omitempty"`

	Memory *Memory `json:"memory,omitempty"` // of comparisons that need much

	Hashed int   `json:"hashed"` // files read for a checksum
	Reused int   `json:"reused"` // contents whose signature came from the journal
	Millis int64 `json:"millis"`
}

// Source is where the files came from.
type Source struct {
	Kind     string `json:"kind"` // files or analysis
	Files    int    `json:"files"`
	Schema   string `json:"schema,omitempty"`
	Complete *bool  `json:"complete,omitempty"` // of the analysis
}

// RelatedFile is a file that takes part in some relation or gap.
type RelatedFile struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Modified string `json:"modified,omitempty"` // as the file system says, which recovery often changes
}

var unsupported = []string{
	"pictures that look alike but differ in their bytes; analyze lists some of them as similar",
	"cut or damaged copies of a file that exists whole",
	"versions of a document, and files that only share an id, a title or a name",
	"components of 7z, RAR, xz, zstd, bzip2 and CAB archives, of older Office files, and of e-mails",
	"components more than one container down",
	"pictures that a PDF stores as bare pixels",
}

// Relate finds out how files belong together. It takes checksums from analysis
// reports or reads the files under roots, and writes nothing but the journal.
// A cancelled run returns what it has found.
func Relate(ctx context.Context, roots []string, c RelateScan) (Relations, error) {
	start := time.Now()
	switch {
	case (len(roots) == 0) == (len(c.Reports) == 0):
		return Relations{}, errors.New("either files or an analysis report are needed")
	case c.Workers < 1 || c.Workers > 32:
		return Relations{}, errors.New("workers must be 1-32")
	case c.Memory < 0 || c.Memory > 1<<20:
		return Relations{}, errors.New("the memory limit must be positive")
	case c.Budget < 0:
		return Relations{}, errors.New("the time limit must not be negative")
	case c.Text && (c.TextLimits.Text < 1 || c.TextLimits.Text > 256<<20 || c.TextLimits.Time <= 0 || c.TextLimits.Time > time.Hour):
		return Relations{}, errors.New("limits must be positive, and the time per file at most an hour")
	case (c.Versions || c.References) && !c.Text:
		return Relations{}, errors.New("versions and references need the comparison of texts")
	case c.Stated && !c.Versions:
		return Relations{}, errors.New("stated versions need the search for versions")
	case c.Crops && !c.Pictures:
		return Relations{}, errors.New("a search for cut-out pictures needs the comparison of pictures")
	case len(c.IDKey) > 0 && (len(c.IDKey) != 32 || c.Journal == nil || !c.Versions && !c.References):
		return Relations{}, errors.New("keeping ids needs a journal, a key, and a search for versions or references")
	case c.Inspect && (c.Limits.Entries < 1 || c.Limits.Total < 1 || c.Limits.Entry < 1 || c.Limits.Time <= 0 || c.Limits.Time > time.Hour):
		return Relations{}, errors.New("limits must be positive, and the time per file at most an hour")
	}
	s := &relater{RelateScan: c, pool: &pipeline{workers: c.Workers, tell: c.Tell, gate: &gate{}}}
	if c.Budget > 0 {
		s.pool.gate.until = start.Add(c.Budget)
	}
	s.out = Relations{Schema: RelationsSchema, Note: relationsNote, Versions: map[string]string{"content": "sha256", "rules": relate.Version}, Unsupported: unsupported}
	var err error
	if len(c.Reports) > 0 {
		err = s.fromReports()
	} else {
		err = s.fromFiles(ctx, roots)
	}
	if err != nil {
		return Relations{}, err
	}
	s.hash(ctx, len(c.Reports) > 0)
	if c.Inspect {
		s.out.Versions["parts"] = c.Limits.Identity()
		s.inspect(ctx)
	} else {
		s.out.NotLooked = append(s.out.NotLooked, "embedded copies and statements about other files; add --inspect to look inside files")
	}
	if c.Damaged {
		s.reserve(ctx)
		s.out.Versions["damaged"] = relate.CutVersion + "|" + relate.SegmentsVersion + "|" + chunk.Version + "|" + parts.ShapeVersion
		s.out.Unsupported = slices.Clone(unsupported)
		s.out.Unsupported[1] = "damaged copies and fragments under 64 KB other than a cut-off end, and damage inside compressed data that changes all that follows"
		s.beginnings(ctx)
	}
	if c.Text {
		s.reserve(ctx)
		s.out.Unsupported = slices.Clone(s.out.Unsupported)
		s.out.Unsupported[2] = "which of two texts is the later version, and files that only share an id, a title or a name"
		s.out.Unsupported = append(s.out.Unsupported, "texts of older Office files, of encoded e-mails, and of stored data such as JSON and XML")
		if c.Versions || c.References {
			s.unsupportedFacts()
		}
		s.texts(ctx)
	}
	opt := relate.Options{Versions: c.Versions, References: c.References, Stated: c.Stated}
	if c.Pictures {
		s.reserve(ctx)
		see := s.pictures(ctx)
		defer see.close()
		opt.Sight, opt.Crops = see, c.Crops
	}
	files := s.signatures()
	// This takes a second or two at most, so a cancelled run still gets it.
	// Pictures can take longer. They watch ctx themselves.
	if s.out.Result, err = relate.With(context.WithoutCancel(ctx), files, opt); err != nil {
		return Relations{}, err
	}
	s.report()
	s.out.Millis = time.Since(start).Milliseconds()
	return s.out, nil
}

type relatedUnit struct {
	relate.File
	stated  string // checksum from a report, which has to be confirmed before a look
	st      os.FileInfo
	stopped bool // left out because of a limit
}

type relater struct {
	RelateScan
	pool  *pipeline // only for its workers and limits
	files []relatedUnit
	out   Relations
	byID  map[string]string
	// missed counts files that the search for cut-off copies left out.
	missed map[string]int
	untold map[string]int // the same for the comparison of texts
	unseen map[string]int // and of pictures
	// stoppedLooks is why the comparison of pictures ended early.
	stoppedLooks Cause
}

// splitPath works for paths of either system, because a report may come from
// another computer.
func splitPath(p string) (folder, name string) {
	i := strings.LastIndexAny(p, `/\`)
	return p[:max(i, 0)], norm.NFC.String(p[i+1:])
}

func (s *relater) fromReports() error {
	at := map[string]int{}
	for _, path := range s.Reports {
		a, err := readAnalysis(path)
		if err != nil {
			return err
		}
		s.out.Sources = append(s.out.Sources, Source{Kind: "analysis", Files: len(a.Files), Schema: a.Schema, Complete: &a.Complete})
		for _, f := range a.Files {
			if have, ok := at[f.Path]; ok {
				if u := &s.files[have]; u.Content != f.SHA256 {
					u.Problem = "two reports state different contents"
				}
				continue
			}
			at[f.Path] = len(s.files)
			u := relatedUnit{File: relate.File{ID: f.ID, Path: f.Path, Bytes: f.Bytes, Content: f.SHA256, Usual: f.Extension}, stated: f.SHA256}
			u.Folder, u.Name = splitPath(f.Path)
			if f.SHA256 == "" {
				u.Problem = "the analysis states no checksum: " + f.FindingWhy
				u.stopped = f.Finding == NotExamined
			}
			s.files = append(s.files, u)
		}
	}
	slices.SortStableFunc(s.files, func(a, b relatedUnit) int { return strings.Compare(a.Path, b.Path) })
	return nil
}

func (s *relater) fromFiles(ctx context.Context, roots []string) error {
	// Listing goes on after a cancel, as the report names what was not read.
	paths, err := inputs(context.WithoutCancel(ctx), roots, nil)
	if err != nil {
		return err
	}
	s.out.Sources = []Source{{Kind: "files", Files: len(paths)}}
	s.files = make([]relatedUnit, len(paths))
	for i, p := range paths {
		s.files[i].Path = p
		s.files[i].Folder, s.files[i].Name = splitPath(p)
	}
	return nil
}

// stat reads what the file system says. It reports whether the file may be
// opened.
func (u *relatedUnit) stat() bool {
	st, err := os.Lstat(u.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		u.Problem = "the file is no longer there"
	case err != nil:
		u.Problem = "the file cannot be accessed"
	case !st.Mode().IsRegular():
		u.Problem = "a link or special file, which is not followed"
	case utils.CheckPath(u.Path) != nil:
		u.Problem = "the path leads through a link"
	default:
		u.st, u.Bytes, u.Modified, u.Place = st, st.Size(), st.ModTime(), storage(u.Path, st)
		return true
	}
	return false
}

// hash finds the content of files. With a report, that happens only before a
// look inside, to make sure that the report still describes the file.
func (s *relater) hash(ctx context.Context, stated bool) {
	if stated && !s.Inspect && !s.Damaged && !s.Text && !s.Pictures {
		s.out.NotLooked = append(s.out.NotLooked, "whether paths lead to the same storage, and whether files changed since the analysis, because no file was opened")
		return
	}
	var which []int
	sizes := map[int64]int{}
	for i := range s.files {
		u := &s.files[i]
		if u.Problem == "" && u.stat() {
			sizes[u.Bytes]++
			which = append(which, i)
		}
	}
	which = slices.DeleteFunc(which, func(i int) bool {
		u := &s.files[i]
		u.Alone = !s.Inspect && sizes[u.Bytes] == 1
		return u.Alone || u.Bytes == 0 && !stated
	})
	cause, rest := s.pool.each(ctx, StageHash, which, false, func() (func(int), func()) {
		return func(i int) {
			u := &s.files[i]
			sum, err := utils.Digest(ctx, u.Path)
			switch {
			case ctx.Err() != nil:
				u.stop(CauseCancelled)
			case err != nil:
				u.Problem = "the file changed or could not be read completely"
			case stated && sum != u.stated:
				u.Problem = "the file changed since the analysis"
			default:
				u.Content = sum
			}
		}, func() {}
	})
	for _, i := range rest {
		s.files[i].stop(cause)
	}
	s.out.Hashed = len(which) - len(rest)
	for i := range s.files {
		if u := &s.files[i]; !stated {
			u.ID = fileID(u.Path, u.Content)
		}
	}
}

func (u *relatedUnit) stop(c Cause) { u.Problem, u.stopped, u.Content = c.String(), true, "" }

// inspect looks into the first file of every content.
func (s *relater) inspect(ctx context.Context) {
	key := s.key()
	seen := map[string]bool{}
	var which []int
	for i := range s.files {
		u := &s.files[i]
		if u.Problem != "" || u.Content == "" || seen[u.Content] {
			continue
		}
		seen[u.Content] = true
		stage := "parts|" + s.Limits.Identity() + "|" + u.Content
		var in relate.Inside
		if s.Journal != nil && s.Journal.Recall(stage, &in) && in.Version == parts.Version {
			u.Inside = &in
			s.out.Reused++
			continue
		}
		which = append(which, i)
	}
	cause, rest := s.pool.each(ctx, StageInspect, which, false, func() (func(int), func()) {
		reader := parts.NewReader()
		return func(i int) {
			u := &s.files[i]
			in, err := reader.Read(ctx, u.Path, s.Limits)
			if err != nil {
				u.Inside = unlooked(CauseCancelled)
				return
			}
			if st, err := os.Lstat(u.Path); err != nil || !os.SameFile(st, u.st) || st.Size() != u.st.Size() || !st.ModTime().Equal(u.st.ModTime()) {
				u.Problem, u.Content = "the file changed while it was read", ""
				return
			}
			parts.Seal(&in, key)
			u.Inside = &in
			// A look that ran out of time may get further next time, and one that
			// found nothing is as cheap to repeat as to look up.
			if s.Journal != nil && in.Outcome != relate.Failed && in.Outcome != relate.Plain && !(in.Outcome == relate.Limited && strings.Contains(in.Why, "time")) {
				// A journal that cannot be written only costs a later run some time.
				_ = s.Journal.Keep("parts|"+s.Limits.Identity()+"|"+u.Content, in)
			}
		}, reader.Close
	})
	for _, i := range rest {
		s.files[i].Inside = unlooked(cause)
	}
	for i := range s.files {
		if u := &s.files[i]; u.Usual == "" && u.Inside != nil {
			u.Usual = u.Inside.Usual
		}
	}
	// Copies have the same usual extension. Only one of them was looked into.
	usual := map[string]string{}
	for _, u := range s.files {
		if u.Inside != nil {
			usual[u.Content] = u.Usual
		}
	}
	for i := range s.files {
		if u := &s.files[i]; u.Usual == "" && u.Content != "" {
			u.Usual = usual[u.Content]
		}
	}
}

func unlooked(c Cause) *relate.Inside {
	return &relate.Inside{Version: parts.Version, Outcome: relate.Limited, Why: c.String()}
}

// key seals stored ids and selects which words stand for a long text. With a
// journal it is random and stays there, next to what it seals, so it protects
// reports and not the journal. Without one, nothing made with it outlives the
// run. It then follows from the files, so that the same files give the same
// report, and one file alone cannot be made to fit it.
func (s *relater) key() []byte {
	const name = "relate|key"
	if s.Journal == nil {
		var all []string
		for _, u := range s.files {
			all = append(all, fmt.Sprintf("%d %s", u.Bytes, u.Content))
		}
		slices.Sort(all)
		sum := sha256.Sum256([]byte(name + "\n" + strings.Join(all, "\n")))
		return sum[:]
	}
	var text string
	if s.Journal.Recall(name, &text) {
		if key, err := hex.DecodeString(text); err == nil && len(key) == 32 {
			return key
		}
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails
	_ = s.Journal.Keep(name, hex.EncodeToString(key))
	return key
}

func (s *relater) report() {
	r := &s.out
	named := map[string]bool{}
	add := func(ids ...string) {
		for _, id := range ids {
			named[id] = true
		}
	}
	add(r.Empty...)
	for i, g := range r.Copies {
		add(g.Files...)
		if s.Digests {
			r.Copies[i].SHA256 = s.content(g.Files[0])
		}
	}
	for _, x := range r.Relations {
		add(append([]string{x.From, x.To}, x.Candidates...)...)
	}
	for _, g := range r.Texts {
		add(g.Files...)
	}
	for _, g := range r.Passages {
		add(g.Files...)
	}
	for _, g := range r.Templates {
		add(g.Files...)
	}
	for _, g := range r.Families {
		add(g.Files...)
	}
	for _, g := range r.SharedIDs {
		add(g.Files...)
	}
	for _, g := range r.Pictures {
		add(g.Files...)
	}
	if r.PictureScan != nil {
		for _, g := range r.PictureScan.Gaps {
			add(g.File)
		}
	}
	if r.TextScan != nil {
		for _, g := range r.TextScan.Gaps {
			add(g.File)
		}
	}
	for _, x := range r.Shared {
		for _, w := range x.In {
			add(w.File)
		}
	}
	for _, g := range slices.Concat(r.Unread, r.Partly) {
		add(g.File)
	}
	r.Files = []RelatedFile{}
	stopped := map[string]int{}
	for i := range s.files {
		u := &s.files[i]
		if u.stopped {
			stopped[u.Problem]++
		}
		if named[u.ID] {
			f := RelatedFile{ID: u.ID, Path: u.Path, Bytes: u.Bytes}
			if !u.Modified.IsZero() {
				f.Modified = u.Modified.UTC().Format(time.RFC3339)
			}
			r.Files = append(r.Files, f)
		}
	}
	for _, g := range r.Partly {
		if g.Outcome == relate.Limited || g.Outcome == relate.Failed {
			stopped["not looked into completely: "+g.Why]++
		}
	}
	for why, n := range s.missed {
		r.Incomplete = append(r.Incomplete, fmt.Sprintf("cut-off copies, %s: %d files", why, n))
	}
	if t := r.Summary.Texts; t != nil && t.Crowded > 0 {
		s.untold["more similar texts than are checked for one file"] += t.Crowded
	}
	if t := r.Summary.Texts; t != nil && t.Unlisted > 0 {
		r.Incomplete = append(r.Incomplete, fmt.Sprintf("texts, limit on relations in a report: %d not listed", t.Unlisted))
	}
	for why, n := range s.untold {
		r.Incomplete = append(r.Incomplete, fmt.Sprintf("texts, %s: %d files", why, n))
	}
	for why, n := range stopped {
		r.Incomplete = append(r.Incomplete, fmt.Sprintf("%s: %d files", why, n))
	}
	s.incompleteFacts()
	s.incompletePictures()
	slices.Sort(r.Incomplete)
	r.Complete = len(r.Incomplete) == 0
}

func (s *relater) content(id string) string {
	if s.byID == nil {
		s.byID = make(map[string]string, len(s.files))
		for _, u := range s.files {
			s.byID[u.ID] = u.Content
		}
	}
	return s.byID[id]
}
