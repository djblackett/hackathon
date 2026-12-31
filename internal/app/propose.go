package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

// Basis is what a proposed name rests on.
type Basis string

const (
	BasisFile   Basis = "file"   // words in the file or details stored in it
	BasisLabels Basis = "labels" // fixed words chosen by the small picture model
	BasisModel  Basis = "model"  // words written by the vision-language model
)

// Finding is how far the evidence in the file got, before any model wrote
// something. It stays the same whatever is proposed.
type Finding string

const (
	Informative    Finding = "informative"    // one good name
	Generic        Finding = "generic"        // accurate at best, and true of many files
	Ambiguous      Finding = "ambiguous"      // several names, a contradiction or thin support
	NoCandidate    Finding = "no-candidate"   // nothing yet, and something was left undone or is unreadable
	Unidentifiable Finding = "unidentifiable" // nothing, and every stage that applies has run
	Unreadable     Finding = "unreadable"     // the file itself could not be processed
	NotExamined    Finding = "not-examined"   // the run ended before this file
)

// Care is how closely a person has to look before using a name. No name is
// ever applied by the program that proposes it.
type Care string

const (
	CareNone    Care = "none"    // nothing is proposed
	CareConfirm Care = "confirm" // well supported; a glance should do
	CareCheck   Care = "check"   // open the file first
)

