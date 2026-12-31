package main

import (
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
)

func TestUsageErrorsAreShortAndHaveStatusOne(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"analyse", "x"}, []string{`unknown command "analyse"`, `"analyze"`}},
		{[]string{"zzz"}, []string{`unknown command "zzz"`, "--help"}},
		{[]string{"analyze", "--profil", "deep", "x"}, []string{"-profil", "recovername analyze --help"}},
		{[]string{"collections", "lst"}, []string{`unknown command "lst"`, `"list"`}},
		{[]string{"collections", "list", "--limit", "x"}, []string{"limit", "recovername collections list --help"}},
	} {
		out, err := capture(t, c.args...)
		if err == nil || analyzecmd.ExitCode(err) != 1 || out != "" {
			t.Errorf("%q: %v, printed %d bytes", c.args, err, len(out))
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%q: %q does not mention %q", c.args, err, w)
			}
		}
	}
	out, err := capture(t, "--help")
	if err != nil || !strings.Contains(out, "Find names and groups") || !strings.Contains(out, "exit status") || strings.Index(out, "collections") > strings.Index(out, "duplicates") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestDoctorShowsTheLocalAnalysis(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	defer analyzecmd.UseForTests(nil, nil)()
	out, err := capture(t, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Recovername doctor", "For analyze and collections scan", "ocr", "labels", "describe", "memory free:", "nothing is downloaded"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in\n%s", want, out)
		}
	}
	if strings.Contains(out, "pages must be") {
		t.Errorf("a wrong reason:\n%s", out)
	}
}
