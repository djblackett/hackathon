package evidence

// Item is one Fact with everything fusion needs to weigh it against others.
// M3.5 naming keeps using plain Facts. An Item never carries a probability:
// each producer's own measure stays in its own words, and Strength is an
// ordinal set by rules that differ per source.
type Item struct {
	Fact
	Channel  Channel  `json:"channel"`
	Strength Strength `json:"strength"`
	// Measure is the producer's own measure in its own terms, such as
	// "calibrated label score 0.86" or "8 of 9 words reliable".
	Measure string `json:"measure,omitempty"`
	// Merit orders items of one producer and role. It means nothing elsewhere.
	Merit  float64  `json:"merit,omitempty"`
	Method string   `json:"method,omitempty"` // extractor, engine or model, with its version
	Place  *Place   `json:"place,omitempty"`
	Why    []string `json:"why,omitempty"` // what raised or lowered Merit
	// Unfit says why the text must not appear in a name. Empty means it may.
	Unfit string `json:"unfit,omitempty"`
}

// Place locates evidence inside the file. Box is left, top, right, bottom as
// fractions of the stored picture or page.
type Place struct {
	Page int         `json:"page,omitempty"`
	Box  *[4]float64 `json:"box,omitempty"`
}

// Reasons that a layout gives for a phrase which rest on its place alone. The
// place is relative to the text that was found, not to the picture.
const (
	WhyTop     = "at the top"
	WhyNearTop = "near the top"
)

// Channel groups evidence that can be wrong for the same reason. Two items
// corroborate each other only across channels.
type Channel string

const (
	ChannelContent    Channel = "content"    // text decoded from the file
	ChannelStored     Channel = "stored"     // properties somebody or some program filled in
	ChannelRecognised Channel = "recognised" // text read from pixels
	ChannelSeen       Channel = "seen"       // what an image model reports
	ChannelOutside    Channel = "outside"    // names, folders and times kept by the filesystem
)

// Strength is how far a source can be relied on for this statement.
type Strength int

const (
	Weak   Strength = 1 // a hint: it may fill a gap or support something else
	Fair   Strength = 2 // enough to suggest a name for review
	Strong Strength = 3 // as good as this source gets
)

func (s Strength) String() string {
	return [...]string{"none", "weak", "fair", "strong"}[max(0, min(3, int(s)))]
}

// MarshalText keeps reports readable.
func (s Strength) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *Strength) UnmarshalText(b []byte) error {
	*s = map[string]Strength{"weak": Weak, "fair": Fair, "strong": Strong}[string(b)]
	return nil
}
