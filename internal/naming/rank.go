package naming

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"golang.org/x/text/unicode/norm"
)

// Document deliberately omits paths, original filenames and extractor scores.
type Document struct {
	Format, Body, OCR string
	Samples           []extractors.TextSample
	Observations      *evidence.Observations
	Failed            bool
}

func Client(i extractors.ExtractedFileInfo) Document {
	d := Document{Format: i.DetectedType, Body: i.RawContent, Observations: i.Observations, Samples: slices.Clone(i.TextSamples)}
	d.properties(i.Metadata)
	for _, s := range d.Samples {
		if s.Source == "ocr" {
			d.OCR = "unverified"
			break
		}
	}
	if i.DetectedType == "html" {
		// RawContent contains head and body flattened together. Never count head copies as votes.
		d.Body = ""
		for _, s := range i.TextSamples {
			if s.Source == "html-h1" {
				d.Body = s.Text
				break
			}
		}
	}
	return d
}

func Recovery(e evidence.FileEvidence) Document {
	d := Document{Format: e.DetectedMIME, Body: e.TextPreview, Observations: e.Observations, OCR: e.Metadata["ocr_quality"], Failed: len(e.Errors) > 0}
	d.properties(e.Metadata)
	for _, s := range e.TextSignals {
		d.Samples = append(d.Samples, extractors.TextSample{Source: "signal", Text: s})
	}
	return d
}

func (d *Document) properties(m map[string]string) {
	// Fixed order, never iterate metadata maps for tie breaking.
	for _, key := range []string{"title", "Title", "dc:title", "pdf:docinfo:title", "og_title", "subject", "Subject", "description", "Description", "ImageDescription", "project", "name"} {
		if m[key] != "" {
			d.Samples = append(d.Samples, extractors.TextSample{Source: "property-" + key, Text: m[key]})
		}
	}
}

type Candidate struct {
	Phrase, Base, Source, Group string
	Features                    map[string]float64
	Score                       float64
}

var separator = regexp.MustCompile(`[^\pL\pM\pN]+`)
var field = regexp.MustCompile(`(?i)^(subject|project|module|package|title|report|name|work|invoice)[ :=#]+(.+)$`)
var noise = regexp.MustCompile(`(?i)(^page [0-9]|^untitled\b|^document[0-9]*$|^sheet[0-9]+$|^old draft|^microsoft (word|powerpoint)|confidential|all rights reserved|^template\b|^click to|^copyright|^slide [0-9])`)
var day = regexp.MustCompile(`\b\d{4}-\d\d-\d\d\b`)

// Base keeps whole tokens, including combining marks, within a byte budget.
func Base(s string, limit int, ascii bool) string {
	if limit <= 0 || limit > 80 {
		limit = 80
	}
	s = strings.ToLower(s)
	if ascii {
		s = norm.NFD.String(s)
		s = strings.Map(func(r rune) rune {
			if unicode.IsMark(r) {
				return -1
			}
			if r > 127 {
				return ' '
			}
			return r
		}, s)
	}
	parts := strings.Fields(separator.ReplaceAllString(norm.NFC.String(s), " "))
	base := ""
	for _, p := range parts {
		next := strings.TrimPrefix(base+"-"+p, "-")
		if len(next) > limit {
			break
		}
		base = next
	}
	if !utils.ValidName(base) {
		return ""
	}
	return base
}

func terms(s string) []string {
	return strings.Fields(separator.ReplaceAllString(strings.ToLower(s), " "))
}

