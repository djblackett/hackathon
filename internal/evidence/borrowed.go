package evidence

// ChannelRelated is what another file says. It never confirms anything: it is
// weaker than all that a file states itself.
const ChannelRelated Channel = "related"

// Use is what became of borrowed evidence.
type Use string

const (
	UseProposed    Use = "proposed"    // the first name offered, still for review
	UseAlternative Use = "alternative" // offered beside the file's own name, or instead of none
	UseRejected    Use = "rejected"    // considered and not offered
)

// Borrowed is evidence of one file that is considered for the name of another.
// It keeps where it came from, so it can never pass for the target's own, and
// it is never lent on.
type Borrowed struct {
	Source string `json:"source"` // id of the file that the evidence describes
	// Link names the relation in the report of relate, and Relation, Reading
	// and Strength repeat what is said there. Nothing here changes them.
	Link     string `json:"link"`
	Relation string `json:"relation"`
	Reading  string `json:"reading,omitempty"`
	Strength string `json:"strength"`
	// Verified means that the equality on which this evidence rests was checked
	// completely. It does not mean that the name is right.
	Verified bool `json:"verified"`

	Name     string `json:"name"`               // as it would be offered
	Filename string `json:"filename,omitempty"` // with the extension that suits the target
	// Claims are the parts that crossed, with the channel of the source, and
	// LeftOut the kinds of details that did not.
	Claims  []Claim  `json:"claims"`
	LeftOut []string `json:"leftOut,omitempty"`
	// Basis and Reliability are those of the source's own name.
	Basis       string `json:"basis"`
	Reliability string `json:"reliability,omitempty"`
	// Origin identifies the evidence itself. Two entries with one origin are one
	// piece of evidence that arrived by two ways.
	Origin string `json:"origin"`

	Use       Use      `json:"use"`
	Why       string   `json:"why"`
	Conflicts []string `json:"conflicts,omitempty"`
	Limits    []string `json:"limits,omitempty"`
}

// Claim is one part of a borrowed name.
type Claim struct {
	Is   string  `json:"is"` // title, thing, place, kind and so on
	Text string  `json:"text"`
	From Channel `json:"from"` // where the source had it from
}
