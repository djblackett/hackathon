package bridge

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
)

func TestMain(m *testing.M) { engine.WorkerMain(); m.Run() }

// unchanged fails the test for every change since the last call.
func unchanged(t *testing.T, w *enginetest.Watch, stage string) {
	t.Helper()
	some, err := w.After(stage)
	if err != nil {
		t.Fatal(stage, err)
	}
	for _, c := range some {
		t.Error(c)
	}
}

func watch(t *testing.T, dirs ...string) *enginetest.Watch {
	t.Helper()
	w, err := enginetest.NewWatch(dirs...)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range w.Unrest {
		t.Log("before the test, and not by the program:", c)
	}
	return w
}

// browse asks for everything that the page can ask for, and returns how many
// answers it got. Refusals are fine, as the reports may be nonsense.
func browse(r *Review, session int, most int) (answers int) {
	got := func(err error) bool {
		if err == nil {
			answers++
		}
		return err == nil
	}
	w := engine.Window{Limit: 50}
	yes := true
	_, err := r.Overview(session)
	got(err)
	var ids []string
	for _, q := range []engine.FileQuery{{Window: w}, {Window: w, Text: "a", Sort: engine.ByName, Descending: true}, {Window: w, Related: &yes}, {Window: w, Several: &yes}, {Window: w, Unsettled: &yes, Sort: engine.ByType}} {
		p, err := r.Files(session, q)
		got(err)
		for _, f := range p.Items[:min(len(p.Items), most)] {
			ids = append(ids, f.ID)
		}
	}
	var links []string
	for _, id := range ids {
		_, err := r.Inspect(session, id)
		got(err)
		_, err = r.Copies(session, id, w)
		got(err)
		p, err := r.Related(session, id, "", w)
		got(err)
		for _, l := range p.Items[:min(len(p.Items), 3)] {
			links = append(links, l.ID)
		}
	}
	for _, id := range links {
		_, err := r.Link(session, id, w)
		got(err)
	}
	_, err = r.Duplicates(session, engine.CopyQuery{Window: w, Text: "a", Sort: engine.ByTotal})
	got(err)
	for _, q := range []engine.FamilyQuery{{Window: w}, {Window: w, Sort: engine.ByFiles, Descending: true}, {Window: w, Text: "a", Contradictory: &yes}} {
		p, err := r.Families(session, q)
		got(err)
		for _, f := range p.Items[:min(len(p.Items), most)] {
			_, err := r.Family(session, f.ID, w)
			got(err)
			_, err = r.FamilySteps(session, f.ID, w)
			got(err)
		}
	}
	for _, q := range []engine.CollectionQuery{{}, {Sort: engine.ByFiles, Descending: true, Anywhere: true, Text: "a"}, {Doubtful: true}, {Overlapping: true}} {
		p, err := r.Collections(session, q, w)
		got(err)
		for _, c := range p.Items[:min(len(p.Items), most)] {
			_, err := r.Collection(session, c.ID, w)
			got(err)
			_, err = r.Files(session, engine.FileQuery{Window: w, Collection: c.ID})
			got(err)
		}
	}
	return answers
}

// crash makes a fault that the window would survive fail the test.
func crash(t *testing.T, about func() string) {
	old := crashed
	crashed = func(why any) {
		stack := make([]byte, 4000)
		t.Errorf("%s: %v\n%s", about(), why, stack[:runtime.Stack(stack, false)])
	}
	t.Cleanup(func() { crashed = old })
}

// Opening, every question, switching and closing leave the reports and the
// files that they are about as they were.
func TestBrowsingChangesNothing(t *testing.T) {
	crash(t, func() string { return "browsing" })
	parent := t.TempDir()
	source, large, real := filepath.Join(parent, "source"), filepath.Join(parent, "large"), filepath.Join(parent, "real")
	for _, d := range []string{source, real} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := enginetest.Write(t.Context(), large, enginetest.Options{Files: 600, Equal: 50, Hub: 50, Family: 100}); err != nil {
		t.Fatal(err)
	}
	// A review about files that exist.
	names := map[string]any{"schema": "analysis-1", "complete": true}
	var files []map[string]any
	for i := range 20 {
		path := filepath.Join(source, fmt.Sprintf("写真 %02d.txt", i))
		if err := os.WriteFile(path, []byte(fmt.Sprint("contents ", i/2)), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, map[string]any{"id": fmt.Sprintf("a%015x", i), "path": path, "bytes": 10, "format": "text/plain", "sha256": fmt.Sprintf("%064x", i/2), "proposal": map[string]any{"filename": "notes.txt", "confidence": "high"}})
	}
	names["files"] = files
	put(t, filepath.Join(real, "names.json"), names)
	job, _ := json.Marshal(engine.Record{Schema: engine.JobSchema, Roots: []string{source}})
	if err := os.WriteFile(filepath.Join(real, engine.JobFile), job, 0o600); err != nil {
		t.Fatal(err)
	}

	w := watch(t, source, large, real)
	n := 0
	dirs := []string{large, real}
	r := New(func() (string, error) { n++; return dirs[(n-1)%2], nil })
	for round := range 4 {
		stage := func(s string) string { return fmt.Sprintf("round %d, %s %s", round, s, filepath.Base(dirs[(n-1)%2])) }
		s, err := r.Open()
		if err != nil {
			t.Fatal(err)
		}
		unchanged(t, w, stage("opening"))
		if got := browse(r, s.Session, 20); got < 40 {
			t.Errorf("only %d answers", got)
		}
		unchanged(t, w, stage("browsing"))
		if round%2 == 1 { // else the next opening switches
			r.Close()
			unchanged(t, w, stage("closing"))
		}
	}
}

