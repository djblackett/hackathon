package plan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func TestBuildResolvesDuplicateSuggestedNamesDeterministically(t *testing.T) {
	files := []evidence.FileEvidence{
		testEvidence("recovered/a", "Statement April"),
		testEvidence("recovered/b", "Statement April"),
		testEvidence("recovered/c", "Statement April"),
	}

	got := Build("recovered", files, zeroTime())

	want := []string{
		"recovered/statement-april.pdf",
		"recovered/statement-april_002.pdf",
		"recovered/statement-april_003.pdf",
	}
	for i := range want {
		if filepath.ToSlash(got.Items[i].SuggestedPath) != want[i] {
			t.Fatalf("item %d suggested = %q, want %q", i, got.Items[i].SuggestedPath, want[i])
		}
	}
	if got.Items[1].Conflict == nil || got.Items[2].Conflict == nil {
		t.Fatalf("duplicate items should include conflict metadata: %+v", got.Items)
	}
}

func TestWriteReviewMarkdown(t *testing.T) {
	p := Build("recovered", []evidence.FileEvidence{
		testEvidence("recovered/a", "Statement April"),
		{
			Path:         "recovered/random.txt",
			DetectedMIME: "text/plain",
			Extension:    ".txt",
			Sources:      []evidence.EvidenceSource{evidence.SourceNativeMIME},
			Warnings:     []string{"low signal"},
		},
		{
			Path:         "recovered/scan.pdf",
			DetectedMIME: "application/pdf",
			Extension:    ".pdf",
			Metadata: map[string]string{
				"ocr":                     "true",
				"ocr_source":              "pdf",
				"ocr_quality":             "usable",
				"ocr_avg_confidence":      "82.5",
				"ocr_word_count":          "42",
				"pdf_ocr_pages":           "2",
				"pdf_ocr_non_empty_pages": "1",
			},
			TextSignals: []string{"Nova Scotia Power Bill"},
			Sources:     []evidence.EvidenceSource{evidence.SourceNativeMIME, evidence.SourcePDFOCR},
		},
	}, zeroTime())
	out := filepath.Join(t.TempDir(), "review.md")

	if err := WriteReviewMarkdown(out, p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"# Rename Plan Review", "Medium confidence: 1", "Low confidence: 2", "statement-april.pdf", "low signal", "source=pdf; quality=usable; avg_conf=82.5; words=42; pages=2 non_empty=1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("review markdown missing %q:\n%s", want, got)
		}
	}
}

func TestOCRSummary(t *testing.T) {
	got := OCRSummary(evidence.FileEvidence{Metadata: map[string]string{
		"ocr":                     "true",
		"ocr_source":              "pdf",
		"ocr_quality":             "weak",
		"ocr_avg_confidence":      "61.2",
		"ocr_word_count":          "18",
		"pdf_ocr_pages":           "3",
		"pdf_ocr_non_empty_pages": "2",
	}})

	want := "source=pdf; quality=weak; avg_conf=61.2; words=18; pages=3 non_empty=2"
	if got != want {
		t.Fatalf("OCRSummary = %q, want %q", got, want)
	}
}

func testEvidence(path, title string) evidence.FileEvidence {
	return evidence.FileEvidence{
		Path:         path,
		DetectedMIME: "application/pdf",
		Extension:    ".pdf",
		Metadata:     map[string]string{"title": title},
		Sources:      []evidence.EvidenceSource{evidence.SourceNativeMIME},
	}
}

func zeroTime() time.Time {
	return time.Time{}
}
