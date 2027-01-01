package filetype

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

const sampleSize = 8192

type Detection struct {
	BudgetExceeded     bool
	Type               string
	Subtype            string
	Extension          string
	CanonicalExtension string
	Encoding           string
	Basis              string
	Warning            string
	// Inside is a readable file at the end of one that isn't, if there is one.
	Inside *Detection
}

func Detect(path string) Detection { return detect(path, false) }

// DetectRecovered records the original suffix but never uses it to choose
// between conflicting document parsers.
func DetectRecovered(path string) Detection { return detect(path, true) }

func detect(path string, recovery bool) Detection {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	detection := Detection{
		Type:      "unknown",
		Extension: ext,
	}

	f, err := source.Open(path)
	if err != nil {
		detection.Warning = err.Error()
		return detection
	}
	defer f.Close()

	buf := make([]byte, sampleSize+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		detection.Warning = err.Error()
		return detection
	}
	sample := buf[:min(n, sampleSize)]
	detection.Basis = "signature"
	kind, sub := signature(sample)
	if kind != "" {
		detection.Type, detection.Subtype, detection.CanonicalExtension = kind, sub, sub
		return detection
	}

	switch {
	case validPDFHeader(sample):
		detection.Type = "pdf"
		detection.CanonicalExtension = "pdf"
	case isImageSignature(sample), bytes.HasPrefix(sample, []byte("%PDF")), bytes.HasPrefix(sample, []byte("ID3")), bytes.HasPrefix(sample, []byte("fLaC")), bytes.HasPrefix(sample, []byte("RIFF")) && len(sample) < 12:
		detection.Warning = "incomplete signature"
		return detection
	case bytes.HasPrefix(sample, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")):
		sub, damaged := legacySubtype(f)
		detection.Type, detection.Subtype = "ole", sub
		if damaged {
			detection.Warning = "incomplete compound directory"
			detection.Basis = "partial-signature"
		}
		if detection.Subtype != "" {
			detection.Type = "office"
		}
		detection.CanonicalExtension = detection.Subtype
		return detection
	case bytes.HasPrefix(sample, []byte("PK\x03\x04")), bytes.HasPrefix(sample, []byte("PK\x05\x06")):
		if st, e := f.Stat(); e != nil || st.Size() > 128<<20 {
			detection.Type, detection.Subtype, detection.CanonicalExtension = "archive", "zip", "zip"
			detection.BudgetExceeded = true
			detection.Warning = "ZIP container exceeds identification budget"
			return detection
		}
		detection.Type, detection.Subtype = detectZipContainer(path)
		if detection.Type == "unknown" {
			detection.Warning = "damaged or incomplete ZIP"
			return detection
		}
		if borrowedDirectory(f) {
			detection.CanonicalExtension = canonicalExtension(detection.Type, detection.Subtype, "")
			inside := detection
			return Detection{Type: "unknown", Extension: ext, Basis: "signature", Warning: InnerDirectory, Inside: &inside}
		}

	case isTarSignature(sample):
		detection.Type, detection.Subtype = "archive", "tar"
	case isGzipSignature(sample):
		detection.Type, detection.Subtype = detectGzipContainer(path)
	default:
		detection.Basis = "content"
		decoded, enc := Decode(sample, n > sampleSize)
		detection.Encoding = enc
		hint := ext
		if recovery {
			hint = ""
		}
		detection.Type, detection.Subtype = detectTextLike(decoded, hint)
		prefix := bytes.TrimSpace(decoded)
		if n > sampleSize && enc != "" && len(prefix) > 0 && (prefix[0] == '{' || prefix[0] == '[') && detection.Type != "rtf" {
			if data, err := io.ReadAll(io.LimitReader(f, 1<<20)); err == nil {
				full, _ := Decode(append(buf[:n], data...), false)
				if json.Valid(full) && detection.Type != "notebook" {
					detection.Type, detection.Subtype = "json", ""
				}
			}
		}
		if detection.Type == "unknown" {
			detection.Basis = "unrecognized"
		} else if enc == "" || len(decoded) == 0 || detection.Type == "notebook" || detection.Type == "yaml" && !looksYAML(string(decoded)) {
			detection.Basis = "extension"
		}
	}

	if detection.Type == "unknown" && len(sample) > 0 {
		detection.Warning = "unrecognized content"
	}
	if detection.CanonicalExtension == "" {
		hint := ext
		if recovery {
			hint = ""
		}
		detection.CanonicalExtension = canonicalExtension(detection.Type, detection.Subtype, hint)
	}

	return detection
}

func detectZipContainer(path string) (string, string) {
	zr, err := source.OpenZip(path)
	if err != nil {
		return "unknown", ""
	}
	defer zr.Close()

	kind, sub := "", ""
	markers := 0
	if len(zr.File) > 4096 {
		return "archive", "zip"
	}
	for _, file := range zr.File {
		var k, v string
		switch strings.ToLower(file.Name) {
		case "mimetype":
			if file.UncompressedSize64 > 256 || file.CompressedSize64 > 4096 {
				return "archive", "zip"
			}
			m := readZipEntry([]*zip.File{file}, file.Name)
			if m == "application/epub+zip" {
				k = "epub"
			} else if v = openDocumentSubtype(m); v != "" {
				k = "opendocument"
			}
		case "meta-inf/container.xml":
			if len(zr.File) > 1 {
				k = "epub"
			}
		case "word/document.xml":
			k, v = "office", "docx"
		case "xl/workbook.xml":
			k, v = "office", "xlsx"
		case "ppt/presentation.xml", "ppt/slides/slide1.xml":
			k, v = "office", "pptx"
		}
		if k != "" {
			markers++
			if markers > 16 {
				return "archive", "zip"
			}
			if kind != "" && (kind != k || sub != v) {
				return "archive", "zip"
			}
			kind, sub = k, v
		}
	}
	if kind != "" {
		return kind, sub
	}
	return "archive", "zip"
}

func detectGzipContainer(path string) (string, string) {
	f, err := source.Open(path)
	if err != nil {
		return "unknown", ""
	}
	defer f.Close()
	gr, err := gzip.NewReader(io.LimitReader(f, 64<<10))
	if err != nil {
		return "unknown", ""
	}
	defer gr.Close()
	header := make([]byte, 512)
	n, _ := io.ReadFull(gr, header)
	if n >= 265 && isTarSignature(header[:n]) {
		return "archive", "tar.gz"
	}
	return "unknown", ""
}

func detectTextLike(sample []byte, ext string) (string, string) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(sample, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		if isTextExtension(ext) {
			return "text", ""
		}
		return "unknown", ""
	}
	if !utf8.Valid(trimmed) || mostlyBinary(trimmed) {
		if ext == "mp3" || ext == "mp4" {
			return "media", ""
		}
		return "unknown", ""
	}

	lower := strings.ToLower(string(trimmed))

	switch {
	case looksEmail(lower):
		return "email", ""
	case (ext == "ipynb" || bytes.Contains(trimmed, []byte(`"nbformat"`))) && bytes.Contains(trimmed, []byte(`"cells"`)):
		return "notebook", "ipynb"
	case looksRTF(lower):
		return "rtf", ""
	case json.Valid(trimmed):
		return "json", ""
	case looksHTML(lower):
		return "html", ""
	case looksXML(lower):
		return "xml", xmlSubtype(lower)
	case looksMarkdown(lower):
		return "markdown", ""
	case looksCSV(string(trimmed)):
		return "csv", ""
	case looksYAML(string(trimmed)) || ext == "yaml" || ext == "yml":
		return "yaml", ""
	default:
		return "text", ""
	}
}

