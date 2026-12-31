package plan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadRefusesOtherReports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	for text, ok := range map[string]bool{
		`{"version":1,"root":"a","items":[]}`:         true,
		`{"root":"a","items":[]}`:                     true, // written by hand
		`{"version":2,"root":"a","items":[]}`:         false,
		`{"schema":"organization-1","items":[]}`:      false,
		`{"schema":"analysis-1","files":[]}`:          false,
		`{"version":1,"root":"a","items":[]} {"x":1}`: false,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}
