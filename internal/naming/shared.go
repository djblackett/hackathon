package naming

import (
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Small parts of the fusion rules that later stages must share, so that text
// kept out of a name is kept out of a model's request and answer too.

const (
	tied        = "another phrase is equally prominent"
	clippedText = "supporting text is incomplete"
	missingPart = "part of the file is missing, so the evidence may be incomplete"
)

// Contradicted tells conflicts that speak against a name from those that only
// say that its support is thin.
func Contradicted(conflicts []string) bool {
	return slices.ContainsFunc(conflicts, func(c string) bool { return c != tied && c != clippedText && c != missingPart })
}

// Private explains why text must not appear in a name, or returns "".
func Private(text string) string {
	switch {
	case privateValue.MatchString(isoAny.ReplaceAllString(text, " ")):
		return unfitNumber
	case privateLabel.MatchString(text) && hasDigit(text):
		return unfitField
	}
	return ""
}

func hasDigit(s string) bool {
	for _, r := range s {
		if '0' <= r && r <= '9' {
			return true
		}
	}
	return false
}

// Words splits text as names are compared. KeyWords drops connecting words.
func Words(s string) []string    { return terms(s) }
func KeyWords(s string) []string { return keyTerms(s) }

// SameSubject reports that one name only extends the other.
func SameSubject(a, b string) bool { return related(a, b) }

// Scene reports that recognition saw a scene or thing, not a page.
func Scene(s Seen) bool { return (&fuser{seen: s}).look().photo }

// Page reports that recognition saw a page of text, a drawing of data or a
// screen, where words are the subject.
func Page(s Seen) bool { return (&fuser{seen: s}).look().page }

// Compose joins parts as fused names are joined: words that were said already
// are left out, and the first part is shortened before what follows it.
func Compose(parts []Part, limit int, ascii bool) string {
	if limit <= 0 || limit > 80 {
		limit = 80
	}
	return (&fuser{o: FuseOptions{Limit: limit, ASCII: ascii}}).compose(parts)
}

// Bare reports text that is true of many files, such as "monthly report".
func Bare(text string) bool { return classify(evidence.RoleTitle, text) == Generic }
