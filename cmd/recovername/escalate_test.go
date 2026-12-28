package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vlm/vlmtest"
)

func savedReport(t *testing.T) string {
	t.Helper()
	r := &evidence.Reading{Outcome: evidence.ReadText, Words: 20, Trusted: 20}
	for _, h := range []string{"Exact location of amendment", "Harbour dredging survey"} {
		r.Layout = append(r.Layout, evidence.Item{Fact: evidence.Fact{Producer: "ocr:test", Role: evidence.RoleHeading, Origin: evidence.OriginInferred, Text: h, Reliability: .95}, Channel: evidence.ChannelRecognised, Strength: evidence.Fair, Method: "test"})
	}
	b, err := json.Marshal(app.SuggestReport{Files: []app.Suggestion{{FileEvidence: evidence.FileEvidence{Path: "scan.png", DetectedMIME: "image/png", Reading: r, Visual: &evidence.Visual{Outcome: evidence.ReadText}}}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	mustWriteFile(t, path, string(b))
	return path
}

func capture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()
	all := make(chan string)
	go func() { // a pipe holds little on Windows
		b, _ := io.ReadAll(r)
		all <- string(b)
	}()
	err = runApp(append([]string{"recovername"}, args...))
	w.Close()
	return <-all, err
}

func TestEscalateCommand(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/api/show" {
			io.WriteString(w, `{}`)
			return
		}
		io.WriteString(w, `{"message":{"content":"{\"choice\":\"c2\"}"},"done":true,"done_reason":"stop"}`)
	}))
	defer s.Close()
	t.Setenv("OLLAMA_HOST", s.URL+"/api/generate")
	path := savedReport(t)

	out, err := capture(t, "escalate", path)
	if err != nil || calls != 0 || !strings.Contains(out, "competing-names") || !strings.Contains(out, "no model was used") {
		t.Fatalf("calls=%d %v\n%s", calls, err, out)
	}
	out, err = capture(t, "escalate", "--model", "small:1b", path)
	if err != nil || calls != 2 || !strings.Contains(out, `model=harbour-dredging-survey`) || !strings.Contains(out, "exact-location-of-amendment") {
		t.Fatalf("calls=%d %v\n%s", calls, err, out)
	}
	for _, bad := range [][]string{{}, {"--policy", "x", path}, {"--task", "x", path}, {"--detail", "9", path}, {"--task", "refine", path}, {path + ".missing"}, {"--model", "big:cloud", path}} {
		if _, err := capture(t, append([]string{"escalate"}, bad...)...); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// photos saves a report about two copies of a picture and a different one.
func photos(t *testing.T) (dir, report string) {
	t.Helper()
	dir = t.TempDir()
	var files []app.Suggestion
	for i, name := range []string{"a.png", "copy.png", "other.png"} {
		m := image.NewRGBA(image.Rect(0, 0, 200, 120))
		for y := range 120 {
			for x := range 200 {
				m.Set(x, y, color.RGBA{uint8(x + i/2*90), uint8(y * 2), uint8(x ^ y), 255})
			}
		}
		path := filepath.Join(dir, name)
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, m); err != nil {
			t.Fatal(err)
		}
		f.Close()
		files = append(files, app.Suggestion{FileEvidence: evidence.FileEvidence{Path: path, DetectedMIME: "image/png", Visual: &evidence.Visual{Outcome: evidence.ReadText, Reason: "nothing certain"}}})
	}
	b, err := json.Marshal(app.SuggestReport{Files: files})
	if err != nil {
		t.Fatal(err)
	}
	report = filepath.Join(t.TempDir(), "report.json")
	mustWriteFile(t, report, string(b))
	return dir, report
}

func TestEscalateLooksAtPictures(t *testing.T) {
	dir, report := photos(t)
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	vlmCommand = vlmtest.Command(exe, state, `{"name":"red kite"}`, "")
	vlmFree = func(context.Context) resources.Free {
		return resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}
	}
	defer func() { vlmCommand, vlmFree = nil, nil }()
	journal := filepath.Join(t.TempDir(), "answers")
	look := []string{"escalate", "--look", "--keep-free", "512", "--journal", journal}
	out, err := capture(t, append(look, report)...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"model=red-kite (generate", "only the model claims to see: [red kite]", "a suggestion to check", "policy=picture", "wanted=3 asked=3", `device="Test Card"`} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
	if n := len(vlmtest.Requests(state)); n != 2 {
		t.Errorf("a copy of a picture was asked about again: %d requests", n)
	}
	// Again: every answer is known, and nothing is asked.
	if out, err = capture(t, append(look, "--json", report)...); err != nil || strings.Count(out, `"reused": true`) != 3 || len(vlmtest.Requests(state)) != 2 {
		t.Errorf("%v\n%s", err, out)
	}
	if after, _ := os.ReadDir(dir); len(after) != len(before) {
		t.Error("the preview changed the folder")
	}
}

func TestEscalateLookFailsGracefully(t *testing.T) {
	_, report := photos(t)
	out, err := capture(t, "escalate", "--look", "--vlm-dir", t.TempDir(), report)
	if err != nil || !strings.Contains(out, "no local vision-language model is installed") || !strings.Contains(out, "--setup") || strings.Count(out, "current=") != 3 {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := capture(t, "escalate", "--setup"); err != nil || !strings.Contains(out, "SHA-256") {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err := capture(t, "escalate", "--look", "--policy", "never", report); err != nil || !strings.Contains(out, "no model was used") {
		t.Errorf("%v\n%s", err, out)
	}
	for _, bad := range [][]string{{"--device", "cpu"}, {"--journal", "x"}, {"--policy", "picture"}, {"--look", "--model", "x"}, {"--look", "--hint", "x"}, {"--look", "--budget", "-1s"}, {"--look", "--task", "x"}} {
		if _, err := capture(t, append(append([]string{"escalate"}, bad...), report)...); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
