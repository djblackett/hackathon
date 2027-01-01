package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/reason"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

// Part is an optional component. The program works without any of them.
type Part string

const (
	PartOCR      Part = "ocr"      // Tesseract
	PartPages    Part = "pages"    // pdftoppm, to read scanned PDFs
	PartSecond   Part = "ocr2"     // another recognition program
	PartLabels   Part = "labels"   // the small picture model
	PartDescribe Part = "describe" // the vision-language model
)

// Parts are the names that can be required.
var Parts = []Part{PartOCR, PartPages, PartSecond, PartLabels, PartDescribe}

// Component is what was found of a part before any work. Nothing is ever
// downloaded or replaced by a service elsewhere.
type Component struct {
	Part   Part   `json:"part"`
	State  string `json:"state"` // ready, unavailable, not-used or broken
	Detail string `json:"detail"`
	Device string `json:"device,omitempty"`
	Help   string `json:"help,omitempty"`
}

const (
	stateReady   = "ready"
	stateMissing = "unavailable"
	stateUnused  = "not-used"
	stateBroken  = "broken" // it was there and stopped working
)

// Missing says that a scan asked for the part and could not use it, or that it
// stopped working.
func (c Component) Missing() bool { return c.State == stateMissing || c.State == stateBroken }

// Inspect looks for every part that Analyze would use with these settings. It
// opens no file and loads no model.
func (c AnalyzeScan) Inspect(ctx context.Context) []Component {
	c.bound()
	return c.inspect(ctx)
}

// bound gives recognition the limits of the profile.
func (c *AnalyzeScan) bound() {
	c.OCR.Pages, c.OCR.Tries, c.OCR.Timeout = c.Effort.Pages, c.Effort.Tries, c.Effort.FileTime
}

// inspect looks for every part that the run would use. It loads no model.
func (c AnalyzeScan) inspect(ctx context.Context) []Component {
	var out []Component
	add := func(p Part, device, detail, help string, err error) {
		x := Component{Part: p, State: stateReady, Detail: detail, Device: device}
		if err != nil {
			x.State, x.Detail, x.Device, x.Help = stateMissing, err.Error(), "", help
		}
		out = append(out, x)
	}
	unused := func(p Part, why string) { out = append(out, Component{Part: p, State: stateUnused, Detail: why}) }
	off := func(p Part) bool {
		if !slices.Contains(c.Without, p) {
			return false
		}
		unused(p, "turned off for this analysis")
		return true
	}

	if !off(PartOCR) {
		plain := c.OCR
		plain.Command = nil
		r, err := plain.Open(ctx)
		if err == nil {
			r.Close()
		}
		add(PartOCR, "processor", "Tesseract", "install Tesseract with the languages you need", err)
	}
	if !off(PartPages) {
		_, err := exec.LookPath("pdftoppm")
		if err != nil {
			err = errors.New("pdftoppm was not found, so scanned PDFs cannot be read")
		}
		add(PartPages, "processor", "pdftoppm", "install the Poppler tools", err)
	}
	switch {
	case off(PartSecond):
	case !c.Effort.Reread:
		unused(PartSecond, fmt.Sprintf("the profile %s reads every file once", c.Profile))
	case len(c.OCR.Command) == 0:
		unused(PartSecond, "no second recognition program was named")
	default:
		r, err := c.OCR.Open(ctx)
		if err == nil {
			r.Close()
		}
		add(PartSecond, "", "the named recognition program", "check --ocr-command", err)
	}
	if !off(PartLabels) {
		name, err := "the given worker", error(nil)
		if len(c.Vision.Command) == 0 {
			name, err = vision.Installed(c.Vision.Dir)
		}
		add(PartLabels, "processor", name, "run \"recovername vision --setup\"", err)
	}
	switch {
	case off(PartDescribe):
	case c.Effort.Describe == reason.Never || c.Effort.Pictures == 0:
		unused(PartDescribe, fmt.Sprintf("the profile %s uses no generative model", c.Profile))
	case c.Naming.Propose == ProposeSupported:
		unused(PartDescribe, "the naming policy accepts no names from a picture model")
	default:
		model, device, err := c.VLM.Probe(ctx)
		help := "run \"recovername escalate --setup\""
		if errors.Is(err, vlm.ErrNoGPU) {
			help = "the processor is used only with --device cpu"
		}
		add(PartDescribe, device, model, help, err)
	}
	return out
}

func ready(parts []Component, p Part) bool {
	return slices.ContainsFunc(parts, func(c Component) bool { return c.Part == p && c.State == stateReady })
}

func missing(parts []Component, p Part) string {
	for _, c := range parts {
		if c.Part == p && c.State != stateReady && c.State != stateUnused {
			return c.Detail
		}
	}
	return ""
}

// ErrRequired means that a part the caller insisted on is absent.
var ErrRequired = errors.New("a required part is not available")

func require(parts []Component, wanted []Part) error {
	var lacking []string
	for _, w := range wanted {
		if !slices.Contains(Parts, w) {
			return fmt.Errorf("unknown part %q", w)
		}
		for _, c := range parts {
			if c.Part == w && c.State != stateReady {
				s := string(w) + ": " + c.Detail
				if c.Help != "" {
					s += " (" + c.Help + ")"
				}
				lacking = append(lacking, s)
			}
		}
	}
	if len(lacking) > 0 {
		return fmt.Errorf("%w: %s", ErrRequired, strings.Join(lacking, "; "))
	}
	return nil
}
