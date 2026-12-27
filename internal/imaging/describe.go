package imaging

import (
	"fmt"
	"io"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Describe prints an analysis for local review, keeping what was observed
// apart from what was inferred.
func Describe(w io.Writer, a evidence.ImageAnalysis) {
	if a.Observed == nil {
		fmt.Fprintf(w, "image: status=%s next=%s %s\n", a.Status, a.Next, a.Problem)
		return
	}
	o := a.Observed
	fmt.Fprintf(w, "image: %s %dx%d %s status=%s next=%s", a.Format, o.Width, o.Height, o.Shape, a.Status, a.Next)
	if a.Problem != "" {
		fmt.Fprintf(w, " problem=%q", a.Problem)
	}
	if o.Orientation >= 5 {
		fmt.Fprint(w, " stored-rotated")
	}
	if o.Frames > 1 {
		fmt.Fprintf(w, " frames=%d", o.Frames)
	}
	fmt.Fprintln(w)
	if o.CameraMake+o.CameraModel+o.Captured+o.Software != "" || o.HasLocation {
		fmt.Fprintf(w, "  observed: camera=%q captured=%s software=%q location=%t\n", cameraName(o), o.Captured, o.Software, o.HasLocation)
	}
	for _, f := range a.Embedded {
		fmt.Fprintf(w, "  stored: %s %q\n", f.Source, evidence.Clip(f.Text, 120))
	}
	if p := o.Pixels; p != nil {
		var colours []string
		for _, c := range p.Colours {
			colours = append(colours, fmt.Sprintf("%s %.0f%%", c.Hex, 100*c.Share))
		}
		fmt.Fprintf(w, "  measured: brightness=%.0f contrast=%d sharpness=%.0f edges=%.2f flat=%.2f text-like=%.2f transparent=%.2f gray=%t colours=%s\n",
			p.Brightness, p.Contrast, p.Sharpness, p.EdgeShare, p.FlatShare, p.TextLikeShare, p.TransparentShare, p.Grayscale, strings.Join(colours, ", "))
		if p.RecoveredRows > 0 {
			fmt.Fprintf(w, "  recovered: %d of %d rows\n", p.RecoveredRows, o.Height)
		}
	}
	for _, i := range a.Inferred {
		fmt.Fprintf(w, "  inferred: %s %s score=%.2f (%s)\n", i.Kind, i.Label, i.Score, strings.Join(i.Basis, ", "))
	}
}
