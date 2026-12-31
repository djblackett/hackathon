package extractors

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func TestFallbackQuality(t *testing.T) {
	for _, test := range []struct {
		text string
		want bool
	}{
		{"A field study in modern science", false},
		{"Résumé – équipe", false},
		{"� ��� ���", true},
		{"\u0001\u0002ABCDE", true},
		{"", true},
	} {
		info := NewExtractedFileInfo("recovered", "pdf", test.text)
		if needsFallback(info) != test.want {
			t.Fatalf("wrong route for %q", test.text)
		}
	}
	strong := NewExtractedFileInfo("unused", "office", "")
	strong.TextSamples = []TextSample{{Source: "office-title", Text: "Regional water survey", Score: 0.94}}
	if needsFallback(strong) {
		t.Fatal("strong structural title caused a fallback")
	}
	strong.Observations = &evidence.Observations{Status: "partial"}
	if !needsFallback(strong) {
		t.Fatal("incomplete parsing should be eligible")
	}
}

func TestFilterAndUnsupportedStayDistinct(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unknown")
	if err := os.WriteFile(path, []byte{0, 1, 2, 3}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter, status string
		eligible       bool
	}{{"text", "excluded", false}, {"unknown", "unsupported", true}} {
		info, err := Filtered(path, map[string]struct{}{tc.filter: {}})
		if !errors.Is(err, ErrUnsupported) || info.Observations == nil || info.Observations.Status != tc.status || (info.Path != "") != tc.eligible {
			t.Fatalf("%s %+v %v", tc.filter, info, err)
		}
	}
}

func TestDamagedSignatureAndMetadataBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "part.txt")
	if err := os.WriteFile(path, []byte("%PDF-1.4\nmissing objects"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := Filtered(path, map[string]struct{}{"pdf": {}})
	if err == nil || info.Observations.Status != "failed" || !needsFallback(info) {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestPartsAreReadWithinLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.docx")
	parts := map[string]string{"small.xml": "<a>small</a>"}
	for i := range 8 {
		parts[fmt.Sprintf("big%d.xml", i)] = strings.Repeat("<a>words</a>", 400_000)
	}
	writeZip(t, path, parts)
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	z := &zipParts{files: r.File}
	total := 0
	if z.read("small.xml") != "<a>small</a>" || z.limit != "" {
		t.Fatal("small part")
	}
	for i := range 8 {
		n := len(z.read(fmt.Sprintf("big%d.xml", i)))
		if total += n; n > partLimit {
			t.Fatalf("read %d bytes of one part", n)
		}
		z.read(fmt.Sprintf("big%d.xml", i)) // read once only
	}
	if total > partsLimit || total < partsLimit-partLimit || z.limit == "" || z.corrupt != "" {
		t.Fatalf("total %d, %q %q", total, z.limit, z.corrupt)
	}
}

func TestBoundedPreviewAndRTFEncoding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc")
	if err := os.WriteFile(path, []byte(strings.Repeat("報告書", 100000)), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := ExtractInfoForPath(path)
	if err != nil || len(info.RawContent) > 64<<10 || !info.Observations.Truncated {
		t.Fatalf("len=%d err=%v", len(info.RawContent), err)
	}
	if got := rtfPlainText(`{\rtf1\ansi R\'e9sum\'e9 final}`); got != "Résumé final" {
		t.Fatalf("decoded %q", got)
	}
}
