package evidence

// Fact is one bounded statement about a file's content. Every naming strategy
// produces facts, and so can any later local producer (OCR, vision, audio,
// damaged-file recovery, collection analysis). The naming engine depends on
// this type only, never on the component that produced it.
type Fact struct {
	Producer string `json:"producer"`
	Role     Role   `json:"role"`
	Origin   Origin `json:"origin"`
	Text     string `json:"text"`
	// Reliability is the producer's own 0-1 weight for this fact. Zero means
	// unstated. It scales a rank and is never a probability of correctness.
	Reliability float64 `json:"reliability,omitempty"`
	// Partial marks clipped, repaired or otherwise incomplete evidence.
	Partial bool   `json:"partial,omitempty"`
	Note    string `json:"note,omitempty"`
}

// Role says how a fact may be used in a name.
type Role string

const (
	RoleTitle      Role = "title"      // a declared title or subject
	RoleHeading    Role = "heading"    // a visible heading or structural label
	RoleHeader     Role = "header"     // the columns of a table
	RoleLine       Role = "line"       // a line of ordinary text
	RoleName       Role = "name"       // a declared name, such as a package
	RoleEntity     Role = "entity"     // a person, place, object or organisation
	RoleLabel      Role = "label"      // says what kind of file it is, not which one
	RoleIdentifier Role = "identifier" // qualifies another name
	RoleDate       Role = "date"       // qualifies another name
	RoleProposal   Role = "proposal"   // a complete name composed by the producer
)

// Origin separates what a file says from what was deduced or stored around it.
type Origin string

const (
	OriginExtracted Origin = "extracted" // read directly from the content
	OriginEmbedded  Origin = "embedded"  // a property stored inside the file
	OriginInferred  Origin = "inferred"  // a heuristic, model or composition
	// OriginFilesystem covers names, paths and timestamps kept outside the
	// file. Recovery often invents or loses these, so they never name a file.
	OriginFilesystem Origin = "filesystem"
	// OriginComponent covers what a file inside this one says about itself.
	// It is worth knowing, and never names the file around it.
	OriginComponent Origin = "component"
)
