package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// CombinationSchema changes when a field changes its meaning. CompactSchema is
// the form that states every offer once, see Compact.
const (
	CombinationSchema = "combination-1"
	CompactSchema     = "combination-2"
)

// StageVerify checks that files are still those that the reports describe.
const StageVerify Stage = "verify"

const combinationNote = "These are proposals from related files. Every one needs a person's decision, no file was renamed, and nothing applies this report. It holds names from private files, so treat it as private."

// Verify is how closely files are compared with the reports.
type Verify string

const (
	VerifyNone     Verify = "none"     // the reports are believed
	VerifySize     Verify = "size"     // the file is there and has the same size
	VerifyChecksum Verify = "checksum" // it has the same content
)

// Look compares a file with what a report says about it, and returns what is
// wrong.
func (v Verify) Look(ctx context.Context, path string, bytes int64, sha string) string {
	if v == VerifyNone {
		return ""
	}
	st, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "the file is no longer there"
	case err != nil || !st.Mode().IsRegular() || utils.CheckPath(path) != nil:
		return "the file cannot be accessed safely"
	case st.Size() != bytes:
		return "the file changed since the analysis"
	case v == VerifyChecksum:
		if sum, err := utils.Digest(ctx, path); err != nil || sum != sha {
			return "the file changed since the analysis"
		}
	}
	return ""
}

// CombineScan configures Combine.
type CombineScan struct {
	Analyses     []string // reports of analyze
	Relations    string   // a report of relate, or empty for equal checksums only
	Limit        int      // bytes in a name
	ASCII        bool
	VerifiedOnly bool // leave out names that rest on uncertain relations
	Verify       Verify
	Workers      int
	Tell         func(stage Stage, done, total int)
}

// Combination is the report of Combine.
type Combination struct {
	Schema    string            `json:"schema"`
	Note      string            `json:"note"`
	Rules     map[string]string `json:"rules"`
	Analyses  []Source          `json:"analyses"`
	Relations *Source           `json:"relations,omitempty"`

	Complete   bool     `json:"complete"`
	Incomplete []string `json:"incomplete,omitempty"`
	Gains      Gains    `json:"summary"`

	// Files lists those with something to tell, and Others the sources that
	// are not among them.
	Files  []CombinedFile `json:"files"`
	Others []RelatedFile  `json:"others"`
	// Left lists files that changed since the reports, or are gone.
	Left []relate.Gap `json:"left,omitempty"`

	Millis int64 `json:"millis"`
}

// CombinedFile shows a file's own proposal, unchanged, beside what its
// relations offer.
type CombinedFile struct {
	ID       string  `json:"id"`
	Path     string  `json:"path"`
	Finding  Finding `json:"finding"`
	Damage   string  `json:"damage,omitempty"`
	Own      OwnName `json:"own"`
	Review   Care    `json:"review"`             // of what is offered
	Shares   int     `json:"shares,omitempty"`   // other contents here with the first offered name
	Withheld int     `json:"withheld,omitempty"` // kinds of sensitive details that analyze kept out
	borrow.Outcome
}

