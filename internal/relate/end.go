package relate

// End is what the structure of a file says about where it should stop. A
// missing end is a sign of damage and not proof that anything was cut off:
// some programs write files without one.
type End struct {
	State EndState `json:"state"`
	Why   string   `json:"why,omitempty"` // of a broken structure
	// Header is where the picture data of a JPEG, PNG or GIF starts, or 0.
	// Files of one source often share everything before it.
	Header int64 `json:"header,omitempty"`
}

// EndState is the result of a structural check.
type EndState string

const (
	EndWhole     EndState = "whole"     // the structure ends where the format says
	EndBroken    EndState = "broken"    // it stops early or stops making sense
	EndUnchecked EndState = "unchecked" // a format without a check
)
