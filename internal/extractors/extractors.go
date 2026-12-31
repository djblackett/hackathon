package extractors

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/tika"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

type Extractor interface {
	CanHandle(path string) bool
	Extract(path string) (string, error)
}

var registered []Extractor
var tikaClient *tika.Client

func Register(e Extractor) { registered = append(registered, e) }

func ConfigureTika(baseURL string) error {
	if strings.TrimSpace(baseURL) == "" {
		tikaClient = nil
		return nil
	}
	client, err := tika.NewClient(baseURL)
	if err != nil {
		return err
	}
	tikaClient = client
	return nil
}

// Walk over dir; for each supported file call fn(path, content)
func Walk(dir string, types map[string]struct{}, fn func(string, string) error) error {
	return WalkInfo(dir, types, func(info ExtractedFileInfo) error {
		if info.Observations == nil || info.Observations.Status == "unsupported" && info.Observations.Fallback == "" {
			return nil
		}
		if s := info.Observations.Status; (s == "failed" || s == "limited") && info.Observations.Fallback == "" {
			return errors.New("local extraction failed")
		}
		return fn(info.Path, info.RawContent)
	})
}

// WalkInfo walks over dir and returns structured extraction output for each
// supported file. Existing extractors can opt into richer metadata by
// implementing InfoExtractor; otherwise the plain extracted content is wrapped.
func WalkInfo(dir string, types map[string]struct{}, fn func(ExtractedFileInfo) error) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			return nil
		}
		info := NewExtractedFileInfo(path, "unknown", "")
		if err == nil && d.Type().IsRegular() {
			info, err = Filtered(path, types)
			if info.Path != "" && shouldTryTikaFallback(info) {
				return fn(mergeTikaFallback(info))
			}
			if err == nil {
				return fn(info)
			}
		}
		info.Path = path
		info.Warnings = append(info.Warnings, "unsupported, unreadable or extraction failed")
		return fn(info)
	})
}

func ExtractInfoForPath(path string) (ExtractedFileInfo, error) {
	detection := filetype.Detect(path)
	info, err := ExtractDetected(path, detection)
	if shouldTryTikaFallback(info) {
		return mergeTikaFallback(info), nil
	}
	return info, err
}

// ExtractDetected performs local extraction only. Tika runs in the caller.
func ExtractDetected(path string, d filetype.Detection) (info ExtractedFileInfo, err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("native parser interrupted")
		}
		if info.Path == "" {
			info = NewExtractedFileInfo(path, d.Type, "")
		}
		applyDetection(&info, d)
		if err == ErrNoParser {
			info.Observations.Status = "unsupported"
			info.Observations.BodyParser = ""
		} else if errors.Is(err, ErrBudget) {
			// The file was not read, so nothing is known against it.
			info.Observations.Status, info.Observations.Truncated = "limited", true
			info.Observations.Limit = "not read: " + err.Error()
			info.Warnings = append(info.Warnings, info.Observations.Limit)
		} else if err != nil {
			info.Observations.Status = "failed"
			switch {
			case errors.Is(err, zip.ErrFormat), errors.Is(err, zip.ErrChecksum):
				info.Observations.Validation = "corrupt"
			case !info.Observations.Truncated:
				info.Observations.Validation = "parse-error"
			}
			info.Warnings = append(info.Warnings, "local extraction failed")
		}
	}()
	if d.Type == "ole" || d.Subtype == "doc" || d.Subtype == "xls" || d.Subtype == "ppt" {
		return legacyInfo(path)
	}
	// TIFF and WebP have reliable headers but the standard library
	// cannot decode them. This is a capability gap, not a parser crash.
	if d.Type == "image" && (d.Subtype == "tiff" || d.Subtype == "webp" || d.Subtype == "avif") {
		return info, ErrNoParser
	}
	if d.Type == "unknown" || d.Type == "office" && d.Subtype == "" {
		return info, ErrNoParser
	}
	if d.BudgetExceeded {
		info = NewExtractedFileInfo(path, d.Type, "")
		info.Observations = &evidence.Observations{Truncated: true}
		return info, ErrNoParser
	}
	switch d.Type {
	case "json", "yaml", "csv", "notebook", "html", "email", "xml":
		st, e := os.Stat(path)
		if e != nil {
			return info, e
		}
		if st.Size() > 2<<20 {
			return info, fmt.Errorf("structured text of more than 2 MB is %w", ErrBudget)
		}
	}
	for _, ex := range registered {
		if !extractorCanHandle(ex, path, d.Type, d.Subtype) {
			continue
		}
		if parser, ok := ex.(InfoExtractor); ok {
			return parser.ExtractInfo(path)
		}
		content, err := ex.Extract(path)
		return NewExtractedFileInfo(path, d.Type, content), err
	}
	return info, ErrNoParser
}

