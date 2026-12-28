package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vision/visiontest"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
	"github.com/djblackett/bootdev-hackathon/internal/vlm/vlmtest"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

func TestMain(m *testing.M) {
	nativeWorker()
	imaging.WorkerMain()
	ocr.WorkerMain()
	vision.WorkerMain()
	visiontest.Main()
	vlm.WorkerMain()
	vlmtest.Main()
	testEngine()
	os.Exit(m.Run())
}

// testEngine is a recognition program that answers every picture alike.
func testEngine() {
	if len(os.Args) != 2 || os.Args[1] != "--test-engine" {
		return
	}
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

func TestLocalOCRAddsEvidenceWithoutChangingNames(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // without Tesseract, the program reads everything
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, out := t.TempDir(), t.TempDir()
	b := textPicture(t)
	mustWriteFile(t, filepath.Join(dir, "f1"), string(b))
	mustWriteFile(t, filepath.Join(dir, "f2.txt"), "Meeting notes for the harbour lamps")
	scan := func(name string, flags ...string) plan.Plan {
		path := filepath.Join(out, name)
		if err := runApp(append([]string{"recovername", "scan", "--out", path, dir}, flags...)); err != nil {
			t.Fatal(err)
		}
		p, err := plan.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before, after := scan("before.json"), scan("after.json", "--local-ocr", "--ocr-command="+exe+" --test-engine")
	for i, item := range after.Items {
		if item.SuggestedPath != before.Items[i].SuggestedPath || item.Confidence != before.Items[i].Confidence || item.Evidence.TextPreview != before.Items[i].Evidence.TextPreview {
			t.Errorf("default suggestion changed: %+v", item)
		}
	}
	got := after.Items[0].Evidence
	if got.Reading == nil || got.Reading.Outcome != evidence.ReadText || got.Reading.Regions != nil || len(got.Facts) == 0 || after.Items[1].Evidence.Reading != nil || before.Items[0].Evidence.Reading != nil {
		t.Fatalf("%+v", got)
	}
	var review bytes.Buffer
	naming.ExplainUnified(&review, naming.FromRecovery(got), 80, false)
	if !strings.Contains(review.String(), "harbour-lighting-review") || !strings.Contains(review.String(), "action=review") {
		t.Fatal(review.String())
	}
	if err := runApp([]string{"recovername", "scan", "--out", filepath.Join(out, "x"), "--ocr-command", "x", dir}); err == nil {
		t.Fatal("--ocr-command worked alone")
	}
}

func TestOCRCommandReportsEveryFile(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // without Tesseract, the program reads everything
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	b := textPicture(t)
	mustWriteFile(t, filepath.Join(dir, "a.png"), string(b))
	mustWriteFile(t, filepath.Join(dir, "b.txt"), "plain words")
	mustWriteFile(t, filepath.Join(dir, "c.png"), string(b[:50]))
	engine := ocr.Config{Command: []string{exe, "--test-engine"}, Pages: 3, Timeout: time.Minute}
	files, err := app.ReadText(t.Context(), []string{dir, filepath.Join(dir, "a.png")}, engine, 3)
	if err != nil || len(files) != 3 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	var out bytes.Buffer
	if err := listReadings(&out, files, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"files=3", "read:1", "failed:1", "not applicable:1", "harbour-lighting-review"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := listReadings(&out, files, true); err != nil || !json.Valid(out.Bytes()) {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Fatal("the command wrote files")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if files, err := app.ReadText(ctx, []string{dir}, engine, 2); err == nil || len(files) != 3 {
		t.Fatalf("cancelled: %d files, %v", len(files), err)
	}
	if _, err := app.ReadText(t.Context(), []string{dir}, engine, 0); err == nil {
		t.Fatal("zero workers were accepted")
	}
	if err := runApp([]string{"recovername", "ocr"}); err == nil {
		t.Fatal("missing path was accepted")
	}
}

func recognises(t *testing.T, concept string) vision.Config {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := filepath.Abs("../../internal/vision/testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	return vision.Config{Command: visiontest.Command(exe, golden, concept)}
}

func TestLocalVisionAddsEvidenceWithoutChangingNames(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "f1"), string(textPicture(t)))
	mustWriteFile(t, filepath.Join(dir, "f2.txt"), "Meeting notes for the harbour lamps")
	see := recognises(t, "castle")
	scan := func(name string, v *vision.Config) plan.Plan {
		p, err := app.Scan(t.Context(), app.ScanConfig{IsolateNative: true, Root: dir, OutPath: filepath.Join(out, name), NoTimestamp: true, LocalVision: v})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	before, after := scan("before.json", nil), scan("after.json", &see)
	for i, item := range after.Items {
		if item.SuggestedPath != before.Items[i].SuggestedPath || item.Confidence != before.Items[i].Confidence {
			t.Errorf("default suggestion changed: %+v", item)
		}
	}
	got := after.Items[0].Evidence
	if got.Visual == nil || got.Visual.Description != "castle" || got.Visual.Embeddings != nil || after.Items[1].Evidence.Visual != nil || before.Items[0].Evidence.Visual != nil {
		t.Fatalf("%+v", got.Visual)
	}
	raw, err := os.ReadFile(filepath.Join(out, "before.json"))
	if err != nil || strings.Contains(string(raw), `"visual"`) {
		t.Fatal("the default plan changed", err)
	}
	var review bytes.Buffer
	naming.ExplainUnified(&review, naming.FromRecovery(got), 80, false)
	if !strings.Contains(review.String(), "castle class=generic") || !strings.Contains(review.String(), "action=review") {
		t.Fatal(review.String())
	}
	for _, args := range [][]string{{"--vision-dir", "x", dir}, {"--local-vision", "--vision-dir", t.TempDir(), dir}, {dir, "--local-vision", "--vision-dir=" + t.TempDir()}, {dir, "--vision-device=cpu"}} {
		if err := runApp(append([]string{"recovername", "scan", "--out", filepath.Join(out, "x")}, args...)); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestVisionCommand(t *testing.T) {
	dir := t.TempDir()
	b := textPicture(t)
	mustWriteFile(t, filepath.Join(dir, "a.png"), string(b))
	mustWriteFile(t, filepath.Join(dir, "b.txt"), "plain words")
	mustWriteFile(t, filepath.Join(dir, "c.png"), string(b[:50]))
	see := app.VisionScan{Vision: recognises(t, "cat"), Workers: 3}
	r, err := app.Look(t.Context(), []string{dir, filepath.Join(dir, "a.png")}, see)
	if err != nil || len(r.Files) != 3 || r.Device != "cpu" || r.Batches != 1 {
		t.Fatalf("%+v, %v", r, err)
	}
	var out bytes.Buffer
	if err := listVisuals(&out, r, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"files=3", "generic:1", "failed:1", "not a picture:1", "cat class=generic", "unverified"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := listVisuals(&out, r, true); err != nil || !json.Valid(out.Bytes()) {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Fatal("the command wrote files")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := app.Look(ctx, []string{dir}, see); err == nil {
		t.Error("cancellation was ignored")
	}
	if err := runApp([]string{"recovername", "vision"}); err == nil {
		t.Error("missing path was accepted")
	}
	if err := runApp([]string{"recovername", "vision", "--vision-dir", t.TempDir(), dir}); err == nil || !strings.Contains(err.Error(), "--setup") {
		t.Errorf("no advice for a missing installation: %v", err)
	}
	if err := runApp([]string{"recovername", "vision", "--setup"}); err != nil {
		t.Error(err)
	}
}

func TestScanAcceptsFlagsAfterDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file000421"), []byte("%PDF-1.7\nbody"), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "plan.json")
	reviewOut := filepath.Join(t.TempDir(), "review.md")

	if err := runApp([]string{"recovername", "scan", root, "--out", out, "--review-out", reviewOut, "--no-timestamp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("expected plan at trailing --out path: %v", err)
	}
	if _, err := os.Stat(reviewOut); err != nil {
		t.Fatalf("expected review at trailing --review-out path: %v", err)
	}
}

func TestApplyTrailingScanFlagsAcceptsSiegfried(t *testing.T) {
	cfg := app.ScanConfig{}

	err := applyTrailingScanFlags([]string{"--siegfried", "--siegfried-timeout", "3s", "--exiftool", "--exiftool-timeout=4s", "--ffprobe", "--ffprobe-timeout", "5s", "--validate", "--jhove-timeout=6s", "--ocr", "--ocr-lang", "eng+fra", "--ocr-timeout=7s", "--ocr-pdf", "--ocr-pdf-pages", "3", "--ocr-pdf-timeout=8s", "--hash=false"}, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseSiegfried {
		t.Fatal("UseSiegfried = false, want true")
	}
	if cfg.SiegfriedTimeout != 3*time.Second {
		t.Fatalf("SiegfriedTimeout = %s, want 3s", cfg.SiegfriedTimeout)
	}
	if !cfg.UseExifTool {
		t.Fatal("UseExifTool = false, want true")
	}
	if cfg.ExifToolTimeout != 4*time.Second {
		t.Fatalf("ExifToolTimeout = %s, want 4s", cfg.ExifToolTimeout)
	}
	if !cfg.UseFFProbe {
		t.Fatal("UseFFProbe = false, want true")
	}
	if cfg.FFProbeTimeout != 5*time.Second {
		t.Fatalf("FFProbeTimeout = %s, want 5s", cfg.FFProbeTimeout)
	}
	if !cfg.Validate {
		t.Fatal("Validate = false, want true")
	}
	if cfg.JHOVETimeout != 6*time.Second {
		t.Fatalf("JHOVETimeout = %s, want 6s", cfg.JHOVETimeout)
	}
	if !cfg.UseOCR {
		t.Fatal("UseOCR = false, want true")
	}
	if cfg.OCRLang != "eng+fra" {
		t.Fatalf("OCRLang = %q, want eng+fra", cfg.OCRLang)
	}
	if cfg.OCRTimeout != 7*time.Second {
		t.Fatalf("OCRTimeout = %s, want 7s", cfg.OCRTimeout)
	}
	if !cfg.UsePDFOCR {
		t.Fatal("UsePDFOCR = false, want true")
	}
	if cfg.PDFOCRPages != 3 {
		t.Fatalf("PDFOCRPages = %d, want 3", cfg.PDFOCRPages)
	}
	if cfg.PDFOCRTimeout != 8*time.Second {
		t.Fatalf("PDFOCRTimeout = %s, want 8s", cfg.PDFOCRTimeout)
	}
	if cfg.Hash {
		t.Fatal("Hash = true, want false")
	}
}

func TestApplyPlanCopiesHighAndMediumByDefault(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "bravo")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "charlie")
	planPath := writeApplyTestPlan(t, root)
	output := t.TempDir()

	summary, err := applyPlan(ApplyConfig{PlanPath: planPath, Output: output})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Copied != 2 || summary.Skipped != 1 {
		t.Fatalf("summary = %+v, want copied=2 skipped=1", summary)
	}
	assertFileContent(t, filepath.Join(output, "renamed", "alpha.txt"), "alpha")
	assertFileContent(t, filepath.Join(output, "renamed", "bravo.txt"), "bravo")
	if _, err := os.Stat(filepath.Join(output, "renamed", "charlie.txt")); !os.IsNotExist(err) {
		t.Fatalf("low-confidence file should be skipped by default, stat err=%v", err)
	}
}

func TestApplyCommandAcceptsFlagsAfterPlanPath(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "bravo")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "charlie")
	planPath := writeApplyTestPlan(t, root)
	output := t.TempDir()

	if err := runApp([]string{"recovername", "apply", planPath, "--output", output, "--include-low"}); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(output, "renamed", "alpha.txt"), "alpha")
	assertFileContent(t, filepath.Join(output, "renamed", "charlie.txt"), "charlie")
}

func TestApplyCommandRequiresOutput(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "bravo")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "charlie")
	planPath := writeApplyTestPlan(t, root)

	if err := runApp([]string{"recovername", "apply", planPath}); err == nil {
		t.Fatal("expected missing output error")
	}
}

func TestApplyPlanCanIncludeLowConfidence(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "bravo")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "charlie")
	planPath := writeApplyTestPlan(t, root)
	output := t.TempDir()

	summary, err := applyPlan(ApplyConfig{PlanPath: planPath, Output: output, IncludeLow: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Copied != 3 || summary.Skipped != 0 {
		t.Fatalf("summary = %+v, want copied=3 skipped=0", summary)
	}
	assertFileContent(t, filepath.Join(output, "renamed", "charlie.txt"), "charlie")
}

func TestApplyPlanDryRunDoesNotCopy(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "alpha")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "bravo")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "charlie")
	planPath := writeApplyTestPlan(t, root)
	output := t.TempDir()

	summary, err := applyPlan(ApplyConfig{PlanPath: planPath, Output: output, DryRun: true, IncludeLow: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Planned != 3 || summary.Copied != 0 {
		t.Fatalf("summary = %+v, want planned=3 copied=0", summary)
	}
	if entries, err := os.ReadDir(output); err != nil || len(entries) != 0 {
		t.Fatalf("dry-run should not write output entries=%d err=%v", len(entries), err)
	}
}

func TestApplyPlanCanSkipDuplicates(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "different")
	mustWriteFile(t, filepath.Join(root, "a.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "different")
	planPath := writeDuplicateTestPlan(t, root)
	output := t.TempDir()

	summary, err := applyPlan(ApplyConfig{PlanPath: planPath, Output: output, SkipDupes: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Copied != 2 || summary.Skipped != 1 {
		t.Fatalf("summary = %+v, want copied=2 skipped=1", summary)
	}
	assertFileContent(t, filepath.Join(output, "renamed", "alpha.txt"), "same")
	assertFileContent(t, filepath.Join(output, "renamed", "charlie.txt"), "different")
	if _, err := os.Stat(filepath.Join(output, "renamed", "bravo.txt")); !os.IsNotExist(err) {
		t.Fatalf("duplicate file should be skipped, stat err=%v", err)
	}
}

func TestDuplicateGroupsAndListDuplicates(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "a.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "b.txt"), "same")
	mustWriteFile(t, filepath.Join(root, "c.txt"), "different")
	planPath := writeDuplicateTestPlan(t, root)
	p, err := plan.Read(planPath)
	if err != nil {
		t.Fatal(err)
	}

	groups := duplicateGroups(p)
	if len(groups) != 1 || groups[0].Hash != fmt.Sprintf("%x", sha256.Sum256([]byte("same"))) || len(groups[0].Items) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	var out bytes.Buffer
	if err := listDuplicates(p, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Duplicate groups: 1", "sha256: " + fmt.Sprintf("%x", sha256.Sum256([]byte("same"))), "a.txt", "b.txt"} {
		if !strings.Contains(got, want) {
			t.Fatalf("duplicates output missing %q:\n%s", want, got)
		}
	}
}

func TestListReviewIncludesLowWarningsAndConflicts(t *testing.T) {
	p := plan.Plan{
		Root: "recovered",
		Items: []plan.Item{
			{OldPath: "recovered/high.txt", SuggestedPath: "recovered/high-name.txt", Confidence: naming.ConfidenceHigh, Score: 0.9},
			{OldPath: "recovered/low.txt", SuggestedPath: "recovered/low-name.txt", Confidence: naming.ConfidenceLow, Score: 0.2},
			{OldPath: "recovered/warn.txt", SuggestedPath: "recovered/warn-name.txt", Confidence: naming.ConfidenceMedium, Score: 0.8, Warnings: []string{"check metadata"}, Evidence: evidence.FileEvidence{Metadata: map[string]string{"ocr": "true", "ocr_quality": "weak", "ocr_avg_confidence": "52.5", "ocr_word_count": "9"}}},
			{OldPath: "recovered/conflict.txt", SuggestedPath: "recovered/conflict-name.txt", Confidence: naming.ConfidenceHigh, Score: 0.9, Conflict: &plan.ConflictResolution{Reason: "duplicate"}},
		},
	}

	items := reviewItems(p, false)
	if len(items) != 3 {
		t.Fatalf("review item count = %d, want 3", len(items))
	}
	var out bytes.Buffer
	if err := listReview(p, &out, false); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Review entries: 3 of 4", "recovered/low.txt", "check metadata", "ocr: quality=weak; avg_conf=52.5; words=9", "conflict: duplicate"} {
		if !strings.Contains(got, want) {
			t.Fatalf("list-review output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "recovered/high.txt") {
		t.Fatalf("high-confidence clean item should be omitted:\n%s", got)
	}
}

func TestListReviewAllIncludesEveryItem(t *testing.T) {
	p := plan.Plan{
		Root: "recovered",
		Items: []plan.Item{
			{OldPath: "recovered/high.txt", SuggestedPath: "recovered/high-name.txt", Confidence: naming.ConfidenceHigh, Score: 0.9},
			{OldPath: "recovered/low.txt", SuggestedPath: "recovered/low-name.txt", Confidence: naming.ConfidenceLow, Score: 0.2},
		},
	}

	var out bytes.Buffer
	if err := listReview(p, &out, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "M2 type=") {
		t.Fatal("private details shown by default")
	}
	p.Items[0].Evidence.TextPreview = "Project: Café Renovation"
	var review bytes.Buffer
	if err := reviewWithNames(p, &review, true, true); err != nil {
		t.Fatal(err)
	}
	if strings.Count(review.String(), "M2 type=") != 2 || !strings.Contains(review.String(), "café-renovation") || p.Items[0].SuggestedPath != "recovered/high-name.txt" {
		t.Fatalf("unexpected M2 review: %s", review.String())
	}
	got := out.String()
	for _, want := range []string{"Review entries: 2 of 2", "recovered/high.txt", "recovered/low.txt"} {
		if !strings.Contains(got, want) {
			t.Fatalf("list-review --all output missing %q:\n%s", want, got)
		}
	}
}

func TestListReviewCommandRequiresPlanPath(t *testing.T) {
	if err := runApp([]string{"recovername", "list-review"}); err == nil {
		t.Fatal("expected missing plan path error")
	}
}

func TestRunDoctorReportsOptionalTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake shell tools are POSIX-only")
	}
	dir := t.TempDir()
	for _, name := range []string{"exiftool", "ffprobe", "jhove", "tesseract", "pdftoppm", "sf"} {
		writeFakeDoctorTool(t, dir, name, name+" version 1.2.3")
	}
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CONFIG_HOME", dir) // hides an installed image model
	t.Setenv("HOME", dir)

	var out bytes.Buffer
	got := runDoctor(context.Background(), DoctorConfig{
		Out:     &out,
		Timeout: time.Second,
	})

	if got.OK != 6 || got.Skipped != 2 || got.Missing != 0 || got.Failed != 0 {
		t.Fatalf("summary = %+v\n%s", got, out.String())
	}
	for _, want := range []string{"Recovername doctor", "ExifTool: ok", "Poppler pdftoppm: ok", "Apache Tika: skipped", "Summary: ok=6 missing=0 failed=0 skipped=2"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out.String())
		}
	}
}

func TestRunDoctorStrictFailsForMissingTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	got := runDoctor(context.Background(), DoctorConfig{
		Out:     io.Discard,
		Timeout: time.Second,
		Strict:  true,
	})

	if !got.StrictFailed || got.Missing == 0 {
		t.Fatalf("summary = %+v, want strict failure with missing tools", got)
	}
}

