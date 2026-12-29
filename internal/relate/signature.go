// Package relate finds out how the files of a collection belong together. It
// works on signatures only: it opens no file, starts no program and uses no
// network, and a test enforces that. Package parts reads signatures.
//
// A relation says exactly as much as its evidence. Equal bytes prove that two
// files hold the same content. They do not prove which one is the original,
// who made it, or which one to keep.
package relate

import "time"

// Version names the rules below. It changes when the same signatures would
// give other relations.
const Version = "relate-1"

// File is what is known about one file. An empty field means "not known",
// and is never read as a difference.
type File struct {
	ID       string
	Path     string
	Name     string // last element of the path
	Folder   string // the rest of it
	Bytes    int64
	Content  string // SHA-256 of all bytes
	Alone    bool   // no other file has this size, so there was no need to hash it
	Usual    string // extension that suits the content, without a dot
	Modified time.Time
	// Place identifies the storage behind a path. Two paths with the same place
	// are one file with two names.
	Place   string
	Problem string   // why Content is missing
	Inside  *Inside  // nil when nobody looked
	Cut     *Cut     // nil when nobody looked for beginnings
	Pieces  *Pieces  // nil when nobody cut it into parts
	Text    *Text    // nil when nobody read its text
	Facts   *Facts   // nil when nobody asked for what it states
	Picture *Picture // nil when nobody decoded it
}

// Inside is what was found in a file: components with their checksums, ids it
// states about itself, and what it says about other files. Copies share it.
type Inside struct {
	Version string         `json:"version"`
	Kind    string         `json:"kind,omitempty"`  // zip, docx, pdf, jpeg, cue and so on
	Usual   string         `json:"usual,omitempty"` // extension that suits the content
	Outcome Outcome        `json:"outcome"`
	Why     string         `json:"why,omitempty"`
	Skipped map[string]int `json:"skipped,omitempty"` // components without a checksum, by reason
	Parts   []Part         `json:"parts,omitempty"`

	// Document and Instance are XMP ids as keyed hashes, see parts.Seal.
	Document string  `json:"document,omitempty"`
	Instance string  `json:"instance,omitempty"`
	Claims   []Claim `json:"claims,omitempty"`
}

// Outcome is how far a look inside got.
type Outcome string

const (
	Plain       Outcome = "nothing-inside" // no container, and no statement about other files
	Whole       Outcome = "complete"
	Partly      Outcome = "partial"     // some components could not be compared, see Skipped
	Limited     Outcome = "limited"     // a limit came first, see Why
	Damaged     Outcome = "damaged"     // unreadable from some point on
	Encrypted   Outcome = "encrypted"   // nothing could be read without a password
	Unsupported Outcome = "unsupported" // a container this program cannot open
	Failed      Outcome = "failed"      // the parser had to be stopped
)

// Part is a component of a file, as its bytes would be if saved separately.
type Part struct {
	Content string `json:"content"` // SHA-256
	Bytes   int64  `json:"bytes"`
	At      string `json:"at"` // where in the file; may quote a stored name
	// Within is the position, from 1, of the component that this one is inside.
	Within int `json:"within,omitempty"`
}

// Claim is one statement of a file about another. Anybody can write anything
// into a file, so only a checksum in a claim can be verified.
type Claim struct {
	Type     Type   `json:"type"`
	At       string `json:"at"`
	Content  string `json:"content,omitempty"` // SHA-256 of the other file
	Document string `json:"document,omitempty"`
	Instance string `json:"instance,omitempty"`
	Name     string `json:"name,omitempty"`  // stored name of the other file
	Bytes    int64  `json:"bytes,omitempty"` // stated size of the other file
}

// Type is a kind of relation, read as "from ... to".
type Type string

const (
	SameContent Type = "same-content" // equal bytes; groups in Copies, not a Relation
	Holds       Type = "holds"        // a component of one file is the other file, byte for byte
	Lists       Type = "lists"        // one file states the SHA-256 of the other
	Describes   Type = "describes"    // one file is stored metadata about the other
	PreviewOf   Type = "preview-of"   // one file is a thumbnail that names its source
	DerivedFrom Type = "derived-from" // one file states that it was made from the other
	Mentions    Type = "mentions"     // one file refers to the other by name
)

// Strength is how well a relation is supported.
type Strength string

const (
	Proven       Strength = "proven"       // equal checksums, which can be verified again at any time
	Likely       Strength = "likely"       // a stored id fits one file only and nothing speaks against it
	Possible     Strength = "possible"     // a stored name fits, or an id with something against it
	Insufficient Strength = "insufficient" // several files fit, and nothing decides between them
)
