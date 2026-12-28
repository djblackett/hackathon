package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/exiftool"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/ffprobe"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/jhove"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/native"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/pdfocr"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/siegfried"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/tesseract"
	"github.com/djblackett/bootdev-hackathon/internal/extractors/tikaextractor"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
	"github.com/djblackett/bootdev-hackathon/internal/privacy"
	"github.com/djblackett/bootdev-hackathon/internal/tika"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/walk"
)

type NativeRequest struct {
	Path  string
	Limit int
}

func Scan(ctx context.Context, cfg ScanConfig) (plan.Plan, error) {
	start := time.Now()
	if cfg.Root == "" {
		return plan.Plan{}, fmt.Errorf("scan root is required")
	}
	if err := utils.CheckPath(cfg.Root); err != nil {
		return plan.Plan{}, err
	}
	if cfg.OutPath == "" {
		cfg.OutPath = "rename-plan.json"
	}
	if cfg.TikaTimeout <= 0 {
		cfg.TikaTimeout = 30 * time.Second
	}
	if cfg.ExifToolTimeout <= 0 {
		cfg.ExifToolTimeout = 15 * time.Second
	}
	if cfg.FFProbeTimeout <= 0 {
		cfg.FFProbeTimeout = 15 * time.Second
	}
	if cfg.JHOVETimeout <= 0 {
		cfg.JHOVETimeout = 30 * time.Second
	}
	if cfg.OCRTimeout <= 0 {
		cfg.OCRTimeout = 60 * time.Second
	}
	if cfg.PDFOCRTimeout <= 0 {
		cfg.PDFOCRTimeout = 90 * time.Second
	}
	if cfg.PDFOCRPages <= 0 {
		cfg.PDFOCRPages = 2
	}
	if strings.TrimSpace(cfg.OCRLang) == "" {
		cfg.OCRLang = "eng"
	}
	if cfg.SiegfriedTimeout <= 0 {
		cfg.SiegfriedTimeout = 10 * time.Second
	}
	if cfg.MaxTextPreview <= 0 {
		cfg.MaxTextPreview = 2000
	}

	paths, err := walk.Files(cfg.Root)
	if err != nil {
		return plan.Plan{}, err
	}

	parser := tools.Parser{Flag: "--internal-native"}
	defer parser.Close()
	nativeExtractor := native.Extractor{MaxTextPreview: cfg.MaxTextPreview}
	exifToolExtractor := exiftool.Extractor{Timeout: cfg.ExifToolTimeout}
	exifToolUnavailable := cfg.UseExifTool && !exifToolExtractor.Available(ctx)
	ffprobeExtractor := ffprobe.Extractor{Timeout: cfg.FFProbeTimeout}
	ffprobeUnavailable := cfg.UseFFProbe && !ffprobeExtractor.Available(ctx)
	jhoveExtractor := jhove.Extractor{Timeout: cfg.JHOVETimeout}
	jhoveUnavailableWarning := ""
	if cfg.Validate && !jhoveExtractor.Available(ctx) {
		jhoveUnavailableWarning = "jhove unavailable; validation skipped"
	}
	tesseractExtractor := tesseract.Extractor{Timeout: cfg.OCRTimeout, Lang: cfg.OCRLang, MaxTextPreview: cfg.MaxTextPreview}
	tesseractUnavailable := cfg.UseOCR && !tesseractExtractor.Available(ctx)
	pdfOCRExtractor := pdfocr.Extractor{Timeout: cfg.PDFOCRTimeout, Lang: cfg.OCRLang, Pages: cfg.PDFOCRPages, MaxTextPreview: cfg.MaxTextPreview}
	pdfOCRUnavailable := cfg.UsePDFOCR && !pdfOCRExtractor.Available(ctx)
	siegfriedExtractor := siegfried.Extractor{Timeout: cfg.SiegfriedTimeout}
	siegfriedUnavailableWarning := ""
	if cfg.UseSiegfried && !siegfriedExtractor.Available(ctx) {
		siegfriedUnavailableWarning = "siegfried unavailable; extraction skipped"
	}
	if cfg.TikaURL != "" && !cfg.NoTika {
		if _, err := privacy.Endpoint(cfg.TikaURL, cfg.AllowExternal); err != nil {
			return plan.Plan{}, err
		}
	}
	var tikaExtractor *tikaextractor.Extractor
	tikaUnavailableWarning := ""
	if !cfg.NoTika && (cfg.TikaURL != "" || cfg.TikaClient != nil) {
		client := cfg.TikaClient
		var err error
		if client == nil {
			client, err = tika.WithPolicy(cfg.TikaURL, cfg.AllowExternal, cfg.TikaTimeout)
		}
		if err != nil {
			if cfg.RequireTika {
				return plan.Plan{}, err
			}
			tikaUnavailableWarning = "tika unavailable: " + err.Error()
		} else {
			tikaExtractor = &tikaextractor.Extractor{Client: client, MaxTextPreview: cfg.MaxTextPreview}
			checkCtx, cancel := context.WithTimeout(ctx, cfg.TikaTimeout)
			available := tikaExtractor.Available(checkCtx)
			cancel()
			if !available {
				if cfg.RequireTika {
					return plan.Plan{}, fmt.Errorf("tika server is not available")
				}
				tikaUnavailableWarning = "tika unavailable; extraction skipped"
				tikaExtractor = nil
			}
		}
	}

	var textReader *ocr.Reader
	if cfg.LocalOCR != nil {
		if textReader, err = cfg.LocalOCR.Open(ctx); err != nil {
			return plan.Plan{}, err
		}
		defer textReader.Close()
	}

	var model *vision.Model
	var eyes *vision.Reader
	if cfg.LocalVision != nil {
		if model, err = cfg.LocalVision.Open(ctx); err != nil {
			return plan.Plan{}, err
		}
		defer model.Close()
		eyes = model.Reader()
		defer eyes.Close()
	}

	files := make([]evidence.FileEvidence, 0, len(paths))
	sent := map[string]bool{}
	var remote string
	for _, path := range paths {
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || utils.CheckPath(path) != nil || ctx.Err() != nil {
			ev := evidence.FileEvidence{Path: path, Errors: []evidence.ToolError{{Source: evidence.SourceNativeMIME, Message: "cancelled or unsafe input"}}}
			files = append(files, ev)
			continue
		}
		ev := baseEvidence(path)
		{
			if hash, err := utils.Digest(ctx, path); err != nil {
				ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: "sha256 failed"})
				files = append(files, ev)
				continue
			} else {
				ev.SHA256 = hash
			}
		}
		if tikaUnavailableWarning != "" {
			ev.Warnings = append(ev.Warnings, tikaUnavailableWarning)
		}
		if siegfriedUnavailableWarning != "" {
			ev.Warnings = append(ev.Warnings, siegfriedUnavailableWarning)
		}
		if jhoveUnavailableWarning != "" {
			ev.Warnings = append(ev.Warnings, jhoveUnavailableWarning)
		}

		if nativeExtractor.Available(ctx) {
			var partial evidence.PartialEvidence
			var err error
			if cfg.IsolateNative {
				err = parser.Call(ctx, 30*time.Second, NativeRequest{path, cfg.MaxTextPreview}, &partial)
			} else {
				partial, err = nativeExtractor.Extract(ctx, path)
			}
			if err != nil {
				ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: "analysis failed or timed out"})
			} else {
				ev = evidence.Merge(ev, partial)
			}
		}

		if ctx.Err() != nil {
			files = append(files, ev)
			continue
		}
		if cfg.UseSiegfried && siegfriedUnavailableWarning == "" {
			extractCtx, cancel := context.WithTimeout(ctx, cfg.SiegfriedTimeout)
			partial, err := siegfriedExtractor.Extract(extractCtx, path)
			cancel()
			if err != nil {
				ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceSiegfried, Message: "analysis failed or timed out"})
			} else {
				ev = evidence.Merge(ev, partial)
			}
		}

		if cfg.UseExifTool && shouldRunExifTool(ev) {
			if exifToolUnavailable {
				ev.Warnings = append(ev.Warnings, "exiftool unavailable; extraction skipped")
			} else {
				extractCtx, cancel := context.WithTimeout(ctx, cfg.ExifToolTimeout)
				partial, err := exifToolExtractor.Extract(extractCtx, path)
				cancel()
				if err != nil {
					ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceExifTool, Message: "analysis failed or timed out"})
				} else {
					ev = evidence.Merge(ev, partial)
				}
			}
		}

		if cfg.UseFFProbe && shouldRunFFProbe(ev) {
			if ffprobeUnavailable {
				ev.Warnings = append(ev.Warnings, "ffprobe unavailable; extraction skipped")
			} else {
				extractCtx, cancel := context.WithTimeout(ctx, cfg.FFProbeTimeout)
				partial, err := ffprobeExtractor.Extract(extractCtx, path)
				cancel()
				if err != nil {
					ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceFFProbe, Message: "analysis failed or timed out"})
				} else {
					ev = evidence.Merge(ev, partial)
				}
			}
		}

		if cfg.UseOCR && shouldRunOCR(ev) {
			if tesseractUnavailable {
				ev.Warnings = append(ev.Warnings, "tesseract unavailable; OCR skipped")
			} else {
				extractCtx, cancel := context.WithTimeout(ctx, cfg.OCRTimeout)
				partial, err := tesseractExtractor.Extract(extractCtx, path)
				cancel()
				if err != nil {
					ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceTesseract, Message: "analysis failed or timed out"})
				} else {
					ev = evidence.Merge(ev, partial)
				}
			}
		}

		if tikaExtractor != nil && (cfg.RequireTika || needsDocumentFallback(ev)) {
			extractCtx, cancel := context.WithTimeout(ctx, cfg.TikaTimeout)
			extractCtx = privacy.Audit(extractCtx, func(service string) { sent[path] = true; remote = service })
			partial, err := tikaExtractor.Extract(extractCtx, path)
			cancel()
			if err != nil {
				ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceTika, Message: "analysis failed or timed out"})
			} else {
				ev = evidence.Merge(ev, partial)
			}
		}

		if cfg.UsePDFOCR && shouldRunPDFOCR(ev) {
			if pdfOCRUnavailable {
				ev.Warnings = append(ev.Warnings, "pdftoppm or tesseract unavailable; PDF OCR skipped")
			} else if !weakPDFText(ev) {
				ev.Warnings = append(ev.Warnings, "PDF OCR skipped because native/Tika text evidence was already available")
			} else {
				extractCtx, cancel := context.WithTimeout(ctx, cfg.PDFOCRTimeout)
				partial, err := pdfOCRExtractor.Extract(extractCtx, path)
				cancel()
				if err != nil {
					ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourcePDFOCR, Message: "analysis failed or timed out"})
				} else {
					ev = evidence.Merge(ev, partial)
				}
			}
		}

		if textReader != nil && ctx.Err() == nil {
			readText(ctx, textReader, &ev)
			if ev.Reading != nil {
				ev.Reading.Regions = nil // the plan keeps the chosen facts, not the page
			}
		}

		if model != nil && ctx.Err() == nil {
			if finish := look(ctx, model, eyes, &ev, false); finish != nil {
				finish()
			}
		}

		if cfg.Validate && jhoveUnavailableWarning == "" {
			extractCtx, cancel := context.WithTimeout(ctx, cfg.JHOVETimeout)
			partial, err := jhoveExtractor.Extract(extractCtx, path)
			cancel()
			if err != nil {
				ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceJHOVE, Message: "analysis failed or timed out"})
			} else {
				ev = evidence.Merge(ev, partial)
			}
		}

		files = append(files, ev)
	}

	generatedAt := time.Now().UTC()
	if cfg.NoTimestamp {
		generatedAt = time.Time{}
	}
	p := plan.Build(cfg.Root, files, generatedAt)
	p.Privacy = "local-only"
	if cfg.AllowExternal {
		p.Privacy = "external-enabled"
	}
	p.ExternalTikaFiles = len(sent)
	p.ExternalTikaService = remote
	if !cfg.NoTimestamp {
		p.Duration = time.Since(start).Milliseconds()
	}
	for i := range p.Items {
		item := &p.Items[i]
		item.ExternalTika = sent[item.OldPath]
		item.Status = "planned"
		if item.Evidence.DetectedMIME == "" || item.Evidence.DetectedMIME == "application/octet-stream" {
			item.Status = "unsupported"
		}
		if item.Evidence.SHA256 == "" || len(item.Evidence.Errors) > 0 {
			item.Status = "failed"
		}
		if ctx.Err() != nil && item.Evidence.SHA256 == "" {
			item.Status = "cancelled"
		}
	}
	p.Outcomes = map[string]int{}
	for _, item := range p.Items {
		p.Outcomes[item.Status]++
	}
	if err := utils.CheckPath(cfg.OutPath); err != nil {
		return plan.Plan{}, err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.OutPath), 0700); err != nil && filepath.Dir(cfg.OutPath) != "." {
		return plan.Plan{}, err
	}
	if err := plan.Write(cfg.OutPath, p); err != nil {
		return plan.Plan{}, err
	}
	return p, ctx.Err()
}

