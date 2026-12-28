package tesseract

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/ocrstats"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

type Extractor struct {
	Timeout        time.Duration
	Lang           string
	MaxTextPreview int
}

func (Extractor) Name() evidence.EvidenceSource { return evidence.SourceTesseract }

func (Extractor) Available(ctx context.Context) bool {
	return tools.Available("tesseract")
}

func (e Extractor) Extract(ctx context.Context, path string) (evidence.PartialEvidence, error) {
	lang := strings.TrimSpace(e.Lang)
	if lang == "" {
		lang = "eng"
	}
	result, err := tools.Run(ctx, e.Timeout, "tesseract", ocrstats.TesseractArgs(path, lang)...)
	if err != nil {
		return evidence.PartialEvidence{}, fmt.Errorf("tesseract failed: %w", err)
	}
	ev := Parse(path, result.Stdout, e.MaxTextPreview)
	ev.Metadata["tesseract_lang"] = lang
	return evidence.PartialEvidence{Source: evidence.SourceTesseract, Evidence: ev}, nil
}

func Parse(path string, data []byte, maxPreview int) evidence.FileEvidence {
	if maxPreview <= 0 {
		maxPreview = 2000
	}
	text, stats := ocrstats.FromTesseractOutput(data)
	ev := evidence.FileEvidence{
		Path:     path,
		Metadata: map[string]string{"ocr": "true"},
		Sources:  []evidence.EvidenceSource{evidence.SourceTesseract},
		Warnings: []string{"OCR evidence can be noisy; review suggested names carefully"},
	}
	ocrstats.AddMetadata(ev.Metadata, stats)
	ev.Warnings = append(ev.Warnings, ocrstats.ReviewWarnings(stats, "OCR")...)
	if text == "" {
		ev.Warnings = append(ev.Warnings, "tesseract returned no text")
		return ev
	}
	ev.TextPreview = ocrstats.Preview(text, maxPreview)
	if signal := ocrstats.Signal(text); signal != "" {
		ev.TextSignals = append(ev.TextSignals, signal)
	}
	return ev
}