// OwnName is what analyze proposed for the file alone.
type OwnName struct {
	Name       string   `json:"name,omitempty"`
	Filename   string   `json:"filename,omitempty"`
	Level      string   `json:"level"`
	Basis      Basis    `json:"basis,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
	Review     Care     `json:"review"`
	Support    []string `json:"support,omitempty"`
	Conflicts  []string `json:"conflicts,omitempty"`
}

// Gains compares names before and after.
type Gains struct {
	Files   int `json:"files"`
	Unnamed int `json:"unnamed"` // before
	Generic int `json:"generic"` // only a category, before
	Good    int `json:"good"`    // more than a category, before

	UnnamedProposed    int `json:"unnamedProposed"`    // have a verified name now
	UnnamedAlternative int `json:"unnamedAlternative"` // have uncertain ones to look at
	GenericProposed    int `json:"genericProposed"`
	GenericAlternative int `json:"genericAlternative"`
	GoodOffered        int `json:"goodOffered"`  // more to look at beside a good name, which stays
	NeedReview         int `json:"needReview"`   // files with anything offered
	FromPictures       int `json:"fromPictures"` // offered names that only a picture model vouches for

	Relations borrow.Summary `json:"relations"`
	// Spared is the work of analyze that copies did not repeat.
	Spared map[Stage]Spared `json:"spared,omitempty"`
}

// Spared counts copies that took a result over, and the time it took once.
type Spared struct {
	Files  int   `json:"files"`
	Millis int64 `json:"millis"`
}

// readAnalysis reads a report of analyze that states checksums.
func readAnalysis(path string) (a Analysis, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(b, &a); err != nil || a.Schema != AnalysisSchema {
		return a, fmt.Errorf("%q is not a report of analyze in the form %s", path, AnalysisSchema)
	}
	if a.Estimate != nil {
		return a, fmt.Errorf("%q only estimates the work and holds no checksums", path)
	}
	return a, nil
}

// ReadRelations reads a report of relate that was made by the present rules.
func ReadRelations(path string) (Relations, error) { return readRelations(path) }

// readRelations reads a report of relate that was made by the present rules.
func readRelations(path string) (r Relations, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Schema != RelationsSchema {
		return r, fmt.Errorf("%q is not a report of relate in the form %s", path, RelationsSchema)
	}
	for part, rules := range map[string][]string{"rules": {relate.Version}, "damaged": {relate.CutVersion, relate.SegmentsVersion}, "text": {relate.TextVersion},
		"facts": {relate.VersionsVersion, relate.ReferencesVersion}, "pictures": {relate.PicturesVersion}} {
		have, used := r.Versions[part]
		if !used && part != "rules" {
			continue
		}
		for _, v := range rules {
			if !slices.Contains(strings.Split(have, "|"), v) {
				return r, fmt.Errorf("%q was made by other rules (%s: %s), so its strengths mean something else; run relate again", path, part, have)
			}
		}
	}
	return r, nil
}

// known is one file of an analysis.
type known struct {
	Analyzed
	gone string // why it was left out
}

type combiner struct {
	CombineScan
	files []known
	byID  map[string]int
	lost  map[string]string // files without a checksum, by path, if not nil
	out   Combination
}

// Combine proposes names from what related files say. It takes finished
// reports, repeats no analysis, and writes nothing.
func Combine(ctx context.Context, c CombineScan) (Combination, error) {
	start := time.Now()
	switch {
	case len(c.Analyses) == 0:
		return Combination{}, errors.New("a report of analyze is needed")
	case c.Workers < 1 || c.Workers > 32:
		return Combination{}, errors.New("workers must be 1-32")
	case c.Limit < 1 || c.Limit > 80:
		return Combination{}, errors.New("a name must have 1-80 bytes")
	case !slices.Contains([]Verify{VerifyNone, VerifySize, VerifyChecksum}, c.Verify):
		return Combination{}, fmt.Errorf("files can be verified by none, size or checksum, not %q", c.Verify)
	}
	s := &combiner{CombineScan: c, byID: map[string]int{}}
	s.out = Combination{Schema: CombinationSchema, Note: combinationNote, Rules: map[string]string{"combine": borrow.Version, "verify": string(c.Verify)}, Files: []CombinedFile{}, Others: []RelatedFile{}}
	if err := s.load(); err != nil {
		return Combination{}, err
	}
	var r Relations
	if c.Relations != "" {
		var err error
		if r, err = readRelations(c.Relations); err != nil {
			return Combination{}, err
		}
		s.out.Relations = &Source{Kind: "relations", Files: r.Summary.Files, Schema: r.Schema, Complete: &r.Complete}
		s.match(&r)
	}
	opt := borrow.Options{Limit: c.Limit, ASCII: c.ASCII, VerifiedOnly: c.VerifiedOnly, Mentions: vision.Mentions,
		Filename: func(file, name string) string { return withExtension(name, &s.files[s.byID[file]].Analyzed) }}
	// What changed since the reports is left out, and the rest is decided again.
	checked := map[string]bool{}
	var result borrow.Result
	for {
		result = borrow.Combine(s.input(), r.Result, opt)
		changed, err := s.verify(ctx, result, checked)
		if err != nil {
			return Combination{}, err
		}
		if !changed {
			break
		}
	}
	s.report(result)
	s.out.Millis = time.Since(start).Milliseconds()
	return s.out, nil
}

func (s *combiner) load() error {
	contents := map[string]string{} // by path
	for _, path := range s.Analyses {
		a, err := readAnalysis(path)
		if err != nil {
			return err
		}
		s.out.Analyses = append(s.out.Analyses, Source{Kind: "analysis", Files: len(a.Files), Schema: a.Schema, Complete: &a.Complete})
		if !a.Complete {
			s.out.Incomplete = append(s.out.Incomplete, "an analysis was incomplete: "+strings.Join(a.Incomplete, "; "))
		}
		s.spare(&a)
		for _, f := range a.Files {
			if f.SHA256 == "" { // unreadable, or not examined
				if s.lost != nil {
					s.lost[f.Path] = f.FindingWhy
				}
				continue
			}
			k := known{Analyzed: f}
			if have, ok := contents[f.Path]; ok && have != f.SHA256 {
				k.gone = "two analyses state different contents"
				for i := range s.files {
					if s.files[i].Path == f.Path {
						s.files[i].gone = k.gone
					}
				}
			}
			contents[f.Path] = f.SHA256
			s.files = append(s.files, k)
		}
	}
	slices.SortStableFunc(s.files, func(a, b known) int { return strings.Compare(a.Path, b.Path) })
	for i, f := range s.files {
		if _, again := s.byID[f.ID]; !again {
			s.byID[f.ID] = i
		}
	}
	return nil
}

// spare adds up what copies did not repeat.
func (s *combiner) spare(a *Analysis) {
	first := map[string]*Analyzed{}
	for i := range a.Files {
		first[a.Files[i].ID] = &a.Files[i]
	}
	for _, f := range a.Files {
		o := first[f.SameAs]
		if o == nil {
			continue
		}
		for _, r := range f.Stages {
			if r.Did != DidReuse || r.Why != sharedContent {
				continue
			}
			for _, q := range o.Stages {
				if q.Stage == r.Stage {
					if s.out.Gains.Spared == nil {
						s.out.Gains.Spared = map[Stage]Spared{}
					}
					x := s.out.Gains.Spared[r.Stage]
					x.Files++
					x.Millis += q.Millis
					if q.Stage == StageOpen { // which includes measuring
						for _, m := range o.Stages {
							if m.Stage == StageMeasure {
								x.Millis -= m.Millis
							}
						}
					}
					s.out.Gains.Spared[r.Stage] = x
				}
			}
		}
	}
}

// match checks that both reports speak of the same files. An id stands for a
// path and a content, so one that no analysis knows is another state of a file
// or another file.
func (s *combiner) match(r *Relations) {
	if !r.Complete {
		s.out.Incomplete = append(s.out.Incomplete, "the search for relations was incomplete: "+strings.Join(r.Incomplete, "; "))
	}
	paths := map[string]bool{}
	for _, f := range s.files {
		paths[f.Path] = true
	}
	other, strange := 0, 0
	for _, f := range r.Files {
		if _, ok := s.byID[f.ID]; ok {
			continue
		}
		if paths[f.Path] {
			other++
		} else {
			strange++
		}
	}
	if other > 0 {
		s.out.Incomplete = append(s.out.Incomplete, fmt.Sprintf("%d files have another content in the relations, or none that relate checked; run relate --from with the report of analyze", other))
	}
	if strange > 0 {
		s.out.Incomplete = append(s.out.Incomplete, fmt.Sprintf("%d files of the relations are in no analysis", strange))
	}
}

var channelWords = map[evidence.Channel]string{
	evidence.ChannelContent: "written in the file", evidence.ChannelStored: "stored in the file", evidence.ChannelRecognised: "read from the picture or page",
	evidence.ChannelSeen: "recognised by the small picture model", evidence.ChannelOutside: "kept outside the file"}

const agreedPrefix = "confirmed by another source: "

var keptExtension = regexp.MustCompile(`^\.[A-Za-z0-9]{1,8}$`)

var supportLine = regexp.MustCompile(`^([a-z]+): ("(?:[^"\\]|\\.)*"), (.+)$`)

