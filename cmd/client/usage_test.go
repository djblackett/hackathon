package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A mistyped command once started an ordinary run, which copies files.
func TestUnknownCommandDoesNothing(t *testing.T) {
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.Mkdir(in, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(in, "a.md"), []byte("# Orchard irrigation plan\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runApp([]string{"client", "--input", in, "--output", out, "analyse", "x"})
	if err == nil || !strings.Contains(err.Error(), `unknown command "analyse"`) || !strings.Contains(err.Error(), "analyze") {
		t.Errorf("%v", err)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Error("a mistyped command wrote files")
	}
}
