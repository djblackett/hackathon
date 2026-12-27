package extractors

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"golang.org/x/text/encoding/charmap"
)

type rtfExtractor struct{}

func (rtfExtractor) CanHandle(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".rtf")
}

func (rtfExtractor) CanHandleType(detectedType string) bool { return detectedType == "rtf" }

func (rtfExtractor) Extract(path string) (string, error) {
	info, err := rtfExtractor{}.ExtractInfo(path)
	if err != nil {
		return "", err
	}
	return info.RawContent, nil
}

func (rtfExtractor) ExtractInfo(path string) (ExtractedFileInfo, error) {
	b, _, truncated, err := filetype.ReadText(path, 128<<10)
	if err != nil {
		return ExtractedFileInfo{}, err
	}

	text := rtfPlainText(b)
	info := NewExtractedFileInfo(path, "rtf", text)
	info.SuggestedExtension = "rtf"
	if truncated {
		info.Observations = &evidence.Observations{Truncated: true}
		info.Warnings = append(info.Warnings, "RTF preview truncated")
	}
	if text == "" {
		info.Warnings = append(info.Warnings, "no rtf text extracted")
		return info, nil
	}

	if title := firstRTFHeading(text); title != "" {
		info.TextSamples = append([]TextSample{{
			Source: "rtf-heading",
			Text:   title,
			Score:  0.86,
		}}, info.TextSamples...)
	}
	return info, nil
}

func rtfPlainText(s string) string {
	// Decode signed UTF-16 control values with the default one-byte
	// fallback. Other code pages and nested rtf destinations are not parsed.
	s = regexp.MustCompile(`\\u(-?[0-9]{1,5}) ?\?`).ReplaceAllStringFunc(s, func(m string) string {
		value := strings.TrimSpace(strings.TrimSuffix(m[2:], "?"))
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n < -32768 || n > 65535 {
			return "�"
		}
		return string(rune(uint16(n)))
	})
	s = regexp.MustCompile(`\\(?:par|line)\b ?`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`\\'[0-9a-fA-F]{2}`).ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.ParseUint(m[2:], 16, 8)
		return string(charmap.Windows1252.DecodeByte(byte(n)))
	})
	s = regexp.MustCompile(`\\[a-zA-Z]+-?\d* ?`).ReplaceAllString(s, " ")
	s = strings.NewReplacer("{", " ", "}", " ", "\\", " ").Replace(s)

	var lines []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func firstRTFHeading(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if idx := strings.IndexAny(line, ".!?"); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}
		return line
	}
	return ""
}

func init() { Register(rtfExtractor{}) }