// partsOf reads back what support wrote, so that reports made without the
// complete evidence can be used too.
func partsOf(lines []string) (out []naming.Part) {
	for _, l := range lines {
		m := supportLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		text, err := strconv.Unquote(m[2])
		if err != nil {
			continue
		}
		for c, words := range channelWords {
			if words == m[3] {
				out = append(out, naming.Part{Is: m[1], Text: text, Channel: c})
			}
		}
	}
	return out
}

func levelOf(s string) naming.Level {
	for l := naming.Unnamed; l <= naming.Specific; l++ {
		if l.String() == s {
			return l
		}
	}
	return naming.Unnamed
}

// ownNames lists what an analysis found for a file by itself. Nothing that was
// borrowed can be among it, because Combine reads reports of analyze only.
func ownNames(f *Analyzed) (out []borrow.Name) {
	p := &f.Proposal
	add := func(n borrow.Name) {
		if n.Base != "" && !slices.ContainsFunc(out, func(o borrow.Name) bool { return o.Base == n.Base }) {
			out = append(out, n)
		}
	}
	if p.Name != "" {
		n := borrow.Name{Base: p.Name, Level: levelOf(p.Level), Basis: string(p.Basis), Confidence: p.Confidence, Disputed: naming.Contradicted(p.Conflicts)}
		if p.Basis != BasisModel {
			n.Parts, n.InText = partsOf(p.Support), slices.Contains(p.Support, agreedPrefix+string(evidence.ChannelContent))
		}
		add(n)
	}
	if f.Evidence != nil {
		for _, n := range f.Evidence.Name.Names {
			add(borrow.Name{Base: n.Base, Level: n.Level, Basis: string(basisOf(n)), Confidence: n.Confidence, Disputed: naming.Contradicted(n.Conflicts), Parts: n.Parts, InText: slices.Contains(n.Agreed, evidence.ChannelContent)})
		}
	}
	for _, a := range p.Alternatives {
		// Another phrase of the file was preferred, so these stay behind.
		// Labels are lent, because a picture shows the same to everybody.
		if a.Basis != BasisFile {
			add(borrow.Name{Base: a.Name, Level: levelOf(a.Level), Basis: string(a.Basis)})
		}
	}
	return out
}

