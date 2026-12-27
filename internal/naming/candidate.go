package naming

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
	ConfidenceNone   Confidence = "none"
)

type Suggestion struct {
	Filename   string
	Confidence Confidence
	Score      float64
	Reasons    []string
	Warnings   []string
}

type scoredCandidate struct {
	Base    string
	Score   float64
	Reasons []string
}

var datePattern = regexp.MustCompile(`\b(\d{4})[-:/](\d{2})[-:/](\d{2})(?:[ T_](\d{2})[-:](\d{2})(?:[-:](\d{2}))?)?\b`)
var wordPattern = regexp.MustCompile(`[a-zA-Z0-9]+`)

func Generate(ev evidence.FileEvidence, sequence int) Suggestion {
	ext := NormalizeExtension(ev.Extension)
	candidates := candidatesForEvidence(ev)
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].Score > candidates[j].Score
	})

	if len(candidates) > 0 {
		best := candidates[0]
		filename := WithExtension(best.Base, ext)
		return Suggestion{
			Filename:   filename,
			Confidence: confidenceForScore(best.Score),
			Score:      best.Score,
			Reasons:    best.Reasons,
			Warnings:   append([]string(nil), ev.Warnings...),
		}
	}

	base := fallbackBase(ev, sequence)
	score := 0.18
	if ev.DetectedMIME != "" && ev.DetectedMIME != "application/octet-stream" {
		score = 0.28
	}
	return Suggestion{
		Filename:   WithExtension(base, ext),
		Confidence: confidenceForScore(score),
		Score:      score,
		Reasons:    []string{"only file type evidence was available"},
		Warnings:   append([]string(nil), ev.Warnings...),
	}
}

func candidatesForEvidence(ev evidence.FileEvidence) []scoredCandidate {
	out := []scoredCandidate{}
	date := strongestDate(ev)
	title, titleReason := strongestTitle(ev)
	textSignal := strongestTextSignal(ev)

	if date != "" && title != "" {
		out = append(out, scoredCandidate{
			Base:    date + "_" + title,
			Score:   scoreWithSourceBoost(0.88, ev),
			Reasons: []string{"found useful date evidence", titleReason},
		})
	}
	if date != "" && textSignal != "" && textSignal != title {
		score := 0.78
		if ocrOnlySignal(ev) {
			score = ocrDateTextScore(ev)
		}
		out = append(out, scoredCandidate{
			Base:    date + "_" + textSignal,
			Score:   score,
			Reasons: []string{"found useful date evidence", "extracted useful text signal"},
		})
	}
	if title != "" {
		out = append(out, scoredCandidate{
			Base:    title,
			Score:   0.66,
			Reasons: []string{titleReason},
		})
	}
	if textSignal != "" {
		score := 0.56
		if ocrOnlySignal(ev) {
			score = ocrTextScore(ev)
		}
		out = append(out, scoredCandidate{
			Base:    textSignal,
			Score:   score,
			Reasons: []string{"extracted useful text signal"},
		})
	}
	if ev.Image != nil {
		if taken := firstNonEmpty(ev.Image.TakenAt, ev.Image.GPSDate, date); taken != "" {
			device := SanitizeBase(strings.TrimSpace(ev.Image.CameraMake + " " + ev.Image.CameraModel))
			if device == "unidentified" {
				device = "image"
			}
			out = append(out, scoredCandidate{
				Base:    normalizeDate(taken) + "_" + device,
				Score:   0.62,
				Reasons: []string{"found image timestamp or camera evidence"},
			})
		}
	}
	return out
}

func strongestTitle(ev evidence.FileEvidence) (string, string) {
	keys := []string{
		"title", "dc:title", "pdf:docinfo:title", "subject", "dc:subject",
		"description", "dc:description", "tika:title",
	}
	for _, key := range keys {
		for gotKey, value := range ev.Metadata {
			if !strings.EqualFold(gotKey, key) {
				continue
			}
			value = strings.TrimSpace(value)
			if value == "" || IsGenericTitle(value) {
				continue
			}
			if base := wordsBase(value, 8); base != "" {
				return base, "metadata provided a useful title"
			}
		}
	}
	return "", ""
}

func strongestTextSignal(ev evidence.FileEvidence) string {
	if ocrOnlySignal(ev) {
		if signal := documentSignal(textForSignals(ev)); signal != "" {
			return signal
		}
	}
	for _, signal := range ev.TextSignals {
		if base := wordsBase(signal, 8); base != "" && !IsGenericTitle(base) {
			return base
		}
	}
	if classified := classifyText(ev.TextPreview); classified != "" {
		return classified
	}
	if base := wordsBase(ev.TextPreview, 7); base != "" && !IsGenericTitle(base) {
		return base
	}
	return ""
}

func textForSignals(ev evidence.FileEvidence) string {
	parts := append([]string{}, ev.TextSignals...)
	parts = append(parts, ev.TextPreview)
	return strings.Join(parts, " ")
}

