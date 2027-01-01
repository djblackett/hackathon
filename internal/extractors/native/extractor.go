package native

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/source"
)

const textPreviewLimit = 2000

type Extractor struct {
	MaxTextPreview int
}

func (Extractor) Name() evidence.EvidenceSource { return evidence.SourceNativeMIME }

func (Extractor) Available(ctx context.Context) bool { return true }

func (e Extractor) Extract(ctx context.Context, path string) (evidence.PartialEvidence, error) {
	detection := filetype.DetectRecovered(path)
	ev := evidence.FileEvidence{
		Path:      path,
		Metadata:  map[string]string{},
		Sources:   []evidence.EvidenceSource{evidence.SourceNativeMIME},
		Warnings:  warnings(detection.Warning),
		Extension: dotExt(detection.CanonicalExtension),
	}

	ev.Observations = &evidence.Observations{Validation: "unchecked", Status: "identified", Format: detection.Type, Subtype: detection.Subtype, Basis: detection.Basis, Encoding: detection.Encoding, Warning: detection.Warning}
	if detection.Type == "unknown" {
		ev.Observations.Status = "unknown"
		if detection.Warning != "" && (detection.Basis == "signature" || detection.Basis == "partial-signature") {
			ev.Observations.Validation = "incomplete"
			ev.Observations.Status = "damaged"
		}
	}
	if detection.BudgetExceeded {
		ev.Observations.Truncated = true
	}
	if detection.Basis == "extension" {
		ev.Extension = ""
	}
	if detection.Extension != "" {
		ev.Metadata["original_extension"] = evidence.Clip("."+detection.Extension, 64)
	}
	if detection.Subtype != "" {
		ev.Metadata["detected_subtype"] = detection.Subtype
	}

	ev.DetectedMIME = mimeForDetection(detection)
	if ev.Extension == "" && detection.Type != "unknown" {
		ev.Extension = extensionForMIME(ev.DetectedMIME)
	}
	ev.FormatIDs = append(ev.FormatIDs, evidence.FormatID{
		Source:     evidence.SourceNativeMIME,
		Name:       formatName(detection),
		MIME:       ev.DetectedMIME,
		Extension:  ev.Extension,
		Confidence: nativeConfidence(detection),
	})

	if detection.Type == "image" {
		if img := imageEvidence(path); img != nil {
			ev.Image = img
			if ext := imageExtFromFormat(img.Tags["format"]); ext != "" && (ev.Extension == "" || ev.Extension == ".img") {
				ev.Extension = ext
			}
			if mime := imageMIMEFromFormat(img.Tags["format"]); mime != "" {
				ev.DetectedMIME = mime
				if len(ev.FormatIDs) > 0 {
					ev.FormatIDs[len(ev.FormatIDs)-1].MIME = mime
					ev.FormatIDs[len(ev.FormatIDs)-1].Extension = ev.Extension
				}
			}
			if ev.Extension == "" {
				ev.Extension = imageExtFromFormat(img.Tags["format"])
			}
		}
	}

	if detection.Inside != nil {
		ev.Facts = componentFacts(path, *detection.Inside)
	}
	switch detection.Type {
	case "pdf", "office", "opendocument", "ole", "rtf":
		info, err := extractors.ExtractDetected(path, detection)
		if info.Observations != nil {
			ev.Observations = info.Observations
		}

		ev.Warnings = append(ev.Warnings, info.Warnings...)
		for k, v := range info.Metadata {
			if len(v) > 1024 {
				ev.Observations.Truncated = true
			}
			if k != "detected_subtype" {
				ev.Metadata[k] = evidence.Clip(v, 1024)
			}
		}
		// A file that no parser here can read, or that is too large, isn't broken.
		if err != nil && !errors.Is(err, extractors.ErrNoParser) && !errors.Is(err, extractors.ErrBudget) {
			ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: "local document extraction failed"})
		}
		limit := e.MaxTextPreview
		if limit <= 0 {
			limit = textPreviewLimit
		}
		limit = min(limit, 64<<10)
		ev.TextPreview = evidence.Clip(info.RawContent, limit)
		if len(info.RawContent) > limit {
			ev.Observations.Truncated = true
		}
		if detection.Type == "opendocument" {
			ev.Facts = documentFacts(info.TextSamples)
			info.TextSamples = nil
		}
		for _, sample := range info.TextSamples {
			if len(ev.TextSignals) >= 8 {
				ev.Observations.Truncated = true
				break
			}
			if sample.Source != "content" && evidence.Meaningful(sample.Text) {
				ev.TextSignals = append(ev.TextSignals, evidence.Clip(sample.Text, min(limit, 512)))
			}
		}
	}
	if isTextLike(detection.Type) && detection.Type != "rtf" {
		limit := e.MaxTextPreview
		if limit <= 0 {
			limit = textPreviewLimit
		}
		limit = min(limit, 64<<10)
		signalLimit := textPreviewLimit
		if limit > signalLimit {
			signalLimit = limit
		}
		preview, _, truncated, err := filetype.ReadText(path, min(signalLimit, 32<<10)*2)
		preview = strings.TrimSpace(preview)
		ev.Observations.Truncated = truncated || len(preview) > limit
		ev.Observations.BodyParser = "native-" + detection.Type
		if err != nil {
			ev.Observations.Status = "failed"
			ev.Warnings = append(ev.Warnings, "native text preview failed: "+err.Error())
		} else {
			ev.TextPreview = evidence.Clip(preview, limit)
			ev.Observations.Status = "weak"
			if evidence.Meaningful(ev.TextPreview) {
				ev.Observations.Status = "text"
			}
			if signal := signalForDetection(detection, preview); signal != "" {
				ev.TextSignals = append(ev.TextSignals, evidence.Clip(signal, limit))
			}
		}
	}

	return evidence.PartialEvidence{Source: evidence.SourceNativeMIME, Evidence: ev}, nil
}

