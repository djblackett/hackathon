package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/report"
	"image"
	"image/png"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func setup(t *testing.T) options {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "input")
	if err := os.Mkdir(in, 0700); err != nil {
		t.Fatal(err)
	}
	return options{input: in, output: filepath.Join(dir, "out"), reportPath: filepath.Join(dir, "report.json"), workers: 4, timeout: 25 * time.Second, quiet: true, strategy: "metadata-only", types: map[string]struct{}{"markdown": {}, "pdf": {}, "text": {}, "image": {}}, limit: 2000}
}
func fixture(t *testing.T, o options, path, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(o.input, path), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
func runBatch(t *testing.T, o options) report.Report {
	t.Helper()
	if err := batch(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return readReport(t, o.reportPath)
}

func TestSameNameSurvival(t *testing.T) {
	for _, move := range []bool{false, true} {
		o := setup(t)
		o.move = move
		for i := range 3 {
			fixture(t, o, fmt.Sprintf("%d.md", i), fmt.Sprintf("# Quarterly budget review\nversion %d", i))
		}
		got := runBatch(t, o)
		names := map[string]bool{}
		for i, e := range got.Entries {
			b, err := os.ReadFile(e.DestinationPath)
			if err != nil || !strings.HasSuffix(string(b), fmt.Sprint(i)) {
				t.Fatalf("incorrect result %+v %v", e, err)
			}
			names[e.DestinationPath] = true
			if _, err := os.Stat(e.SourcePath); move != os.IsNotExist(err) {
				t.Fatal("incorrect original state")
			}
		}
		if len(names) != 3 {
			t.Fatal(got.Summary)
		}
	}
}

func TestMixedRecovery980(t *testing.T) {
	if testing.Short() {
		t.Skip("synthetic batch")
	}
	o := setup(t)
	o.dry = true
	for i := range 978 {
		fixture(t, o, fmt.Sprintf("f%04d.md", i), "# Fisheries commission annual report\n")
	}
	fixture(t, o, "000.pdf", "%PDF-1.4\ninvalid")
	fixture(t, o, "001.bin", strings.Repeat("\x00", 1024))
	got := runBatch(t, o)
	t.Logf("synthetic: %+v", got.Summary)
	if len(got.Entries) != 980 || got.Summary.Unsupported != 1 || got.Summary.Failed != 1 || got.Summary.PlannedCount != 978 {
		t.Fatal(got.Summary)
	}
}

func TestThousandFailedRequests(t *testing.T) {
	if testing.Short() {
		t.Skip("synthetic batch")
	}
	o := setup(t)
	o.local = true
	o.model = "mock"
	o.strategy = "ai-only"
	o.dry = true
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "missing model", 404)
	}))
	defer server.Close()
	o.cfg.OllaHost = server.URL + "/api/generate"
	for i := range 1000 {
		fixture(t, o, fmt.Sprintf("%04d.md", i), "# Fisheries annual report\n")
	}
	got := runBatch(t, o)
	t.Logf("HTTP failures: %d summary: %+v", calls.Load(), got.Summary)
	if calls.Load() != 1000 || len(got.Entries) != 1000 || got.Summary.InvalidAI != 1000 {
		t.Fatal(calls.Load(), got.Summary)
	}
	for _, e := range got.Entries {
		if e.Status != "planned" || e.Confidence == 1 || e.SuggestedName != "fisheries-annual-report.md" || len(e.Warnings) == 0 {
			t.Fatal(e)
		}
	}
}

func TestGate(t *testing.T) {
	info := extractors.NewExtractedFileInfo("/private/MARKER", "image", "png image 8x8")
	info.Metadata = map[string]string{"GPSLatitude": "MARKER", "SerialNumber": "MARKER", "OwnerName": "MARKER", "SourceFile": "MARKER"}
	info.TextSamples = append(info.TextSamples, extractors.TextSample{Source: "image-filename", Text: "private MARKER"})
	if evidenceForAI(info, 2000) != "" {
		t.Fatal("technical image eligible")
	}
	for _, title := range []string{"Flood Atlas", "Invoice-12345"} {
		info.TextSamples = append(info.TextSamples[:2], extractors.TextSample{Source: "image-exif-title", Text: title})
		s := evidenceForAI(info, 2000)
		if !strings.Contains(s, title) || strings.Contains(s, "MARKER") {
			t.Fatal(s)
		}
	}
}

func TestCancellationAndTimeout(t *testing.T) {
	for _, cancelled := range []bool{true, false} {
		o := setup(t)
		fixture(t, o, "test.md", "# Coastal erosion survey\n")
		ctx, cancel := context.WithCancel(context.Background())
		if cancelled {
			cancel()
		} else {
			o.timeout = time.Nanosecond
		}
		err := batch(ctx, o)
		cancel()
		if cancelled && err == nil {
			t.Fatal("expected cancellation")
		}
		got := readReport(t, o.reportPath)
		if got.Summary.TotalFiles != 1 || got.Summary.CopiedCount != 0 || cancelled && got.Summary.Cancelled != 1 || !cancelled && got.Summary.Failed != 1 {
			t.Fatal(got.Summary)
		}
	}
}

