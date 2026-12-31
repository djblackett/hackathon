package report

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadRefusesOtherReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	for text, ok := range map[string]bool{
		`{"entries":[]}`:                      true,
		`{"schema":"analysis-1","files":[]}`:  false,
		`{"version":1,"root":"a","items":[]}`: false,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}