func shouldRunOCR(ev evidence.FileEvidence) bool {
	mime := strings.ToLower(ev.DetectedMIME)
	ext := strings.ToLower(ev.Extension)
	if strings.HasPrefix(mime, "image/") {
		return true
	}
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".tif", ".tiff", ".heic":
		return true
	default:
		return false
	}
}

func shouldRunPDFOCR(ev evidence.FileEvidence) bool {
	mime := strings.ToLower(ev.DetectedMIME)
	ext := strings.ToLower(ev.Extension)
	return strings.Contains(mime, "pdf") || ext == ".pdf"
}

func needsDocumentFallback(ev evidence.FileEvidence) bool {
	if ev.Observations == nil {
		return true
	}
	if ev.Observations.Format == "image" || ev.Observations.Format == "media" {
		if ev.Observations.Format == "image" && ev.Image != nil && len(ev.Image.Tags) <= 1 {
			return true
		}
		return len(ev.TextSignals) == 0 && ev.Image == nil && ev.Media == nil
	}
	if ev.Observations.NeedsMore() {
		return true
	}
	if ev.Observations.Format != "pdf" {
		for _, field := range []string{"title", "dc:title", "office:title"} {
			if evidence.Meaningful(ev.Metadata[field]) {
				return false
			}
		}
	}
	return !evidence.Meaningful(ev.TextPreview) && !evidence.Meaningful(strings.Join(ev.TextSignals, " "))
}

