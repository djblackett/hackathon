package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// AnalysisSchema changes when a field changes its meaning.
const AnalysisSchema = "analysis-1"

const previewNote = "These are proposals. No file was renamed, copied or sent anywhere, and nothing applies this report."

// Analysis is the report of one run. It holds names and short quotes from
// private files, so treat it as private.
type Analysis struct {
	Schema   string  `json:"schema"`
	Note     string  `json:"note"`
	Profile  Profile `json:"profile"`
	Effort   Effort  `json:"effort"`
	Naming   Naming  `json:"naming"`
	BudgetMS int64   `json:"budgetMs,omitempty"`
	KeepMB   int     `json:"keepMb"`
	Workers  int     `json:"workers"`

	Components []Component `json:"components"`
	// Settings identify the engines and models that produced evidence, so that
	// later work can tell which results may be compared or reused.
	Settings map[string]string `json:"settings"`

	// Complete means that nothing was left out because of a limit, an
	// interruption or a part that broke. Files can still have failed.
	Complete   bool      `json:"complete"`
	Incomplete []string  `json:"incomplete,omitempty"`
	Summary    Tally     `json:"summary"`
	Estimate   *Estimate `json:"estimate,omitempty"` // instead of files, for a plan

	Files []Analyzed `json:"files"`
	// Similar groups pictures that look alike without being identical, by id.
	Similar [][]string `json:"similar,omitempty"`

	Model    *vlm.Stats `json:"model,omitempty"` // of the vision-language model
	PausedMS int64      `json:"pausedMs,omitempty"`
	Millis   int64      `json:"millis"`
}

// Analyzed is one file.
type Analyzed struct {
	// ID stays the same while path and content do. SHA256 identifies content.
	ID        string `json:"id"`
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256,omitempty"`
	PHash     string `json:"phash,omitempty"`
	DHash     string `json:"dhash,omitempty"`
	SameAs    string `json:"sameAs,omitempty"` // id of the first file with this content
	Format    string `json:"format,omitempty"` // from the content
	Extension string `json:"extension,omitempty"`
	Damage    string `json:"damage,omitempty"`
	// NotRead says why a file was not read completely although nothing is known
	// to be wrong with it: a limit, or no reader for its format.
	NotRead string `json:"notRead,omitempty"`
	// Recovered is what single parts of a damaged file still say, on request.
	Recovered *Recovery `json:"recovered,omitempty"`
	// Exported is set for a file that recover took out of another one.
	Exported   *Exported `json:"exported,omitempty"`
	Finding    Finding   `json:"finding"`
	FindingWhy string    `json:"findingWhy"`
	Proposal   Proposal  `json:"proposal"`
	// Withheld names kinds of sensitive details that were kept out of the name.
	// The filter knows some patterns only, so its silence proves nothing.
	Withheld []string    `json:"withheld,omitempty"`
	Stages   []StageRun  `json:"stages"`
	Millis   int64       `json:"millis"`
	Evidence *Suggestion `json:"evidence,omitempty"` // complete, on request
}

// StageTally counts files. Wanted counts those whose evidence called for the
// stage, whether or not it could run.
type StageTally struct {
	Wanted  int         `json:"wanted"`
	Did     map[Did]int `json:"did"`
	Seconds float64     `json:"seconds"` // of the run, starting a model included
}

// Tally counts every file once in Findings, in Levels and in Review.
type Tally struct {
	Files      int                  `json:"files"`
	Examined   int                  `json:"examined"`
	Named      int                  `json:"named"`
	Unnamed    int                  `json:"unnamed"`  // examined, and nothing proposed
	Failed     int                  `json:"failed"`   // the file could not be processed
	Limited    int                  `json:"limited"`  // a limit stopped some work on the file
	Lacking    int                  `json:"lacking"`  // a missing part could have helped
	Copies     int                  `json:"copies"`   // files whose content came earlier
	Damaged    int                  `json:"damaged"`  // something is known to be missing
	Disputed   int                  `json:"disputed"` // proposals with conflicting evidence
	Findings   map[Finding]int      `json:"findings"`
	Levels     map[string]int       `json:"levels"`
	Basis      map[Basis]int        `json:"basis"`
	Review     map[Care]int         `json:"review"`
	Stages     map[Stage]StageTally `json:"stages"`
	LimitedFor map[Cause]int        `json:"limitedFor,omitempty"`
}

func fileID(path, sha string) string {
	h := sha256.Sum256([]byte(sha + "\x00" + path))
	return hex.EncodeToString(h[:8])
}