var ErrNoParser = errors.New("no local parser")

func Filtered(path string, types map[string]struct{}) (ExtractedFileInfo, error) {
	if err := utils.CheckPath(path); err != nil {
		return ExtractedFileInfo{}, err
	}
	d := filetype.Detect(path)
	// A reliable content signature takes precedence over a misleading suffix.
	ext := d.Extension
	if d.Basis == "signature" && d.CanonicalExtension != "" && ext != d.CanonicalExtension && !(ext == "jpeg" && d.CanonicalExtension == "jpg") {
		ext = ""
	}
	if types != nil && !allowedType(types, ext, d.Type, d.Subtype, d.CanonicalExtension) {
		return ExtractedFileInfo{Observations: &evidence.Observations{Format: d.Type, Status: "excluded"}}, ErrUnsupported
	}
	info, err := ExtractDetected(path, d)
	if err == ErrNoParser {
		return info, ErrUnsupported
	}
	return info, err
}

var ErrUnsupported = errors.New("unsupported or filtered type")

func Fallback(ctx context.Context, info ExtractedFileInfo, client *tika.Client) ExtractedFileInfo {
	if client == nil || info.Path == "" || !needsFallback(info) {
		return info
	}
	return mergeWith(ctx, info, client)
}
func needsFallback(info ExtractedFileInfo) bool {
	if info.Observations != nil && info.Observations.NeedsMore() {
		return true
	}
	if info.DetectedType != "image" && info.DetectedType != "media" && evidence.Meaningful(info.RawContent) {
		return false
	}
	for _, sample := range info.TextSamples {
		if sample.Score >= 0.8 && !strings.Contains(sample.Source, "filename") && evidence.Meaningful(sample.Text) {
			return false
		}
	}
	return true
}
func allowedType(types map[string]struct{}, values ...string) bool {
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := types[value]; ok {
			return true
		}
	}
	return false
}

func extractorCanHandle(ex Extractor, path, detectedType, detectedSubtype string) bool {
	if typed, ok := ex.(TypeExtractor); ok {
		return typed.CanHandleType(detectedType) || typed.CanHandleType(detectedSubtype)
	}
	return ex.CanHandle(path)
}

