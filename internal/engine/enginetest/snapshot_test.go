package enginetest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Each kind of change is told apart, with the path and the stage.
func TestASnapshotTellsChangesApart(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, filepath.FromSlash(name)) }
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(at(name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	still := func(name string) { // as if nobody had touched it
		t.Helper()
		if err := os.Chtimes(at(name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(at("sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"same", "sub/text", "sub/time", "sub/gone", "sub/swapped"} {
		write(name, "1234")
		still(name)
	}
	still("sub")
	w, err := NewWatch(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(stage string, want ...string) {
		t.Helper()
		got, err := w.After(stage)
		if err != nil {
			t.Fatal(err)
		}
		var some []string
		for _, c := range got {
			if c.Stage != stage {
				t.Errorf("stage %q", c.Stage)
			}
			some = append(some, c.What+" "+c.Path)
		}
		if strings.Join(some, ", ") != strings.Join(want, ", ") {
			t.Errorf("after %s: %v, want %v", stage, got, want)
		}
	}
	check("nothing")
	if _, err := os.ReadFile(at("same")); err != nil {
		t.Fatal(err)
	}
	check("reading")

	write("sub/text", "4321")
	still("sub/text")
	check("a change that hides its time and size", "content sub/text")
	if err := os.Chtimes(at("sub/time"), old, old.Add(time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	check("another time", "metadata sub/time")
	check("once is enough")
	if err := os.Remove(at("sub/gone")); err != nil {
		t.Fatal(err)
	}
	still("sub")
	write("sub/new", "")
	still("sub")
	check("added and removed", "removed sub/gone", "added sub/new")
	write("sub/other", "1234")
	still("sub/other")
	if err := os.Rename(at("sub/other"), at("sub/swapped")); err != nil {
		t.Fatal(err)
	}
	still("sub")
	check("the same contents in another file", "replaced sub/swapped")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(at("same"), 0o400); err != nil {
			t.Fatal(err)
		}
		check("a mode", "metadata same")
	}
	if err := os.Symlink(at("same"), at("sub/link")); err != nil {
		t.Log("links not tested:", err)
		return
	}
	still("sub")
	check("a link", "added sub/link")
}

func TestAFolderThatIsStillWrittenIsNoBaseline(t *testing.T) {
	dir := t.TempDir()
	go func() {
		time.Sleep(70 * time.Millisecond)
		_ = os.WriteFile(filepath.Join(dir, "late"), nil, 0o600)
	}()
	w, err := NewWatch(dir)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	late, err := w.After("the first stage")
	if err != nil || len(w.Unrest)+len(late) == 0 {
		t.Error(w.Unrest, late, err)
	}
	for _, c := range w.Unrest {
		if c.Stage != "preparation" {
			t.Error(c)
		}
	}
}