func (a *Analysis) collect(p *pipeline, c AnalyzeScan) {
	t := Tally{Files: len(p.files), Findings: map[Finding]int{}, Levels: map[string]int{}, Basis: map[Basis]int{}, Review: map[Care]int{}, Stages: map[Stage]StageTally{}, LimitedFor: map[Cause]int{}}
	a.Files = make([]Analyzed, len(p.files))
	contents := map[string]map[string]bool{} // of each proposed name
	taken := exports{}
	for i := range p.files {
		u := &p.files[i]
		f := Analyzed{Path: u.Path, Bytes: u.SizeBytes, SHA256: u.SHA256, Format: u.DetectedMIME, Extension: u.Extension, Damage: damage(u), NotRead: notRead(u), Recovered: recovery(u.Recovered), Withheld: u.Name.Withheld, Stages: u.runs, Millis: u.Millis}
		f.ID = fileID(u.Path, u.SHA256)
		f.Exported = taken.find(u.Path, u.SHA256)
		if u.same != i {
			f.SameAs = a.Files[u.same].ID
			t.Copies++
		}
		if u.picture != nil {
			f.PHash, f.DHash = imaging.Fingerprints(*u.picture)
		}
		f.Finding, f.FindingWhy = finding(u)
		if f.Finding == NotExamined || !u.open {
			f.Proposal = Proposal{Level: naming.Unnamed.String(), Review: CareNone, Abstain: f.FindingWhy}
		} else {
			f.Proposal = propose(u, u.answer, c.Naming, c.Limit, c.ASCII)
		}
		if c.Evidence {
			s := u.Suggestion
			f.Evidence = &s
		}
		if name := f.Proposal.Name; name != "" {
			if contents[name] == nil {
				contents[name] = map[string]bool{}
			}
			contents[name][f.SHA256] = true
		}
		a.Files[i] = f
		t.count(f)
	}
	for i := range a.Files {
		if q := &a.Files[i].Proposal; q.Name != "" {
			q.Shares = len(contents[q.Name]) - 1
		}
	}
	for _, g := range near(p) {
		if len(g) < 2 {
			continue
		}
		ids := make([]string, len(g))
		for n, i := range g {
			ids[n] = a.Files[i].ID
		}
		a.Similar = append(a.Similar, ids)
	}
	for s, x := range t.Stages {
		x.Seconds = p.wall[s].Seconds()
		t.Stages[s] = x
	}
	a.Summary = t
	for _, cause := range []Cause{CauseCancelled, CauseTime, CauseMemory, CausePictures, CauseFileTime} {
		if n := t.LimitedFor[cause]; n > 0 {
			a.Incomplete = append(a.Incomplete, fmt.Sprintf("%s: %d files", cause, n))
		}
	}
	for _, x := range a.Components {
		if x.State == stateBroken {
			a.Incomplete = append(a.Incomplete, fmt.Sprintf("the part %s stopped working: %s", x.Part, x.Detail))
		}
	}
	a.Complete = len(a.Incomplete) == 0
}

func (t *Tally) count(f Analyzed) {
	if f.Finding != NotExamined {
		t.Examined++
	}
	switch {
	case f.Finding == Unreadable:
		t.Failed++
	case f.Proposal.Name != "":
		t.Named++
	case f.Finding != NotExamined:
		t.Unnamed++
	}
	if f.Damage != "" {
		t.Damaged++
	}
	if len(f.Proposal.Conflicts) > 0 {
		t.Disputed++
	}
	t.Findings[f.Finding]++
	t.Levels[f.Proposal.Level]++
	t.Review[f.Proposal.Review]++
	if f.Proposal.Basis != "" {
		t.Basis[f.Proposal.Basis]++
	}
	var causes []Cause
	lacking := false
	for _, r := range f.Stages {
		s := t.Stages[r.Stage]
		if s.Did == nil {
			s.Did = map[Did]int{}
		}
		s.Did[r.Did]++
		if r.Did != DidSkip {
			s.Wanted++
		}
		t.Stages[r.Stage] = s
		if r.Did == DidLimit && !slices.Contains(causes, r.Cause) {
			causes = append(causes, r.Cause)
			t.LimitedFor[r.Cause]++
		}
		lacking = lacking || r.Did == DidMiss
	}
	if len(causes) > 0 {
		t.Limited++
	}
	if lacking {
		t.Lacking++
	}
}

// Estimate is what a run may have to do. Each stage decides about a file only
// when it gets there, so these are upper limits, and usually far too high.
type Estimate struct {
	Files     int            `json:"files"`
	Contents  int            `json:"contents"` // different ones
	Pictures  int            `json:"pictures"`
	Documents int            `json:"documents"` // PDFs, which may hold scanned pages
	Failed    int            `json:"failed"`
	AtMost    map[Stage]int  `json:"atMost"`
	Known     map[string]int `json:"known,omitempty"` // results that the journal already holds
}

func (p *pipeline) estimate(c AnalyzeScan, parts []Component) *Estimate {
	e := &Estimate{Files: len(p.files), AtMost: map[Stage]int{}}
	for i := range p.files {
		u := &p.files[i]
		if !u.reached || !u.open {
			e.Failed++
			continue
		}
		if u.same != i {
			continue
		}
		e.Contents++
		seen := naming.See(u.FileEvidence)
		decodable := u.picture == nil || u.picture.Status == evidence.ImageDecoded || u.picture.Status == evidence.ImagePartial
		pdf := strings.Contains(seen.Format, "pdf")
		if seen.Picture {
			e.Pictures++
		}
		if pdf {
			e.Documents++
		}
		enough := naming.Enough(naming.Fuse(seen, p.fuse))
		if seen.Picture && decodable {
			if p.next(u).Step == naming.StepLook && p.vision != nil {
				e.AtMost[StageLabel]++
			}
			if !enough && ready(parts, PartDescribe) && e.AtMost[StageDescribe] < c.Effort.Pictures {
				e.AtMost[StageDescribe]++
			}
		}
		if p.ocr != nil && (pdf || seen.Picture && decodable && !enough) {
			e.AtMost[StageRead]++
		}
	}
	if c.Journal != nil {
		e.Known = map[string]int{"answers": c.Journal.Answers(), "recognition": c.Journal.Kept()}
	}
	return e
}
