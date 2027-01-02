package bridge

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"weak"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
)

// full opens a complete made-up review.
func full(t testing.TB, o enginetest.Options) (*Review, int, enginetest.Made, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := enginetest.Write(t.Context(), dir, o)
	if err != nil {
		t.Fatal(err)
	}
	r := New(func() (string, error) { return dir, nil })
	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	return r, s.Session, m, dir
}

func first(n int) engine.Window { return engine.Window{Limit: n} }

func TestExplore(t *testing.T) {
	r, s, m, dir := full(t, enginetest.Options{Files: 600, Equal: 150, Hub: 60})
	before, _ := os.ReadDir(dir)

	groups, err := r.Duplicates(s, engine.CopyQuery{Window: first(50)})
	if err != nil || groups.Total != m.Copies {
		t.Fatal(groups.Total, err)
	}
	g, err := r.Copies(s, m.Equal, engine.Window{Offset: 100, Limit: 100})
	if err != nil || g.Members.Total != 150 || len(g.Members.Items) != 50 {
		t.Fatal(g.Members.Total, len(g.Members.Items), err)
	}

	d, err := r.Inspect(s, m.Borrower)
	if err != nil || d.Row.ID != m.Borrower || d.Kins[engine.KinCopy] != 1 || len(d.Offers) == 0 {
		t.Fatalf("%+v, %v", d, err)
	}
	o := d.Offers[0]
	if o.Source.ID != m.Lender || o.Source.Path == "" || o.Name != d.Row.Proposed || o.Strength == "" || o.Why == "" || len(o.Limits) == 0 {
		t.Errorf("the source of a borrowed name: %+v", o)
	}
	l, err := r.Link(s, o.Link, first(10))
	if err != nil || l.Members.Total != 2 || len(l.Evidence) == 0 {
		t.Errorf("%+v, %v", l, err)
	}
	p, err := r.Related(s, m.Hub, engine.KinSimilar, engine.Window{Offset: 50, Limit: 50})
	if err != nil || p.Total != 59 || len(p.Items) != 9 {
		t.Errorf("%d, %v", p.Total, err)
	}

	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Errorf("something was written: %v", after)
	}
}

// What the page sends is checked as if a stranger had sent it, and no answer
// repeats it.
func TestExploreRefuses(t *testing.T) {
	r, s, m, dir := full(t, enginetest.Options{Files: 200})
	secret := filepath.Join(dir, "names.json")
	calls := map[string]func(session int, id string, w engine.Window) error{
		"copies": func(n int, id string, w engine.Window) error { _, err := r.Copies(n, id, w); return err },
		"link":   func(n int, id string, w engine.Window) error { _, err := r.Link(n, id, w); return err },
		"related": func(n int, id string, w engine.Window) error {
			_, err := r.Related(n, id, engine.KinCopy, w)
			return err
		},
		"family":     func(n int, id string, w engine.Window) error { _, err := r.Family(n, id, w); return err },
		"steps":      func(n int, id string, w engine.Window) error { _, err := r.FamilySteps(n, id, w); return err },
		"collection": func(n int, id string, w engine.Window) error { _, err := r.Collection(n, id, w); return err },
	}
	for name, call := range calls {
		for _, id := range []string{"", secret, "../names.json", strings.Repeat("x", 1<<20)} {
			if err := call(s, id, first(1)); err == nil || id != "" && strings.Contains(err.Error(), id) {
				t.Errorf("%s %.40q: %v", name, id, err)
			}
		}
		for _, w := range []engine.Window{{Limit: 0}, {Limit: 101}, {Offset: -1, Limit: 1}, {Offset: 1 << 31, Limit: 1}} {
			good := m.Borrower
			switch name {
			case "link", "family", "steps":
				good = "versions-1"
			case "collection":
				p, err := r.Collections(s, engine.CollectionQuery{}, first(1))
				if err != nil {
					t.Fatal(err)
				}
				good = p.Items[0].ID
			}
			if err := call(s, good, first(1)); err != nil && name != "copies" { // it has none
				t.Errorf("%s refuses %q: %v", name, good, err)
			}
			if err := call(s, good, w); err == nil {
				t.Errorf("%s accepted %+v", name, w)
			}
		}
	}
	if _, err := r.Duplicates(s, engine.CopyQuery{Window: first(101)}); err == nil {
		t.Error("an endless page")
	}
	huge := strings.Repeat("x", 1<<20)
	lists := map[string]func(w engine.Window, text string) error{
		"files": func(w engine.Window, x string) error {
			_, err := r.Files(s, engine.FileQuery{Window: w, Reasons: []string{x}})
			return err
		},
		"families": func(w engine.Window, x string) error {
			_, err := r.Families(s, engine.FamilyQuery{Window: w, Text: x})
			return err
		},
		"collections": func(w engine.Window, x string) error {
			_, err := r.Collections(s, engine.CollectionQuery{Text: x}, w)
			return err
		},
	}
	for name, list := range lists {
		if err := list(first(1), "x"); err != nil {
			t.Error(name, err)
		}
		if list(first(101), "x") == nil || list(first(1), huge) == nil {
			t.Error(name, "has no limit")
		}
	}
	r.Close()
	if _, err := r.Overview(s); err != errStale {
		t.Error(err)
	}
	for name, call := range calls {
		if err := call(s, m.Borrower, first(1)); err != errStale {
			t.Errorf("%s after closing: %v", name, err)
		}
	}
	if _, err := r.Duplicates(s, engine.CopyQuery{Window: first(1)}); err != errStale {
		t.Error(err)
	}
}