// put writes a report as the programs do: the schema first, records last. The
// reader refuses another order.
func put(t *testing.T, path string, report map[string]any) {
	t.Helper()
	keys := slices.SortedFunc(maps.Keys(report), func(a, b string) int {
		rank := func(k string) int {
			if k == "schema" {
				return 0
			}
			if k == "files" {
				return 2
			}
			return 1
		}
		return cmp.Or(rank(a)-rank(b), strings.Compare(a, b))
	})
	var out bytes.Buffer
	for i, k := range keys {
		b, err := json.Marshal(report[k])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%c%q:%s", "{,"[min(i, 1)], k, b)
	}
	out.WriteByte('}')
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// spoil changes some values of a report in the ways that a broken or a hostile
// writer would. Most keep their type, as the readers refuse the others at once.
func spoil(r *rand.Rand, x any, texts *[]string) any {
	hit := r.IntN(25) == 0
	if hit && r.IntN(3) == 0 {
		return nil
	}
	if hit && r.IntN(300) == 0 {
		return []any{[]any{}, map[string]any{}, "", 7.0, true}[r.IntN(5)]
	}
	switch x := x.(type) {
	case string:
		if len(*texts) < 5000 {
			*texts = append(*texts, x)
		}
		if hit {
			return (*texts)[r.IntN(len(*texts))] // an id or a word of another place
		}
	case float64:
		if hit {
			return []any{-1.0, 0.0, 1.0, 1e9, 1e15}[r.IntN(5)]
		}
	case []any:
		for i := range x {
			x[i] = spoil(r, x[i], texts)
		}
		if hit && len(x) > 0 {
			return append(x, x[r.IntN(len(x))])
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if r.IntN(100) == 0 {
				delete(x, k)
			} else {
				x[k] = spoil(r, x[k], texts)
			}
		}
	}
	return x
}

// Reports that contradict themselves and each other are refused or shown, and
// neither crash the window, keep it busy nor change a file.
func TestSpoiledReports(t *testing.T) {
	good := t.TempDir()
	if _, err := enginetest.Write(t.Context(), good, enginetest.Options{Files: 300, Family: 20}); err != nil {
		t.Fatal(err)
	}
	reports := []string{"names.json", "relations.json", "combined.json", "collections.json"}
	seeds := uint64(150)
	if testing.Short() {
		seeds = 10
	}
	crash(t, func() string { return "one of the spoiled reviews" })
	var opened atomic.Int64
	t.Run("seeds", func(t *testing.T) {
		for seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				if spoiled(t, good, reports, rand.New(rand.NewPCG(seed, 7))) {
					opened.Add(1)
				}
			})
		}
	})
	t.Log(opened.Load(), "of", seeds, "spoiled reviews could be opened")
	if opened.Load() < int64(seeds)/4 {
		t.Error("most reviews were refused, so little was browsed")
	}
}

