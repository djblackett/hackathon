package pdfocr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParsePDFOCRText(t *testing.T) {
	got := Parse("recovered/scan.pdf", "Nova Scotia Power Bill Amount Due April 2022", 2, 1, "eng", 24)

	if got.TextPreview != "Nova Scotia Power Bill" {
		t.Fatalf("TextPreview = %q", got.TextPreview)
	}
	if len(got.TextSignals) != 1 || got.TextSignals[0] != "Nova Scotia Power Bill Amount Due April 2022" {
		t.Fatalf("TextSignals = %+v", got.TextSignals)
	}
	if got.Metadata["ocr_source"] != "pdf" || got.Metadata["pdf_ocr_pages"] != "2" || got.Metadata["pdf_ocr_non_empty_pages"] != "1" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
	if got.Metadata["ocr_word_count"] != "8" || got.Metadata["ocr_quality"] != "weak" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
}

func TestExtractWithFakeTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake shell tools are POSIX-only")
	}
	dir := t.TempDir()
	writeFakeTool(t, dir, "pdftoppm", `#!/bin/sh
prefix="$7"
printf 'fake png 1' > "${prefix}-1.png"
printf 'fake png 2' > "${prefix}-2.png"
`)
	writeFakeTool(t, dir, "tesseract", `#!/bin/sh
case "$1" in
  *-1.png) printf 'level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n5\t1\t1\t1\t1\t1\t0\t0\t1\t1\t90\tQuarterly\n5\t1\t1\t1\t1\t2\t0\t0\t1\t1\t80\tPlanning\n5\t1\t1\t1\t1\t3\t0\t0\t1\t1\t70\tNotes\n' ;;
  *-2.png) printf 'Action items and owners\n' ;;
esac
`)
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
	pdf := filepath.Join(t.TempDir(), "scan.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n"), 0644); err != nil {
		t.Fatal(err)
	}

	partial, err := (Extractor{Timeout: time.Second, Pages: 2, Lang: "eng"}).Extract(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}

	got := partial.Evidence
	if got.Metadata["pdf_ocr_pages"] != "2" || got.Metadata["pdf_ocr_non_empty_pages"] != "2" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
	if got.Metadata["ocr_quality"] == "" || got.Metadata["ocr_word_count"] == "" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
	if got.Metadata["ocr_avg_confidence"] != "80.0" || got.Metadata["ocr_confidence_samples"] != "3" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
	if !strings.Contains(got.TextPreview, "Quarterly Planning Notes Action items") {
		t.Fatalf("TextPreview = %q", got.TextPreview)
	}
}

func TestExtractReportsPDFRenderFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake shell tools are POSIX-only")
	}
	dir := t.TempDir()
	writeFakeTool(t, dir, "pdftoppm", "#!/bin/sh\nprintf 'render failed' >&2\nexit 2\n")
	writeFakeTool(t, dir, "tesseract", "#!/bin/sh\nprintf unused\n")
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
	pdf := filepath.Join(t.TempDir(), "scan.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := (Extractor{Timeout: time.Second, Pages: 1}).Extract(context.Background(), pdf)
	if err == nil || !strings.Contains(err.Error(), "pdftoppm failed") {
		t.Fatalf("err = %v, want pdftoppm failure", err)
	}
}

func TestExtractAddsLowConfidenceWarning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake shell tools are POSIX-only")
	}
	dir := t.TempDir()
	writeFakeTool(t, dir, "pdftoppm", `#!/bin/sh
prefix="$7"
printf 'fake png 1' > "${prefix}-1.png"
`)
	writeFakeTool(t, dir, "tesseract", `#!/bin/sh
printf 'level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n5\t1\t1\t1\t1\t1\t0\t0\t1\t1\t20\tBlurry\n5\t1\t1\t1\t1\t2\t0\t0\t1\t1\t40\tInvoice\n'
`)
	oldPath := os.Getenv("PATH")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+oldPath)
	pdf := filepath.Join(t.TempDir(), "scan.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.7\n"), 0644); err != nil {
		t.Fatal(err)
	}

	partial, err := (Extractor{Timeout: time.Second, Pages: 1, Lang: "eng"}).Extract(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, warning := range partial.Evidence.Warnings {
		if warning == "PDF OCR average confidence is low (30.0); review suggested names carefully" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Warnings = %+v", partial.Evidence.Warnings)
	}
}

func writeFakeTool(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
}