func looksEmail(s string) bool {
	s = "\n" + s
	return strings.Contains(s, "\nsubject:") &&
		(strings.Contains(s, "\nfrom:") || strings.Contains(s, "\nto:"))
}

func looksRTF(s string) bool {
	return strings.HasPrefix(s, "{\\rtf")
}

func isTextExtension(ext string) bool {
	switch ext {
	case "txt", "log", "cfg", "ini":
		return true
	}
	return false
}

func mostlyBinary(sample []byte) bool {
	if len(sample) == 0 {
		return false
	}

	control := 0
	for _, b := range sample {
		if b == 0 {
			return true
		}
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			control++
		}
	}

	return float64(control)/float64(len(sample)) > 0.05
}

func looksHTML(s string) bool {
	return strings.HasPrefix(s, "<!doctype html") ||
		strings.HasPrefix(s, "<html") ||
		strings.Contains(s, "<html") ||
		strings.Contains(s, "<head") ||
		strings.Contains(s, "<body")
}

func looksXML(s string) bool {
	return strings.HasPrefix(s, "<?xml") ||
		strings.HasPrefix(s, "<score-partwise") ||
		strings.HasPrefix(s, "<score-timewise") ||
		strings.HasPrefix(s, "<") && strings.Contains(s, ">") && strings.Contains(s, "</")
}

