package evidence

// Recovered records what is still readable in a file whose own structure is
// damaged. It describes what was found and never what should have been there:
// nothing in it is guessed, completed or repaired. It can hold private text.
type Recovered struct {
	Version string `json:"version"`
	// Format is what the surviving parts belong to, such as pdf or docx. Empty
	// means that nothing identifies it.
	Format  string           `json:"format,omitempty"`
	Outcome RecoveredOutcome `json:"outcome"`
	Why     string           `json:"why"`
	// Lost names structures that ordinary reading needs and that are missing.
	Lost []string `json:"lost,omitempty"`
	// Limits says what the text and parts must not be taken for.
	Limits []string `json:"limits,omitempty"`

	Parts []RecoveredPart `json:"parts,omitempty"`
	// Count is the number of parts found, of which Parts may list fewer.
	Count int `json:"count"`
	// Text is in the best order that surviving structure supports.
	Text []RecoveredText `json:"text,omitempty"`
	// Unclear lists pages of which less was read than was not, because the
	// codes of the letters are unknown. What was read there may be a side note.
	Unclear []int `json:"unclear,omitempty"`
	// Outdated means that a later version of some part is there but broken, so
	// what was read can be older than the document last was.
	Outdated bool `json:"outdated,omitempty"`
}

type RecoveredOutcome string

const (
	RecoveredSome    RecoveredOutcome = "found"       // readable content survives
	RecoveredNothing RecoveredOutcome = "nothing"     // the file was searched and holds nothing readable
	RecoveredLocked  RecoveredOutcome = "encrypted"   // content is there and stays closed
	RecoveredLimited RecoveredOutcome = "limited"     // a limit ended the search; what was found before counts
	RecoveredNone    RecoveredOutcome = "unsupported" // no recovery for this format
	RecoveredFailed  RecoveredOutcome = "failed"      // the parser had to be stopped
)

// RecoveredPart is one surviving object, stream or archive entry.
type RecoveredPart struct {
	ID   string `json:"id"`   // "object 12 0", or the stored name of an entry. Never a path to use
	Kind string `json:"kind"` // picture, text, properties, file, entry and so on
	// Format is that of the content as it would be exported, such as jpeg.
	Format string `json:"format,omitempty"`
	// From and To are the stored bytes in the source, before any unpacking.
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Bytes  int64  `json:"bytes"`            // after unpacking
	Method string `json:"method,omitempty"` // how it is packed
	Check  Check  `json:"check"`
	// Sum is the stored checksum that the content agrees with, if there is one.
	Sum string `json:"sum,omitempty"`
	// Whole means that both ends were found and nothing in between is missing.
	Whole bool `json:"whole"`
	// Integrity says how far the content was confirmed.
	Integrity Integrity `json:"integrity,omitempty"`
	// Inside is the ID of a damaged part that this one stands in. It then
	// belongs to a file in there, and not to the document itself.
	Inside string `json:"inside,omitempty"`
	// Old means that a later version of the same part stands in the file.
	Old   bool     `json:"old,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

// Check is what confirms a part. None of them shows who made it, or that it
// is the version a reader last saw.
type Check string

const (
	CheckSum       Check = "checksum"  // agrees with a checksum stored in the file
	CheckStructure Check = "structure" // begins and ends as its format requires
	CheckNone      Check = "none"      // nothing in the file confirms it
	CheckFailed    Check = "mismatch"  // contradicts its checksum. Never used and never exported as whole
)

// Integrity says what is known about content between its two ends. Only a
// checksum confirms it. Data that was overwritten can still have a right
// beginning and end, and can even be decoded.
type Integrity string

const (
	IntegritySum        Integrity = "checksum"   // agrees with a checksum stored for it
	IntegrityDecoded    Integrity = "decoded"    // all of it could be decoded. Not proven to be intact
	IntegrityStructure  Integrity = "structure"  // both ends are right, and the rest was not decoded
	IntegrityPartly     Integrity = "partial"    // it breaks off, or only a part can be decoded
	IntegrityCorrupt    Integrity = "corrupt"    // contradicts its checksum
	IntegrityUnverified Integrity = "unverified" // nothing confirms or contradicts it
)

// RecoveredText is a run of text from one part.
type RecoveredText struct {
	Text string  `json:"text"`
	Part string  `json:"part"`           // the ID of the part it came from
	Page int     `json:"page,omitempty"` // 0 if no surviving page shows it
	Size float64 `json:"size,omitempty"` // of the letters, to tell headings
	X    float64 `json:"x,omitempty"`
	Y    float64 `json:"y,omitempty"`
	// Role is empty unless the structure of the file states one, such as title.
	Role    Role    `json:"role,omitempty"`
	Letters Letters `json:"letters"`
	Cut     bool    `json:"cut,omitempty"` // its part breaks off, so words may be missing
	Old     bool    `json:"old,omitempty"` // replaced later in the file
}

// Letters says how codes in a file became letters.
type Letters string

const (
	LettersStated  Letters = "stated"  // by tables or an encoding in the file
	LettersAssumed Letters = "assumed" // the table is lost, and the usual codes give words
)