// Proposal is the outcome for one file.
type Proposal struct {
	Name       string `json:"name,omitempty"` // empty means that the file keeps its name
	Filename   string `json:"filename,omitempty"`
	Level      string `json:"level"` // unidentified, category, descriptive or specific
	Basis      Basis  `json:"basis,omitempty"`
	Confidence string `json:"confidence,omitempty"` // of the evidence; a model's name has none
	Review     Care   `json:"review"`
	Check      string `json:"check,omitempty"`   // what a person should look at
	Abstain    string `json:"abstain,omitempty"` // why nothing is proposed
	Shares     int    `json:"shares,omitempty"`  // other contents in this run with the same name

	Support   []string `json:"support,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
	// Unverified lists words that nothing but the model vouches for.
	Unverified   []string      `json:"unverified,omitempty"`
	Alternatives []Alternative `json:"alternatives,omitempty"`

	level naming.Level
}

// Alternative is a name that was found and not preferred.
type Alternative struct {
	Name  string `json:"name"`
	Level string `json:"level"`
	Basis Basis  `json:"basis"`
}

func basisOf(n naming.FusedName) Basis {
	if slices.ContainsFunc(n.Parts, func(p naming.Part) bool { return p.Channel != evidence.ChannelSeen }) {
		return BasisFile
	}
	return BasisLabels
}

// propose turns evidence and an optional answer into one proposal. The two are
// compared here, outside the model, which never saw the other names:
//
//   - words from the file always stay first;
//   - labels give way to the model when it says more;
//   - whatever loses is listed, and a disagreement is a conflict.
func propose(u *unit, a *reason.Answer, c Naming, limit int, ascii bool) Proposal {
	r := u.Name
	var out Proposal
	var local *naming.FusedName
	if len(r.Names) > 0 {
		local = &r.Names[0]
		from := 1
		if r.Suggested == "" {
			from = 0 // found, but not good enough for the goal
		}
		for _, n := range r.Names[from:min(3, len(r.Names))] {
			out.Alternatives = append(out.Alternatives, Alternative{n.Base, n.LevelName, basisOf(n)})
		}
	}
	if r.Suggested != "" {
		out.Name, out.level, out.Basis = r.Suggested, r.Level, basisOf(*local)
		out.Confidence, out.Conflicts, out.Check = local.Confidence, slices.Clone(local.Conflicts), r.Review
		out.Support = support(*local)
	}
	out.Abstain = r.Abstain
	if a != nil && a.Name != "" {
		out.consider(u, a, naming.Base(strings.ReplaceAll(a.Name, "-", " "), limit, ascii))
	}
	switch strict := c.Propose == ProposeSupported; {
	case out.Name == "":
	case !c.Categories && out.level < naming.Descriptive:
		out.withdraw("only a category is supported, and categories were not wanted")
	case strict && out.Basis != BasisFile:
		out.withdraw("only a picture model suggests a name, and the policy wants support from the file")
	case strict && (out.level < naming.Descriptive || out.Confidence == naming.Low || len(out.Conflicts) > 0):
		out.withdraw("the support for the name is weak or disputed, and the policy wants more")
	}
	out.Level = out.level.String()
	if out.Name == "" {
		out.Review, out.level, out.Check = CareNone, naming.Unnamed, ""
		out.Level = out.level.String()
		return out
	}
	out.Abstain = ""
	out.Filename = out.Name
	if ext := strings.TrimPrefix(u.Extension, "."); ext != "" {
		out.Filename += "." + ext
	}
	if out.Review = CareCheck; out.Basis == BasisFile && out.level >= naming.Descriptive && out.Confidence != naming.Low && len(out.Conflicts) == 0 && !r.Tied() {
		out.Review = CareConfirm
	}
	if out.Basis == BasisFile && len(r.Names) > 0 {
		if where, damaged := fromRecovered(r.Names[0]); damaged {
			// Whatever else speaks for it, somebody has to look at the file.
			out.Review, out.Check = CareCheck, "the file is damaged, and the name comes from what is left of it"
			out.Support = append(out.Support, "read from a single part of a damaged file: "+cmp.Or(where, "its text"))
		}
	}
	return out
}

func support(n naming.FusedName) []string {
	var out []string
	for _, p := range n.Parts {
		out = append(out, fmt.Sprintf("%s: %q, %s", p.Is, evidence.Clip(p.Text, 100), channelWords[p.Channel]))
	}
	for _, c := range n.Agreed {
		out = append(out, agreedPrefix+string(c))
	}
	return out
}

func (p *Proposal) withdraw(why string) {
	p.Alternatives = slices.Insert(p.Alternatives, 0, Alternative{p.Name, p.level.String(), p.Basis})
	p.Name, p.Filename, p.Basis, p.Confidence, p.Abstain = "", "", "", "", why
	p.Support, p.Unverified = nil, nil
}

func (p *Proposal) consider(u *unit, a *reason.Answer, name string) {
	if name == "" {
		return
	}
	level := naming.Descriptive
	if len(naming.KeyWords(name)) < 2 {
		level = naming.Category
	}
	guess := Alternative{name, level.String(), BasisModel}
	if p.Name != "" && naming.SameSubject(p.Name, name) && !says(name, p.Name) {
		p.Support = append(p.Support, "the vision-language model names it alike")
		return
	}
	verdict := vision.Unclear
	if u.Visual != nil {
		verdict = vision.Compare(name, *u.Visual)
	}
	if p.Basis == BasisFile {
		p.Alternatives = slices.Insert(p.Alternatives, 0, guess)
		return
	}
	if p.Name != "" && !says(name, p.Name) {
		p.Alternatives = slices.Insert(p.Alternatives, 0, guess)
		return
	}
	if p.Name != "" {
		p.Alternatives = slices.Insert(p.Alternatives, 0, Alternative{p.Name, p.level.String(), p.Basis})
	}
	damaged := slices.DeleteFunc(p.Conflicts, func(c string) bool { return !strings.HasPrefix(c, "part of the file") })
	*p = Proposal{Name: name, level: level, Basis: BasisModel, Alternatives: p.Alternatives, Conflicts: damaged, Unverified: a.Unverified,
		Support: []string{"written by the vision-language model, which saw only the picture"}, Check: "only a model vouches for this name, and some of its names are wrong"}
	switch verdict {
	case vision.Agree:
		p.Support = append(p.Support, "the small picture model recognised the same kind of thing")
	case vision.Differ:
		p.Conflicts = append(p.Conflicts, fmt.Sprintf("the small picture model recognised something else: %s", u.Visual.Description))
		p.Check = p.Conflicts[len(p.Conflicts)-1]
	}
}

// says reports that a name holds a word that the other does not.
func says(name, other string) bool {
	have := naming.KeyWords(other)
	return slices.ContainsFunc(naming.KeyWords(name), func(w string) bool { return !slices.Contains(have, w) })
}

// finding sorts a file by what its own evidence allows, using the triage that
// also decides about questions to a model.
func finding(u *unit) (Finding, string) {
	switch {
	case !u.reached:
		return NotExamined, "the run ended before this file was opened"
	case !u.open || len(u.Errors) > 0 && len(u.Name.Names) == 0:
		why := "the file could not be processed"
		if len(u.Errors) > 0 {
			why = u.Errors[0].Message
		}
		return Unreadable, why
	}
	v := reason.Triage(naming.See(u.FileEvidence), u.Name)
	why := v.Why[0]
	undone := u.Observations != nil && u.Observations.Limit != "" || slices.ContainsFunc(u.runs, func(r StageRun) bool {
		return r.Did == DidLimit || r.Did == DidMiss || r.Did == DidFail && r.Stage != StageMeasure
	})
	switch v.Case {
	case reason.CaseGood:
		return Informative, why
	case reason.CaseCompeting, reason.CaseConflict, reason.CaseUnsure:
		return Ambiguous, why
	}
	switch {
	case len(u.Name.Names) > 0 && u.Name.Names[0].Level >= naming.Descriptive:
		return Ambiguous, why
	case len(u.Name.Names) > 0 && u.Name.Names[0].Level == naming.Category:
		return Generic, why
	case v.Case == reason.CaseNoisy || v.Case == reason.CaseNoCandidate || undone:
		return NoCandidate, why
	}
	return Unidentifiable, why
}
