package app

import (
	"fmt"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/reason"
)

// Profile is how much work a file is worth. It says nothing about which names
// are acceptable: that is Naming.
type Profile string

const (
	Fast     Profile = "fast"
	Balanced Profile = "balanced"
	Deep     Profile = "deep"
)

// Effort is what a profile spends. Every field is a limit, so that each
// profile ends, whatever it is given.
type Effort struct {
	Pages    int           `json:"pages"`    // recognised per document
	Tries    int           `json:"tries"`    // attempts per picture or page
	Reread   bool          `json:"reread"`   // one more reading by other means
	FileTime time.Duration `json:"fileTime"` // all optional stages of one file together
	Describe reason.Policy `json:"describe"` // which pictures the vision-language model is asked about
	Pictures int           `json:"pictures"` // asked about at most
}

// Effort returns the defaults of a profile.
func (p Profile) Effort() (Effort, error) {
	switch p {
	case Fast:
		// Reading one page instead of three saved no time and lost titles.
		return Effort{Pages: 3, Tries: 1, FileTime: 20 * time.Second, Describe: reason.Never}, nil
	case Balanced:
		return Effort{Pages: 3, Tries: 2, FileTime: time.Minute, Describe: reason.Picture, Pictures: 500}, nil
	case Deep:
		return Effort{Pages: 8, Tries: 2, Reread: true, FileTime: 3 * time.Minute, Describe: reason.Photos, Pictures: 5000}, nil
	}
	return Effort{}, fmt.Errorf("the profile must be fast, balanced or deep, not %q", p)
}

// Naming is which names may be proposed, however they were found. A deep
// analysis can go with a strict policy, and a fast one with a generous policy.
type Naming struct {
	Goal naming.Goal `json:"goal"` // how specific a name should be
	// Categories allows names that are true of many files, such as "castle".
	Categories bool    `json:"categories"`
	Propose    Propose `json:"propose"`
}

// Propose is how much support a name needs.
type Propose string

const (
	// ProposeGuesses also offers what picture models say, marked as such.
	ProposeGuesses Propose = "guesses"
	// ProposeSupported offers only names that the file's own words or stored
	// details support without a known doubt. Everything else keeps its name.
	ProposeSupported Propose = "supported"
)

// ParsePropose accepts an empty string as the default.
func ParsePropose(s string) (Propose, error) {
	switch p := Propose(s); p {
	case "":
		return ProposeGuesses, nil
	case ProposeGuesses, ProposeSupported:
		return p, nil
	}
	return "", fmt.Errorf("names to propose must be guesses or supported, not %q", s)
}
