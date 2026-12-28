package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/vlm/vlmtest"
)

func TestAnalyzeCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir, _ := photos(t)
	mustWriteFile(t, filepath.Join(dir, "notes.md"), "# Orchard irrigation plan\n\nThe pumps will be replaced in spring.\n")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	defer analyzecmd.UseForTests(recognises(t, "castle").Command, vlmtest.Command(exe, state, `{"name":"castle on green hill"}`, ""))()

	out, err := capture(t, "analyze", "--quiet", dir)
	if err != nil || !strings.Contains(out, "propose=castle.png level=category basis=labels review=check") || !strings.Contains(out, "propose=orchard-irrigation-plan.md") || !strings.Contains(out, "profile=fast files=4 named=4") {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(vlmtest.Requests(state)) != 0 {
		t.Error("the default profile asked a generative model")
	}

	report := filepath.Join(t.TempDir(), "report.json")
	args := []string{"analyze", "--quiet", "--profile", "balanced", "--report", report, dir}
	out, err = capture(t, args...)
	if err != nil || !strings.Contains(out, "propose=castle-on-green-hill.png level=descriptive basis=model review=check") || !strings.Contains(out, "similar pictures") && !strings.Contains(out, "same content as") {
		t.Fatalf("%v\n%s", err, out)
	}
	b, err := os.ReadFile(report)
	var r app.Analysis
	if err != nil || json.Unmarshal(b, &r) != nil || r.Schema != app.AnalysisSchema || !r.Complete || len(r.Files) != 4 || strings.Contains(string(b), "textPreview") {
		t.Fatalf("%v\n%s", err, b)
	}
	if st, err := os.Stat(report); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the report is not private: %v %v", st.Mode(), err)
	}
	if _, err := capture(t, args...); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("a report was replaced: %v", err)
	}

	// A limit gives a valid report and a status of its own.
	out, err = capture(t, "analyze", "--quiet", "--profile", "balanced", "--max-pictures", "1", "--json", dir)
	if analyzecmd.ExitCode(err) != 3 || json.Unmarshal([]byte(out), &r) != nil || r.Complete || r.Summary.LimitedFor[app.CausePictures] != 1 {
		t.Errorf("%v\n%s", err, out)
	}
	if out, err = capture(t, "analyze", "--check", "--profile", "balanced", dir); err != nil || !strings.Contains(out, "at most 2 pictures to label") || !strings.Contains(out, "part ocr") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestAnalyzeRefusesWhatItCannotDo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir, _ := photos(t)
	for _, bad := range [][]string{
		{},
		{"--profile", "cloud", dir},
		{"--goal", "x", dir},
		{"--propose", "x", dir},
		{"--device", "auto", "--profile", "deep", dir},
		{"--device", "gpu", dir},
		{"--max-pictures", "3", dir},
		{"--ocr-command", "x", dir},
		{"--keep-free", "1", dir},
		{"--name-bytes", "300", dir},
		{"--pages", "99", dir},
		{"--budget", "-1s", dir},
		{"--workers", "0", dir},
		{"--require", "describe", dir},
		{"--require", "ocr", dir},
		{"--require", "x", dir},
		{dir, "--profile", "deep"},
		{filepath.Join(dir, "missing")},
	} {
		if out, err := capture(t, append([]string{"analyze", "--quiet"}, bad...)...); analyzecmd.ExitCode(err) != 1 || out != "" {
			t.Errorf("%v: %v\n%s", bad, err, out)
		}
	}
}