// spoiled browses one review whose reports were changed at random.
func spoiled(t *testing.T, good string, reports []string, r *rand.Rand) (opened bool) {
	dir := t.TempDir()
	which := r.IntN(len(reports))
	for i, name := range reports {
		b, err := os.ReadFile(filepath.Join(good, name))
		if err != nil {
			t.Fatal(err)
		}
		if i == which || r.IntN(4) == 0 {
			var x map[string]any
			if err := json.Unmarshal(b, &x); err != nil {
				t.Fatal(err)
			}
			// Only some records, so that most reports still have the right shape.
			put(t, filepath.Join(dir, name), spoilSome(r, x))
		} else if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := watch(t, dir)
	begin := time.Now()
	review := New(func() (string, error) { return dir, nil })
	if s, err := review.Open(); err == nil {
		opened = true
		browse(review, s.Session, 15)
	} else if strings.Contains(err.Error(), dir) {
		t.Error("tells a path:", err)
	}
	review.Close()
	if took := time.Since(begin); took > 30*time.Second {
		t.Error("took", took)
	}
	unchanged(t, w, "browsing")
	return opened
}

func spoilSome(r *rand.Rand, report map[string]any) map[string]any {
	texts := []string{"../../names.json"}
	for k, v := range report {
		list, ok := v.([]any)
		if _, lent := report["offers"]; !ok || lent && k == "files" { // these only count offers, and a wrong number is refused
			continue
		}
		for range 1 + r.IntN(len(list)/4+1) {
			if len(list) > 0 {
				i := r.IntN(len(list))
				list[i] = keep(list[i], spoil(r, list[i], &texts))
			}
		}
		report[k] = list
	}
	return report
}

// keep leaves a record a record, which the readers insist on.
func keep(old, now any) any {
	if _, ok := old.(map[string]any); ok {
		if _, ok := now.(map[string]any); !ok {
			return old
		}
	}
	return now
}

// Paths of a report are texts. None is opened, whatever it looks like, and each
// arrives as it was written.
func TestPathsAreOnlyTexts(t *testing.T) {
	crash(t, func() string { return "paths" })
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret of another file"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "review")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	paths := []string{outside, `C:\Users\somebody\notes.txt`, `C:notes.txt`, `\\server.invalid\share\a.txt`, `//server.invalid/share/a.txt`, `\\?\C:\long\a.txt`, `\\.\PhysicalDrive0`, `\\.\pipe\name`, `CON`, `folder\NUL.txt`, `a.txt:stream`, `trailing. `, `..\..\names.json`, "../outside.txt", "line\nbreak", "\u202egnp.exe", strings.Repeat(`very long\`, 4000), "nul\x00byte"}
	var files []map[string]any
	for i, p := range paths {
		files = append(files, map[string]any{"id": fmt.Sprintf("a%015x", i), "path": p, "bytes": 1, "sha256": fmt.Sprintf("%064x", i)})
	}
	put(t, filepath.Join(dir, "names.json"), map[string]any{"schema": "analysis-1", "complete": true, "files": files})
	w := watch(t, parent)
	r := New(func() (string, error) { return dir, nil })
	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range paths {
		d, err := r.Inspect(s.Session, fmt.Sprintf("a%015x", i))
		if err != nil || d.Row.Path != p {
			t.Errorf("%.40q arrives as %.40q, %v", p, d.Row.Path, err)
		}
		if b, _ := json.Marshal(d); strings.Contains(string(b), "secret of") {
			t.Errorf("%q was read", p)
		}
		if len(p) <= mostID {
			if _, err := r.Inspect(s.Session, p); err == nil {
				t.Errorf("%q passed for an id", p)
			}
		}
	}
	r.Close()
	unchanged(t, w, "paths")
	for _, bad := range []string{"review", "./review", "../review", "."} {
		r := New(func() (string, error) { return bad, nil })
		if _, err := r.Open(); err == nil {
			t.Errorf("opened %q", bad)
		}
	}
}

// Links and folders in place of a report are refused, and what they lead to is
// left alone. Windows lets every account make junctions, but not symbolic links.
func TestLinksAreRefused(t *testing.T) {
	good := fixture(t, 5)
	parent := t.TempDir()
	link := map[string]func(to, at string) error{"symbolic link": os.Symlink}
	if runtime.GOOS == "windows" {
		link["junction"] = func(to, at string) error {
			if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, to).CombinedOutput(); err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			return nil
		}
	}
	for kind, connect := range link {
		t.Run(kind, func(t *testing.T) {
			name := strings.ReplaceAll(kind, " ", "-")
			at := filepath.Join(parent, name)
			if err := connect(good, at); err != nil {
				t.Skip("this account may not make one, so this was not tested:", err)
			}
			through := filepath.Join(parent, name+"-review")
			if err := os.Mkdir(through, 0o700); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(good, "names.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(through, "names.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := connect(good, filepath.Join(through, "relations.json")); err != nil {
				t.Fatal(err)
			}
			w := watch(t, good, parent)
			for _, dir := range []string{at, through} {
				r := New(func() (string, error) { return dir, nil })
				if _, err := r.Open(); err != errInvalid {
					t.Errorf("%s: %v", filepath.Base(dir), err)
				}
			}
			unchanged(t, w, kind)
		})
	}
}

// A report that is exchanged for a link after the review was opened is not read.
func TestAReportExchangedLater(t *testing.T) {
	dir := fixture(t, 5)
	r := New(func() (string, error) { return dir, nil })
	s, err := r.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Inspect(s.Session, "1"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "names.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(b), "title", "TITLE")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Inspect(s.Session, "1"); err == nil {
		t.Log("a change of the same length is read as it is now; the row stays the old one")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Inspect(s.Session, "1"); err != errStale {
		t.Error(err)
	}
}
