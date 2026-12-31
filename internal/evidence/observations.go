package evidence

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Observations are local parser output independent of naming scores.
type Observations struct {
	Fallback   string `json:"fallback,omitempty"`
	Validation string `json:"validation,omitempty"`
	BodyParser string `json:"bodyParser,omitempty"`

	Warning    string            `json:"warning,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`

	Format    string  `json:"format,omitempty"`
	Subtype   string  `json:"subtype,omitempty"`
	Basis     string  `json:"basis,omitempty"`
	Encoding  string  `json:"encoding,omitempty"`
	Status    string  `json:"status,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Limit     string  `json:"limit,omitempty"` // which limit kept a part unread. It says nothing against the file
	Blocks    []Block `json:"blocks,omitempty"`
}

// Block records a bounded run of positioned text in source coordinates.
type Block struct {
	Source   string  `json:"source"`
	Page     int     `json:"page"`
	Line     int     `json:"line"`
	FontSize float64 `json:"fontSize,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Text     string  `json:"text"`
}

// Meaningful is a low-cost routing heuristic. It cannot verify that
// a correctly encoded stream says what a document displays.
func Meaningful(text string) bool {
	letters, total := 0, 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if unicode.IsLetter(r) {
			letters++
		}
		if r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Co, r) {
			return false
		}
	}
	return letters >= 4 && letters*2 >= total
}
func Clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n])
}

// NeedsMore reports known gaps in local document parsing.
func (o Observations) NeedsMore() bool {
	switch o.Status {
	case "failed", "limited", "partial", "properties-only", "unsupported":
		return true
	}
	return false
}
