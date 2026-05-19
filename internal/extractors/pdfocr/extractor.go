package pdfocr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/ocrstats"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

type Extractor struct {
	Timeout        time.Duration
	Lang           string
	Pages          int
	MaxTextPreview int
}

func (Extractor) Name() evidence.EvidenceSource { return evidence.SourcePDFOCR }

func (Extractor) Available(ctx context.Context) bool {
	return tools.Available("pdftoppm") && tools.Available("tesseract")
}

func (e Extractor) Extract(ctx context.Context, path string) (evidence.PartialEvidence, error) {
	pages := e.Pages
	if pages <= 0 {
		pages = 2
	}
	lang := strings.TrimSpace(e.Lang)
	if lang == "" {
		lang = "eng"
	}
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}

	tmpDir, err := os.MkdirTemp("", "recovername-pdf-ocr-*")
	if err != nil {
		return evidence.PartialEvidence{}, err
	}
	defer os.RemoveAll(tmpDir)

	prefix := filepath.Join(tmpDir, "page")
	result, err := tools.Run(ctx, timeout, "pdftoppm", "-f", "1", "-l", strconv.Itoa(pages), "-png", path, prefix)
	if err != nil {
		message := strings.TrimSpace(string(result.Stderr))
		if message == "" {
			message = err.Error()
		}
		return evidence.PartialEvidence{}, fmt.Errorf("pdftoppm failed: %s", message)
	}

	images, err := filepath.Glob(prefix + "-*.png")
	if err != nil {
		return evidence.PartialEvidence{}, err
	}
	sort.Strings(images)
	if len(images) == 0 {
		return evidence.PartialEvidence{}, fmt.Errorf("pdftoppm produced no page images")
	}

	var pageTexts []string
	nonEmptyPages := 0
	confidenceTotal := 0.0
	confidenceSamples := 0
	for _, image := range images {
		result, err := tools.Run(ctx, timeout, "tesseract", image, "stdout", "-l", lang, "tsv")
		if err != nil {
			message := strings.TrimSpace(string(result.Stderr))
			if message == "" {
				message = err.Error()
			}
			return evidence.PartialEvidence{}, fmt.Errorf("tesseract failed: %s", message)
		}
		text, stats := ocrstats.FromTesseractOutput(result.Stdout)
		if text != "" {
			nonEmptyPages++
			pageTexts = append(pageTexts, text)
		}
		if stats.ConfidenceSamples > 0 {
			confidenceTotal += stats.AvgConfidence * float64(stats.ConfidenceSamples)
			confidenceSamples += stats.ConfidenceSamples
		}
	}

	fullText := strings.Join(pageTexts, " ")
	ev := Parse(path, fullText, len(images), nonEmptyPages, lang, e.MaxTextPreview)
	if confidenceSamples > 0 {
		stats := ocrstats.AnalyzeWithConfidence(fullText, confidenceTotal, confidenceSamples)
		ocrstats.AddMetadata(ev.Metadata, stats)
		ev.Warnings = append(ev.Warnings, ocrstats.ReviewWarnings(stats, "PDF OCR")...)
	}
	return evidence.PartialEvidence{Source: evidence.SourcePDFOCR, Evidence: ev}, nil
}

func Parse(path, text string, pages int, nonEmptyPages int, lang string, maxPreview int) evidence.FileEvidence {
	if maxPreview <= 0 {
		maxPreview = 2000
	}
	stats := ocrstats.Analyze(text)
	text = strings.Join(strings.Fields(text), " ")
	ev := evidence.FileEvidence{
		Path: path,
		Metadata: map[string]string{
			"ocr":                     "true",
			"ocr_source":              "pdf",
			"pdf_ocr_pages":           strconv.Itoa(pages),
			"pdf_ocr_non_empty_pages": strconv.Itoa(nonEmptyPages),
			"tesseract_lang":          lang,
		},
		Sources:  []evidence.EvidenceSource{evidence.SourcePDFOCR},
		Warnings: []string{"PDF OCR evidence can be noisy; review suggested names carefully"},
	}
	ocrstats.AddMetadata(ev.Metadata, stats)
	ev.Warnings = append(ev.Warnings, ocrstats.ReviewWarnings(stats, "PDF OCR")...)
	if text == "" {
		ev.Warnings = append(ev.Warnings, "PDF OCR returned no text")
		return ev
	}
	ev.TextPreview = trimText(text, maxPreview)
	if signal := firstSignal(text); signal != "" {
		ev.TextSignals = append(ev.TextSignals, signal)
	}
	return ev
}

func firstSignal(text string) string {
	if len(text) <= 240 {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(text[:240])
}

func trimText(text string, max int) string {
	if max <= 0 || len(text) <= max {
		return text
	}
	trimmed := strings.TrimSpace(text[:max])
	if idx := strings.LastIndex(trimmed, " "); idx > 0 {
		return strings.TrimSpace(trimmed[:idx])
	}
	return trimmed
}
