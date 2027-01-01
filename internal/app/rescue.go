package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

const (
	RescueSchema   = "recovered-1"
	ManifestSchema = "recovered-manifest-1"
	// ManifestName is written last in the folder of a source. A folder without
	// it was not finished.
	ManifestName = "manifest.json"
	RescueReport = "recover-report.json"

	rescueNote   = "Parts that survive in damaged files. None is a repaired original. A checksum shows that a part is as it was stored, not who made it or whether it was the last version. No source was changed, and nothing was opened or run. This report holds paths and names, so treat it as private."
	manifestNote = "Where each file in this folder comes from. Byte ranges count from 0 and end before \"to\". A file in this folder is a component of the source or derived from it, and no separate find. Treat it like the source: it was not checked for harmful content."
)

// Kinds of artifacts.
const (
	KindPicture   = "picture"
	KindFile      = "file"
	KindText      = "text"
	KindComponent = "component" // of an Office or OpenDocument file, such as word/styles.xml
)

// Kinds lists all of them. The last one is left out unless asked for.
var Kinds = []string{KindPicture, KindFile, KindText, KindComponent}

// Completeness says how much of a part an artifact holds.
type Completeness string

const (
	CompleteWhole  Completeness = "complete"    // it agrees with a checksum stored in the source
	CompleteUnsure Completeness = "unconfirmed" // both ends are there, and nothing in the file confirms the rest
	CompletePartly Completeness = "partial"     // something is known or likely to be missing
)

type ArtifactState string

const (
	ArtifactPlanned ArtifactState = "planned" // a preview; nothing was written
	ArtifactWritten ArtifactState = "written"
	ArtifactFailed  ArtifactState = "failed"
)

// Artifact is one file that was or could be written.
type Artifact struct {
	File   string        `json:"file"` // in the folder of its source
	State  ArtifactState `json:"state"`
	Why    string        `json:"why,omitempty"` // of a failure
	Kind   string        `json:"kind"`
	Format string        `json:"format,omitempty"` // from the content
	// Part is what the source calls it. It may hold anything and is no path.
	Part string `json:"part,omitempty"`
	// From and To are the stored bytes in the source.
	From      int64  `json:"from,omitempty"`
	To        int64  `json:"to,omitempty"`
	Procedure string `json:"procedure"`
	Bytes     int64  `json:"bytes"`

	Check        evidence.Check `json:"check"`
	Expected     string         `json:"expected,omitempty"` // checksum stored in the source, which the content agrees with
	Completeness Completeness   `json:"completeness"`
	// Integrity says how far the content was checked.
	Integrity evidence.Integrity `json:"integrity,omitempty"`
	// Inside is the damaged part of the source that this one stands in. It is
	// then no part of the document itself.
	Inside   string    `json:"inside,omitempty"`
	Old      bool      `json:"old,omitempty"` // replaced later in the source
	Limits   []string  `json:"limits,omitempty"`
	SHA256   string    `json:"sha256,omitempty"` // of the written file
	Sections []Section `json:"sections,omitempty"`

	index int // in the list of parts, or derivedPart or missingPart
}

const (
	derivedPart = -1 // the text
	missingPart = -2 // approved, and not found again
)

// Leftover counts parts that are not offered, for one reason.
type Leftover struct {
	Why   string   `json:"why"`
	Count int      `json:"count"`
	Parts []string `json:"parts,omitempty"` // the first of them
}

// RescueSource is one damaged file and what can be taken from it.
type RescueSource struct {
	Path    string                    `json:"path"`
	Copies  []string                  `json:"copies,omitempty"` // further files with the same bytes
	Bytes   int64                     `json:"bytes"`
	SHA256  string                    `json:"sha256"`
	Asked   string                    `json:"asked"` // why it was searched
	Format  string                    `json:"format,omitempty"`
	Outcome evidence.RecoveredOutcome `json:"outcome"`
	Why     string                    `json:"why"`
	Lost    []string                  `json:"lost,omitempty"`
	Limits  []string                  `json:"limits,omitempty"`

	Folder    string     `json:"folder,omitempty"` // in the output folder
	Artifacts []Artifact `json:"artifacts"`
	Left      []Leftover `json:"left,omitempty"`
}

// Manifest describes the folder of one source.
type Manifest struct {
	Schema  string       `json:"schema"`
	Note    string       `json:"note"`
	Version string       `json:"version"`
	Source  RescueSource `json:"source"`
}

