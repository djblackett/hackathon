package tesseract

import "testing"

func TestParseOCRText(t *testing.T) {
	got := Parse("recovered/scan.png", []byte("Nova Scotia Power Bill\nAmount due April 2022\n"), 20)

	if got.TextPreview != "Nova Scotia Power" {
		t.Fatalf("TextPreview = %q", got.TextPreview)
	}
	if len(got.TextSignals) != 1 || got.TextSignals[0] != "Nova Scotia Power Bill Amount due April 2022" {
		t.Fatalf("TextSignals = %+v", got.TextSignals)
	}
	if got.Metadata["ocr"] != "true" || got.Metadata["ocr_word_count"] != "8" || got.Metadata["ocr_line_count"] != "2" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
	if len(got.Warnings) == 0 {
		t.Fatal("expected OCR caution warning")
	}
}

func TestParseTesseractTSVConfidence(t *testing.T) {
	data := []byte("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t0\t0\t10\t10\t93\tNova\n" +
		"5\t1\t1\t1\t1\t2\t10\t0\t10\t10\t81\tScotia\n")

	got := Parse("recovered/scan.png", data, 2000)

	if got.TextPreview != "Nova Scotia" {
		t.Fatalf("TextPreview = %q", got.TextPreview)
	}
	if got.Metadata["ocr_avg_confidence"] != "87.0" || got.Metadata["ocr_confidence_samples"] != "2" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
}

func TestParseTesseractTSVLowConfidenceWarning(t *testing.T) {
	data := []byte("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t0\t0\t10\t10\t25\tBlurry\n" +
		"5\t1\t1\t1\t1\t2\t10\t0\t10\t10\t35\tText\n")

	got := Parse("recovered/scan.png", data, 2000)

	found := false
	for _, warning := range got.Warnings {
		if warning == "OCR average confidence is low (30.0); review suggested names carefully" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Warnings = %+v", got.Warnings)
	}
}

func TestParseEmptyOCRText(t *testing.T) {
	got := Parse("recovered/blank.png", nil, 2000)

	if got.TextPreview != "" || len(got.TextSignals) != 0 {
		t.Fatalf("unexpected text evidence: %+v", got)
	}
	if len(got.Warnings) < 2 {
		t.Fatalf("Warnings = %+v, want caution and empty text warnings", got.Warnings)
	}
	if got.Metadata["ocr_quality"] != "empty" {
		t.Fatalf("Metadata = %+v", got.Metadata)
	}
}
