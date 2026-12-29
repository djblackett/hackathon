package relate

import "time"

// Result is everything found, in a stable order.
type Result struct {
	Summary Summary `json:"summary"`
	// Copies are groups of files with the same bytes. This is the only relation
	// that chains, so it is the only one with groups of any size.
	Copies []Group `json:"copies"`
	// Relations are between contents. When a side has copies, the relation
	// holds for each of them and is written once.
	Relations []Relation `json:"relations"`
	// Texts are groups of contents with the same words, and Templates groups
	// that share a form.
	Texts     []TextGroup     `json:"texts,omitempty"`
	Passages  []PassageGroup  `json:"passages,omitempty"`
	Templates []TemplateGroup `json:"templates,omitempty"`
	// Families are documents that seem to be versions of one another, and
	// SharedIDs ids that several documents state or mention.
	Families  []Family   `json:"families,omitempty"`
	SharedIDs []SharedID `json:"sharedIds,omitempty"`
	// Pictures are groups of files with the same picture, by pixels or by look.
	Pictures []PictureGroup `json:"pictures,omitempty"`
	// Shared are components that several files hold and no separate file has.
	Shared []Shared `json:"shared,omitempty"`
	// Empty files all have the same content, which means nothing.
	Empty []string `json:"empty,omitempty"`
	// Unread and Partly say what the result does not cover.
	Unread []Gap `json:"unread,omitempty"`
	Partly []Gap `json:"partly,omitempty"`
	// Limits say what each kind of relation does not mean.
	Limits map[Type]string `json:"limits"`
	// Took is for measurements. It would make equal reports differ.
	Took map[string]time.Duration `json:"-"`
}

// Group is a set of files with the same bytes.
type Group struct {
	ID     string   `json:"id"`
	Bytes  int64    `json:"bytes"` // of one copy
	SHA256 string   `json:"sha256,omitempty"`
	Files  []string `json:"files"`
	// Look is the file to open first. It is not claimed to be the original.
	Look    string `json:"look"`
	LookWhy string `json:"lookWhy"`

	Names      int  `json:"names"` // how many different ones
	Extensions int  `json:"extensions"`
	Folders    int  `json:"folders"`
	Times      bool `json:"timesDiffer,omitempty"`

	// Linked lists paths that lead to the same storage, such as hard links.
	Linked [][]string `json:"linked,omitempty"`
	Stored int        `json:"stored,omitempty"` // separate files on the disk, 0 when unknown
	Spare  int64      `json:"spareBytes"`       // size of all paths but one
	// Reclaimable leaves linked paths out. File systems that share, compress or
	// snapshot data can still free less.
	Reclaimable *int64   `json:"reclaimableBytes,omitempty"`
	Notes       []string `json:"notes,omitempty"`
}

// Relation is directed, from one content to another.
type Relation struct {
	Type       Type       `json:"type"`
	From       string     `json:"from"`
	To         string     `json:"to,omitempty"`         // missing when several files fit
	FromCopies string     `json:"fromCopies,omitempty"` // group of that side
	ToCopies   string     `json:"toCopies,omitempty"`
	Strength   Strength   `json:"strength"`
	Evidence   []Evidence `json:"evidence"`
	Conflicts  []string   `json:"conflicts,omitempty"`
	Limits     []string   `json:"limits,omitempty"` // of this relation, besides those of its type
	Fits       int        `json:"fits,omitempty"`   // how many contents fit
	Candidates []string   `json:"candidates,omitempty"`
	// Reading is what the compared bytes suggest, apart from what they show.
	Reading *Reading `json:"reading,omitempty"`
	// Segments are the equal ranges behind a relation between parts of files.
	Segments []Segment `json:"segments,omitempty"`
	// Undirected relations say the same of both files. From is only the first.
	Undirected  bool  `json:"undirected,omitempty"`
	SharedBytes int64 `json:"sharedBytes,omitempty"`
	// Text measures what two texts have in common.
	Text *TextOverlap `json:"text,omitempty"`
	// Picture measures what two pictures have in common.
	Picture *PictureOverlap `json:"picture,omitempty"`
}

// Evidence is one reason, with its origin.
type Evidence struct {
	What   string `json:"what"`
	Origin string `json:"origin"` // compared: the program checked both files; stated: a file says so
	At     string `json:"at"`     // in which part of "from"
	More   int    `json:"more,omitempty"`
	Name   string `json:"name,omitempty"` // a name stored there
	By     string `json:"by"`             // version of the rule or reader
	// Check is how the bytes were compared, where that is not a SHA-256 of a
	// whole file or component.
	Check string `json:"check,omitempty"`
}

const (
	Compared = "compared"
	Stated   = "stated"
)

// Shared is a component found in several contents.
type Shared struct {
	Bytes  int64   `json:"bytes"`
	SHA256 string  `json:"sha256,omitempty"`
	In     []Where `json:"in"`
}

// Where is a component of a file.
type Where struct {
	File   string `json:"file"`
	Copies string `json:"copies,omitempty"`
	At     string `json:"at"`
}

// Gap is a file that was not, or not completely, compared.
type Gap struct {
	File    string         `json:"file"`
	Outcome Outcome        `json:"outcome,omitempty"`
	Why     string         `json:"why,omitempty"`
	Skipped map[string]int `json:"skipped,omitempty"`
}

// Summary counts. Paths are counted as files, also when two of them lead to
// the same storage.
type Summary struct {
	Files     int   `json:"files"`
	Unique    int   `json:"unique"`    // files whose content occurs once
	Groups    int   `json:"groups"`    // of copies
	Instances int   `json:"instances"` // files in those groups
	Extra     int   `json:"extra"`     // instances beyond the first of each group
	Empty     int   `json:"empty"`
	Unread    int   `json:"unread"`
	Linked    int   `json:"linked"` // paths that lead to storage already counted
	Spare     int64 `json:"spareBytes"`
	// Reclaimable is missing when nobody looked at the storage.
	Reclaimable *int64 `json:"reclaimableBytes,omitempty"`

	Looked    int                       `json:"looked"` // contents that were looked into
	Outcomes  map[Outcome]int           `json:"outcomes,omitempty"`
	Parts     int                       `json:"parts"`
	Relations map[Type]map[Strength]int `json:"relations,omitempty"`
	Unmatched map[Type]int              `json:"unmatched,omitempty"` // statements that fit no file here
	Shared    int                       `json:"shared"`
	Readings  map[Strength]int          `json:"readings,omitempty"`
	Texts     *TextSummary              `json:"texts,omitempty"`
	// Versions and References are missing when nobody asked for them.
	Versions   *VersionSummary   `json:"versions,omitempty"`
	References *ReferenceSummary `json:"references,omitempty"`
	Pictures   *PictureSummary   `json:"pictures,omitempty"`
}
