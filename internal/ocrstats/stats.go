package ocrstats

import (
	"fmt"
	"strconv"
	"strings"
)

type Stats struct {
	Characters int
	Words      int
	Lines      int
	Quality    string

	AvgConfidence     float64
	ConfidenceSamples int
}

func Analyze(text string) Stats {
	return AnalyzeWithConfidence(text, 0, 0)
}

func AnalyzeWithConfidence(text string, confidenceTotal float64, confidenceSamples int) Stats {
	text = strings.TrimSpace(text)
	stats := Stats{Characters: len([]rune(text))}
	if confidenceSamples > 0 {
		stats.AvgConfidence = confidenceTotal / float64(confidenceSamples)
		stats.ConfidenceSamples = confidenceSamples
	}
	if text == "" {
		stats.Quality = "empty"
		return stats
	}

	stats.Words = len(strings.Fields(text))
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			stats.Lines++
		}
	}
	switch {
	case stats.Words >= 8 && stats.Characters >= 50:
		stats.Quality = "usable"
	case stats.Words >= 3 && stats.Characters >= 15:
		stats.Quality = "weak"
	default:
		stats.Quality = "poor"
	}
	if stats.ConfidenceSamples > 0 {
		switch {
		case stats.AvgConfidence < 35:
			stats.Quality = "poor"
		case stats.AvgConfidence < 55 && stats.Quality == "usable":
			stats.Quality = "weak"
		}
	}
	return stats
}

func FromTesseractOutput(data []byte) (string, Stats) {
	if text, stats, ok := parseTesseractTSV(data); ok {
		return text, stats
	}
	text := strings.Join(strings.Fields(string(data)), " ")
	return text, Analyze(string(data))
}

func AddMetadata(metadata map[string]string, stats Stats) {
	metadata["ocr_char_count"] = strconv.Itoa(stats.Characters)
	metadata["ocr_word_count"] = strconv.Itoa(stats.Words)
	metadata["ocr_line_count"] = strconv.Itoa(stats.Lines)
	metadata["ocr_quality"] = stats.Quality
	if stats.ConfidenceSamples > 0 {
		metadata["ocr_avg_confidence"] = fmt.Sprintf("%.1f", stats.AvgConfidence)
		metadata["ocr_confidence_samples"] = strconv.Itoa(stats.ConfidenceSamples)
	}
}

func ReviewWarnings(stats Stats, label string) []string {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "OCR"
	}
	warnings := []string{}
	if stats.ConfidenceSamples > 0 && stats.AvgConfidence < 55 {
		warnings = append(warnings, fmt.Sprintf("%s average confidence is low (%.1f); review suggested names carefully", label, stats.AvgConfidence))
	}
	if stats.Quality == "poor" {
		warnings = append(warnings, label+" quality is poor; review suggested names carefully")
	}
	return warnings
}

// Word is one recognised word in the coordinates of the picture that was read.
type Word struct {
	Text                     string
	Confidence               float64 // 0-100, or negative when unstated
	Left, Top, Width, Height int
	Block, Paragraph, Line   int
}

// ParseTSV reads Tesseract's tab-separated output. The format has no quoting,
// so a CSV reader would join rows at the first word that starts with a quote.
func ParseTSV(data []byte) ([]Word, bool) {
	head, rest, _ := strings.Cut(string(data), "\n")
	cols := map[string]int{}
	for i, name := range strings.Split(strings.TrimSpace(head), "\t") {
		cols[strings.ToLower(name)] = i
	}
	textCol, hasText := cols["text"]
	confCol, hasConf := cols["conf"]
	if !hasText || !hasConf {
		return nil, false
	}
	var words []Word
	for line := range strings.SplitSeq(rest, "\n") {
		row := strings.SplitN(line, "\t", len(cols))
		if textCol >= len(row) || confCol >= len(row) {
			continue
		}
		number := func(name string) int {
			if i, ok := cols[name]; ok && i < len(row) {
				n, _ := strconv.Atoi(strings.TrimSpace(row[i]))
				return n
			}
			return 0
		}
		w := Word{Text: strings.TrimSpace(row[textCol]), Confidence: -1, Left: number("left"), Top: number("top"), Width: number("width"), Height: number("height"),
			Block: number("block_num"), Paragraph: number("par_num"), Line: number("line_num")}
		if w.Text == "" {
			continue
		}
		if conf, err := strconv.ParseFloat(strings.TrimSpace(row[confCol]), 64); err == nil {
			w.Confidence = conf
		}
		words = append(words, w)
	}
	return words, true
}

func parseTesseractTSV(data []byte) (string, Stats, bool) {
	found, ok := ParseTSV(data)
	if !ok {
		return "", Stats{}, false
	}
	words := make([]string, len(found))
	total, samples := 0.0, 0
	for i, w := range found {
		words[i] = w.Text
		if w.Confidence >= 0 {
			total += w.Confidence
			samples++
		}
	}
	text := strings.Join(words, " ")
	return text, AnalyzeWithConfidence(text, total, samples), true
}

// TesseractArgs asks for tab-separated output of one picture. The usual "tsv"
// argument names a configuration file. If that file is missing, Tesseract
// prints nothing and still reports success, so set the variable instead.
func TesseractArgs(picture, language string) []string {
	return []string{picture, "stdout", "-l", language, "-c", "tessedit_create_tsv=1"}
}

// Preview shortens text at a word boundary.
func Preview(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	cut := strings.TrimSpace(strings.ToValidUTF8(text[:limit], ""))
	if i := strings.LastIndex(cut, " "); i > 0 {
		return strings.TrimSpace(cut[:i])
	}
	return cut
}

// Signal is the opening of the text, used as a naming signal.
func Signal(text string) string {
	return strings.TrimSpace(strings.ToValidUTF8(text[:min(len(text), 240)], ""))
}
