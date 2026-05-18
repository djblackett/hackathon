package ocrstats

import (
	"strconv"
	"strings"
)

type Stats struct {
	Characters int
	Words      int
	Lines      int
	Quality    string
}

func Analyze(text string) Stats {
	text = strings.TrimSpace(text)
	stats := Stats{Characters: len([]rune(text))}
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
	return stats
}

func AddMetadata(metadata map[string]string, stats Stats) {
	metadata["ocr_char_count"] = strconv.Itoa(stats.Characters)
	metadata["ocr_word_count"] = strconv.Itoa(stats.Words)
	metadata["ocr_line_count"] = strconv.Itoa(stats.Lines)
	metadata["ocr_quality"] = stats.Quality
}