func xmlSubtype(s string) string {
	if strings.Contains(s, "<score-partwise") || strings.Contains(s, "<score-timewise") {
		return "musicxml"
	}
	return ""
}

func looksMarkdown(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		return strings.HasPrefix(line, "# ") ||
			strings.HasPrefix(line, "## ") ||
			strings.HasPrefix(line, "---")
	}
	return false
}

func looksYAML(s string) bool {
	lines := 0
	keyValueLines := 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || line == "---" || line == "..." {
			continue
		}
		lines++
		key, _, ok := strings.Cut(strings.TrimPrefix(line, "- "), ":")
		if ok && key != "" && !strings.ContainsAny(key, "{}[]<>") {
			keyValueLines++
		}
		if lines >= 4 {
			break
		}
	}
	return keyValueLines >= 2
}

func looksCSV(s string) bool {
	reader := csv.NewReader(strings.NewReader(s))
	reader.FieldsPerRecord = 0

	records := 0
	for records < 3 {
		fields, err := reader.Read()
		if err != nil {
			break
		}
		if len(fields) < 2 {
			return false
		}
		records++
	}

	return records >= 2
}

func isImageSignature(sample []byte) bool {
	return bytes.HasPrefix(sample, []byte{0xFF, 0xD8, 0xFF}) ||
		bytes.HasPrefix(sample, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) ||
		bytes.HasPrefix(sample, []byte("GIF87a")) ||
		bytes.HasPrefix(sample, []byte("GIF89a"))
}

func isTarSignature(sample []byte) bool {
	return len(sample) >= 265 && string(sample[257:262]) == "ustar"
}

func isGzipSignature(sample []byte) bool {
	return bytes.HasPrefix(sample, []byte{0x1f, 0x8b})
}

func readZipEntry(files []*zip.File, name string) string {
	for _, file := range files {
		if file.Name != name {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, 256))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	return ""
}

func openDocumentSubtype(mimetype string) string {
	switch strings.TrimSpace(mimetype) {
	case "application/vnd.oasis.opendocument.text":
		return "odt"
	case "application/vnd.oasis.opendocument.spreadsheet":
		return "ods"
	case "application/vnd.oasis.opendocument.presentation":
		return "odp"
	default:
		return ""
	}
}

func canonicalExtension(detectedType, subtype, originalExt string) string {
	switch detectedType {
	case "pdf":
		return "pdf"
	case "json":
		return "json"
	case "yaml":
		if originalExt == "yml" {
			return "yml"
		}
		return "yaml"
	case "csv":
		return "csv"
	case "html":
		return "html"
	case "xml":
		if subtype == "musicxml" {
			return "musicxml"
		}
		return "xml"
	case "markdown":
		return "md"
	case "office":
		return subtype
	case "email":
		return "eml"
	case "notebook":
		return "ipynb"
	case "rtf":
		return "rtf"
	case "epub":
		return "epub"
	case "opendocument":
		return subtype
	case "archive":
		if subtype == "tar.gz" {
			if originalExt == "tgz" {
				return "tgz"
			}
			return "tar.gz"
		}
		if subtype != "" {
			return subtype
		}
		return originalExt
	case "image":
		if originalExt == "jpg" || originalExt == "jpeg" || originalExt == "png" || originalExt == "gif" {
			return originalExt
		}
		return "img"
	case "media":
		return originalExt
	case "text":
		if originalExt == "log" || originalExt == "cfg" || originalExt == "ini" || originalExt == "txt" {
			return originalExt
		}
		return "txt"
	default:
		return ""
	}
}
