package ocrstats

import "testing"

func TestFromTesseractOutputParsesTSVConfidence(t *testing.T) {
	data := []byte("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"5\t1\t1\t1\t1\t1\t0\t0\t10\t10\t91\tNova\n" +
		"5\t1\t1\t1\t1\t2\t10\t0\t10\t10\t87\tScotia\n" +
		"5\t1\t1\t1\t1\t3\t20\t0\t10\t10\t-1\t\n")

	text, stats := FromTesseractOutput(data)

	if text != "Nova Scotia" {
		t.Fatalf("text = %q", text)
	}
	if stats.Words != 2 || stats.ConfidenceSamples != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.AvgConfidence != 89 {
		t.Fatalf("AvgConfidence = %v, want 89", stats.AvgConfidence)
	}
}

func TestFromTesseractOutputFallsBackToPlainText(t *testing.T) {
	text, stats := FromTesseractOutput([]byte("Nova Scotia Power Bill\nAmount due April 2022\n"))

	if text != "Nova Scotia Power Bill Amount due April 2022" {
		t.Fatalf("text = %q", text)
	}
	if stats.Words != 8 || stats.ConfidenceSamples != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestReviewWarningsForLowConfidence(t *testing.T) {
	stats := AnalyzeWithConfidence("hard to read invoice text", 44, 1)

	warnings := ReviewWarnings(stats, "PDF OCR")

	if len(warnings) != 1 || warnings[0] != "PDF OCR average confidence is low (44.0); review suggested names carefully" {
		t.Fatalf("warnings = %+v", warnings)
	}
}
