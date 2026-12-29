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
)

func TestCombineCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	defer analyzecmd.UseForTests(nil, nil)()
	dir, out := t.TempDir(), t.TempDir()
	things := strings.Fields("bolt cable girder rivet pylon railing walkway lamp drain hinge anchor beam plate sensor gauge ladder")
	body := func(n string) string {
		text := "# Harbor Bridge Inspection Handbook\n\nVersion " + n + "\n\n"
		for i, x := range things {
			text += "The " + x + " near the " + things[(i*5+3)%16] + " was tested before the " + things[(i*7+1)%16] + ", and its " + things[(i*3+2)%16] + " was replaced by hand.\n\n"
		}
		return text + "End of the chapter about version " + n + ".\n"
	}
	mustWriteFile(t, filepath.Join(dir, "a.md"), body("1.0"))
	mustWriteFile(t, filepath.Join(dir, "b.md"), body("2.0"))
	mustWriteFile(t, filepath.Join(dir, "c.txt"), strings.TrimPrefix(body("1.0"), "# "))
	names, relations, report := filepath.Join(out, "names.json"), filepath.Join(out, "relations.json"), filepath.Join(out, "combined.json")
	if _, err := capture(t, "analyze", "--quiet", "--reuse-copies", "--vision-dir", t.TempDir(), "--report", names, dir); err != nil {
		t.Fatal(err)
	}
	if text, err := capture(t, "relate", "--quiet", "--from", names, "--versions", "--stated", "--report", relations); err != nil || !strings.Contains(text, "version 2.0") {
		t.Fatalf("%v\n%s", err, text)
	}
	args := []string{"combine", "--quiet", "--from", names, "--relations", relations, "--report", report}
	text, err := capture(t, args...)
	for _, want := range []string{"to tell versions apart: harbor-bridge-inspection-handbook-version-2", "by itself: harbor-bridge-inspection-handbook.md", "no file was renamed"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if err != nil || t.Failed() {
		t.Fatalf("%v\n%s", err, text)
	}
	b, err := os.ReadFile(report)
	var r app.Combination
	if err != nil || json.Unmarshal(b, &r) != nil || r.Schema != app.CombinationSchema || !r.Complete {
		t.Fatalf("%v\n%s", err, b)
	}
	if st, err := os.Stat(report); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the report is not private: %v", err)
	}
	if _, err := capture(t, args...); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Errorf("a report was replaced: %v", err)
	}
	for _, bad := range [][]string{{}, {"--from", names, dir}, {"--from", report}, {"--from", names, "--relations", names}, {"--from", names, "--verify", "x"}, {"--from", names, "--workers", "0"}, {"--from", names, "--name-bytes", "0"}, {"--from", filepath.Join(dir, "none")}} {
		if text, err := capture(t, append([]string{"combine", "--quiet"}, bad...)...); analyzecmd.ExitCode(err) != 1 || text != "" {
			t.Errorf("%v: %v\n%s", bad, err, text)
		}
	}
	if err := os.Remove(filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	if text, err := capture(t, "combine", "--quiet", "--from", names, "--relations", relations); analyzecmd.ExitCode(err) != 3 || !strings.Contains(text, "no longer there") {
		t.Errorf("%v\n%s", err, text)
	}
	// Without --versions there is nothing to state.
	if _, err := capture(t, "relate", "--quiet", "--stated", dir); err == nil {
		t.Error("--stated was accepted alone")
	}
}