// documentFacts keeps what the structure of a document says about its lines.
// Stored properties are read from the metadata.
func documentFacts(samples []extractors.TextSample) (out []evidence.Fact) {
	for _, s := range samples {
		f := evidence.Fact{Producer: s.Source, Origin: evidence.OriginExtracted, Text: evidence.Clip(s.Text, 512), Partial: len(s.Text) > 512}
		switch s.Source {
		case "opendocument-heading":
			f.Role, f.Reliability = evidence.RoleHeading, 1
		case "office-sheet-name":
			f.Role, f.Reliability = evidence.RoleHeading, .85
		case "office-headers":
			f.Role, f.Reliability = evidence.RoleHeader, .7
		case "opendocument-first-paragraph":
			f.Role, f.Reliability = evidence.RoleLine, .75
		default:
			continue
		}
		out = append(out, f)
	}
	return out
}

// componentFacts says what a file inside this one is about. It is kept as
// evidence and can't name the file around it.
func componentFacts(path string, inside filetype.Detection) (out []evidence.Fact) {
	info, err := extractors.ExtractDetected(path, inside)
	if err != nil {
		return nil
	}
	for _, s := range info.TextSamples {
		if len(out) < 4 && s.Source != "content" && s.Source != "office-text" && evidence.Meaningful(s.Text) {
			out = append(out, evidence.Fact{Producer: s.Source, Role: evidence.RoleLabel, Origin: evidence.OriginComponent, Text: evidence.Clip(s.Text, 384), Note: "from a file of type " + inside.CanonicalExtension + " inside this one"})
		}
	}
	return out
}

func warnings(warning string) []string {
	if strings.TrimSpace(warning) == "" {
		return nil
	}
	return []string{warning}
}

func mimeForDetection(d filetype.Detection) string {
	switch d.Type {
	case "pdf":
		return "application/pdf"
	case "json":
		return "application/json"
	case "csv":
		return "text/csv"
	case "html":
		return "text/html"
	case "xml":
		if d.Subtype == "musicxml" {
			return "application/vnd.recordare.musicxml+xml"
		}
		return "application/xml"
	case "markdown":
		return "text/markdown"
	case "text":
		return "text/plain"
	case "email":
		return "message/rfc822"
	case "rtf":
		return "application/rtf"
	case "epub":
		return "application/epub+zip"
	case "office":
		return officeMIME(d.Subtype)
	case "opendocument":
		return openDocumentMIME(d.Subtype)
	case "archive":
		if d.Subtype == "tar" || d.Subtype == "tar.gz" {
			return "application/x-tar"
		}
		return "application/zip"
	case "image":
		return detectHTTPMIME(d.CanonicalExtension)
	case "ole":
		return "application/x-ole-storage"
	case "media":
		return mediaMIME(d.CanonicalExtension)
	default:
		return "application/octet-stream"
	}
}

func officeMIME(subtype string) string {
	switch subtype {
	case "doc":
		return "application/msword"
	case "ppt":
		return "application/vnd.ms-powerpoint"
	case "xls":
		return "application/vnd.ms-excel"
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	default:
		return "application/zip"
	}
}

func openDocumentMIME(subtype string) string {
	switch subtype {
	case "odt":
		return "application/vnd.oasis.opendocument.text"
	case "ods":
		return "application/vnd.oasis.opendocument.spreadsheet"
	case "odp":
		return "application/vnd.oasis.opendocument.presentation"
	default:
		return "application/vnd.oasis.opendocument"
	}
}

func mediaMIME(ext string) string {
	switch strings.ToLower(ext) {
	case "mp3":
		return "audio/mpeg"
	case "wav":
		return "audio/wav"
	case "flac":
		return "audio/flac"
	case "m4a":
		return "audio/mp4"
	case "mp4":
		return "video/mp4"
	case "avi":
		return "video/x-msvideo"
	case "mov":
		return "video/quicktime"
	case "mkv":
		return "video/x-matroska"
	default:
		return "application/octet-stream"
	}
}

func detectHTTPMIME(ext string) string {
	switch strings.ToLower(ext) {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif", "webp", "tiff", "avif":
		return "image/" + ext
	}
	return "application/octet-stream"
}

func extensionForMIME(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "application/pdf":
		return ".pdf"
	case "text/plain":
		return ".txt"
	default:
		return ""
	}
}

