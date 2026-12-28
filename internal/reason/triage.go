// Package reason decides whether a file could gain from a language model,
// builds the smallest request for one and checks the answer. It holds no
// client and cannot read files, start programs or use the network.
package reason

import (
	"fmt"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

// Case is the situation local evidence leaves a file in.
type Case string

const (
	CaseGood        Case = "good-name"
	CaseGeneric     Case = "generic-name"      // right as far as it goes, with text that may say more
	CaseCompeting   Case = "competing-names"   // several unrelated names, none clearly first
	CaseUnsure      Case = "uncertain-name"    // one descriptive name on thin support
	CaseNoCandidate Case = "text-without-name" // legible text that gave no name
	CaseNoisy       Case = "noisy-text"        // mostly unreadable recognition
	CaseConflict    Case = "conflicting"       // text and picture disagree
	CasePicture     Case = "picture-category"  // a photo with a plain category
	CaseDamaged     Case = "damaged"           // part of the file is missing
	CaseNothing     Case = "unidentifiable"    // nothing legible or recognisable
)

// Outcome is the broad answer to "is more inference worthwhile?".
type Outcome string

const (
	Sufficient   Outcome = "sufficient"   // the existing evidence settles it
	MayHelp      Outcome = "may-help"     // a model could reason over what is known
	Insufficient Outcome = "insufficient" // no reasoning can replace what is missing
)

// Need is what would move the case on.
type Need string

const (
	NeedNothing    Need = "nothing"
	NeedText       Need = "text-model"
	NeedImage      Need = "image-model"
	NeedExtraction Need = "better-extraction"
	NeedPerson     Need = "person"
)

// Verdict explains itself in words. There is no score to put a threshold on.
type Verdict struct {
	Case    Case     `json:"case"`
	Outcome Outcome  `json:"outcome"`
	Need    Need     `json:"need"`
	Why     []string `json:"why"`
}

const (
	enoughWords = 12 // legible words that a model could reason over

	// How naming.Fuse starts these remarks.
	missingPart   = "part of the file"
	contradiction = "the stored text says"
)

// Triage sorts a file by what its evidence allows. It runs no model.
func Triage(s naming.Seen, r naming.Fused) Verdict {
	words := legible(s)
	rivals := rivalsOf(r)
	var best naming.FusedName
	if len(r.Names) > 0 {
		best = r.Names[0]
	}
	missing := s.Failed || slices.ContainsFunc(best.Conflicts, func(c string) bool { return strings.HasPrefix(c, missingPart) })
	// Parsers also note milder doubts as conflicts. Only this one sets a stored
	// title against the picture.
	disputed := s.Picture && slices.ContainsFunc(best.Conflicts, func(c string) bool { return strings.HasPrefix(c, contradiction) })
	noisy := s.Reading != nil && s.Reading.Words >= 5 && s.Reading.Trusted*3 < s.Reading.Words
	why := []string{fmt.Sprintf("%d legible words", words), fmt.Sprintf("%d other descriptive names", rivals)}
	say := func(c Case, o Outcome, n Need, reason string) Verdict {
		return Verdict{Case: c, Outcome: o, Need: n, Why: append([]string{reason}, why...)}
	}
	switch {
	case disputed:
		return say(CaseConflict, MayHelp, NeedImage, "the sources disagree, and only the picture can show which is wrong")
	case missing && rivals > 0 && words >= enoughWords:
		return say(CaseDamaged, MayHelp, NeedText, "part of the file is missing, but what is left offers several names")
	case missing:
		return say(CaseDamaged, Insufficient, NeedPerson, "part of the file is missing and too little is left to reason over")
	case naming.Enough(r):
		return say(CaseGood, Sufficient, NeedNothing, "the name is specific and well supported")
	case r.Level < naming.Descriptive && noisy && words < enoughWords:
		return say(CaseNoisy, Insufficient, NeedExtraction, "the text could not be read reliably, and guessing at it would invent details")
	case r.Suggested == "" && words >= enoughWords:
		return say(CaseNoCandidate, MayHelp, NeedText, "there is legible text and no name")
	case r.Suggested == "" && !s.Picture:
		return say(CaseNothing, Insufficient, NeedExtraction, "no usable text could be extracted from this format")
	case r.Suggested == "":
		return say(CaseNothing, Insufficient, NeedPerson, "nothing legible or recognisable was found")
	case r.Level < naming.Descriptive && s.Picture && (naming.Scene(s) || words < enoughWords):
		return say(CasePicture, MayHelp, NeedImage, "only the picture itself can say more than its category")
	case r.Level < naming.Descriptive && words >= enoughWords:
		return say(CaseGeneric, MayHelp, NeedText, "the name is generic and the text may say more")
	case r.Level < naming.Descriptive:
		return say(CaseGeneric, Insufficient, NeedPerson, "the name is generic and there is no text to improve it")
	case rivals > 0:
		return say(CaseCompeting, MayHelp, NeedText, "nothing marks which of several names is the subject")
	case best.Confidence == naming.Low && words >= enoughWords:
		return say(CaseUnsure, MayHelp, NeedText, "the only descriptive name has weak support")
	}
	return say(CaseGood, Sufficient, NeedNothing, "one descriptive name and no competitor")
}

// legible counts words that can be relied on.
func legible(s naming.Seen) int {
	n := len(naming.Words(evidence.Clip(s.Text, 16<<10)))
	if s.Reading != nil {
		n += s.Reading.Trusted
	}
	return n
}

// rivalsOf counts descriptive names about something else than the first.
func rivalsOf(r naming.Fused) int {
	n := 0
	for _, x := range r.Names[min(1, len(r.Names)):] {
		if x.Level >= naming.Descriptive && !naming.SameSubject(x.Base, r.Names[0].Base) {
			n++
		}
	}
	return n
}

// Policy decides which files are worth a request.
type Policy string

const (
	Never    Policy = "never"
	Always   Policy = "always"
	Unnamed  Policy = "unnamed"  // no name at all
	Vague    Policy = "vague"    // no name, or a plain category
	Doubt    Policy = "doubt"    // uncertainty, conflict or poor extraction
	Combined Policy = "combined" // Triage says that reasoning over text may help
)

// ParsePolicy accepts an empty string as the default.
func ParsePolicy(s string) (Policy, error) {
	switch p := Policy(s); p {
	case "":
		return Combined, nil
	case Never, Always, Unnamed, Vague, Doubt, Combined:
		return p, nil
	}
	return "", fmt.Errorf("the policy must be never, always, unnamed, vague, doubt or combined, not %q", s)
}

// Asks reports whether the policy wants a request, and always says why.
func (p Policy) Asks(s naming.Seen, r naming.Fused) (bool, string) {
	switch p {
	case Always:
		return true, "every file is asked about"
	case Unnamed:
		if r.Suggested == "" {
			return true, "there is no name"
		}
		return false, "there is a name"
	case Vague:
		if r.Suggested == "" || r.Level < naming.Descriptive {
			return true, "there is no descriptive name"
		}
		return false, "the name is descriptive"
	case Doubt:
		if u := naming.Escalate(s, r); u != nil && u.Gap != naming.GapCategory && u.Gap != naming.GapPicture && u.Gap != naming.GapNone {
			return true, u.Why
		}
		return false, "nothing about the evidence is in doubt"
	case Combined:
		v := Triage(s, r)
		return v.Outcome == MayHelp && v.Need == NeedText, v.Why[0]
	}
	return false, "no model is used"
}
