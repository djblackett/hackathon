package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReuseOfCopiesChangesNoName(t *testing.T) {
	useTesseract(t, "")
	dir := folder(t)
	for from, to := range map[string][]string{"a.md": {"a-copy.md", "00.md", "a.dat", "noext", "A2.MD"}, "b.png": {"b.jpg", "0.png", "bare"}, "f.bin": {"f2.bin"}, "d-broken.png": {"d2.png", "d.bin"}} {
		b, err := os.ReadFile(filepath.Join(dir, from))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range to {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Equal size and other content.
	for _, name := range []string{"x1.txt", "x2.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# Minutes of meeting "+name[1:2]+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, profile := range []Profile{Fast, Balanced} {
		c, _ := setup(t, profile, "castle", `{"name":"castle on green hill"}`, "")
		c.Evidence = true
		plain := analyze(t, dir, c)
		c, _ = setup(t, profile, "castle", `{"name":"castle on green hill"}`, "")
		c.Evidence, c.Reuse = true, true
		spared := analyze(t, dir, c)
		if a, b := names(plain), names(spared); !slices.Equal(a, b) {
			t.Fatalf("%s:\n%q\n%q", profile, a, b)
		}
		// What is known about each file is the same too, apart from times.
		for i := range plain.Files {
			a, b := plain.Files[i].Evidence, spared.Files[i].Evidence
			a.Millis, b.Millis = 0, 0
			for _, s := range []*Suggestion{a, b} {
				if s.Visual != nil {
					s.Visual.Millis = 0
				}
				if s.Reading != nil {
					s.Reading.Millis = 0
				}
			}
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			if string(x) != string(y) {
				t.Errorf("%s %s:\n%s\n%s", profile, plain.Files[i].Path, x, y)
			}
		}
		if did(file(t, spared, "a.md"), StageOpen) != DidReuse || did(file(t, spared, "a.dat"), StageOpen) != DidRun || did(file(t, spared, "b.jpg"), StageMeasure) != DidReuse || did(file(t, spared, "x2.txt"), StageOpen) != DidRun {
			t.Errorf("%+v", spared.Summary.Stages)
		}
		if n := plain.Summary.Stages[StageOpen]; did(file(t, plain, "a.md"), StageOpen) != DidRun {
			t.Errorf("copies were spared without being asked to: %+v", n)
		}
	}
}
