package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
	"github.com/djblackett/bootdev-hackathon/internal/app"
)

func cutZIP(t *testing.T, name, data string) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	if w, err := z.Create(name); err != nil {
		t.Fatal(err)
	} else if _, err := w.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()[:strings.Index(b.String(), "PK\x01\x02")]
}

func TestRecoverCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	defer analyzecmd.UseForTests(nil, nil)()
	base := t.TempDir()
	in, out := filepath.Join(base, "in"), filepath.Join(base, "out")
	if err := os.Mkdir(in, 0o700); err != nil {
		t.Fatal(err)
	}
	letter := "Harbor Bridge Inspection Handbook\n\nEvery bolt near the walkway was tested before the winter.\n"
	mustWriteFile(t, filepath.Join(in, "box.zip"), cutZIP(t, "docs/letter.txt", letter))
	mustWriteFile(t, filepath.Join(in, "found.txt"), letter)

	text, err := capture(t, "recover", "--quiet", in)
	for _, want := range []string{"docs-letter.txt", "docs/letter.txt", "crc32", "Nothing was written", "--output"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if _, e := os.Lstat(out); err != nil || !os.IsNotExist(e) || t.Failed() {
		t.Fatalf("%v %v\n%s", err, e, text)
	}
	if text, err = capture(t, "recover", "--quiet", "--output", out, in); err != nil || !strings.Contains(text, "1 of 1 parts were written") {
		t.Fatalf("%v\n%s", err, text)
	}
	for _, bad := range [][]string{{}, {"--output", out, in}, {"--output", filepath.Join(in, "x"), in}, {"--output", "", in}, {"--kinds", "programs", in}, {"--workers", "0", in}, {filepath.Join(base, "none")}} {
		if text, err := capture(t, append([]string{"recover", "--quiet"}, bad...)...); analyzecmd.ExitCode(err) != 1 || text != "" {
			t.Errorf("%v: %v\n%s", bad, err, text)
		}
	}
	var r app.Rescue
	if text, err := capture(t, "recover", "--quiet", "--json", in); err != nil || json.Unmarshal([]byte(text), &r) != nil || r.Schema != app.RescueSchema || r.Output != "" {
		t.Errorf("%v\n%s", err, text)
	}

	// What was exported is marked wherever it turns up later.
	names := filepath.Join(base, "names.json")
	if _, err := capture(t, "analyze", "--quiet", "--vision-dir", t.TempDir(), "--report", names, in, out); err != nil {
		t.Fatal(err)
	}
	var a app.Analysis
	b, _ := os.ReadFile(names)
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	for _, f := range a.Files {
		if want := filepath.Base(f.Path) == "docs-letter.txt"; want != (f.Exported != nil) || want && (f.Exported.Part != "docs/letter.txt" || filepath.Base(f.Exported.Source) != "box.zip") {
			t.Errorf("%s: %+v", f.Path, f.Exported)
		}
	}
	review := filepath.Join(base, "review")
	if text, err := capture(t, "collections", "scan", "--quiet", "--vision-dir", t.TempDir(), "--dir", review, in, out); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	b, _ = os.ReadFile(filepath.Join(review, app.CollectionsFile))
	if !strings.Contains(string(b), "exported from a damaged file") {
		t.Errorf("%s", b)
	}
}
