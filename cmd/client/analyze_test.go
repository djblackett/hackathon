package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
)

// Both programs offer the same command. The other one tests it in full.
func TestAnalyzeCommandIsShared(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(notes, []byte("# Orchard irrigation plan\n\nThe pumps will be replaced.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer analyzecmd.UseForTests(nil, nil)()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	all := make(chan string)
	go func() { // a pipe holds little on Windows
		b, _ := io.ReadAll(r)
		all <- string(b)
	}()
	err = runApp([]string{"client", "analyze", "--quiet", "--vision-dir", t.TempDir(), notes})
	os.Stdout = old
	w.Close()
	out := <-all
	if err != nil || !strings.Contains(out, "propose=orchard-irrigation-plan.md level=specific basis=file review=confirm") {
		t.Fatalf("%v\n%s", err, out)
	}
	if !slices.ContainsFunc(commands(), func(c *cli.Command) bool { return c.Name == "relate" }) {
		t.Error("relate is missing")
	}
	// Nothing of the ordinary run happened.
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 1 {
		t.Errorf("%v", left)
	}
}