// A report can hold a text of any length. The window must not get it.
func TestHugeAnswersStayOut(t *testing.T) {
	r, _, m, dir := full(t, enginetest.Options{Files: 200})
	r.Close()
	path := filepath.Join(dir, "relations.json")
	var all map[string]any
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	for _, x := range all["relations"].([]any) {
		if x := x.(map[string]any); x["from"] == m.Borrower {
			x["evidence"].([]any)[0].(map[string]any)["what"] = strings.Repeat("long ", 2<<20)
		}
	}
	b, _ = json.Marshal(all)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	summary, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	s := summary.Session
	p, err := r.Related(s, m.Borrower, engine.KinCopy, first(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Link(s, p.Items[0].ID, first(1)); err != errTooLarge {
		t.Error(err)
	}
}

// Queries, switches and closing at the same time never give an answer of
// another review.
func TestSwitchingDuringQueries(t *testing.T) {
	dirs := []string{t.TempDir(), t.TempDir()}
	sizes := []int{200, 300}
	for i, n := range sizes {
		if _, err := enginetest.Write(t.Context(), dirs[i], enginetest.Options{Files: n}); err != nil {
			t.Fatal(err)
		}
	}
	n := -1
	r := New(func() (string, error) { n++; return dirs[n%2], nil })
	var mu sync.Mutex
	want := map[int]int{} // files of a session
	var wait sync.WaitGroup
	done := make(chan struct{})
	for range 6 {
		wait.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				mu.Lock()
				session := rand.IntN(len(want)*2 + 2)
				files, known := want[session]
				mu.Unlock()
				p, err := r.Files(session, engine.FileQuery{Window: first(1)})
				if err == nil && known && p.Total != files {
					t.Errorf("session %d has %d files and not %d", session, p.Total, files)
				}
				_, _ = r.Duplicates(session, engine.CopyQuery{Window: first(10)})
				_, _ = r.Related(session, "a000000000000000", engine.KinCopy, first(10))
				_, _ = r.Inspect(session, "a000000000000000")
			}
		})
	}
	for i := range 30 {
		s, err := r.Open()
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		want[s.Session] = sizes[i%2]
		mu.Unlock()
		if p, err := r.Files(s.Session, engine.FileQuery{Window: first(1)}); err != nil || p.Total != sizes[i%2] {
			t.Errorf("%d, %v", p.Total, err)
		}
	}
	close(done)
	wait.Wait()
}

// A large review takes hundreds of megabytes. Go would keep them until it needs
// memory again, which can be never in a window that waits for a person.
func TestClosingGivesMemoryBack(t *testing.T) {
	r, _, _, _ := full(t, enginetest.Options{Files: 2000})
	c := weak.Make(r.catalog)
	r.Close()
	for end := time.Now().Add(5 * time.Second); c.Value() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the closed review is still in memory")
		}
	}
}