func strongestDate(ev evidence.FileEvidence) string {
	keys := make([]string, 0, len(ev.Metadata))
	for key := range ev.Metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		lower := strings.ToLower(key)
		if !strings.Contains(lower, "date") && !strings.Contains(lower, "created") && !strings.Contains(lower, "creation") && !strings.Contains(lower, "modified") {
			continue
		}
		if date := normalizeDateOnly(ev.Metadata[key]); date != "" {
			return date
		}
	}
	if ev.Image != nil {
		if date := normalizeDate(firstNonEmpty(ev.Image.TakenAt, ev.Image.GPSDate)); date != "" {
			return date
		}
	}
	if date := normalizeDate(ev.TextPreview); date != "" {
		return date
	}
	return ""
}

func scoreWithSourceBoost(score float64, ev evidence.FileEvidence) float64 {
	hasNative := false
	hasOther := false
	for _, source := range ev.Sources {
		switch source {
		case evidence.SourceNativeMIME:
			hasNative = true
		default:
			hasOther = true
		}
	}
	if hasNative && hasOther {
		score += 0.05
	}
	if score > 0.95 {
		return 0.95
	}
	return score
}

func ocrOnlySignal(ev evidence.FileEvidence) bool {
	if !strings.EqualFold(ev.Metadata["ocr"], "true") {
		return false
	}
	for _, source := range ev.Sources {
		switch source {
		case evidence.SourceTika, evidence.SourceExifTool, evidence.SourceFFProbe, evidence.SourceSiegfried:
			return false
		}
	}
	return true
}

func ocrTextScore(ev evidence.FileEvidence) float64 {
	switch strings.ToLower(strings.TrimSpace(ev.Metadata["ocr_quality"])) {
	case "usable":
		if metadataInt(ev.Metadata, "ocr_word_count") >= 12 {
			return 0.52
		}
		return 0.50
	case "weak":
		return 0.46
	case "poor", "empty":
		return 0.34
	default:
		return 0.48
	}
}

func ocrDateTextScore(ev evidence.FileEvidence) float64 {
	switch strings.ToLower(strings.TrimSpace(ev.Metadata["ocr_quality"])) {
	case "usable":
		if metadataInt(ev.Metadata, "ocr_word_count") >= 12 {
			return 0.62
		}
		return 0.58
	case "weak":
		return 0.54
	case "poor", "empty":
		return 0.38
	default:
		return 0.54
	}
}

func metadataInt(metadata map[string]string, key string) int {
	value, err := strconv.Atoi(strings.TrimSpace(metadata[key]))
	if err != nil {
		return 0
	}
	return value
}

func normalizeDate(value string) string {
	match := datePattern.FindStringSubmatch(value)
	if len(match) == 0 {
		return ""
	}
	if match[4] != "" && match[5] != "" {
		sec := match[6]
		if sec == "" {
			sec = "00"
		}
		return fmt.Sprintf("%s-%s-%s_%s-%s-%s", match[1], match[2], match[3], match[4], match[5], sec)
	}
	return fmt.Sprintf("%s-%s-%s", match[1], match[2], match[3])
}

func normalizeDateOnly(value string) string {
	match := datePattern.FindStringSubmatch(value)
	if len(match) == 0 {
		return ""
	}
	return fmt.Sprintf("%s-%s-%s", match[1], match[2], match[3])
}

func classifyText(text string) string {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "monthly statement") || strings.Contains(lower, "account summary"):
		return "monthly-statement"
	case strings.Contains(lower, "invoice"):
		return "invoice"
	case strings.Contains(lower, "receipt"):
		return "receipt"
	case strings.Contains(lower, "tax slip") || strings.Contains(lower, "t4"):
		return "possible-tax-slip"
	default:
		return ""
	}
}

func documentSignal(text string) string {
	words := documentWords(text)
	for i, word := range words {
		switch word {
		case "bill", "invoice", "receipt", "statement":
			if base := documentBase(words, i, word); base != "" {
				return base
			}
		case "t4":
			return "possible-tax-slip"
		case "tax":
			if i+1 < len(words) && words[i+1] == "slip" {
				return "possible-tax-slip"
			}
		}
	}
	return ""
}

func documentWords(text string) []string {
	raw := wordPattern.FindAllString(text, -1)
	words := []string{}
	for _, word := range raw {
		if randomToken(word) {
			continue
		}
		word = strings.ToLower(strings.TrimSpace(word))
		if len(word) < 2 || stopWord(word) {
			continue
		}
		words = append(words, word)
	}
	return words
}

func documentBase(words []string, markerIndex int, marker string) string {
	before := nearbyDocumentTerms(words[:markerIndex], true, 4)
	after := nearbyDocumentTerms(words[markerIndex+1:], false, 4)
	tokens := before
	if len(tokens) < 2 && (marker == "invoice" || marker == "receipt") {
		tokens = append(tokens, after...)
	}
	tokens = append(tokens, marker)
	return SanitizeBase(strings.Join(uniqueWords(tokens), "-"))
}