func TestNoImplicitBackend(t *testing.T) {
	o := setup(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); io.WriteString(w, "{}") }))
	defer server.Close()
	o.cfg.ServerURL = server.URL
	o.cfg.OpenAIKey = "secret-marker"
	o.strategy = "auto"
	o.threshold = 1
	o.dry = true
	fixture(t, o, "title.md", "# Maritime accident investigation\n")
	got := runBatch(t, o)
	if calls.Load() != 0 || !got.Entries[0].NeedsAI || got.Summary.ExternalFiles != 0 {
		t.Fatal(got.Summary)
	}
}

func TestUndoRejectsChangedFile(t *testing.T) {
	o := setup(t)
	t.Chdir(filepath.Dir(o.input))
	fixture(t, o, "title.md", "# Fisheries annual report\n")
	e := runBatch(t, o).Entries[0]
	if err := os.WriteFile(e.DestinationPath, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := undoReport(o.reportPath, false, true, false); err == nil {
		t.Fatal("accepted changed file")
	}
	b, _ := os.ReadFile(e.DestinationPath)
	if string(b) != "unrelated" {
		t.Fatal("changed copy lost")
	}
}

func TestPlanRace(t *testing.T) {
	for _, changeSource := range []bool{false, true} {
		o := setup(t)
		o.dry = true
		fixture(t, o, "title.md", "# Fisheries annual report\n")
		e := runBatch(t, o).Entries[0]
		target := e.DestinationPath
		if changeSource {
			target = e.SourcePath
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("other"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := applyReport(o.reportPath, false, false, "", true, false); err == nil {
			t.Fatal("accepted stale plan")
		}
		if b, _ := os.ReadFile(target); string(b) != "other" {
			t.Fatal("overwritten")
		}
	}
}

func TestReportNoContent(t *testing.T) {
	o := setup(t)
	fixture(t, o, "title.md", "# Fisheries annual report\nprivate MARKER")
	data, _ := json.Marshal(runBatch(t, o))
	if strings.Contains(string(data), "MARKER") {
		t.Fatal("report included document text")
	}
}
func TestAllowedOutgoingEvidence(t *testing.T) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if !bytes.Contains(data, []byte("Fisheries budget")) || bytes.Contains(data, []byte("MARKER")) || r.Header.Get("Authorization") != "" {
			t.Error("sensitive material in request")
		}
		io.WriteString(w, `{"done":true,"response":"budget-review"}`)
	}))
	defer server.Close()
	cfg := config.Config{OpenAIKey: "SECRET-MARKER", OllaHost: server.URL + "/api/generate"}
	c, err := ai.NewClient(cfg, true, "local")
	if err != nil {
		t.Fatal(err)
	}
	info := extractors.NewExtractedFileInfo("/home/MARKER", "image", "jpeg image 80x80")
	info.Metadata = map[string]string{"Title": "Fisheries budget", "OwnerName": "MARKER", "GPSLatitude": "MARKER", "SourceFile": "MARKER", "CameraSerialNumber": "MARKER"}
	if _, err := c.SuggestFilenameFromEvidence(evidenceForAI(info, 512)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "MARKER") {
		t.Error("leaked credentials or content")
	}
}
func TestNoTechnicalImageRequest(t *testing.T) {
	o := setup(t)
	o.local = true
	o.strategy = "ai-only"
	o.model = "mock"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	o.cfg.OllaHost = server.URL + "/api/generate"
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	fixture(t, o, "f12345678.png", img.String())
	got := runBatch(t, o)
	if calls.Load() != 0 || !got.Entries[0].Prevented {
		t.Fatal("image triggered request", got.Summary)
	}
}
func TestLegacyUndoRefused(t *testing.T) {
	o := setup(t)
	t.Chdir(filepath.Dir(o.input))
	fixture(t, o, "src.md", "protected")
	fixture(t, o, "other.md", "unrelated")
	if err := report.Write(o.reportPath, []report.Entry{{SourcePath: filepath.Join(o.input, "src.md"), DestinationPath: filepath.Join(o.input, "other.md")}}); err != nil {
		t.Fatal(err)
	}
	if err := undoReport(o.reportPath, false, true, false); err == nil {
		t.Fatal("unsafe undo")
	}
}

func TestExistingCaseAlias(t *testing.T) {
	o := setup(t)
	if err := os.Mkdir(o.output, 0700); err != nil {
		t.Fatal(err)
	}
	fixture(t, o, "test.md", "# Quarterly budget review\n")
	existing := filepath.Join(o.output, "QUARTERLY-BUDGET-REVIEW.md")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(o.output, "quarterly-budget-review.md"))
	insensitive := err == nil
	got := runBatch(t, o).Entries[0]
	t.Logf("case-insensitive=%t status=%s destination=%s", insensitive, got.Status, filepath.Base(got.DestinationPath))
	if got.Status != "copied" || insensitive && strings.EqualFold(got.DestinationPath, existing) {
		t.Fatal(got)
	}
	if b, err := os.ReadFile(existing); err != nil || string(b) != "keep" {
		t.Fatal("existing destination changed")
	}
}