func (s *combiner) input() []borrow.File {
	out := make([]borrow.File, 0, len(s.files))
	for i := range s.files {
		f := &s.files[i]
		if f.gone != "" {
			continue
		}
		x := borrow.File{ID: f.ID, Content: f.SHA256, Names: ownNames(&f.Analyzed), Named: f.Proposal.Name != "", Guarded: len(f.Withheld) > 0}
		for _, r := range f.Stages {
			if r.Did == DidLimit || r.Did == DidMiss {
				x.Undone = fmt.Sprintf("the stage %q did not run, %s", r.Stage, r.Why)
			}
		}
		out = append(out, x)
	}
	return out
}

// verify looks at the files behind what is offered. It reports whether some
// had to be left out.
func (s *combiner) verify(ctx context.Context, r borrow.Result, checked map[string]bool) (changed bool, err error) {
	if s.Verify == VerifyNone {
		return false, ctx.Err()
	}
	var which []int
	add := func(id string) {
		if i, ok := s.byID[id]; ok && !checked[id] {
			checked[id] = true
			which = append(which, i)
		}
	}
	for _, o := range r.Files {
		if len(o.Borrowed) == 0 && o.Apart == nil {
			continue
		}
		add(o.File)
		for _, b := range o.Borrowed {
			add(b.Source)
		}
	}
	problems := make([]string, len(s.files))
	pool := &pipeline{workers: s.Workers, tell: s.Tell, gate: &gate{}}
	pool.each(ctx, StageVerify, which, false, func() (func(int), func()) {
		return func(i int) {
			f := &s.files[i]
			problems[i] = s.Verify.Look(ctx, f.Path, f.Bytes, f.SHA256)
		}, func() {}
	})
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	for i, why := range problems {
		if why == "" {
			continue
		}
		changed = true
		for k := range s.files { // another analysis may describe it too
			if s.files[k].Path == s.files[i].Path {
				s.files[k].gone = why
			}
		}
	}
	return changed, nil
}

