package naming

import (
	"cmp"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Gap is why the evidence was not enough.
type Gap string

const (
	GapNone       Gap = "no-evidence"     // nothing legible or recognisable
	GapLegibility Gap = "illegible-text"  // there is text, and it could not be read reliably
	GapSubject    Gap = "unclear-subject" // text was read, but nothing marks the subject
	GapPicture    Gap = "unknown-picture" // recognition found nothing convincing
	GapCategory   Gap = "category-only"   // right as far as it goes, and true of many files
	GapConflict   Gap = "contradiction"   // sources disagree
	GapTie        Gap = "close-call"      // several names are about as good
	GapDamage     Gap = "damaged-file"
	GapPrivate    Gap = "private-only" // the only details are ones a name must not hold
)

// Ask is the least that would settle a case. A later stage may answer with a
// local model, a person or not at all. Nothing in this program does so yet.
type Ask string

const (
	AskChoose     Ask = "choose-subject"  // needs only the candidates and evidence below
	AskTranscribe Ask = "read-picture"    // needs the file
	AskDescribe   Ask = "describe-detail" // needs the file
	AskPerson     Ask = "person"          // needs the file; no reader or model can know this
)

// Unresolved describes a file that local evidence cannot name well. It is data
// only: creating one sends nothing and runs nothing. It holds text from the
// file, so it is private, whatever Sensitive says.
type Unresolved struct {
	Version    string          `json:"version"`
	Gap        Gap             `json:"gap"`
	Why        string          `json:"why"`
	Ask        Ask             `json:"ask"`
	NeedsFile  bool            `json:"needsFile"` // the evidence below is not enough to answer
	Candidates []FusedName     `json:"candidates,omitempty"`
	Evidence   []evidence.Item `json:"evidence,omitempty"` // strongest first, without private values
	Conflicts  []string        `json:"conflicts,omitempty"`
	Missing    []string        `json:"missing,omitempty"`
	// Local is a cheaper step on this computer that has not run.
	Local Request `json:"local"`
	// Sensitive lists reasons for extra care, without the values.
	Sensitive []string `json:"sensitive,omitempty"`
}

const (
	unresolvedVersion = "unresolved-1"
	maxCandidates     = 5
	maxEvidence       = 12
)

// Escalate returns nil when the name is good enough.
func Escalate(s Seen, r Fused) *Unresolved {
	u := &Unresolved{Version: unresolvedVersion, Local: r.More, Candidates: r.Names[:min(maxCandidates, len(r.Names))]}
	var best FusedName
	if len(r.Names) > 0 {
		best = r.Names[0]
	}
	u.Conflicts = append(slices.Clone(best.Conflicts), conflictsOf(s)...)
	set := func(g Gap, a Ask, why string) { u.Gap, u.Ask, u.Why = g, a, why }
	read, doubtful := s.Reading != nil, false
	if read {
		doubtful = s.Reading.Words >= 5 && s.Reading.Trusted*3 < s.Reading.Words
	}
	missing := func(c string) bool { return strings.HasPrefix(c, "part of the file") }
	disputed := slices.ContainsFunc(best.Conflicts, func(c string) bool { return !missing(c) && c != clippedText })
	switch {
	case s.Failed || slices.ContainsFunc(best.Conflicts, missing) && !disputed:
		set(GapDamage, AskPerson, "part of the file is missing or unreadable")
	case disputed:
		set(GapConflict, AskChoose, "sources disagree about the subject")
	case len(r.Names) == 0 && (slices.Contains(r.Withheld, unfitNumber) || slices.Contains(r.Withheld, unfitField)):
		set(GapPrivate, AskPerson, "the only details found must not appear in a name")
	case r.Level < Descriptive && doubtful:
		set(GapLegibility, AskTranscribe, "text is present but could not be read reliably")
	case r.Level == Category && s.Picture:
		set(GapCategory, AskDescribe, "only a category is supported")
	case r.Level < Descriptive && s.Picture && s.Visual != nil && s.Visual.Outcome != evidence.ReadSkipped:
		set(GapPicture, AskDescribe, "recognition found nothing convincing")
	case len(r.Names) > 0 && (r.Level < Descriptive || best.Confidence == Low):
		set(GapSubject, AskChoose, "nothing marks the words found as the subject")
	case len(r.Names) == 0:
		set(GapNone, AskPerson, "no usable evidence")
		if s.Picture {
			u.Ask = AskDescribe
		}
	case closeCall(r):
		set(GapTie, AskChoose, "several names are about as well supported")
	default:
		return nil
	}
	u.NeedsFile = u.Ask != AskChoose
	for _, i := range r.Items {
		if i.Unfit == "" {
			u.Evidence = append(u.Evidence, i)
		}
	}
	slices.SortStableFunc(u.Evidence, func(a, b evidence.Item) int { return cmp.Compare(b.Strength, a.Strength) })
	u.Evidence = u.Evidence[:min(maxEvidence, len(u.Evidence))]
	for want, have := range map[string]bool{
		"a title or heading that can be trusted": slices.ContainsFunc(r.Items, func(i evidence.Item) bool {
			return i.Unfit == "" && i.Strength >= evidence.Fair && (i.Role == evidence.RoleTitle || i.Role == evidence.RoleHeading)
		}),
		"what the picture shows":    !s.Picture || s.Visual != nil && s.Visual.Description != "",
		"the words in the picture":  !s.Picture || read && s.Reading.Outcome == evidence.ReadText,
		"the undamaged file":        u.Gap != GapDamage,
		"which source is mistaken?": u.Gap != GapConflict,
	} {
		if !have {
			u.Missing = append(u.Missing, strings.TrimSuffix(want, "?"))
		}
	}
	slices.Sort(u.Missing)
	u.Sensitive = slices.Clone(r.Withheld)
	for _, i := range r.Items {
		if i.Channel == evidence.ChannelSeen && (i.Text == "people" || i.Text == "portrait" || i.Text == "group of people") && !slices.Contains(u.Sensitive, "may show people") {
			u.Sensitive = append(u.Sensitive, "may show people")
		}
	}
	return u
}

func closeCall(r Fused) bool {
	return len(r.Names) > 1 && r.Names[0].Merit-r.Names[1].Merit < closeMerit && !related(r.Names[0].Base, r.Names[1].Base)
}

func conflictsOf(s Seen) []string {
	if s.Visual == nil {
		return nil
	}
	return s.Visual.Conflicts
}

// Tied reports that another, unrelated name is about as well supported.
func (r Fused) Tied() bool { return closeCall(r) }
