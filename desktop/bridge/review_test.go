package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
)

func fixture(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	if parent := os.Getenv("EXPORT_REVIEW_FIXTURES"); parent != "" && os.Getenv("MEASURE_REVIEW") != "" {
		var err error
		dir, err = os.MkdirTemp(parent, fmt.Sprintf("review-%d-", n))
		if err != nil {
			t.Fatal(err)
		}
		t.Log("Synthetic review", dir)
	}
	f, err := os.Create(filepath.Join(dir, "names.json"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, `{"schema":"analysis-1","complete":false,"incomplete":["reader unavailable"],"files":[`)
	for i := 0; i < n; i++ {
		if i != 0 {
			fmt.Fprint(f, ",")
		}
		stem := []string{"Résumé", "写真", "invoice", "<img onerror=alert(1)>", "notes"}[i%5]
		if i%21 == 0 {
			stem = strings.Repeat("long folder/", 22) + stem
		}
		format := []string{"pdf", "jpeg", "unknown"}[i%3]
		row := map[string]any{"id": fmt.Sprint(i), "path": fmt.Sprintf("%s-%06d.bin", stem, i), "format": format, "bytes": n - i, "sha256": fmt.Sprintf("%064x", i/3), "proposal": map[string]any{"filename": fmt.Sprintf("report-%d", i), "support": []string{"title"}, "confidence": []string{"high", "low", ""}[i%3]}}
		if i%13 == 0 {
			row["notRead"] = "no reader"
		}
		if i%17 == 0 {
			row["damage"] = "broken"
		}
		if err := json.NewEncoder(f).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Fprint(f, "]}")
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}
func TestReview(t *testing.T) {
	dir := fixture(t, 103)
	r := New(func() (string, error) { return dir, nil })
	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	q := engine.FileQuery{Window: engine.Window{Limit: 50}, Text: "写真"}
	page, err := r.Files(s.Session, q)
	if err != nil || page.Total != 21 || len(page.Items) != 21 {
		t.Fatal(page.Total, err)
	}
	wire, _ := json.Marshal(page.Items[0])
	if !strings.Contains(string(wire), `"proposed":"report-`) {
		t.Fatal(string(wire))
	}
	d, err := r.Inspect(s.Session, page.Items[0].ID)
	if err != nil || len(d.Support) != 1 {
		t.Fatal(d, err)
	}
	if _, err := r.Inspect(s.Session, "../../secret"); err == nil {
		t.Fatal("unknown id")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	dir = fixture(t, 0)
	next, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Files(s.Session, q); err == nil {
		t.Fatal("old session")
	}
	empty, err := r.Files(next.Session, q)
	if err != nil || empty.Total != 0 {
		t.Fatal(err)
	}
	r.Close()
	if _, err := r.Inspect(next.Session, "0"); err == nil {
		t.Fatal("closed")
	}
	dir = t.TempDir()
	if _, err := r.Open(); err == nil {
		t.Fatal("missing analysis")
	}
	if err := os.Symlink(filepath.Join(fixture(t, 1), "names.json"), filepath.Join(dir, "names.json")); err != nil {
		t.Skip(err)
	}
	if _, err := r.Open(); err == nil {
		t.Fatal("followed link")
	}
}

func TestMeasure(t *testing.T) {
	if os.Getenv("MEASURE_REVIEW") == "" {
		t.Skip("opt in")
	}
	for _, n := range []int{0, 32, 10000, 100000} {
		dir := fixture(t, n)
		r := New(func() (string, error) { return dir, nil })
		for run := 0; run < 3; run++ {
			r.Close()
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			s, err := r.Open()
			if err != nil {
				t.Fatal(err)
			}
			opened := time.Now()
			q := engine.FileQuery{Window: engine.Window{Limit: 50}}
			list := func() time.Duration {
				start := time.Now()
				page, err := r.Files(s.Session, q)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = json.Marshal(page); err != nil {
					t.Fatal(err)
				}
				return time.Since(start).Round(time.Microsecond)
			}
			first := list()
			q.Text = "写真"
			search := list()
			q.Text = ""
			q.Sort = engine.ByName
			sort := list()
			q.Sort = engine.ByPath
			yes := true
			q.NotRead = &yes
			filter := list()
			startDetail := time.Now()
			if n > 0 {
				if _, err := r.Inspect(s.Session, "0"); err != nil {
					t.Fatal(err)
				}
			}
			detail := time.Since(startDetail)
			runtime.GC()
			runtime.ReadMemStats(&after)
			t.Log(n, run, opened.Sub(start), first, search, sort, filter, detail, (int64(after.HeapAlloc)-int64(before.HeapAlloc))>>20)
			runtime.KeepAlive(r)
		}
	}
}

func TestSelectionAndReadOnlyJob(t *testing.T) {
	dir := ""
	r := New(func() (string, error) { return dir, nil })
	if s, err := r.Open(); err != nil || s != nil {
		t.Fatal("cancel", s, err)
	}

	dir = fixture(t, 3)
	private := filepath.Join(t.TempDir(), "missing-source")
	job := filepath.Join(dir, engine.JobFile)
	data, err := json.Marshal(engine.Record{Schema: engine.JobSchema, Roots: []string{private}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(job, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := r.Open()
	if err != nil || s.Complete || len(s.Roots) != 1 || s.Roots[0] != private {
		t.Fatal(s, err)
	}
	if _, err := r.Files(s.Session, engine.FileQuery{Window: engine.Window{Limit: 101}}); err == nil {
		t.Fatal("unbounded page")
	}
	if _, err := r.Inspect(s.Session, private); err == nil || strings.Contains(err.Error(), private) {
		t.Fatal("id used as a path or disclosed in error")
	}
	r.Close()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal("job lock or other write", files, err)
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, bad := range []string{"{}", `{"schema":"job-99"}`, "{"} {
		if err := os.WriteFile(job, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Open(); err == nil || strings.Contains(err.Error(), dir) {
			t.Fatal("invalid job", err)
		}
	}
}

func TestOpeningInterruptedByClose(t *testing.T) {
	dir := fixture(t, 1)
	started := make(chan struct{})
	resume := make(chan struct{})
	r := New(func() (string, error) {
		close(started)
		<-resume
		return dir, nil
	})
	done := make(chan error, 1)
	go func() { _, err := r.Open(); done <- err }()
	<-started
	r.Close()
	close(resume)
	if err := <-done; err == nil {
		t.Fatal("reopened after close")
	}
}

// TestCatalogBaseline holds the standalone engine after opening one report.
// A separate process makes the RSS sample independent of the fixture generator.
func TestCatalogBaseline(t *testing.T) {
	dir := os.Getenv("MEASURE_CATALOG_DIR")
	if dir == "" {
		t.Skip("opt in")
	}
	c, err := engine.At(dir).OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	page, err := c.Files(engine.FileQuery{Window: engine.Window{Limit: 50}})
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	t.Log("files", page.Total, "heap bytes", stats.HeapAlloc)
	time.Sleep(2 * time.Second)
	runtime.KeepAlive(c)
}
