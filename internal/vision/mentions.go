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

// Match is how a phrase relates to what was recognised in a picture.
type Match int

const (
	Unclear Match = iota // the vocabulary cannot tell
	Agree                // both name the same thing, or one is a kind of the other
	Differ               // both name a thing or a place, and not the same
)

// Compare relates words that something else wrote about a picture to the
// labels in its description. Both can be wrong in the same way, so agreement
// is a hint and not a proof.
func Compare(phrase string, v evidence.Visual) Match {
	kin := func(i evidence.Inference) []string {
		out := []string{i.Label}
		for _, b := range i.Basis {
			out = append(out, strings.TrimPrefix(b, "is "))
		}
		return out
	}
	found, differ := Mentions(phrase), false
	for _, i := range v.Inferences {
		theirs := kin(i)
		if !slices.ContainsFunc(theirs, func(l string) bool { return containsRun(wordsOf(v.Description), wordsOf(l)) }) {
			continue // listed, but too doubtful to be said
		}
		for _, m := range found {
			if slices.Contains(theirs, m.Label) || slices.Contains(kin(m), i.Label) {
				return Agree
			}
			differ = differ || i.Kind == m.Kind && i.Kind != evidence.InferCategory
		}
	}
	if differ {
		return Differ
	}
	return Unclear
}