func weakPDFText(ev evidence.FileEvidence) bool {
	if evidence.Meaningful(strings.Join(ev.TextSignals, " ")) {
		return false
	}
	return !evidence.Meaningful(ev.TextPreview) || len(strings.Fields(ev.TextPreview)) < 8
}

func shouldRunFFProbe(ev evidence.FileEvidence) bool {
	mime := strings.ToLower(ev.DetectedMIME)
	ext := strings.ToLower(ev.Extension)
	if strings.HasPrefix(mime, "audio/") || strings.HasPrefix(mime, "video/") {
		return true
	}
	// A suffix may select an explicitly enabled probe without becoming
	// affirmative format evidence.
	if ext == "" && ev.Observations != nil && ev.Observations.Format == "unknown" {
		ext = strings.ToLower(ev.Metadata["original_extension"])
	}
	switch ext {
	case ".mp3", ".m4a", ".wav", ".flac", ".mp4", ".mov", ".mkv", ".avi":
		return true
	default:
		return false
	}
}

func baseEvidence(path string) evidence.FileEvidence {
	ev := evidence.FileEvidence{
		Path:     path,
		Metadata: map[string]string{},
	}
	if st, err := os.Stat(path); err == nil {
		ev.SizeBytes = st.Size()
	} else {
		ev.Errors = append(ev.Errors, evidence.ToolError{Source: evidence.SourceNativeMIME, Message: "stat failed: " + err.Error()})
	}
	return ev
}

func shouldRunExifTool(ev evidence.FileEvidence) bool {
	mime := strings.ToLower(ev.DetectedMIME)
	ext := strings.ToLower(ev.Extension)
	if strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "audio/") || strings.HasPrefix(mime, "video/") {
		return true
	}
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".tif", ".tiff", ".heic", ".mp3", ".m4a", ".wav", ".flac", ".mp4", ".mov", ".mkv", ".avi":
		return true
	default:
		return false
	}
}