func applyDetection(info *ExtractedFileInfo, detection filetype.Detection) {
	if info.Observations == nil {
		info.Observations = &evidence.Observations{}
	}
	obs := info.Observations
	obs.Format, obs.Subtype, obs.Basis, obs.Encoding = detection.Type, detection.Subtype, detection.Basis, detection.Encoding
	obs.Warning = detection.Warning
	if obs.Status != "unsupported" {
		obs.BodyParser = "native-" + detection.Type
	}
	if detection.Type == "ole" || detection.Subtype == "doc" || detection.Subtype == "ppt" || detection.Subtype == "xls" {
		obs.BodyParser = "unavailable"
	}
	if detection.Basis == "partial-signature" {
		obs.Validation = "incomplete"
	}
	if obs.Validation == "" {
		obs.Validation = "unchecked"
	}
	if detection.Type == "pdf" || detection.Type == "office" || detection.Type == "opendocument" || detection.Type == "ole" {
		obs.Properties = map[string]string{}
		for key, value := range info.Metadata {
			if key == "detected_subtype" {
				continue
			}
			if len(obs.Properties) >= 32 {
				obs.Truncated = true
				break
			}
			if len(value) > 512 {
				obs.Truncated = true
			}
			obs.Properties[key] = evidence.Clip(value, 512)
		}
	}

	if obs.Status == "" {
		obs.Status = "weak"
		if evidence.Meaningful(info.RawContent) && info.DetectedType != "image" && info.DetectedType != "media" && info.DetectedType != "archive" {
			obs.Status = "text"
		}
	}
	if detection.Basis == "signature" && detection.CanonicalExtension != "" {
		info.SuggestedExtension = detection.CanonicalExtension
	}
	info.DetectedType = detection.Type
	if info.Extension == "" {
		info.Extension = detection.Extension
	}
	if info.SuggestedExtension == "" || info.SuggestedExtension == info.Extension {
		info.SuggestedExtension = detection.CanonicalExtension
	}
	if info.Metadata == nil {
		info.Metadata = map[string]string{}
	}
	if detection.Subtype != "" {
		info.Metadata["detected_subtype"] = detection.Subtype
	}
	if detection.Warning != "" {
		info.Warnings = append(info.Warnings, detection.Warning)
	}
}

func shouldTryTikaFallback(info ExtractedFileInfo) bool {
	return tikaClient != nil && needsFallback(info)
}

func mergeTikaFallback(info ExtractedFileInfo) ExtractedFileInfo {
	if tikaClient == nil {
		return info
	}

	return mergeWith(context.Background(), info, tikaClient)
}
func mergeWith(ctx context.Context, info ExtractedFileInfo, client *tika.Client) ExtractedFileInfo {
	extracted, err := client.ExtractFile(ctx, info.Path)
	if err != nil {
		info.Warnings = append(info.Warnings, "tika extraction failed")
		return info
	}
	info.Warnings = append(info.Warnings, extracted.Warnings...)
	if info.Observations != nil {
		info.Observations.Fallback = "tika"
	}

	text := strings.TrimSpace(extracted.Text)
	if !evidence.Meaningful(info.RawContent) && evidence.Meaningful(text) {
		info.RawContent = text
	}
	for key, value := range extracted.Metadata {
		switch strings.ToLower(key) {
		case "title", "dc:title", "pdf:docinfo:title", "subject", "dc:subject", "description", "dc:description", "content-type", "dc:format":
		default:
			continue
		}
		if strings.TrimSpace(value) == "" {
			continue
		}
		info.Metadata["tika:"+key] = evidence.Clip(value, 1024)
	}
	appendTikaMetadataSample := func(keys []string, source string, score float64) {
		for _, key := range keys {
			if value := firstMetadataValue(extracted.Metadata, key); value != "" {
				info.TextSamples = append(info.TextSamples, TextSample{Source: source, Text: value, Score: score})
				return
			}
		}
	}

	appendTikaMetadataSample([]string{"title", "dc:title", "pdf:docinfo:title"}, "tika-title", 0.86)
	appendTikaMetadataSample([]string{"subject", "dc:subject", "description", "dc:description"}, "tika-subject", 0.78)
	appendTikaMetadataSample([]string{"creator", "dc:creator", "author", "meta:author"}, "tika-author", 0.62)

	if evidence.Meaningful(text) {
		if first := firstMeaningfulLine(text); first != "" {
			info.TextSamples = append(info.TextSamples, TextSample{
				Source: "tika-first-text",
				Text:   first,
				Score:  0.62,
			})
		}
	}
	if len(info.TextSamples) == 0 {
		info.Warnings = append(info.Warnings, "tika returned no text or metadata")
	}
	return info
}

func firstMetadataValue(metadata map[string]string, keys ...string) string {
	for _, want := range keys {
		for key, value := range metadata {
			if strings.EqualFold(key, want) && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func firstMeaningfulLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			return line
		}
	}
	return ""
}