func dotExt(ext string) string {
	ext = strings.TrimSpace(ext)
	if ext == "" {
		return ""
	}
	if strings.HasPrefix(ext, ".") {
		return strings.ToLower(ext)
	}
	return "." + strings.ToLower(ext)
}

func formatName(d filetype.Detection) string {
	if d.Subtype != "" {
		return d.Type + "/" + d.Subtype
	}
	return d.Type
}

func nativeConfidence(d filetype.Detection) float64 {
	if d.Type == "unknown" {
		return 0
	}
	if d.Basis == "partial-signature" {
		return 0.45
	}
	if d.Basis == "extension" {
		return 0.2
	}
	if d.CanonicalExtension != "" {
		return 0.8
	}
	return 0.55
}

func imageEvidence(path string) *evidence.ImageEvidence {
	f, err := source.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(io.LimitReader(f, 2<<20))
	// Other packages can register more decoders. Saved plans must not depend
	// on which of them happen to be linked in.
	if err != nil || format != "jpeg" && format != "png" && format != "gif" {
		return nil
	}
	return &evidence.ImageEvidence{
		Width:  cfg.Width,
		Height: cfg.Height,
		Tags: map[string]string{
			"format": format,
		},
	}
}

func imageExtFromFormat(format string) string {
	switch strings.ToLower(format) {
	case "jpeg":
		return ".jpg"
	case "png", "gif":
		return "." + strings.ToLower(format)
	default:
		return ""
	}
}

func imageMIMEFromFormat(format string) string {
	switch strings.ToLower(format) {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif", "webp", "tiff", "avif":
		return "image/" + format
	default:
		return ""
	}
}

func isTextLike(detectedType string) bool {
	switch detectedType {
	case "text", "markdown", "csv", "json", "html", "xml", "email", "yaml":
		return true
	default:
		return false
	}
}

func signalForDetection(detection filetype.Detection, preview string) string {
	switch detection.Type {
	case "csv":
		return csvSignal(preview)
	case "json":
		return jsonSignal(preview)
	case "markdown":
		return markdownSignal(preview)
	case "html":
		return htmlSignal(preview)
	case "xml":
		return xmlSignal(preview)
	case "email":
		return emailSignal(preview)
	default:
		return firstMeaningfulLine(preview)
	}
}

func csvSignal(preview string) string {
	reader := csv.NewReader(strings.NewReader(preview))
	reader.FieldsPerRecord = -1
	record, err := reader.Read()
	if err != nil {
		return firstMeaningfulLine(preview)
	}
	fields := make([]string, 0, len(record))
	for _, field := range record {
		field = strings.TrimSpace(field)
		if field != "" {
			fields = append(fields, field)
		}
	}
	return strings.Join(fields, " ")
}

func jsonSignal(preview string) string {
	var value any
	if err := json.Unmarshal([]byte(preview), &value); err != nil {
		return firstMeaningfulLine(preview)
	}
	keys := map[string]struct{}{}
	collectJSONKeys(value, keys)
	if len(keys) == 0 {
		return firstMeaningfulLine(preview)
	}
	sorted := make([]string, 0, len(keys))
	for key := range keys {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	if len(sorted) > 10 {
		sorted = sorted[:10]
	}
	return strings.Join(sorted, " ")
}

func collectJSONKeys(value any, keys map[string]struct{}) {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			keys[key] = struct{}{}
			collectJSONKeys(child, keys)
		}
	case []any:
		for _, child := range v {
			collectJSONKeys(child, keys)
		}
	}
}

func markdownSignal(preview string) string {
	for _, line := range strings.Split(preview, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			return strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
	}
	return firstMeaningfulLine(preview)
}

var (
	htmlTitlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	xmlTitlePattern  = regexp.MustCompile(`(?is)<(?:[^:>]+:)?title[^>]*>(.*?)</(?:[^:>]+:)?title>`)
	tagPattern       = regexp.MustCompile(`(?is)<[^>]+>`)
)

func htmlSignal(preview string) string {
	if match := htmlTitlePattern.FindStringSubmatch(preview); len(match) > 1 {
		return cleanMarkupText(match[1])
	}
	return firstMeaningfulLine(tagPattern.ReplaceAllString(preview, " "))
}

func xmlSignal(preview string) string {
	if match := xmlTitlePattern.FindStringSubmatch(preview); len(match) > 1 {
		return cleanMarkupText(match[1])
	}
	return firstMeaningfulLine(tagPattern.ReplaceAllString(preview, " "))
}

func emailSignal(preview string) string {
	for _, line := range strings.Split(preview, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "subject") {
			return strings.TrimSpace(value)
		}
	}
	return firstMeaningfulLine(preview)
}

func cleanMarkupText(value string) string {
	value = tagPattern.ReplaceAllString(value, " ")
	return strings.Join(strings.Fields(value), " ")
}

func firstMeaningfulLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			return line
		}
	}
	if len(text) > 160 {
		return strings.TrimSpace(text[:160])
	}
	return strings.TrimSpace(text)
}

func DetectContentType(data []byte) string {
	return http.DetectContentType(data)
}
