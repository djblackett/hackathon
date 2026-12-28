package naming

import (
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Step is one more way to learn about a file.
type Step string

const (
	StepNone Step = "none"
	StepLook Step = "look"  // recognise what a picture shows, about 25 ms
	StepRead Step = "read"  // recognise text, about 500 ms
	StepHelp Step = "other" // nothing left to run here; see Unresolved
)

// Request asks for a step, or explains why none is needed.
type Request struct {
	Step   Step   `json:"step"`
	Reason string `json:"reason"`
}

// Enough reports that a name is good enough to stop looking. The test is the
// quality of the name, not its existence.
func Enough(r Fused) bool {
	return len(r.Names) > 0 && r.Suggested != "" && r.Names[0].Level == Specific && r.Names[0].Confidence != Low && len(r.Names[0].Conflicts) == 0
}

// Next chooses the cheapest step that could still improve the name.
func Next(s Seen, r Fused) Request {
	looked := s.Visual != nil && s.Visual.Outcome != evidence.ReadSkipped
	read := s.Reading != nil
	pdf := strings.Contains(s.Format, "pdf") || s.Kind == "pdf"
	switch {
	case pdf && !read:
		// The reader surveys a PDF first and renders nothing without need.
		return Request{StepRead, "stored text may be missing or may not match the pages"}
	case s.Picture && s.Visual == nil && len(r.Names) > 0 && r.Names[0].Parts[0].Channel == evidence.ChannelStored:
		return Request{StepLook, "a cheap look can confirm or contradict the stored title"}
	case Enough(r):
		return Request{StepNone, "the name is specific and well supported"}
	case !s.Picture:
		if len(r.Names) > 0 && r.Level >= Descriptive {
			return Request{StepNone, "no further local step applies to this format"}
		}
		return Request{StepHelp, "the text gives no good name and no local step remains"}
	case !looked && s.Visual == nil:
		return Request{StepLook, "recognition is cheap and tells whether text matters"}
	case !read && textMatters(s):
		return Request{StepRead, "text could name what the picture shows"}
	case !read:
		return Request{StepNone, "a picture of this kind is not named by its text"}
	case len(r.Names) > 0 && r.Level >= Descriptive && r.Names[0].Confidence != Low:
		return Request{StepNone, "no further local step applies"}
	}
	return Request{StepHelp, "no further local step applies and the name is still weak"}
}

// textMatters decides from a look whether reading is worth twenty times its
// cost. It says no only when a scene was recognised in which words are
// scenery at most.
func textMatters(s Seen) bool {
	f := &fuser{seen: s}
	if v := f.look(); !v.photo || s.Visual.Description == "" {
		return true
	}
	return slices.ContainsFunc(s.Visual.Inferences, func(i evidence.Inference) bool { return pageKinds[i.Label] || f.carriesName(i.Label) })
}