type Unsearched struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type RescueTally struct {
	Files     int   `json:"files"`
	Healthy   int   `json:"healthy"`  // or of a kind that is not searched
	Searched  int   `json:"searched"` // contents, each once
	Artifacts int   `json:"artifacts"`
	Bytes     int64 `json:"bytes"`
	Written   int   `json:"written"`
	Failed    int   `json:"failed"`
}

// Rescue is the result of a preview or an export.
type Rescue struct {
	Schema     string         `json:"schema"`
	Note       string         `json:"note"`
	Version    string         `json:"version"`
	Output     string         `json:"output,omitempty"` // empty in a preview
	Kinds      []string       `json:"kinds"`
	Sources    []RescueSource `json:"sources"`
	Unsearched []Unsearched   `json:"unsearched,omitempty"`
	Tally      RescueTally    `json:"tally"`
	Complete   bool           `json:"complete"`
	Incomplete []string       `json:"incomplete,omitempty"`
	Millis     int64          `json:"millis"`
}

// RecoverScan configures Recover. Without Output nothing is written.
type RecoverScan struct {
	Output  string // a folder that doesn't exist yet
	Kinds   []string
	Every   bool // also search files that seem healthy
	Workers int
	Tell    func(stage Stage, done, total int)
	Disk    func(ctx context.Context, dir string) int // free megabytes; for tests
	// Approved limits an export to parts that a person chose from a preview with
	// the same Kinds. Other files are not searched. Nil means everything.
	Approved []Approved
}

// Approved names parts of one source by their File in a preview. They are
// written only if the source still has the same content.
type Approved struct {
	Path   string   `json:"path"`
	SHA256 string   `json:"sha256"`
	Files  []string `json:"files"`
}

const notApproved = "it was not approved"

// rescueLimits allow more parts and time than a proposal of a name needs.
var rescueLimits = func() salvage.Limits {
	l := salvage.Defaults
	l.Listed, l.Time, l.Pixels = 10_000, time.Minute, 400_000_000
	return l
}()

// spareDisk is how many megabytes an export leaves free.
const spareDisk = 512

type rescuer interface {
	Read(ctx context.Context, path string, l salvage.Limits) (evidence.Recovered, error)
	Extract(ctx context.Context, path, digest, dir string, l salvage.Limits, want []salvage.Want) ([]salvage.Extracted, error)
	Close()
}

var newRescuer = func() rescuer { return salvage.NewReader() }

