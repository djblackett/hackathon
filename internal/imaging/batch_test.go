package imaging

import (
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func TestMain(m *testing.M) { WorkerMain(); os.Exit(m.Run()) }

func collection(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	scene := busy(300, 200)
	small := image.NewNRGBA(image.Rect(0, 0, 150, 100))
	for y := range 100 {
		for x := range 150 {
			small.Set(x, y, scene.At(2*x, 2*y))
		}
	}
	for name, b := range map[string][]byte{
		"a.png": fixture(t, "text.png"), "b.dat": fixture(t, "text.png"), "same-scene.webp": fixture(t, "lossy.webp"), "other.jpg": encoded(t, "jpeg", busy(300, 200)),
		"wrong.gif": fixture(t, "progressive.jpg"), "cut.png": encoded(t, "png", scene)[:9000], "notes.txt": []byte("not a picture"), "bomb.png": append(pngHeader(60000, 60000, 8, 6), make([]byte, 64)...),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestScanReportsCollections(t *testing.T) {
	dir := collection(t)
	r, err := Scan(context.Background(), []string{dir}, Options{Workers: 3, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Entry{}
	for _, e := range r.Files {
		byName[filepath.Base(e.Path)] = e
	}
	if len(r.Files) != 8 || r.Summary.Files != 8 || r.Summary.Status["unknown"] != 1 || r.Summary.Status["limited"] != 1 || r.Summary.Status["partial"] != 1 {
		t.Fatalf("%+v", r.Summary)
	}
	if !byName["wrong.gif"].ExtensionMismatch || !byName["b.dat"].ExtensionMismatch || byName["a.png"].ExtensionMismatch || byName["notes.txt"].ExtensionMismatch {
		t.Errorf("mismatch flags: %+v", byName)
	}
	names := func(paths []string) string {
		var out []string
		for _, p := range paths {
			out = append(out, filepath.Base(p))
		}
		return strings.Join(out, " ")
	}
	if len(r.Exact) != 1 || names(r.Exact[0]) != "a.png b.dat" {
		t.Errorf("exact %v", r.Exact)
	}
	// Exact copies appear once here, represented by the first path.
	if len(r.Near) != 1 || names(r.Near[0]) != "a.png same-scene.webp wrong.gif" {
		t.Errorf("near %v", r.Near)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

// A crash, a hang or memory exhaustion costs one file, not the batch.
func TestScanSurvivesAParserThatHangs(t *testing.T) {
	dir := collection(t)
	r, err := Scan(context.Background(), []string{dir}, Options{Workers: 2, Timeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Files {
		if e.Analysis.Status != evidence.ImageDamaged || e.Analysis.Problem == "" {
			t.Fatalf("%+v", e)
		}
	}
}

func TestScanRejectsUnsafeSettingsAndLinks(t *testing.T) {
	for _, o := range []Options{{Workers: 0, Timeout: time.Second}, {Workers: 99, Timeout: time.Second}, {Workers: 1}} {
		if _, err := Scan(context.Background(), []string{t.TempDir()}, o); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(target, encoded(t, "png", busy(20, 20)), 0600); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(target, filepath.Join(dir, "link.png")) != nil {
		t.Skip("no symlinks here")
	}
	r, err := Scan(context.Background(), []string{dir}, Options{Workers: 1, Timeout: 10 * time.Second})
	if err != nil || len(r.Files) != 1 || r.Files[0].Analysis.Observed != nil {
		t.Fatalf("%+v %v", r.Files, err)
	}
}