// withExtension adds the ending that fits a file.
func withExtension(name string, f *Analyzed) string {
	if ext := strings.TrimPrefix(f.Extension, "."); ext != "" {
		return name + "." + ext
	}
	// Nothing is known about the format, so the extension stays as it is.
	if ext := filepath.Ext(f.Path); keptExtension.MatchString(ext) {
		return name + ext
	}
	return name
}

func (s *combiner) report(r borrow.Result) {
	g := &s.out.Gains
	g.Relations = r.Summary
	listed := map[string]bool{}
	sources := map[string]bool{}
	seen, gone := map[string]bool{}, 0
	for i := range s.files {
		f := &s.files[i]
		if seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		if f.gone != "" {
			s.out.Left = append(s.out.Left, relate.Gap{File: f.ID, Why: f.gone})
			s.out.Others = append(s.out.Others, RelatedFile{ID: f.ID, Path: f.Path, Bytes: f.Bytes})
			listed[f.ID] = true
			gone++
			continue
		}
		g.Files++
		switch l := levelOf(f.Proposal.Level); {
		case f.Proposal.Name == "":
			g.Unnamed++
		case l == naming.Category:
			g.Generic++
		default:
			g.Good++
		}
	}
	if gone > 0 {
		s.out.Incomplete = append(s.out.Incomplete, fmt.Sprintf("%d files changed since the analysis or cannot be read, and were left out", gone))
	}
	contents := map[string]map[string]bool{}
	for _, o := range r.Files {
		f := &s.files[s.byID[o.File]]
		p := &f.Proposal
		x := CombinedFile{ID: f.ID, Path: f.Path, Finding: f.Finding, Damage: f.Damage, Withheld: len(f.Withheld), Review: CareNone, Outcome: o,
			Own: OwnName{Name: p.Name, Filename: p.Filename, Level: p.Level, Basis: p.Basis, Confidence: p.Confidence, Review: p.Review, Support: p.Support, Conflicts: p.Conflicts}}
		var first *evidence.Borrowed
		for _, b := range x.Borrowed {
			sources[b.Source] = true
			if b.Use == evidence.UseRejected {
				continue
			}
			if first == nil {
				first = b
			}
			if b.Basis != string(BasisFile) {
				g.FromPictures++
			}
		}
		if x.Apart != nil {
			own := *x.Apart
			own.Filename = withExtension(own.Name, &f.Analyzed)
			x.Apart = &own
		}
		if first != nil || x.Apart != nil {
			x.Review = CareCheck // whatever the relation, a person decides
			g.NeedReview++
			offered := cmp.Or(x.first(), "")
			if contents[offered] == nil {
				contents[offered] = map[string]bool{}
			}
			contents[offered][f.SHA256] = true
		}
		if first != nil {
			proposed := first.Use == evidence.UseProposed
			switch l := levelOf(p.Level); {
			case p.Name == "" && proposed:
				g.UnnamedProposed++
			case p.Name == "":
				g.UnnamedAlternative++
			case l == naming.Category && proposed:
				g.GenericProposed++
			case l == naming.Category:
				g.GenericAlternative++
			default:
				g.GoodOffered++
			}
		} else if x.Apart != nil {
			g.GoodOffered++
		}
		listed[f.ID] = true
		s.out.Files = append(s.out.Files, x)
	}
	for i := range s.out.Files {
		x := &s.out.Files[i]
		x.Shares = max(0, len(contents[x.first()])-1)
	}
	for _, id := range slices.Sorted(maps.Keys(sources)) {
		if !listed[id] {
			f := &s.files[s.byID[id]]
			s.out.Others = append(s.out.Others, RelatedFile{ID: f.ID, Path: f.Path, Bytes: f.Bytes})
		}
	}
	slices.SortFunc(s.out.Others, func(a, b RelatedFile) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.ID, b.ID))
	})
	s.out.Complete = len(s.out.Incomplete) == 0
}

// first is the name that a person would look at first, or empty.
func (x *CombinedFile) first() string {
	for _, b := range x.Borrowed {
		if b.Use != evidence.UseRejected {
			return b.Name
		}
	}
	if x.Apart != nil {
		return x.Apart.Name
	}
	return ""
}