// Recover finds the parts that survive in damaged files. With an output folder
// it also writes them there, and never anywhere else.
func Recover(ctx context.Context, roots []string, c RecoverScan) (Rescue, error) {
	start := time.Now()
	if len(c.Kinds) == 0 {
		c.Kinds = Kinds[:3]
	}
	out := Rescue{Schema: RescueSchema, Note: rescueNote, Version: salvage.Version, Kinds: c.Kinds, Sources: []RescueSource{}}
	for _, k := range c.Kinds {
		if !slices.Contains(Kinds, k) {
			return out, fmt.Errorf("the kind %q is not one of %s", k, strings.Join(Kinds, ", "))
		}
	}
	p, err := newPipeline(ctx, roots, c.Workers, nil)
	if err != nil {
		return out, err
	}
	p.full, p.tell = true, c.Tell
	approved := map[string]Approved{}
	if c.Approved != nil {
		if c.Output == "" {
			return out, errors.New("an approval has no use without an output folder")
		}
		for _, a := range c.Approved {
			if len(a.Files) == 0 || len(a.SHA256) != 64 || approved[a.Path].Path != "" {
				return out, errors.New("an approval needs a file, its checksum and at least one part, each file once")
			}
			approved[a.Path] = a
		}
		if len(approved) == 0 {
			return out, errors.New("nothing was approved")
		}
		c.Every = true // the preview may have been asked for healthy files too
		p.only(func(path string) bool { return approved[path].Path != "" })
	}
	var left atomic.Int64
	if c.Output != "" {
		if c.Output, err = newOutput(c.Output, roots); err != nil {
			return out, err
		}
		out.Output = c.Output
		if c.Disk == nil {
			c.Disk = func(ctx context.Context, dir string) int { return resources.Read(ctx, dir).Disk }
		}
		left.Store(1 << 62)
		if free := c.Disk(ctx, c.Output); free != resources.Unknown {
			left.Store(int64(free-spareDisk) << 20)
		}
	}

	p.open(ctx)
	which := p.damaged(ctx, c.Every)
	first := map[string]int{}
	var once []int
	at := map[int]int{}
	for _, i := range which {
		u := &p.files[i]
		if n, ok := first[u.SHA256]; ok {
			s := &out.Sources[at[n]]
			s.Copies = append(s.Copies, u.Path)
			continue
		}
		first[u.SHA256], at[i] = i, len(out.Sources)
		once = append(once, i)
		out.Sources = append(out.Sources, RescueSource{Path: u.Path, Bytes: u.SizeBytes, SHA256: u.SHA256, Asked: u.asked, Outcome: evidence.RecoveredFailed, Why: "the run ended before it was searched", Artifacts: []Artifact{}})
	}
	p.each(ctx, StageRecover, once, false, func() (func(int), func()) {
		r := newRescuer()
		return func(i int) {
			s := &out.Sources[at[i]]
			found, err := r.Read(ctx, s.Path, rescueLimits)
			if err == nil && !still(ctx, s) {
				err = errChanged
			}
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				s.Why = err.Error()
				return
			}
			text := s.plan(found, c.Kinds)
			if a, ok := approved[s.Path]; ok {
				if err := s.keepOnly(a); err != nil {
					s.Outcome, s.Why, s.Artifacts = evidence.RecoveredFailed, err.Error(), nil
					return
				}
			}
			if c.Output != "" && len(s.Artifacts) > 0 {
				export(ctx, r, c.Output, s, text, &left)
			}
		}, r.Close
	})

	for _, a := range c.Approved {
		if !slices.ContainsFunc(out.Sources, func(s RescueSource) bool { return s.Path == a.Path || slices.Contains(s.Copies, a.Path) }) {
			out.Sources = append(out.Sources, RescueSource{Path: a.Path, SHA256: a.SHA256, Asked: "it was approved", Outcome: evidence.RecoveredFailed, Why: "the file is no longer there, or cannot be read", Artifacts: []Artifact{}})
		}
	}
	for i := range p.files {
		u := &p.files[i]
		switch {
		case !u.reached:
		case !u.open:
			why := "it could not be read"
			if len(u.Errors) > 0 {
				why = u.Errors[0].Message
			}
			out.Unsearched = append(out.Unsearched, Unsearched{u.Path, why})
		case u.asked == "":
			out.Tally.Healthy++
		}
	}
	out.finish(ctx, len(p.files), len(once))
	out.Millis = time.Since(start).Milliseconds()
	if c.Output != "" {
		if err := utils.PrivateJSON(filepath.Join(c.Output, RescueReport), out, false); err != nil {
			out.Complete, out.Incomplete = false, append(out.Incomplete, "the report could not be written: "+err.Error())
		}
	}
	return out, nil
}

// finish moves files without recoverable parts apart and counts.
func (r *Rescue) finish(ctx context.Context, files, searched int) {
	r.Tally.Files, r.Tally.Searched = files, searched
	failed, limited := 0, 0
	r.Sources = slices.DeleteFunc(r.Sources, func(s RescueSource) bool {
		if s.Outcome != evidence.RecoveredNone {
			return false
		}
		for _, path := range append([]string{s.Path}, s.Copies...) {
			r.Unsearched = append(r.Unsearched, Unsearched{path, s.Why})
		}
		return true
	})
	slices.SortFunc(r.Unsearched, func(a, b Unsearched) int { return strings.Compare(a.Path, b.Path) })
	for i := range r.Sources {
		s := &r.Sources[i]
		switch s.Outcome {
		case evidence.RecoveredFailed:
			failed++
		case evidence.RecoveredLimited:
			limited++
		}
		for _, a := range s.Artifacts {
			r.Tally.Artifacts++
			r.Tally.Bytes += a.Bytes
			switch a.State {
			case ArtifactWritten:
				r.Tally.Written++
			case ArtifactFailed:
				r.Tally.Failed++
			}
		}
	}
	for _, x := range []struct {
		n    int
		what string
	}{{failed, "damaged files could not be searched"}, {limited, "damaged files were searched only up to a limit"}, {r.Tally.Failed, "parts could not be written"}} {
		if x.n > 0 {
			r.Incomplete = append(r.Incomplete, fmt.Sprintf("%d %s", x.n, x.what))
		}
	}
	if ctx.Err() != nil {
		r.Incomplete = append(r.Incomplete, "the run was cancelled")
	}
	r.Complete = len(r.Incomplete) == 0
}

