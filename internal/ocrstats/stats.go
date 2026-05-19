package ocrstats

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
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

func parseTesseractTSV(data []byte) (string, Stats, bool) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return "", Stats{}, false
	}
	cols := map[string]int{}
	for i, name := range header {
		cols[strings.ToLower(strings.TrimSpace(name))] = i
	}
	textCol, hasText := cols["text"]
	confCol, hasConf := cols["conf"]
	if !hasText || !hasConf {
		return "", Stats{}, false
	}

	words := []string{}
	total := 0.0
	samples := 0
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil || textCol >= len(row) || confCol >= len(row) {
			continue
		}
		text := strings.TrimSpace(row[textCol])
		if text == "" {
			continue
		}
		words = append(words, text)
		if conf, err := strconv.ParseFloat(strings.TrimSpace(row[confCol]), 64); err == nil && conf >= 0 {
			total += conf
			samples++
		}
	}
	text := strings.Join(words, " ")
	return text, AnalyzeWithConfidence(text, total, samples), true
}
