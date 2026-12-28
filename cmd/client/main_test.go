package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/report"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vision/visiontest"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func TestMain(m *testing.M) {
	parserMain()
	ocr.WorkerMain()
	vision.WorkerMain()
	visiontest.Main()
	if len(os.Args) == 2 && os.Args[1] == "--test-engine" {
		testEngine()
	}
	if len(os.Args) > 1 && os.Args[1] == "--test-client" {
		os.Args = append([]string{"client"}, os.Args[2:]...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// testEngine answers every picture with the same two lines.
func testEngine() {
	in := json.NewDecoder(os.Stdin)
	for {
		var j struct{ Width int }
		if in.Decode(&j) != nil {
			os.Exit(0)
		}
		fmt.Println(`{"engine":"test","lines":[{"text":"Harbour Lighting Review","conf":0.98,"box":[10,10,300,50]},{"text":"the council met to discuss the lamps","conf":0.97,"box":[10,80,300,100]}]}`)
	}
}

// textPicture draws several lines of large letters.
func textPicture(t *testing.T) []byte {
	t.Helper()
	small := image.NewGray(image.Rect(0, 0, 300, 120))
	draw.Draw(small, small.Rect, image.White, image.Point{}, draw.Src)
	d := font.Drawer{Dst: small, Src: image.Black, Face: basicfont.Face7x13}
	for y := 20; y < 120; y += 18 {
		d.Dot = fixed.P(10, y)
		d.DrawString("Harbour lighting review notes")
	}
	m := image.NewGray(image.Rect(0, 0, 900, 360))
	for y := range 360 {
		for x := range 900 {
			m.SetGray(x, y, small.GrayAt(x/3, y/3))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestLocalOCRIsAnOptInPreview(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // without Tesseract, the program reads everything
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, textPicture(t), 0600); err != nil {
		t.Fatal(err)
	}
	explain := func(show previews) string {
		var b bytes.Buffer
		if err := explainNames(t.Context(), path, &b, 30*time.Second, show, 80, false); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	plain := explain(previews{})
	got := explain(previews{unified: true, text: true, engine: []string{exe, "--test-engine"}})
	for _, want := range []string{"ocr: read", "engine=test", "harbour-lighting-review class=informative", "action=review"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(plain, "ocr: ") || !strings.HasSuffix(got, plain) {
		t.Errorf("default text changed\n%s\n%s", plain, got)
	}
	for flag, want := range map[string]string{"--local-ocr": "--explain", "--ocr-command=x": "--local-ocr"} {
		if err := runApp([]string{"client", flag}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", flag, err)
		}
	}
}

func TestLocalVisionIsAnOptInPreview(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := filepath.Abs("../../internal/vision/testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, textPicture(t), 0600); err != nil {
		t.Fatal(err)
	}
	explain := func(show previews) string {
		var b bytes.Buffer
		if err := explainNames(t.Context(), path, &b, 30*time.Second, show, 80, false); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	plain := explain(previews{})
	got := explain(previews{unified: true, vision: &vision.Config{Command: visiontest.Command(exe, golden, "castle")}})
	for _, want := range []string{`unverified generic description: "castle"`, "castle class=generic", "action=review"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(plain, "vision: ") || !strings.HasSuffix(got, plain) {
		t.Errorf("default text changed\n%s\n%s", plain, got)
	}
	for _, c := range [][]string{{"--local-vision", "--explain"}, {"--vision-dir=x", "--local-vision"}, {"--vision-device=cpu", "--local-vision"}} {
		if err := runApp([]string{"client", c[0]}); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v", c[0], err)
		}
	}
	if err := runApp([]string{"client", "--explain", path, "--local-vision", "--vision-dir", t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Error(err)
	}
}

func TestFusedNamingIsAnOptInPreview(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := filepath.Abs("../../internal/vision/testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, textPicture(t), 0600); err != nil {
		t.Fatal(err)
	}
	explain := func(show previews) string {
		var b bytes.Buffer
		if err := explainNames(t.Context(), path, &b, 30*time.Second, show, 80, false); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	plain := explain(previews{})
	got := explain(previews{fused: true, text: true, engine: []string{exe, "--test-engine"}, vision: &vision.Config{Command: visiontest.Command(exe, golden, "chart")}})
	for _, want := range []string{"M4c suggest=harbour-lighting-review", "title from recognised", "next local step:"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(plain, "M4c") || !strings.HasSuffix(got, plain) {
		t.Errorf("default text changed\n%s\n%s", plain, got)
	}
	for _, c := range [][]string{{"--fused-naming", "--explain"}, {"--goal=specific", "--fused-naming"}} {
		if err := runApp([]string{"client", c[0]}); err == nil || !strings.Contains(err.Error(), c[1]) {
			t.Errorf("%s: %v", c[0], err)
		}
	}
	if err := runApp([]string{"client", "--explain", path, "--fused-naming", "--goal", "best"}); err == nil {
		t.Error("accepted an unknown goal")
	}
}

func TestClientDryRunReportRecoveredCorpus(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--report", reportPath,
	)

	got := readReport(t, reportPath)
	if len(got.Entries) != 13 {
		t.Fatalf("report entries = %d, want 13", len(got.Entries))
	}
	if got.Summary.TotalFiles != 13 {
		t.Fatalf("summary total = %d, want 13", got.Summary.TotalFiles)
	}
	if got.Summary.PlannedCount != 12 || got.Summary.CopiedCount != 0 {
		t.Fatalf("unexpected dry-run summary: %+v", got.Summary)
	}
	if got.Summary.LowConfidenceCount != 1 {
		t.Fatalf("low confidence count = %d, want 1", got.Summary.LowConfidenceCount)
	}

	if got.Summary.Unsupported != 1 || entriesByBase(got)["blob"].Status != "unsupported" {
		t.Fatal("missing unsupported input")
	}
	got.Entries = slices.DeleteFunc(got.Entries, func(e report.Entry) bool { return e.Status == "unsupported" })
	bySource := map[string]report.Entry{}
	destNames := map[string]bool{}
	for _, entry := range got.Entries {
		bySource[filepath.Base(entry.SourcePath)] = entry
		destNames[filepath.Base(entry.DestinationPath)] = true
		if !entry.DryRun {
			t.Fatalf("entry should be dry-run: %+v", entry)
		}
	}

	assertDestExt(t, bySource, "recovered-pdf.bin", ".pdf")
	assertDestExt(t, bySource, "file0007", ".json")
	assertDestExt(t, bySource, "recovered-doc", ".docx")
	assertDestExt(t, bySource, "unknown.dat", ".csv")
	assertDestExt(t, bySource, "message", ".eml")
	assertDestExt(t, bySource, "markdown-note", ".md")
	assertDestExt(t, bySource, "recovered-html", ".html")
	assertDestExt(t, bySource, "recovered-musicxml", ".musicxml")
	assertDestExt(t, bySource, "recovered-xml.bin", ".xml")
	assertSuggestedName(t, bySource, "customer-a.csv", "name-email-status.csv")
	assertSuggestedName(t, bySource, "customer-b.csv", "name-email-status.csv")
	assertSuggestedName(t, bySource, "unknown.dat", "customer-first-name-last-company-city-country-phone.csv")
	assertSuggestedName(t, bySource, "markdown-note", "incident-response-runbook.md")
	assertSuggestedName(t, bySource, "message", "customer-onboarding-checklist.eml")
	assertSuggestedName(t, bySource, "recovered-doc", "monumental-construction-panama-canal.docx")
	assertSuggestedName(t, bySource, "recovered-html", "basics-photosynthesis.html")
	assertSuggestedName(t, bySource, "recovered-musicxml", "you-my-sunshine.musicxml")
	assertSuggestedName(t, bySource, "recovered-xml.bin", "quarterly-safety-inspection-log.xml")
	assertSuggestedName(t, bySource, "random.txt", "random-text-fragment.txt")

	if bySource["random.txt"].Confidence >= 0.4 {
		t.Fatalf("random.txt confidence = %.2f, want low confidence", bySource["random.txt"].Confidence)
	}
	if !destNames["name-email-status.csv"] || !destNames["name-email-status-2.csv"] {
		t.Fatalf("missing collision-safe duplicate csv destinations: %+v", destNames)
	}
	assertGoldenReport(t, got, map[string]goldenEntry{
		"customer-a.csv":     {Suggested: "name-email-status.csv", Method: "metadata", Evidence: "csv-headers"},
		"customer-b.csv":     {Suggested: "name-email-status.csv", Method: "metadata", Evidence: "csv-headers"},
		"file0007":           {Dest: "quiz-sport-q1-question-which-one-correct-team.json", Suggested: "quiz-sport-q1-question-which-one-correct-team.json", Method: "metadata", Evidence: "json-structured"},
		"markdown-note":      {Dest: "incident-response-runbook.md", Suggested: "incident-response-runbook.md", Method: "metadata", Evidence: "markdown-heading"},
		"message":            {Dest: "customer-onboarding-checklist.eml", Suggested: "customer-onboarding-checklist.eml", Method: "metadata", Evidence: "email-subject"},
		"random.txt":         {Dest: "random-text-fragment.txt", Suggested: "random-text-fragment.txt", Method: "metadata"},
		"recovered-doc":      {Dest: "monumental-construction-panama-canal.docx", Suggested: "monumental-construction-panama-canal.docx", Method: "metadata", Evidence: "office-heading"},
		"recovered-html":     {Dest: "basics-photosynthesis.html", Suggested: "basics-photosynthesis.html", Method: "metadata", Evidence: "html-title"},
		"recovered-musicxml": {Dest: "you-my-sunshine.musicxml", Suggested: "you-my-sunshine.musicxml", Method: "metadata", Evidence: "musicxml-work-title"},
		"recovered-xml.bin":  {Dest: "quarterly-safety-inspection-log.xml", Suggested: "quarterly-safety-inspection-log.xml", Method: "metadata", Evidence: "xml-title"},
		"recovered-pdf.bin":  {Dest: "some-things-only-actually-potentially.pdf", Suggested: "some-things-only-actually-potentially.pdf", Method: "metadata", Evidence: "pdf-first-text"},
		"unknown.dat":        {Dest: "customer-first-name-last-company-city-country-phone.csv", Suggested: "customer-first-name-last-company-city-country-phone.csv", Method: "metadata", Evidence: "csv-headers"},
	})
}

func TestClientCopyModeCopiesFilesWithoutMutatingSources(t *testing.T) {
	root := repoRoot(t)
	inputDir := filepath.Join(root, "testdata/recovered")
	outputDir := t.TempDir()

	runClient(t, root,
		"--strategy", "metadata-only",
		"--input", inputDir,
		"--output", outputDir,
		"--types", "csv,markdown,email",
	)

	for _, rel := range []string{
		"name-email-status.csv",
		"name-email-status-2.csv",
		"incident-response-runbook.md",
		"customer-onboarding-checklist.eml",
	} {
		if _, err := os.Stat(filepath.Join(outputDir, rel)); err != nil {
			t.Fatalf("expected copied file %s: %v", rel, err)
		}
	}

	for _, source := range []string{"customer-a.csv", "customer-b.csv", "markdown-note", "message"} {
		if _, err := os.Stat(filepath.Join(inputDir, source)); err != nil {
			t.Fatalf("source file was mutated or removed: %s: %v", source, err)
		}
	}
}

func TestClientCopyModeSkipsLowConfidenceFiles(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--types", "text,markdown",
		"--min-confidence-to-copy", "0.75",
		"--report", reportPath,
	)

	got := readReport(t, reportPath)
	bySource := entriesByBase(got)
	random := bySource["random.txt"]
	if !random.Skipped {
		t.Fatalf("random.txt should be skipped: %+v", random)
	}
	if random.ReviewStatus != "pending" {
		t.Fatalf("review status = %q, want pending", random.ReviewStatus)
	}
	if !strings.Contains(random.SkipReason, "below copy threshold") {
		t.Fatalf("skip reason = %q", random.SkipReason)
	}
	if _, err := os.Stat(random.DestinationPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("skipped file should not be copied, stat err=%v", err)
	}
	heading := bySource["markdown-note"]
	if heading.Skipped {
		t.Fatalf("markdown-note should not be skipped: %+v", heading)
	}
	if _, err := os.Stat(heading.DestinationPath); err != nil {
		t.Fatalf("expected markdown copy: %v", err)
	}
	if got.Summary.SkippedCount != 1 {
		t.Fatalf("summary skipped = %d, want 1", got.Summary.SkippedCount)
	}
	if got.Summary.CopiedCount != 1 {
		t.Fatalf("summary copied = %d, want 1", got.Summary.CopiedCount)
	}
}

func TestClientWritesReviewReport(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")
	reviewPath := filepath.Join(t.TempDir(), "review.md")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--types", "text,markdown",
		"--min-confidence-to-copy", "0.75",
		"--report", reportPath,
		"--review-report", reviewPath,
	)

	data, err := os.ReadFile(reviewPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"# File Rename Review", "random.txt", "pending"} {
		if !strings.Contains(got, want) {
			t.Fatalf("review report missing %q:\n%s", want, got)
		}
	}
}

func TestClientApplyReportCopiesPlannedFiles(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--types", "csv",
		"--report", reportPath,
	)
	runClient(t, root, "--apply-report", reportPath)

	got := readReport(t, reportPath)
	for _, entry := range got.Entries {
		if entry.Status == "unsupported" {
			continue
		}
		if _, err := os.Stat(entry.DestinationPath); err != nil {
			t.Fatalf("expected copied file %s: %v", entry.DestinationPath, err)
		}
	}
}

func TestApplyReportDryRunDoesNotCopy(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--types", "csv",
		"--report", reportPath,
	)
	runClient(t, root, "--apply-report", reportPath, "--dry-run")

	got := readReport(t, reportPath)
	for _, entry := range got.Entries {
		if _, err := os.Stat(entry.DestinationPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry-run apply should not copy %s, stat err=%v", entry.DestinationPath, err)
		}
	}
}

func TestApplyReportReturnsMissingSourceError(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	missing := filepath.Join(t.TempDir(), "missing.txt")
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      missing,
		DestinationPath: filepath.Join(t.TempDir(), "out.txt"),
	}}); err != nil {
		t.Fatal(err)
	}

	err := applyReport(reportPath, false, false, "", false, false)
	if err == nil {
		t.Fatal("expected missing source error")
	}
	if !strings.Contains(err.Error(), "source file does not exist") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestApplyReportValidatesEmptyEntries(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	source := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(reportPath, []report.Entry{
		{},
		{SourcePath: "", DestinationPath: filepath.Join(t.TempDir(), "out.txt")},
		{SourcePath: source, DestinationPath: ""},
	}); err != nil {
		t.Fatal(err)
	}

	err := applyReport(reportPath, false, false, "", false, false)
	if err == nil {
		t.Fatal("expected empty source error")
	}
	if !strings.Contains(err.Error(), "empty source path") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestApplyReportSkipsReportSkippedEntries(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.txt")
	dest := filepath.Join(t.TempDir(), "dest.txt")
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      source,
		SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
		DestinationPath: dest,
		Skipped:         true,
		SkipReason:      "low confidence",
	}}); err != nil {
		t.Fatal(err)
	}

	if err := applyReport(reportPath, false, false, "", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("skipped report entry should not copy destination, stat err=%v", err)
	}
}

func TestApplyReportIncludesAcceptedSkippedEntries(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	acceptedDest := filepath.Join(dir, "accepted.txt")
	pendingDest := filepath.Join(dir, "pending.txt")
	reportPath := filepath.Join(dir, "report.json")
	if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(reportPath, []report.Entry{
		{
			SourcePath:      source,
			SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
			DestinationPath: acceptedDest,
			Skipped:         true,
			SkipReason:      "reviewed",
			ReviewStatus:    "accepted",
		},
		{
			SourcePath:      source,
			SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
			DestinationPath: pendingDest,
			Skipped:         true,
			SkipReason:      "not reviewed",
			ReviewStatus:    "pending",
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := applyReport(reportPath, false, true, "", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(acceptedDest); err != nil {
		t.Fatalf("accepted skipped entry should copy: %v", err)
	}
	if _, err := os.Stat(pendingDest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending skipped entry should not copy, stat err=%v", err)
	}
}

func TestApplyAcceptedIncludesAcceptedSkippedEntries(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	acceptedDest := filepath.Join(dir, "accepted.txt")
	pendingDest := filepath.Join(dir, "pending.txt")
	reportPath := filepath.Join(dir, "report.json")
	if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(reportPath, []report.Entry{
		{
			SourcePath:      source,
			SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
			DestinationPath: acceptedDest,
			Skipped:         true,
			ReviewStatus:    "accepted",
		},
		{
			SourcePath:      source,
			SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
			DestinationPath: pendingDest,
			Skipped:         true,
			ReviewStatus:    "pending",
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := runApp([]string{"ai-file-renamer", "--apply-accepted", reportPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(acceptedDest); err != nil {
		t.Fatalf("accepted skipped entry should copy: %v", err)
	}
	if _, err := os.Stat(pendingDest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending skipped entry should not copy, stat err=%v", err)
	}
}

func TestUndoReportRemovesDestinationsInsideWorkdir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll("input", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("output", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("input/source.txt", []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("output/copied.txt", []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	reportPath := "report.json"
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      "input/source.txt",
		DestinationPath: "output/copied.txt",
		Status:          "copied", Receipt: receipt("output/copied.txt"), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
	}}); err != nil {
		t.Fatal(err)
	}

	if err := undoReport(reportPath, false, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("output/copied.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected copied file removed, stat err=%v", err)
	}
	if _, err := os.Stat("input/source.txt"); err != nil {
		t.Fatalf("source file should remain: %v", err)
	}
}

func TestUndoReportRejectsOutsideWorkdir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	outside := filepath.Join(t.TempDir(), "copied.txt")
	if err := os.WriteFile(outside, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	reportPath := "report.json"
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      "input/source.txt",
		DestinationPath: outside,
	}}); err != nil {
		t.Fatal(err)
	}

	err := undoReport(reportPath, false, true, false)
	if err == nil {
		t.Fatal("expected outside workdir error")
	}
	if !strings.Contains(err.Error(), "outside current workdir") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain: %v", err)
	}
}

func TestApplyReportCanWriteReviewReport(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	dest := filepath.Join(dir, "dest.txt")
	reportPath := filepath.Join(dir, "report.json")
	reviewPath := filepath.Join(dir, "review.md")
	if err := os.WriteFile(source, []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      source,
		SHA256:          fmt.Sprintf("%x", sha256.Sum256([]byte("source"))),
		DestinationPath: dest,
		Skipped:         true,
		ReviewStatus:    "pending",
	}}); err != nil {
		t.Fatal(err)
	}

	if err := applyReport(reportPath, true, false, reviewPath, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reviewPath); err != nil {
		t.Fatalf("expected review report: %v", err)
	}
}

func TestUpdateReviewStatus(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := report.Write(reportPath, []report.Entry{{
		SourcePath:      "input/pending.txt",
		DestinationPath: "output/pending.txt",
		Skipped:         true,
		ReviewStatus:    "pending",
	}}); err != nil {
		t.Fatal(err)
	}

	if err := updateReviewStatus(reportPath, []string{"pending.txt=accepted"}, []string{"pending.txt=looks good"}); err != nil {
		t.Fatal(err)
	}

	got := readReport(t, reportPath)
	entry := got.Entries[0]
	if entry.ReviewStatus != "accepted" {
		t.Fatalf("review status = %q, want accepted", entry.ReviewStatus)
	}
	if entry.ReviewNote != "looks good" {
		t.Fatalf("review note = %q, want note", entry.ReviewNote)
	}
	if got.Summary.AcceptedCount != 1 {
		t.Fatalf("accepted summary = %d, want 1", got.Summary.AcceptedCount)
	}
}

func TestJSONSummaryLine(t *testing.T) {
	line := jsonLine("summary", report.Summary{TotalFiles: 3, PlannedCount: 2, SkippedCount: 1})
	var got map[string]any
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("summary should be valid json: %v\n%s", err, line)
	}
	if got["kind"] != "summary" {
		t.Fatalf("kind = %v, want summary", got["kind"])
	}
}

func TestListPendingReport(t *testing.T) {
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := report.Write(reportPath, []report.Entry{
		{
			SourcePath:      "input/accepted.txt",
			DestinationPath: "output/accepted.txt",
			Skipped:         true,
			ReviewStatus:    "accepted",
		},
		{
			SourcePath:      "input/pending.txt",
			DestinationPath: "output/pending.txt",
			Confidence:      0.31,
			Evidence:        []string{"content"},
			Warnings:        []string{"low signal"},
			Skipped:         true,
			SkipReason:      "confidence 0.31 below copy threshold 0.75",
			ReviewStatus:    "pending",
		},
	}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := listPendingReport(reportPath, &out); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	for _, want := range []string{"Pending review: 1", "input/pending.txt", "output/pending.txt", "confidence: 0.31", "evidence: content", "warnings: low signal"} {
		if !strings.Contains(got, want) {
			t.Fatalf("pending output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "accepted.txt") {
		t.Fatalf("accepted entry should not be listed:\n%s", got)
	}
}

func TestExplainFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("# Incident Response Runbook\n\nEscalation steps.\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := explainFile(path, &out); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out.String(), "M2 type=") {
		t.Fatal("preview rendered without opt-in")
	}
	var preview bytes.Buffer
	if err := explainIsolated(t.Context(), path, &preview, 30*time.Second, true, 17, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.String(), "M2 type=") || !strings.Contains(preview.String(), "incident-response source=") || !strings.Contains(preview.String(), out.String()) {
		t.Fatalf("unexpected preview: %s", preview.String())
	}
	got := out.String()
	for _, want := range []string{"source:", "detected_type: markdown", "suggested_name: incident-response-runbook.md", "evidence: markdown-heading", "top_evidence:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("explain output missing %q:\n%s", want, got)
		}
	}
}

func TestClientDryRunReportInputCorpus(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	runClient(t, root,
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", filepath.Join(root, "files/input"),
		"--output", outputDir,
		"--min-confidence-to-copy", "0.75",
		"--report", reportPath,
	)

	got := readReport(t, reportPath)
	if got.Summary.TotalFiles != 17 {
		t.Fatalf("total files = %d, want 17", got.Summary.TotalFiles)
	}
	if got.Summary.PlannedCount != 16 || got.Summary.SkippedCount != 1 || got.Summary.PendingReviewCount != 1 {
		t.Fatalf("unexpected summary: %+v", got.Summary)
	}

	bySource := entriesByBase(got)
	assertSuggestedName(t, bySource, "2026-01-22_00-59-57.mkv", "video-2026-01-22-00-59-57.mkv")
	assertSuggestedName(t, bySource, "cliffs.png", "cliffs.png")
	assertSuggestedName(t, bySource, "sdfjgbfh4644623.docx", "monumental-construction-panama-canal.docx")
	assertSuggestedName(t, bySource, "text.txt", "hello-there-general-kenobi-roger.txt")
	assertSuggestedName(t, bySource, "f823939887.txt", "random-text-fragment.txt")
	if bySource["text.txt"].Skipped {
		t.Fatal("short note should no longer need pending review")
	}
	if !bySource["f823939887.txt"].Skipped {
		t.Fatal("random text should stay pending review")
	}
}

func TestClientProcessesAdditionalFormatsByDefault(t *testing.T) {
	root := repoRoot(t)
	inputDir := t.TempDir()
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(filepath.Join(inputDir, "notes.rtf"), []byte(`{\rtf1\ansi Project Launch Notes\par First paragraph.}`), 0644); err != nil {
		t.Fatal(err)
	}
	notebook := `{
  "metadata": {"title": "Fallback Title"},
  "nbformat": 4,
  "nbformat_minor": 5,
  "cells": [
    {"cell_type": "markdown", "source": ["# Revenue Forecast Analysis\n", "Details"]}
  ]
}`
	if err := os.WriteFile(filepath.Join(inputDir, "analysis.ipynb"), []byte(notebook), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inputDir, "workflow.yaml"), []byte("title: Incident Response Playbook\nowner: security\n"), 0644); err != nil {
		t.Fatal(err)
	}
	writeClientZip(t, filepath.Join(inputDir, "book.epub"), map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`,
		"OEBPS/content.opf":      `<package><metadata><dc:title>Practical Canal Engineering</dc:title></metadata></package>`,
	})
	writeClientZip(t, filepath.Join(inputDir, "plan.odt"), map[string]string{
		"mimetype":    "application/vnd.oasis.opendocument.text",
		"meta.xml":    `<office:document-meta><office:meta><dc:title>Quarterly Planning Notes</dc:title></office:meta></office:document-meta>`,
		"content.xml": `<office:document-content/>`,
	})
	writeClientZip(t, filepath.Join(inputDir, "bundle.zip"), map[string]string{
		"customer-export/accounts.csv": "id,name",
		"customer-export/orders.csv":   "id,total",
	})

	runClient(t, root,
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", inputDir,
		"--output", outputDir,
		"--report", reportPath,
	)

	got := readReport(t, reportPath)
	bySource := entriesByBase(got)
	assertSuggestedName(t, bySource, "notes.rtf", "project-launch.rtf")
	assertSuggestedName(t, bySource, "analysis.ipynb", "revenue-forecast-analysis.ipynb")
	assertSuggestedName(t, bySource, "workflow.yaml", "incident-response-playbook.yaml")
	assertSuggestedName(t, bySource, "book.epub", "practical-canal-engineering.epub")
	assertSuggestedName(t, bySource, "plan.odt", "quarterly-planning.odt")
	assertSuggestedName(t, bySource, "bundle.zip", "customer-export.zip")
}

func TestAutoFallbackRejectsRandomRecoveryText(t *testing.T) {
	root := repoRoot(t)
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")
	fake := &fakeClient{filename: "ai-named-random"}
	withFakeAI(t, fake)

	if err := runApp([]string{
		"ai-file-renamer",
		"--strategy", "auto",
		"--dry-run",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--output", outputDir,
		"--types", "text,markdown",
		"--report", reportPath,
	}); err != nil {
		t.Fatal(err)
	}

	got := readReport(t, reportPath)
	bySource := entriesByBase(got)
	assertSuggestedName(t, bySource, "random.txt", "random-text-fragment.txt")
	assertSuggestedName(t, bySource, "markdown-note", "incident-response-runbook.md")
	if fake.evidenceCalls != 0 || fake.rawCalls != 0 || !bySource["random.txt"].Prevented {
		t.Fatal("random evidence should be blocked")
	}
}

func TestMetadataOnlyDoesNotCreateAIClient(t *testing.T) {
	root := repoRoot(t)
	reportPath := filepath.Join(t.TempDir(), "report.json")
	created := false
	newAIClient = func(config.Config, bool, string) (ai.Client, error) {
		created = true
		return &fakeClient{filename: "unused"}, nil
	}
	t.Cleanup(func() { newAIClient = ai.NewClient })

	if err := runApp([]string{
		"ai-file-renamer",
		"--strategy", "metadata-only",
		"--dry-run",
		"--input", filepath.Join(root, "testdata/recovered"),
		"--types", "text,markdown",
		"--report", reportPath,
	}); err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("metadata-only should not create an AI client")
	}
}

func TestClientLargeFixtureSmoke(t *testing.T) {
	root := repoRoot(t)
	inputDir := t.TempDir()
	outputDir := t.TempDir()
	reportPath := filepath.Join(t.TempDir(), "report.json")

	for i := 0; i < 250; i++ {
		path := filepath.Join(inputDir, fmt.Sprintf("recovered-%03d.txt", i))
		content := fmt.Sprintf("# Batch Recovery File %03d\n\nOperational notes for generated fixture %03d.\n", i, i)
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	runClient(t, root,
		"--strategy", "metadata-only",
		"--input", inputDir,
		"--output", outputDir,
		"--types", "text,markdown",
		"--report", reportPath,
	)

	got := readReport(t, reportPath)
	if len(got.Entries) != 250 {
		t.Fatalf("report entries = %d, want 250", len(got.Entries))
	}
	for _, entry := range got.Entries {
		if entry.Status == "unsupported" {
			continue
		}
		if _, err := os.Stat(entry.DestinationPath); err != nil {
			t.Fatalf("expected copied file %s: %v", entry.DestinationPath, err)
		}
	}
}

func runClient(t *testing.T, root string, args ...string) {
	t.Helper()

	cmdArgs := append([]string{"--test-client"}, args...)
	cmd := exec.Command(os.Args[0], cmdArgs...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GORACE=atexit_sleep_ms=0")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, out)
	}
}

func readReport(t *testing.T, path string) report.Report {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var got report.Report
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func entriesByBase(got report.Report) map[string]report.Entry {
	entries := map[string]report.Entry{}
	for _, entry := range got.Entries {
		entries[filepath.Base(entry.SourcePath)] = entry
	}
	return entries
}

func assertSuggestedName(t *testing.T, entries map[string]report.Entry, source, want string) {
	t.Helper()

	entry, ok := entries[source]
	if !ok {
		t.Fatalf("missing source %s", source)
	}
	if entry.SuggestedName != want {
		t.Fatalf("%s suggested name = %q, want %q", source, entry.SuggestedName, want)
	}
}

type goldenEntry struct {
	Dest      string
	Suggested string
	Method    string
	Evidence  string
}

func assertGoldenReport(t *testing.T, got report.Report, want map[string]goldenEntry) {
	t.Helper()

	seen := map[string]goldenEntry{}
	for _, entry := range got.Entries {
		key := filepath.Base(entry.SourcePath)
		evidence := ""
		if len(entry.Evidence) > 0 {
			evidence = entry.Evidence[0]
		}
		seen[key] = goldenEntry{
			Dest:      filepath.Base(entry.DestinationPath),
			Suggested: entry.SuggestedName,
			Method:    entry.Method,
			Evidence:  evidence,
		}
	}

	if len(seen) != len(want) {
		t.Fatalf("golden entry count = %d, want %d; got keys %v", len(seen), len(want), sortedKeys(seen))
	}
	for source, expected := range want {
		actual, ok := seen[source]
		if !ok {
			t.Fatalf("missing golden source %s; got keys %v", source, sortedKeys(seen))
		}
		if expected.Dest == "" {
			actual.Dest = ""
		}
		if actual != expected {
			t.Fatalf("%s golden entry = %+v, want %+v", source, actual, expected)
		}
	}
}

func sortedKeys(entries map[string]goldenEntry) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func assertDestExt(t *testing.T, entries map[string]report.Entry, source, ext string) {
	t.Helper()

	entry, ok := entries[source]
	if !ok {
		t.Fatalf("missing source %s", source)
	}
	if filepath.Ext(entry.DestinationPath) != ext {
		t.Fatalf("%s destination = %s, want extension %s", source, entry.DestinationPath, ext)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not determine caller path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}

func writeClientZip(t *testing.T, path string, files map[string]string) {
	t.Helper()

	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

type fakeClient struct {
	filename      string
	rawCalls      int
	evidenceCalls int
	lastEvidence  string
}

func (f *fakeClient) SuggestFilename(string) (string, error) {
	f.rawCalls++
	return f.filename, nil
}

func (f *fakeClient) SuggestFilenameFromEvidence(evidence string) (string, error) {
	f.evidenceCalls++
	f.lastEvidence = evidence
	return f.filename, nil
}

func withFakeAI(t *testing.T, fake *fakeClient) {
	t.Helper()
	newAIClient = func(config.Config, bool, string) (ai.Client, error) {
		return fake, nil
	}
	t.Cleanup(func() { newAIClient = ai.NewClient })
}

func TestUnifiedNamingIsOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f0001.txt")
	source := "// Copyright 2009 The Example Authors. All rights reserved.\n\n// Package tides predicts harbour water levels.\npackage tides\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var plain, unified bytes.Buffer
	if err := explainIsolated(t.Context(), path, &plain, 30*time.Second, false, 80, false); err != nil {
		t.Fatal(err)
	}
	if err := explainNames(t.Context(), path, &unified, 30*time.Second, previews{unified: true}, 80, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unified.String(), "tides-predicts-harbour-water-levels class=informative") || strings.Contains(unified.String(), "M2 type=") {
		t.Fatal(unified.String())
	}
	// Everything after the preview is the unchanged default explanation.
	if strings.Contains(plain.String(), "M3.5") || !strings.HasSuffix(unified.String(), plain.String()) {
		t.Fatalf("default output changed:\n%s", plain.String())
	}
	if err := runApp([]string{"client", "--unified-naming"}); err == nil || !strings.Contains(err.Error(), "--explain") {
		t.Fatal(err)
	}
}

func TestImageAnalysisIsAnOptInPreview(t *testing.T) {
	fixture := func(name string) string { return filepath.Join("..", "..", "internal", "imaging", "testdata", name) }
	explain := func(path string, show previews) (string, error) {
		var b bytes.Buffer
		err := explainNames(t.Context(), path, &b, 30*time.Second, show, 80, false)
		return b.String(), err
	}
	// A stored title names a format the default client cannot read.
	got, err := explain(fixture("lossy.webp"), previews{unified: true, images: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lighthouse-at-cape-winter class=informative", "image: webp 160x120", "status=decoded", "xmp:title"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "2021:07") || strings.Contains(got, "12.0") {
		t.Errorf("coordinates printed: %s", got)
	}
	// Without the flag nothing changes, including the failure.
	if _, err := explain(fixture("lossy.webp"), previews{unified: true}); err == nil {
		t.Error("default explain now accepts WebP")
	}
	// Measurements alone must not name a picture.
	got, err = explain(fixture("lossless.webp"), previews{unified: true, images: true})
	if err != nil || !strings.Contains(got, "identity=unidentified") {
		t.Errorf("%v %s", err, got)
	}
	plain, _ := explain(fixture("text.png"), previews{})
	with, _ := explain(fixture("text.png"), previews{images: true})
	if strings.Contains(plain, "image: ") || !strings.HasSuffix(with, plain) {
		t.Errorf("default text changed\n%s\n%s", plain, with)
	}
	if err := runApp([]string{"client", "--image-analysis"}); err == nil || !strings.Contains(err.Error(), "--explain") {
		t.Fatal(err)
	}
}
