package extractors

import (
	"context"
	"encoding/xml"
	"io"
	"path/filepath"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/source"
)

type openDocumentExtractor struct{}

func (openDocumentExtractor) CanHandle(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".odt", ".ods", ".odp":
		return true
	default:
		return false
	}
}

func (openDocumentExtractor) CanHandleType(detectedType string) bool {
	return detectedType == "opendocument"
}

func (openDocumentExtractor) Extract(path string) (string, error) {
	info, err := openDocumentExtractor{}.ExtractInfo(path)
	if err != nil {
		return "", err
	}
	return info.RawContent, nil
}

// ExtractInfo reads a document with the rules that also read what is left of a
// damaged one.
func (openDocumentExtractor) ExtractInfo(path string) (ExtractedFileInfo, error) {
	zr, err := source.OpenZip(path)
	if err != nil {
		return ExtractedFileInfo{}, err
	}
	defer zr.Close()
	z := &zipParts{files: zr.File}
	found, broken := salvage.Contents(context.Background(), zr.File, salvage.ForContents)
	subtype := found.Format
	if subtype != "odt" && subtype != "ods" && subtype != "odp" {
		subtype = openDocumentExtension(path)
	}

	var body strings.Builder
	for _, t := range found.Text {
		if t.Role != evidence.RoleTitle {
			body.WriteString(t.Text + "\n")
		}
	}
	info := NewExtractedFileInfo(path, "opendocument", strings.TrimSpace(body.String()))
	info.SuggestedExtension = subtype
	info.Metadata["detected_subtype"] = subtype
	if broken != nil {
		z.corrupt = "text"
	}
	if len(found.Limits) > 0 {
		z.limit = strings.Join(found.Limits, "; ")
	}

	meta := openDocumentMetadata(z.read("meta.xml"))
	z.report(&info)
	if meta.title != "" {
		info.Metadata["title"] = meta.title
		info.TextSamples = append(info.TextSamples, TextSample{
			Source: "opendocument-title",
			Text:   meta.title,
			Score:  0.92,
		})
	}
	if meta.subject != "" {
		info.Metadata["subject"] = meta.subject
		info.TextSamples = append(info.TextSamples, TextSample{
			Source: "opendocument-subject",
			Text:   meta.subject,
			Score:  0.84,
		})
	}
	if found.Outcome == evidence.RecoveredLocked {
		info.Warnings = append(info.Warnings, "the document is encrypted")
		return info, ErrNoParser
	}

	lines, _ := salvage.Opening(subtype, found.Text)
	for _, t := range lines {
		s := TextSample{Source: "opendocument-heading", Text: t.Text, Score: 0.88}
		switch {
		case t.Role == evidence.RoleHeader:
			s.Source, s.Score = "office-headers", 0.86
		case t.Role == evidence.RoleLine:
			s.Source, s.Score = "opendocument-first-paragraph", 0.74
		case subtype == "ods":
			s.Source, s.Score = "office-sheet-name", 0.78
		}
		info.TextSamples = append(info.TextSamples, s)
	}
	if len(info.TextSamples) == 0 {
		info.Warnings = append(info.Warnings, "no opendocument metadata or headings extracted")
	}
	return info, nil
}

func openDocumentExtension(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	switch ext {
	case "odt", "ods", "odp":
		return ext
	default:
		return "odt"
	}
}

type openDocumentMeta struct {
	title   string
	subject string
}

func openDocumentMetadata(data string) openDocumentMeta {
	var meta openDocumentMeta
	if data == "" {
		return meta
	}
	decoder := xml.NewDecoder(strings.NewReader(data))
	var current string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return meta
		}
		switch t := token.(type) {
		case xml.StartElement:
			current = strings.ToLower(t.Name.Local)
		case xml.EndElement:
			current = ""
		case xml.CharData:
			text := strings.Join(strings.Fields(string(t)), " ")
			if text == "" {
				continue
			}
			switch current {
			case "title":
				if meta.title == "" {
					meta.title = text
				}
			case "subject":
				if meta.subject == "" {
					meta.subject = text
				}
			}
		}
	}
	return meta
}

func init() { Register(openDocumentExtractor{}) }