var errChanged = errors.New("the source changed")

func still(ctx context.Context, s *RescueSource) bool {
	sum, err := utils.Digest(ctx, s.Path)
	return err == nil && sum == s.SHA256
}

// damaged chooses the files to search: those that analyze would search, and
// documents and archives whose end is missing.
func (p *pipeline) damaged(ctx context.Context, every bool) (which []int) {
	var ask []int
	for i := range p.files {
		u := &p.files[i]
		if !u.reached || !u.open || u.Observations == nil {
			continue
		}
		container := slices.Contains([]string{"pdf", "office", "opendocument", "archive"}, u.Observations.Format)
		switch u.asked = u.broken(); {
		case u.asked != "" || !container:
		case every:
			u.asked = "every document and archive was to be searched"
		default:
			ask = append(ask, i)
		}
	}
	p.each(ctx, StageRecover, ask, false, func() (func(int), func()) {
		r := parts.NewReader()
		return func(i int) {
			if end, err := r.Shape(ctx, p.files[i].Path); err == nil && end.State == relate.EndBroken {
				p.files[i].asked = "its structure is damaged: " + end.Why
			}
		}, r.Close
	})
	for i := range p.files {
		if p.files[i].asked != "" {
			which = append(which, i)
		}
	}
	return which
}

// only leaves out all other files.
func (p *pipeline) only(wanted func(path string) bool) {
	p.paths = slices.DeleteFunc(p.paths, func(s string) bool { return !wanted(s) })
	p.files = slices.DeleteFunc(p.files, func(u unit) bool { return !wanted(u.Path) })
	for i := range p.files {
		p.files[i].same = i
	}
	p.workers = min(p.workers, max(1, len(p.files)))
}

// keepOnly takes everything out that was not approved.
func (s *RescueSource) keepOnly(a Approved) error {
	if s.SHA256 != a.SHA256 {
		return errors.New("the source changed since its parts were approved")
	}
	wanted := map[string]bool{}
	for _, f := range a.Files {
		wanted[f] = true
	}
	other := Leftover{Why: notApproved}
	s.Artifacts = slices.DeleteFunc(s.Artifacts, func(x Artifact) bool {
		if wanted[x.File] {
			delete(wanted, x.File)
			return false
		}
		if other.Count++; len(other.Parts) < 20 {
			other.Parts = append(other.Parts, x.File)
		}
		return true
	})
	if other.Count > 0 {
		s.Left = append(s.Left, other)
	}
	for _, f := range slices.Sorted(maps.Keys(wanted)) {
		s.Artifacts = append(s.Artifacts, Artifact{File: filepath.Base(f), State: ArtifactFailed, Why: "this approved part was not found again", index: missingPart})
	}
	return nil
}