func nearbyDocumentTerms(words []string, reverse bool, limit int) []string {
	out := []string{}
	if reverse {
		for i := len(words) - 1; i >= 0 && len(out) < limit; i-- {
			if documentNoiseWord(words[i]) {
				continue
			}
			out = append([]string{words[i]}, out...)
		}
		return out
	}
	for _, word := range words {
		if documentNoiseWord(word) {
			continue
		}
		out = append(out, word)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func documentNoiseWord(word string) bool {
	if _, err := strconv.Atoi(word); err == nil {
		return true
	}
	switch word {
	case "account", "amount", "balance", "charges", "customer", "date", "due", "number", "page", "paid", "payment", "received", "summary", "terms", "total":
		return true
	default:
		return false
	}
}

func uniqueWords(words []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, word := range words {
		if word == "" || seen[word] {
			continue
		}
		out = append(out, word)
		seen[word] = true
	}
	return out
}

func wordsBase(text string, limit int) string {
	words := wordPattern.FindAllString(text, -1)
	out := []string{}
	seen := map[string]bool{}
	for _, word := range words {
		if randomToken(word) {
			continue
		}
		word = strings.ToLower(strings.TrimSpace(word))
		if len(word) < 2 || stopWord(word) || seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, word)
		if len(out) >= limit {
			break
		}
	}
	if len(out) < 2 {
		return ""
	}
	return SanitizeBase(strings.Join(out, "-"))
}

func randomToken(word string) bool {
	if len(word) < 10 {
		return false
	}
	letters := 0
	vowels := 0
	digits := 0
	hasUpper := false
	hasLower := false
	for _, r := range word {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'a' && r <= 'z':
			letters++
			hasLower = true
			if strings.ContainsRune("aeiou", r) {
				vowels++
			}
		case r >= 'A' && r <= 'Z':
			letters++
			hasUpper = true
			if strings.ContainsRune("AEIOU", r) {
				vowels++
			}
		}
	}
	if letters >= 8 && float64(vowels)/float64(letters) < 0.2 {
		return true
	}
	if digits >= 2 && hasUpper && hasLower {
		return true
	}
	return digits >= 4 && letters >= 4
}

func stopWord(word string) bool {
	switch word {
	case "a", "an", "and", "are", "as", "at", "be", "by", "for", "from", "in", "is", "it", "of", "on", "or", "the", "to", "with":
		return true
	case "file", "document", "untitled", "scan", "image", "photo":
		return true
	default:
		return false
	}
}

func fallbackBase(ev evidence.FileEvidence, sequence int) string {
	kind := kindFromEvidence(ev)
	// Recovered names can be arbitrary. Only older evidence records used
	// the original filename for a numeric fallback token.
	path := ev.Path
	if ev.Observations != nil {
		path = ""
	}
	token := sequenceToken(path, sequence)
	if kind == "unidentified" {
		return "unidentified_" + token
	}
	return "unknown-" + kind + "_" + token
}

func kindFromEvidence(ev evidence.FileEvidence) string {
	switch {
	case strings.Contains(ev.DetectedMIME, "pdf"):
		return "pdf"
	case strings.Contains(ev.DetectedMIME, "word"):
		return "docx"
	case strings.Contains(ev.DetectedMIME, "spreadsheet"):
		return "xlsx"
	case strings.Contains(ev.DetectedMIME, "presentation"):
		return "pptx"
	case strings.Contains(ev.DetectedMIME, "jpeg"):
		return "jpeg"
	case strings.Contains(ev.DetectedMIME, "png"):
		return "png"
	case strings.HasPrefix(ev.DetectedMIME, "text/"):
		return "text"
	case ev.Extension != "":
		return strings.TrimPrefix(ev.Extension, ".")
	default:
		return "unidentified"
	}
}

func sequenceToken(path string, sequence int) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	digits := regexp.MustCompile(`\d+`).FindAllString(base, -1)
	if len(digits) > 0 {
		last := digits[len(digits)-1]
		if len(last) >= 3 {
			return last
		}
	}
	if sequence < 1 {
		sequence = 1
	}
	return fmt.Sprintf("%06d", sequence)
}

func confidenceForScore(score float64) Confidence {
	switch {
	case score >= 0.85:
		return ConfidenceHigh
	case score >= 0.55:
		return ConfidenceMedium
	case score > 0:
		return ConfidenceLow
	default:
		return ConfidenceNone
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// LocalNames exposes all M1 bases before extension handling.
func LocalNames(ev evidence.FileEvidence) []string {
	var names []string
	for _, c := range candidatesForEvidence(ev) {
		names = append(names, SanitizeBase(c.Base))
	}
	return names
}
