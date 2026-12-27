package analysis

import (
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"regexp"
	"strings"
)

var words = regexp.MustCompile("[a-zA-Z]{3,}")
var code = regexp.MustCompile("(?i)^(invoice|po|isbn|ref|order|case|project|contract)[- #:]?[0-9]{3,}$")
var sensitiveEvidence = regexp.MustCompile(`(?i)([/\\]|gps|latitude|longitude|owner|serial|sourcefile|directory|filename|password|api[_ -]?key|token|@)`)

// Select semantic samples only. Never serialize raw metadata or recovery basenames.
func EvidenceForAI(info extractors.ExtractedFileInfo, limit int) string {
	if limit < 1 {
		return ""
	}
	if info.DetectedType == "image" {
		if title := info.Metadata["Title"]; title != "" {
			info.TextSamples = []extractors.TextSample{{Source: "image-exif-title", Text: title}}
		}
	}
	for _, sample := range info.TextSamples {
		switch sample.Source {
		case "image-exif-title", "image-exif-description", "image-exif-imagedescription", "image-exif-objectname",
			"first-meaningful-line", "text-summary", "short-text-note", "markdown-heading", "email-subject", "pdf-first-text", "pdf-title", "html-title", "html-og-title", "html-h1", "office-title", "office-heading", "office-subject", "office-first-paragraph", "json-title-field", "yaml-title-field", "epub-title", "tika-title", "tika-subject", "tika-first-text", "xml-title", "csv-headers", "notebook-title", "opendocument-title", "musicxml-work-title", "rtf-heading":
		case "media-tags":
			if sample.Text != info.Metadata["title"] {
				continue
			}
		case "content":
			if info.DetectedType != "text" && info.DetectedType != "markdown" {
				continue
			}
		default:
			continue
		}
		value := strings.TrimSpace(sample.Text)
		if strings.ContainsAny(value, "0123456789") && !code.MatchString(value) {
			if !strings.ContainsAny(value, " \t\n") || strings.HasPrefix(strings.ToLower(value), "img_") {
				continue
			}
		}
		if len(value) > 4096 {
			continue
		}
		if (RandomEvidence(value) && !code.MatchString(value)) || sensitiveEvidence.MatchString(value) {
			continue
		}
		distinct := map[string]bool{}
		for _, token := range words.FindAllString(strings.ToLower(value), -1) {
			switch token {
			case "compressed", "compression", "exif", "metadata", "extension", "kilobytes", "megabytes", "bitmap", "kilohertz", "encoding", "file", "type", "image", "png", "gif", "jpeg", "jpg", "format", "dimensions", "size", "width", "height", "bytes", "text", "unknown", "recovered", "document", "data", "binary", "the", "and", "for", "name", "untitled", "created", "modified", "date", "time", "length", "video", "audio", "duration", "resolution", "camera", "model", "application", "pdf", "plain", "version", "color", "depth", "bits", "dpi", "pixel", "pixels", "rgb", "rgba", "true", "false":
				continue
			}
			if len(token) < 22 {
				distinct[token] = true
			}
		}
		if len(distinct) < 2 && !code.MatchString(value) {
			continue
		}
		evidence := "detected_type: " + info.DetectedType + "\ntext: " + strings.Join(strings.Fields(value), " ")
		if len(evidence) > limit {
			continue
		}
		return evidence
	}
	return ""
}
