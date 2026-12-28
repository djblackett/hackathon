package vision

import (
	"fmt"
	"io"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Describe prints what the model suggested, for local review.
func Describe(w io.Writer, v evidence.Visual) {
	fmt.Fprintf(w, "vision: %s (%s)", v.Outcome, v.Reason)
	if v.Device != "" {
		fmt.Fprintf(w, " model=%s vocabulary=%s device=%s", v.Model, v.Vocabulary, v.Device)
	}
	fmt.Fprintln(w)
	if v.Description != "" {
		fmt.Fprintf(w, "  unverified %s description: %q certainty=%.2f\n", v.Grade, v.Description, v.Certainty)
	}
	for _, i := range v.Inferences {
		fmt.Fprintf(w, "  %s: %s %.2f\n", i.Kind, i.Label, i.Score)
	}
	for _, n := range v.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
	for _, c := range v.Conflicts {
		fmt.Fprintf(w, "  conflict: %s\n", c)
	}
}
