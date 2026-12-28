package evidence

// Reading records how text recognition went for one file, and what it found.
// It holds text from the file, so treat it as private. Only the Facts that a
// producer derives from it can contribute to a name.
type Reading struct {
	Version string        `json:"version"`
	Outcome ReadOutcome   `json:"outcome"`
	Reason  string        `json:"reason"`
	Engine  string        `json:"engine,omitempty"`
	Steps   []ReadingStep `json:"steps,omitempty"` // every decision, in order
	Pages   int           `json:"pages,omitempty"` // in the document
	Regions []TextRegion  `json:"regions,omitempty"`
	// Layout is the subject and details chosen from the page for fused naming.
	// Older previews ignore it and use the file's Facts.
	Layout []Item `json:"layout,omitempty"`
	// Language is en, fr, en+fr or empty. It is guessed from common words.
	Language string `json:"language,omitempty"`
	// Words counts everything the engine returned. Trusted counts the words
	// that passed the engine's own confidence and a shape check.
	Words   int `json:"words"`
	Trusted int `json:"trusted"`
	// TextFrom is the first page with usable stored text, when there is one.
	TextFrom int `json:"textFrom,omitempty"`
	// UnreadableText means that the document's stored text does not match what
	// it shows, so names must not be built from it.
	UnreadableText bool  `json:"unreadableText,omitempty"`
	Millis         int64 `json:"millis"` // complete time for the file
}

type ReadOutcome string

const (
	ReadText      ReadOutcome = "read"      // useful text was recognised
	ReadSkipped   ReadOutcome = "skipped"   // recognition was not worth running
	ReadAbandoned ReadOutcome = "abandoned" // it ran and found nothing reliable
	ReadFailed    ReadOutcome = "failed"    // it was needed and could not run
)

// ReadingStep explains one decision.
type ReadingStep struct {
	Page    int      `json:"page,omitempty"`
	Action  string   `json:"action"` // skip, read, retry or stop
	Reason  string   `json:"reason"`
	Engine  string   `json:"engine,omitempty"`
	Prepare []string `json:"prepare,omitempty"` // changes made to the picture first
	Words   int      `json:"words,omitempty"`
	Trusted int      `json:"trusted,omitempty"`
	Millis  int64    `json:"millis,omitempty"`
}

// TextRegion is one recognised line. Box is left, top, right, bottom as
// fractions of the stored picture or page, before any rotation.
type TextRegion struct {
	Page       int        `json:"page,omitempty"`
	Order      int        `json:"order"`
	Text       string     `json:"text"`
	Box        [4]float64 `json:"box"`
	Confidence float64    `json:"confidence"` // 0-1 on the engine's own scale
	Trusted    float64    `json:"trusted"`    // share of words that can be relied on
	Prominence float64    `json:"prominence"` // letter height against the page's median
}
