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
	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
)

func recovered(t *testing.T) string {
	dir := t.TempDir()
	picture := partstest.JPEG(1, "", nil)
	for name, b := range map[string][]byte{
		"f1.jpg": picture, "f2.doc": picture, "f3.docx": partstest.Docx("Minutes", partstest.E("image1.jpeg", picture)),
		"list.txt": nil, "x.zip": partstest.Locked(partstest.E("secret", picture)),
		"p1.jpg": partstest.JPEG(2, partstest.XMP("xmp.did:12345678", "", "", "", ""), nil),
		"p2.jpg": partstest.JPEG(3, partstest.XMP("xmp.did:12345678", "", "", "", ""), nil),
		"p.xmp":  []byte(partstest.XMP("xmp.did:12345678", "", "", "", "")),
	} {
		mustWriteFile(t, filepath.Join(dir, name), string(b))
	}
	return dir
}

func TestRelateCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := recovered(t)
	out, err := capture(t, "relate", "--quiet", dir)
	if err != nil || !strings.Contains(out, "copies-1: 2 files with the same") || !strings.Contains(out, "not looked for: embedded copies") || strings.Contains(out, "proven") {
		t.Fatalf("%v\n%s", err, out)
	}
	report, journal := filepath.Join(t.TempDir(), "relations.json"), filepath.Join(t.TempDir(), "journal")
	args := []string{"relate", "--quiet", "--inspect", "--journal", journal, "--report", report, dir}
	out, err = capture(t, args...)
	for _, want := range []string{"f3.docx\" holds \"", "[proven]", "at word/media/image1.jpeg", "p.xmp\" describes one of 2 files", "[insufficient]", "x.zip\": encrypted", "copies: groups=1 files=2", "No file was changed"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in\n%s", want, out)
		}
	}
	if err != nil || strings.Contains(out, "12345678") {
		t.Fatalf("%v\n%s", err, out)
	}
	b, err := os.ReadFile(report)
	var r app.Relations
	if err != nil || json.Unmarshal(b, &r) != nil || r.Schema != app.RelationsSchema || len(r.Copies) != 1 || len(r.Relations) != 2 {
		t.Fatalf("%v\n%s", err, b)
	}
	for _, p := range []string{report, journal} {
		if st, err := os.Stat(p); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
			t.Errorf("%s is not private: %v", p, err)
		}
	}
	if _, err := capture(t, args...); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("a report was replaced: %v", err)
	}
	if out, err = capture(t, "relate", "--quiet", "--inspect", "--max-entries", "1", "--json", filepath.Join(dir, "f3.docx"), filepath.Join(dir, "f1.jpg")); err != nil || json.Unmarshal([]byte(out), &r) != nil || len(r.Relations) != 1 {
		t.Errorf("%v\n%s", err, out)
	}
	mustWriteFile(t, filepath.Join(dir, "two.zip"), string(partstest.Zip(partstest.E("1", []byte("a")), partstest.E("2", []byte("b")))))
	if out, err = capture(t, "relate", "--quiet", "--inspect", "--max-entries", "1", dir); analyzecmd.ExitCode(err) != 3 || !strings.Contains(out, "incomplete:") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestRelateReadsAnalysis(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := recovered(t)
	defer analyzecmd.UseForTests(nil, nil)()
	report := filepath.Join(t.TempDir(), "names.json")
	if _, err := capture(t, "analyze", "--quiet", "--vision-dir", t.TempDir(), "--report", report, dir); err != nil {
		t.Fatal(err)
	}
	out, err := capture(t, "relate", "--quiet", "--from", report)
	if err != nil || !strings.Contains(out, "copies-1: 2 files") || !strings.Contains(out, "no file was opened") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = capture(t, "relate", "--quiet", "--inspect", "--from", report); err != nil || !strings.Contains(out, "[proven]") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestRelateRefusesWhatItCannotDo(t *testing.T) {
	dir := recovered(t)
	for _, bad := range [][]string{
		{}, {"--from", filepath.Join(dir, "f1.jpg")}, {"--from", "x", dir}, {"--workers", "0", dir}, {"--budget", "-1s", dir},
		{"--max-entries", "5", dir}, {"--inspect", "--max-entries", "0", dir}, {"--inspect", "--max-expand", "0", dir}, {"--inspect", "--file-time", "0s", dir},
		{dir, "--inspect"}, {filepath.Join(dir, "missing")},
	} {
		if out, err := capture(t, append([]string{"relate", "--quiet"}, bad...)...); analyzecmd.ExitCode(err) != 1 || out != "" {
			t.Errorf("%v: %v\n%s", bad, err, out)
		}
	}
}
