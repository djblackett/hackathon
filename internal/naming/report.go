package naming

import (
	"fmt"
	"io"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// ExplainFused prints a fused result and, when the name is not good enough,
// what is missing. It prints text from the file.
func ExplainFused(w io.Writer, r Fused, u *Unresolved) {
	name := r.Suggested
	if name == "" {
		name = "none"
	}
	fmt.Fprintf(w, "M4c suggest=%s level=%d/%s", name, r.Level, r.LevelName)
	if r.Suggested != "" {
		fmt.Fprintf(w, " confidence=%s review=%q", r.Names[0].Confidence, r.Review)
	} else {
		fmt.Fprintf(w, " abstained=%q", r.Abstain)
	}
	if r.Shares > 0 {
		fmt.Fprintf(w, " shared-with=%d", r.Shares)
	}
	fmt.Fprintln(w)
	for _, n := range r.Names[:min(3, len(r.Names))] {
		fmt.Fprintf(w, "  %s level=%d confidence=%s merit=%.2f\n", n.Base, n.Level, n.Confidence, n.Merit)
		for _, p := range n.Parts {
			fmt.Fprintf(w, "    %s from %s: %q\n", p.Is, p.Channel, evidence.Clip(p.Text, 100))
		}
		if len(n.Reasons) > 0 {
			fmt.Fprintf(w, "    because: %s\n", strings.Join(n.Reasons, "; "))
		}
		for _, c := range n.Conflicts {
			fmt.Fprintf(w, "    conflict: %s\n", c)
		}
	}
	for _, h := range r.Withheld {
		fmt.Fprintf(w, "  withheld: %s\n", h)
	}
	fmt.Fprintf(w, "  next local step: %s (%s)\n", r.More.Step, r.More.Reason)
	if u != nil {
		fmt.Fprintf(w, "  unresolved: %s (%s); could be settled by: %s\n", u.Gap, u.Why, u.Ask)
	}
}