// newOutput makes the folder. It must be new, so that nothing in it can be
// replaced, and lie outside the folders that are searched.
func newOutput(dir string, roots []string) (string, error) {
	if filepath.Clean(dir) != dir && strings.Contains(dir, "..") {
		return "", fmt.Errorf("the output folder %q is ambiguous", dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := utils.CheckDestination(dir); err != nil {
		return "", fmt.Errorf("the output folder %q must be new and must not lead through links: %w", dir, err)
	}
	for _, root := range roots {
		r, err := os.Stat(root)
		if err != nil || !r.IsDir() {
			continue
		}
		for at := filepath.Dir(dir); ; at = filepath.Dir(at) {
			if a, err := os.Stat(at); err == nil && os.SameFile(a, r) {
				return "", fmt.Errorf("the output folder %q is inside the files to search", dir)
			}
			if at == filepath.Dir(at) {
				break
			}
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// plan turns what was found into artifacts, and returns the text of the one
// that is derived.
func (s *RescueSource) plan(r evidence.Recovered, kinds []string) (text string) {
	s.Format, s.Outcome, s.Why, s.Lost, s.Limits = r.Format, r.Outcome, r.Why, r.Lost, r.Limits
	stem := utils.Sanitize(strings.TrimSuffix(filepath.Base(s.Path), filepath.Ext(s.Path)))
	if stem == "" {
		stem = "file"
	}
	// The digest keeps folders apart, whatever else is searched with them.
	s.Folder = stem + "-" + s.SHA256[:12]
	skip := func(why, id string) {
		i := slices.IndexFunc(s.Left, func(l Leftover) bool { return l.Why == why })
		if i < 0 {
			i, s.Left = len(s.Left), append(s.Left, Leftover{Why: why})
		}
		if s.Left[i].Count++; len(s.Left[i].Parts) < 20 {
			s.Left[i].Parts = append(s.Left[i].Parts, id)
		}
	}
	reserved := map[string]struct{}{ManifestName: {}}
	document := r.Format != "zip" && r.Format != "epub" && r.Format != "pdf"
	for i, p := range r.Parts {
		kind := KindFile
		switch {
		case p.Kind == "picture":
			kind = KindPicture
		case document && !strings.Contains(p.ID, "/embeddings/"):
			kind = KindComponent
		}
		switch {
		case r.Format == "zip" && p.Bytes == 0 && strings.HasSuffix(p.ID, "/"):
			continue // a folder
		case r.Format == "pdf" && p.Kind == "text":
			continue // drawing instructions, whose letters are in the text
		case p.Check == evidence.CheckFailed:
			skip("the content contradicts the checksum stored for it", p.ID)
		case !p.Whole:
			why := "part of it is missing or can't be read"
			if len(p.Notes) > 0 {
				why = p.Notes[len(p.Notes)-1]
			}
			skip(why, p.ID)
		case r.Format == "pdf" && kind == KindPicture && p.Format == "":
			skip("bare pixels, which are no picture file of their own", p.ID)
		case p.Bytes == 0:
			skip("it is empty", p.ID)
		case !slices.Contains(kinds, kind):
			skip("the kind "+kind+" was not asked for", p.ID)
		default:
			a := Artifact{Kind: kind, Format: p.Format, Part: p.ID, From: p.From, To: p.To, Procedure: procedure(p, r.Format), Bytes: p.Bytes, Check: p.Check, Expected: p.Sum, Completeness: CompleteUnsure, Integrity: p.Integrity, Inside: p.Inside, Old: p.Old, Limits: p.Notes, State: ArtifactPlanned, index: i}
			switch {
			case p.Check == evidence.CheckSum:
				a.Completeness = CompleteWhole
			case p.Integrity == evidence.IntegrityPartly:
				a.Completeness = CompletePartly
			}
			if p.Old {
				a.Limits = append(slices.Clone(a.Limits), "a later version of this part is in the source")
			}
			a.File = utils.UniquePlannedPath(artifactName(p.ID, p.Format, p.From), reserved)
			s.Artifacts = append(s.Artifacts, a)
		}
	}
	if n := r.Count - len(r.Parts); n > 0 {
		s.Left = append(s.Left, Leftover{Why: "more parts than one report lists", Count: n})
	}
	if len(r.Text) == 0 {
		return ""
	}
	if !slices.Contains(kinds, KindText) {
		s.Left = append(s.Left, Leftover{Why: "the kind " + KindText + " was not asked for", Count: 1})
		return ""
	}
	text, sections := derivedText(r)
	limits := append([]string{"words, lines and whole pages may be missing"}, r.Limits...)
	if r.Outdated {
		limits = append(limits, "a later version of some part is broken, so this can be older than the document last was")
	}
	s.Artifacts = append(s.Artifacts, Artifact{File: utils.UniquePlannedPath("recovered-text.txt", reserved), State: ArtifactPlanned, Kind: KindText, Format: "txt", Procedure: "derived: letters read from the parts named in the sections, with line breaks and marks added; no copy of any bytes in the source",
		Bytes: int64(len(text)), Check: evidence.CheckNone, Completeness: CompletePartly, Integrity: evidence.IntegrityPartly, Limits: limits, Sections: sections, index: derivedPart})
	return text
}

func procedure(p evidence.RecoveredPart, format string) string {
	method := p.Method
	if format == "pdf" && p.Kind == "picture" { // whose last packing is its own format
		method = method[:max(0, strings.LastIndex(method, "+"))]
	}
	if method == "" || method == "stored" {
		return "bytes copied as they are stored"
	}
	return "bytes unpacked with " + method
}

// export writes the artifacts of one source into a folder of its own. What
// fails is recorded with the artifact and never stops the others.
func export(ctx context.Context, r rescuer, output string, s *RescueSource, text string, left *atomic.Int64) {
	fail := func(why string) {
		for i := range s.Artifacts {
			if a := &s.Artifacts[i]; a.State == ArtifactPlanned {
				a.State, a.Why = ArtifactFailed, why
			}
		}
	}
	var need int64
	var want []salvage.Want
	for _, a := range s.Artifacts {
		need += a.Bytes
		if a.index >= 0 {
			want = append(want, salvage.Want{Index: a.index, ID: a.Part, From: a.From, To: a.To})
		}
	}
	if left.Add(-need) < 0 {
		left.Add(need)
		fail("there is not enough free space for the parts of this file")
		return
	}
	dir := filepath.Join(output, s.Folder)
	if err := os.Mkdir(dir, 0o700); err != nil {
		fail("its folder could not be made: " + err.Error())
		return
	}
	defer os.Remove(dir) // only succeeds if nothing was written
	stage, err := os.MkdirTemp(dir, ".partial-*")
	if err != nil {
		fail(err.Error())
		return
	}
	defer os.RemoveAll(stage)

	done := map[int]salvage.Extracted{}
	why := "the part was not found again"
	if len(want) > 0 {
		got, err := r.Extract(ctx, s.Path, s.SHA256, stage, rescueLimits, want)
		if err != nil {
			why = err.Error()
		}
		for _, x := range got {
			done[x.Index] = x
		}
	}
	if slices.ContainsFunc(s.Artifacts, func(a Artifact) bool { return a.index == derivedPart }) {
		x := salvage.Extracted{Index: derivedPart, File: "text", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(text)))}
		if err := utils.PrivateWrite(filepath.Join(stage, x.File), []byte(text), false); err != nil {
			x.Err = err.Error()
		}
		done[derivedPart] = x
	}
	if ctx.Err() != nil {
		fail("cancelled")
		return
	}
	if !still(ctx, s) {
		fail(errChanged.Error())
		return
	}
	for i := range s.Artifacts {
		a := &s.Artifacts[i]
		x, ok := done[a.index]
		a.State, a.Why = ArtifactFailed, why
		switch {
		case ok && x.Err != "":
			a.Why = x.Err
		case ok:
			// The staged file is moved, so nothing is written twice.
			if sum, err := utils.Publish(ctx, filepath.Join(stage, x.File), filepath.Join(dir, a.File), x.SHA256, true); err != nil {
				a.Why = err.Error()
			} else {
				a.State, a.Why, a.SHA256 = ArtifactWritten, "", sum
			}
		}
	}
	if !slices.ContainsFunc(s.Artifacts, func(a Artifact) bool { return a.State == ArtifactWritten }) {
		return
	}
	if err := utils.PrivateJSON(filepath.Join(dir, ManifestName), Manifest{ManifestSchema, manifestNote, salvage.Version, *s}, false); err != nil {
		s.Outcome, s.Why = evidence.RecoveredFailed, "parts were written, but not their manifest: "+err.Error()
	}
}

// passive are endings from a stored name that are kept when the content says
// nothing itself. A program or script never keeps its own.
var passive = []string{"txt", "csv", "tsv", "md", "log", "json", "srt", "mp3", "mp4", "m4a", "wav", "ogg", "flac", "avi", "mov", "mkv", "heic", "jp2"}

var endings = map[string][]string{ // the first is used if the stored name has none of them
	"jpeg": {"jpg"}, "png": {"png"}, "gif": {"gif"}, "tiff": {"tif"}, "bmp": {"bmp"}, "webp": {"webp"}, "jp2": {"jp2"}, "pdf": {"pdf"}, "xml": {"xml"},
	"zip": {"zip", "docx", "xlsx", "pptx", "odt", "ods", "odp", "epub"}, "ole": {"bin", "doc", "xls", "ppt", "msg"},
	"": append([]string{"bin"}, passive...),
}

// artifactName makes a file name that is valid on every system. The stored
// name only lends letters and digits to it.
func artifactName(id, format string, from int64) string {
	ext := filepath.Ext(id)
	base := ""
	steps := strings.FieldsFunc(strings.TrimSuffix(id, ext), func(r rune) bool { return r == '/' || r == '\\' })
	for _, step := range slices.Backward(steps) { // the end of a path tells most
		step = strings.Trim(utils.Sanitize(step), "-_")
		if base != "" && step != "" {
			step += "-"
		}
		if len(step)+len(base) > 60 {
			break
		}
		base = step + base
	}
	allowed := endings[format]
	if len(allowed) == 0 {
		allowed = endings[""]
	}
	e := strings.ToLower(strings.TrimPrefix(ext, "."))
	if !slices.Contains(allowed, e) {
		e = allowed[0]
	}
	if !utils.ValidName(base + "." + e) {
		base = fmt.Sprintf("part-%d", from)
	}
	return base + "." + e
}
