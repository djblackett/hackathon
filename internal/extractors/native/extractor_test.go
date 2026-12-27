package native

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/imaging"
)

func TestExtractorUsesCSVHeadersAsSignal(t *testing.T) {
	path := writeFile(t, "customers.csv", "name,email,status\nAda Lovelace,ada@example.com,active\n")

	got, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	signals := got.Evidence.TextSignals
	if len(signals) != 1 || signals[0] != "name email status" {
		t.Fatalf("TextSignals = %+v, want CSV headers only", signals)
	}
}

func TestExtractorUsesJSONKeysAsSignal(t *testing.T) {
	path := writeFile(t, "file0007", `{"invoice":{"id":123,"customer":{"name":"Ada"},"total_due":42}}`)

	got, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Evidence.TextSignals) != 1 {
		t.Fatalf("TextSignals = %+v", got.Evidence.TextSignals)
	}
	want := "customer id invoice name total_due"
	if got.Evidence.TextSignals[0] != want {
		t.Fatalf("TextSignals[0] = %q, want %q", got.Evidence.TextSignals[0], want)
	}
}

func TestExtractorUsesMarkdownHeadingAsSignal(t *testing.T) {
	path := writeFile(t, "note", "# Incident Response Runbook\n\nBody")

	got, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Evidence.TextSignals[0] != "Incident Response Runbook" {
		t.Fatalf("TextSignals = %+v", got.Evidence.TextSignals)
	}
}

func TestExtractorUsesHTMLTitleAsSignal(t *testing.T) {
	path := writeFile(t, "recovered", `<!doctype html><html><head><title>Basics of Photosynthesis</title></head><body></body></html>`)

	got, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Evidence.TextSignals[0] != "Basics of Photosynthesis" {
		t.Fatalf("TextSignals = %+v", got.Evidence.TextSignals)
	}
}

func TestExtractorUsesEmailSubjectAsSignal(t *testing.T) {
	path := writeFile(t, "message", "Subject: Customer Onboarding Checklist\nFrom: ops@example.com\n\nBody")

	got, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Evidence.TextSignals[0] != "Customer Onboarding Checklist" {
		t.Fatalf("TextSignals = %+v", got.Evidence.TextSignals)
	}
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRecoveredPDFSharesLocalEvidence(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "recovered", "recovered-pdf.bin")
	out, err := (Extractor{MaxTextPreview: 25}).Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	ev := out.Evidence
	if ev.Observations == nil || ev.Observations.Format != "pdf" || len(ev.Observations.Blocks) == 0 || ev.Observations.Blocks[0].FontSize <= 0 || ev.Observations.Blocks[0].Page != 1 || len(ev.TextPreview) > 25 || !ev.Observations.Truncated {
		t.Fatalf("missing local structural evidence: %s %q", ev.DetectedMIME, ev.TextPreview)
	}
}

func TestRecoveryDoesNotTrustSuffix(t *testing.T) {
	path := writeFile(t, "20200103_invoice.pdf", "Field research notes")
	result, err := (Extractor{}).Extract(context.Background(), path)
	if err != nil || result.Evidence.Extension != ".txt" || result.Evidence.DetectedMIME != "text/plain" {
		t.Fatalf("%+v %v", result.Evidence, err)
	}
}

func TestBigRecoveredTextIsBounded(t *testing.T) {
	path := writeFile(t, "lost.rtf", strings.Repeat("Résumé annuel\n", 50000))
	got, err := (Extractor{MaxTextPreview: 20}).Extract(context.Background(), path)
	if err != nil || !got.Evidence.Observations.Truncated || len(got.Evidence.TextPreview) > 20 || !utf8.ValidString(got.Evidence.TextPreview) {
		t.Fatalf("bad bounded preview: %q, %v", got.Evidence.TextPreview, err)
	}
}

// internal/imaging registers more decoders with package image. Default scans
// must keep reporting what they did before those decoders were linked in.
func TestScanIgnoresDecodersLinkedForImageAnalysis(t *testing.T) {
	_ = imaging.Version
	got, err := (Extractor{}).Extract(context.Background(), filepath.Join("..", "..", "imaging", "testdata", "lossy.webp"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Evidence.Image != nil || got.Evidence.DetectedMIME != "image/webp" || got.Evidence.Extension != ".webp" {
		t.Fatalf("default evidence changed: %+v", got.Evidence)
	}
}
