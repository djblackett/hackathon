package naming

import (
	"fmt"
	"io"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/analysis"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
)

// Assessment bands describe evidence, never estimated probabilities.
type Assessment struct {
	Type, Subject, Name, Action, Reason string
	Eligible                            bool
	Alternatives                        []string
}

func Assess(d Document, pool []Candidate, eligible bool) Assessment {
	a := Assessment{Type: "medium", Subject: "none", Name: "none", Action: "abstain", Reason: "no meaningful phrase"}
	visual := strings.Contains(d.Format, "image") || strings.Contains(d.Format, "pdf")
	if d.Format == "" || d.Format == "unknown" || d.Format == "application/octet-stream" {
		a.Type = "low"
	}
	if o := d.Observations; o != nil {
		if o.Status == "unknown" || o.Status == "damaged" {
			a.Type = "low"
		} else if o.Basis == "signature" && o.Validation != "incomplete" {
			a.Type = "high"
		}
		if o.NeedsMore() || o.Truncated || o.Status == "damaged" {
			d.Failed = true
		}
	}
	if len(pool) == 0 {
		switch {
		case d.Failed:
			a.Action, a.Reason = "extract", "parser incomplete"
		case visual:
			a.Action, a.Reason = "ocr", "no usable visual text"
		case a.Type == "low":
			a.Reason = "unknown format"
		case strings.TrimSpace(d.Body) != "":
			a.Reason = "insufficient text"
		}
		return a
	}
	best := pool[0]
	f := best.Features
	a.Subject, a.Name = "medium", "medium"
	a.Action, a.Reason = "review", "single source"
	for _, c := range pool[1:] {
		if c.Base != best.Base && len(a.Alternatives) < 2 && (len(a.Alternatives) == 0 || a.Alternatives[0] != c.Base) {
			a.Alternatives = append(a.Alternatives, c.Base)
		}
	}
	switch {
	case d.Failed:
		a.Action, a.Reason = "extract", "partial or failed parser"
	case d.OCR != "" || best.Source == "ocr":
		a.Reason = "OCR requires review"
	case a.Type == "low":
		a.Action, a.Reason = "extract", "unknown format"
	case f["noise"] > 0 || f["phrase"] == 0 || best.Score < 2:
		a.Name = "low"
		a.Reason = "weak phrase"
		if f["noise"] == 0 && eligible && len(terms(evidence.Clip(d.Body, 8192))) >= 10 {
			a.Action = "consider-llm"
			a.Eligible = true
		}
	case f["conflict"] > 0:
		a.Reason = "metadata disagrees with text"
	default:
		for _, other := range pool[1:] {
			if other.Features["conflict"] > 0 && other.Features["noise"] == 0 {
				a.Reason = "conflicting property"
				return a
			}
			if best.Score-other.Score < .5 && !strings.Contains(best.Base, other.Base) && !strings.Contains(other.Base, best.Base) {
				a.Reason = "competing phrases"
				return a
			}
		}
		if f["structure"] >= .95 || f["field"] > 0 {
			a.Subject = "high"
		}
		if a.Subject == "high" && best.Score >= 4 && (f["recurrence"] >= .5 || f["field"] > 0) && Base(best.Phrase, 0, false) == best.Base && len(best.Base) < 80 {
			a.Action, a.Name, a.Reason = "accept", "high", "prominent recurring phrase or labelled field"
		}
	}
	if a.Name == "low" {
		a.Subject = "low"
	}
	return a
}

// Explain is for deliberate private review. Keep raw passages and metadata out of logs.
func Explain(w io.Writer, d Document, limit int, ascii bool) {
	pool := Rank(d, d.Candidates(limit, ascii))
	a := Assess(d, pool, d.Eligible())
	fmt.Fprintf(w, "M2 type=%s subject=%s name=%s action=%s reason=%s eligible=%t\n", a.Type, a.Subject, a.Name, a.Action, a.Reason, a.Eligible)
	seen := map[string]bool{}
	for _, c := range pool {
		if seen[c.Base] {
			continue
		}
		fmt.Fprintf(w, "  %s source=%q group=%s rank=%.2f factors=%v\n", c.Base, c.Source, c.Group, c.Score, c.Features)
		seen[c.Base] = true
		if len(seen) == 3 {
			break
		}
	}
}

// Eligible reuses the client gate. Recovery previews lack its source allowlist.
func (d Document) Eligible() bool {
	return analysis.EvidenceForAI(extractors.ExtractedFileInfo{DetectedType: d.Format, TextSamples: d.Samples}, 2000) != ""
}
