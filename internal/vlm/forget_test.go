package vlm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestForgottenWorkLeavesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal")
	j, err := OpenJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"facts|a", "text|a", "facts|b", "facts|a"} { // the last one replaces the first
		if err := j.Keep(k, "secret of "+k); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := j.Forget("facts|"); err != nil || n != 2 {
		t.Fatalf("%d, %v", n, err)
	}
	var s string
	if j.Recall("facts|a", &s) || !j.Recall("text|a", &s) || s != "secret of text|a" {
		t.Errorf("%q", s)
	}
	if err := j.Keep("facts|c", "new"); err != nil {
		t.Fatal(err)
	}
	j.Close()
	b, _ := os.ReadFile(path)
	if bytes.Contains(b, []byte("secret of facts")) || !bytes.Contains(b, []byte("secret of text|a")) {
		t.Errorf("%s", b)
	}
	if j, err = OpenJournal(path); err != nil || j.Damaged != 0 || !j.Recall("text|a", &s) || !j.Recall("facts|c", &s) || len(j.Stored("facts|")) != 1 {
		t.Errorf("%v, %+v", err, j)
	}
	j.Close()
	loose, _ := OpenJournal("")
	_ = loose.Keep("facts|a", 1)
	if n, err := loose.Forget("facts|"); n != 1 || err != nil || loose.Kept() != 0 {
		t.Errorf("%d %v", n, err)
	}
}
