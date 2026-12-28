package vision

import (
	"slices"
	"strings"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Mentions lists the vocabulary's things, places and kinds that a phrase names
// in words. It lets text and recognition be compared without either producing
// the other. Broader concepts are listed in Basis, as in a recognised label.
func Mentions(text string) []evidence.Inference {
	p, err := loadPack()
	if err != nil {
		return nil
	}
	words := wordsOf(text)
	var out []evidence.Inference
	for _, c := range p.Concepts {
		if c.Use != "" || !containsRun(words, wordsOf(c.Name)) {
			continue
		}
		var basis []string
		for _, j := range c.above[1:] {
			basis = append(basis, "is "+p.Concepts[j].Name)
		}
		out = append(out, evidence.Inference{Producer: "words", Kind: facetKind[c.Facet], Label: c.Name, Basis: basis})
	}
	return out
}

func wordsOf(s string) []string {
	out := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, w := range out {
		if len(w) > 3 && !strings.HasSuffix(w, "ss") {
			out[i] = strings.TrimSuffix(w, "s") // chairs and chair
		}
	}
	return out
}

func containsRun(words, run []string) bool {
	for i := 0; len(run) > 0 && i+len(run) <= len(words); i++ {
		if slices.Equal(words[i:i+len(run)], run) {
			return true
		}
	}
	return false
}
