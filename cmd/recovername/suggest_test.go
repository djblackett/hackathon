package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
)

func testReader(t *testing.T) *ocr.Config {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // without Tesseract, the program reads everything
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return &ocr.Config{Command: []string{exe, "--test-engine"}, Pages: 3, Timeout: 30 * time.Second}
}

func TestSuggestRunsOnlyWhatCouldHelp(t *testing.T) {
	dir := t.TempDir()
	b := textPicture(t)
	mustWriteFile(t, filepath.Join(dir, "a.png"), string(b))
	mustWriteFile(t, filepath.Join(dir, "b.md"), "# Orchard irrigation plan\n\nThe pumps will be replaced in spring.\n")
	mustWriteFile(t, filepath.Join(dir, "c.png"), string(b[:50]))
	mustWriteFile(t, filepath.Join(dir, "d.png"), string(b))
	read := testReader(t)
	castle, page := recognises(t, "castle"), recognises(t, "chart")

	run := func(c app.SuggestScan) app.SuggestReport {
		t.Helper()
		c.Workers = 3
		r, err := app.Suggest(t.Context(), []string{dir}, c)
		if err != nil || len(r.Files) != 4 {
			t.Fatalf("%+v, %v", r, err)
		}
		for i, f := range r.Files {
			if want := string("abcd"[i]); !strings.HasPrefix(filepath.Base(f.Path), want) {
				t.Fatalf("order: %s at %d", f.Path, i)
			}
			if got := f.Name.Suggested; i == 1 && (got != "orchard-irrigation-plan" || len(f.Steps) > 0) {
				t.Fatalf("a stated title needs no recognition: %q %v", got, f.Steps)
			}
			if i != 1 && f.Name.Suggested == "" && f.Unresolved == nil {
				t.Errorf("%s has no name and no explanation", f.Path)
			}
		}
		return r
	}

	// A scene is not worth reading, and a page is.
	r := run(app.SuggestScan{Vision: &castle, OCR: read})
	if f := r.Files[0]; f.Name.Suggested != "castle" || fmt.Sprint(f.Steps) != "[look]" || f.Name.Shares != 1 || f.Unresolved == nil || f.Unresolved.Gap != naming.GapCategory {
		t.Errorf("%+v %v", f.Name, f.Steps)
	}
	r = run(app.SuggestScan{Vision: &page, OCR: read})
	if f := r.Files[0]; !strings.HasPrefix(f.Name.Suggested, "harbour-lighting-review") || fmt.Sprint(f.Steps) != "[look read]" {
		t.Errorf("%+v %v", f.Name, f.Steps)
	}
	if r.Ran["look"] == 0 || r.Ran["read"] < 2 || r.Batches == 0 {
		t.Errorf("%+v", r.Ran)
	}
	// Every combination of installed parts works.
	r = run(app.SuggestScan{OCR: read})
	if f := r.Files[0]; !strings.HasPrefix(f.Name.Suggested, "harbour-lighting-review") || f.Visual.Outcome != evidence.ReadSkipped {
		t.Errorf("%+v", f.Name)
	}
	r = run(app.SuggestScan{Vision: &page})
	if f := r.Files[0]; f.Name.Suggested != "chart" || f.Reading == nil || f.Reading.Outcome != evidence.ReadSkipped {
		t.Errorf("%+v", f.Name)
	}
	if r = run(app.SuggestScan{}); len(r.Ran) > 0 || r.Files[0].Name.Suggested != "" {
		t.Errorf("%+v", r.Files[0].Name)
	}
	if r = run(app.SuggestScan{Vision: &castle, OCR: read, Always: true}); fmt.Sprint(r.Files[0].Steps) != "[look read]" {
		t.Errorf("%v", r.Files[0].Steps)
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 4 {
		t.Fatal("the command wrote files")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := app.Suggest(ctx, []string{dir}, app.SuggestScan{Vision: &castle, OCR: read, Workers: 2}); err == nil {
		t.Error("cancellation was ignored")
	}
	if _, err := app.Suggest(t.Context(), []string{dir}, app.SuggestScan{}); err == nil {
		t.Error("zero workers were accepted")
	}
}

func TestSuggestDoesNotDependOnWorkers(t *testing.T) {
	dir := t.TempDir()
	b := textPicture(t)
	for i := range 12 {
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("%02d.png", i)), string(b[:len(b)-(i%3)*200]))
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("%02d.md", i)), strings.Repeat("# Harbour dues for the season\n\nBoats pay by length.\n", 1+i%4*300))
	}
	see := recognises(t, "chart")
	read := testReader(t)
	var want string
	for _, workers := range []int{1, 4, 9} {
		r, err := app.Suggest(t.Context(), []string{dir}, app.SuggestScan{Vision: &see, OCR: read, Workers: workers})
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for _, f := range r.Files {
			names, _ := json.Marshal(f.Name)
			fmt.Fprintf(&got, "%s %v %s\n", f.Path, f.Steps, names)
		}
		if want == "" {
			want = got.String()
		} else if got.String() != want {
			t.Fatalf("%d workers gave another result", workers)
		}
	}
}

func TestSuggestCommand(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "a.md"), "# Orchard irrigation plan\n\nThe pumps will be replaced in spring.\n")
	see := recognises(t, "castle")
	mustWriteFile(t, filepath.Join(dir, "b.png"), string(textPicture(t)))
	r, err := app.Suggest(t.Context(), []string{dir}, app.SuggestScan{Vision: &see, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := listSuggestions(&out, r, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"suggest=orchard-irrigation-plan level=3/specific", "suggest=castle level=1/category", "unresolved: category-only", "files=2 goal="} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
	out.Reset()
	if err := listSuggestions(&out, r, true); err != nil || !json.Valid(out.Bytes()) {
		t.Fatal(err)
	}
	for args, want := range map[string]string{
		"": "requires a file", "--goal=best " + dir: "goal", "--device=cuda " + dir: "--vision", "--ocr-command=x " + dir: "--ocr", "--name-bytes=0 " + dir: "1-80",
		"--vision --vision-dir=" + t.TempDir() + " " + dir: "--setup",
	} {
		if err := runApp(append([]string{"recovername", "suggest"}, strings.Fields(args)...)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", args, err)
		}
	}
	if err := runApp([]string{"recovername", "suggest", "--goal", "descriptive", dir}); err != nil {
		t.Error(err)
	}
}

func TestFusedReviewIsOptIn(t *testing.T) {
	p := plan.Plan{Items: []plan.Item{{OldPath: "f1", Confidence: naming.ConfidenceNone, Evidence: evidence.FileEvidence{DetectedMIME: "image/png",
		Visual: &evidence.Visual{Producer: "vision:test", Outcome: evidence.ReadText, Description: "castle", Certainty: .9, Inferences: []evidence.Inference{{Kind: evidence.InferScene, Label: "castle", Score: .9}}}}}}}
	var plain, fused bytes.Buffer
	if err := reviewNames(p, &plain, previews{}, true); err != nil {
		t.Fatal(err)
	}
	if err := reviewNames(p, &fused, previews{fused: true}, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "M4c") || !strings.Contains(fused.String(), "M4c suggest=castle") {
		t.Errorf("%s\n%s", plain.String(), fused.String())
	}
}
