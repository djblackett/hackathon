package ocr

import (
	"fmt"
	"io"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Describe prints a reading for local review. It quotes the file's text.
func Describe(w io.Writer, r evidence.Reading) {
	fmt.Fprintf(w, "ocr: %s (%s) engine=%s words=%d reliable=%d", r.Outcome, r.Reason, r.Engine, r.Words, r.Trusted)
	if r.Language != "" {
		fmt.Fprintf(w, " language=%s", r.Language)
	}
	if r.Pages > 0 {
		fmt.Fprintf(w, " pages=%d", r.Pages)
	}
	fmt.Fprintln(w)
	for _, s := range r.Steps {
		fmt.Fprint(w, "  ")
		if s.Page > 0 {
			fmt.Fprintf(w, "page %d ", s.Page)
		}
		fmt.Fprintf(w, "%s: %s", s.Action, s.Reason)
		if len(s.Prepare) > 0 {
			fmt.Fprintf(w, " [%s]", strings.Join(s.Prepare, ", "))
		}
		if s.Action == "read" || s.Action == "retry" {
			fmt.Fprintf(w, " -> %d of %d words reliable in %d ms by %s", s.Trusted, s.Words, s.Millis, s.Engine)
		}
		fmt.Fprintln(w)
	}
	shown := 0
	for _, t := range r.Regions {
		if t.Trusted >= .5 && shown < 5 {
			fmt.Fprintf(w, "  text: %q prominence=%.2f confidence=%.2f\n", evidence.Clip(t.Text, 100), t.Prominence, t.Confidence)
			shown++
		}
	}
}