func (d Document) Candidates(limit int, ascii bool) []Candidate {
	var options []Candidate
	add := func(text, source, group string, weight float64) {
		if len(options) >= 48 {
			return
		}
		text = strings.TrimSpace(evidence.Clip(text, 384))
		if strings.ContainsAny(text, "@\\") || strings.Contains(text, "://") || strings.ContainsRune(text, '�') || len(strings.Fields(text)) > 20 {
			return
		}
		if !evidence.Meaningful(text) {
			return
		}
		f := map[string]float64{"structure": weight}
		if len([]rune(text)) > 100 || strings.Count(text, "/") > 1 {
			return
		}
		if m := field.FindStringSubmatch(text); m != nil {
			f["field"] = 1
			if !strings.EqualFold(m[1], "invoice") {
				text = m[2]
			}
		}
		for _, date := range day.FindAllString(text, -1) {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return
			}
		}
		base := Base(text, limit, ascii)
		if base == "" {
			return
		}
		if noise.MatchString(text) || IsGenericTitle(text) {
			f["noise"] = 1
		}
		if n := len(terms(text)); n >= 2 && n <= 10 {
			f["phrase"] = 1
		}
		if group == "metadata" {
			f["metadata"] = 1
		}
		options = append(options, Candidate{text, base, source, group, f, 0})
	}
	if o := d.Observations; o != nil {
		var largest float64
		blocks := o.Blocks[:min(32, len(o.Blocks))]
		for _, b := range blocks {
			if b.Page == 1 {
				largest = max(largest, b.FontSize)
			}
		}
		for i, b := range blocks {
			if b.Page != 1 || b.FontSize != largest || largest <= 0 {
				continue
			}
			if i+1 < len(blocks) {
				next := blocks[i+1]
				if next.Page == 1 && next.FontSize == largest && next.Line == b.Line+1 && next.Y < b.Y && b.Y-next.Y <= 2*largest {
					add(b.Text+" "+next.Text, "joined-layout", "page", 1.2)
				}
			}
			add(b.Text, "layout", "page", .95)
		}
	}
	for _, s := range d.Samples[:min(32, len(d.Samples))] {
		src := s.Source
		switch {
		case strings.Contains(src, "filename"), strings.Contains(src, "properties"), src == "content", src == "text-summary":
			continue
		case src == "office-slide-title":
			add(s.Text, src, "structure", 1)
		case strings.Contains(src, "title"), strings.HasPrefix(src, "property-"), strings.Contains(src, "exif"), src == "media-tags":
			add(s.Text, src, "metadata", .85)
		case strings.Contains(src, "heading"), src == "email-subject", src == "html-h1", src == "office-sheet-name", src == "csv-headers", src == "office-headers":
			add(s.Text, src, "structure", 1)
		default:
			add(s.Text, src, "body", .45)
		}
	}
	lines := strings.SplitN(evidence.Clip(d.Body, 8192), "\n", 17)
	for i, line := range lines[:min(16, len(lines))] {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			add(strings.TrimLeft(line, "# "), "heading", "structure", 1)
		} else if !strings.ContainsAny(line, "{}<>") {
			add(line, "line", "body", .6-float64(i)*.03)
		}
	}
	return options
}

var weights = map[string]float64{"structure": 3, "field": 2, "phrase": 1, "noise": -7, "metadata": -.5, "conflict": -4, "recurrence": 1.5, "layout": 1.5, "damage": -2, "ocr": -1}

func Rank(d Document, options []Candidate) []Candidate {
	counts := map[string]int{}
	for _, w := range terms(evidence.Clip(d.Body, 8192)) {
		counts[w]++
	}
	for i := range options {
		c := &options[i]
		f := c.Features
		if c.Group == "page" {
			f["layout"] = 1
		}
		if d.OCR != "" {
			f["ocr"] = 1
		}
		if d.Failed || d.Observations != nil && d.Observations.NeedsMore() {
			f["damage"] = 1
		}
		// Exclude the phrase's own occurrence. Recurrence is a salience feature only.
		words := terms(c.Phrase)
		hits, overlap := 0, 0
		for _, w := range words {
			if counts[w] > 1 {
				hits++
			}
			if counts[w] > 0 {
				overlap++
			}
		}
		f["recurrence"] = float64(hits) / float64(len(words))
		if c.Group == "metadata" && len(counts) >= 2 && overlap*2 < len(words) {
			f["conflict"] = 1
		}
		c.Score = 0
		for _, key := range []string{"structure", "field", "phrase", "noise", "metadata", "conflict", "recurrence", "layout", "damage", "ocr"} {
			c.Score += weights[key] * f[key]
		}
	}
	slices.SortStableFunc(options, func(a, b Candidate) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return 0
	})
	return options
}

// FeatureWeights returns a copy for offline ablations.
func FeatureWeights() map[string]float64 {
	out := map[string]float64{}
	for k, v := range weights {
		out[k] = v
	}
	return out
}