func writeApplyTestPlan(t *testing.T, root string) string {
	t.Helper()
	p := plan.Plan{
		Version: 1,
		Root:    root,
		Items: []plan.Item{
			{OldPath: filepath.Join(root, "a.txt"), SuggestedPath: filepath.Join(root, "renamed", "alpha.txt"), Confidence: naming.ConfidenceHigh},
			{OldPath: filepath.Join(root, "b.txt"), SuggestedPath: filepath.Join(root, "renamed", "bravo.txt"), Confidence: naming.ConfidenceMedium},
			{OldPath: filepath.Join(root, "c.txt"), SuggestedPath: filepath.Join(root, "renamed", "charlie.txt"), Confidence: naming.ConfidenceLow},
		},
	}
	for i := range p.Items {
		data, err := os.ReadFile(p.Items[i].OldPath)
		if err != nil {
			t.Fatal(err)
		}
		p.Items[i].Evidence.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	planPath := filepath.Join(t.TempDir(), "rename-plan.json")
	if err := plan.Write(planPath, p); err != nil {
		t.Fatal(err)
	}
	return planPath
}

func writeDuplicateTestPlan(t *testing.T, root string) string {
	t.Helper()
	p := plan.Plan{
		Version: 1,
		Root:    root,
		Items: []plan.Item{
			{
				OldPath:       filepath.Join(root, "a.txt"),
				SuggestedPath: filepath.Join(root, "renamed", "alpha.txt"),
				Confidence:    naming.ConfidenceHigh,
				Evidence:      evidence.FileEvidence{SHA256: "hash-same"},
			},
			{
				OldPath:       filepath.Join(root, "b.txt"),
				SuggestedPath: filepath.Join(root, "renamed", "bravo.txt"),
				Confidence:    naming.ConfidenceHigh,
				Evidence:      evidence.FileEvidence{SHA256: "hash-same"},
			},
			{
				OldPath:       filepath.Join(root, "c.txt"),
				SuggestedPath: filepath.Join(root, "renamed", "charlie.txt"),
				Confidence:    naming.ConfidenceHigh,
				Evidence:      evidence.FileEvidence{SHA256: "hash-different"},
			},
		},
	}
	for i := range p.Items {
		data, err := os.ReadFile(p.Items[i].OldPath)
		if err != nil {
			t.Fatal(err)
		}
		p.Items[i].Evidence.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	planPath := filepath.Join(t.TempDir(), "rename-plan.json")
	if err := plan.Write(planPath, p); err != nil {
		t.Fatal(err)
	}
	return planPath
}

func mustWriteFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func writeFakeDoctorTool(t *testing.T, dir, name, output string) {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\nprintf '" + output + "\\n'\n"
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
}

func assertFileContent(t *testing.T, path string, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("%s = %q, want %q", path, string(data), want)
	}
}

func TestUnifiedReviewIsOptIn(t *testing.T) {
	p := plan.Plan{Root: "recovered", Items: []plan.Item{{OldPath: "recovered/f1.csv", SuggestedPath: "recovered/old-name.csv", Confidence: naming.ConfidenceLow,
		Evidence: evidence.FileEvidence{DetectedMIME: "text/csv", TextPreview: "Harbour,Berth,Vessel Name\nA,1,B\n"}}}}
	var plain, unified bytes.Buffer
	if err := reviewWithNames(p, &plain, false, true); err != nil {
		t.Fatal(err)
	}
	if err := reviewNames(p, &unified, previews{unified: true}, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "M3.5") || !strings.Contains(unified.String(), "harbour-berth-vessel-name class=informative") || strings.Contains(unified.String(), "M2 type=") {
		t.Fatal(unified.String())
	}
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := plan.Write(path, p); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runApp([]string{"recovername", "list-review", "--unified-naming", "--all", path}); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("preview changed the plan")
	}
}

func TestImagesCommandReportsWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	for from, to := range map[string]string{"text.png": "a.png", "progressive.jpg": "b", "lossy.webp": "c.webp"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "internal", "imaging", "testdata", from))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, to), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var text, data bytes.Buffer
	if err := listImages(t.Context(), &text, []string{dir}, 2, 20*time.Second, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "near duplicates") || !strings.Contains(text.String(), "suggest .jpg") {
		t.Fatal(text.String())
	}
	if err := listImages(t.Context(), &data, []string{dir}, 2, 20*time.Second, true); err != nil {
		t.Fatal(err)
	}
	var r imaging.Report
	if err := json.Unmarshal(data.Bytes(), &r); err != nil || r.Summary.Files != 3 || len(r.Near) != 1 {
		t.Fatalf("%v %+v", err, r.Summary)
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 3 {
		t.Fatalf("directory changed: %v %v", left, err)
	}
}
