package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
)

func put(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// collection holds one of each relation.
func collection(t *testing.T) string {
	dir := t.TempDir()
	picture := partstest.JPEG(1, "", nil)
	own := partstest.JPEG(2, partstest.XMP("xmp.did:holiday-1", "xmp.iid:holiday-1", "", "", ""), nil)
	put(t, dir, map[string][]byte{
		"a/holiday.jpg": picture, "b/f001.doc": picture, "c/f002": picture,
		"a/minutes.docx": partstest.Docx("Minutes", partstest.E("image1.jpeg", picture)),
		"d/f003.jpg":     own, "d/f004.xmp": []byte(partstest.XMP("xmp.did:holiday-1", "xmp.iid:holiday-1", "", "", "")),
		"a/readme.txt": []byte("one text"), "b/readme.txt": []byte("another text"),
		"e/empty": nil, "e/empty.txt": nil,
	})
	return dir
}

// tree is everything about a folder that a read-only run must leave alone.
func tree(t *testing.T, dir string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := os.Lstat(p) // a folder listing can be out of date on Windows
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v %s", p, st.Mode(), st.ModTime())
		if st.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(" %x", b)
		}
		out = append(out, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func scan() RelateScan { return RelateScan{Inspect: true, Limits: parts.Defaults, Workers: 4} }

// roomy is a computer with enough free memory. A report says how much of it a
// run was given, and with the real amount two equal runs differ whenever other
// programs are busy.
func roomy(context.Context) resources.Free {
	return resources.Free{Memory: 1 << 20, Commit: 1 << 20, Disk: 1 << 20, GPU: resources.Unknown}
}

func relateFolder(t *testing.T, c RelateScan, roots ...string) Relations {
	t.Helper()
	if c.Free == nil {
		c.Free = roomy
	}
	r, err := Relate(context.Background(), roots, c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// told lists relations by the names of the files, without the folder.
func told(t *testing.T, dir string, r Relations) (out []string) {
	t.Helper()
	paths := map[string]string{}
	for _, f := range r.Files {
		name, err := filepath.Rel(dir, f.Path)
		if err != nil || f.ID == "" {
			t.Fatalf("%+v", f)
		}
		paths[f.ID] = filepath.ToSlash(name)
	}
	name := func(id string) string {
		if paths[id] == "" {
			t.Errorf("the report does not list the file %q", id)
		}
		return paths[id]
	}
	for _, g := range r.Copies {
		var all []string
		for _, id := range g.Files {
			all = append(all, name(id))
		}
		out = append(out, "copies "+strings.Join(all, " "))
	}
	for _, x := range r.Relations {
		out = append(out, string(x.Strength)+" "+name(x.From)+" "+string(x.Type)+" "+name(x.To))
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

func TestRelateFolder(t *testing.T) {
	dir := collection(t)
	before := tree(t, dir)
	r := relateFolder(t, scan(), dir)
	same(t, told(t, dir, r), "copies a/holiday.jpg b/f001.doc c/f002", "proven a/minutes.docx holds a/holiday.jpg", "likely d/f004.xmp describes d/f003.jpg")
	if !r.Complete || r.Schema != RelationsSchema || r.Summary.Empty != 2 || r.Summary.Files != 10 || r.Copies[0].Stored != 3 || r.Copies[0].Look == "" || len(r.Unsupported) == 0 || r.Versions["parts"] == "" {
		t.Errorf("%+v", r)
	}
	if !slices.Equal(before, tree(t, dir)) {
		t.Error("a file was changed")
	}
	b, _ := json.Marshal(r)
	if text := string(b); strings.Contains(text, "holiday-1") || strings.Contains(text, "one text") || strings.Contains(text, `"sha256":`) {
		t.Errorf("the report holds private values: %s", text)
	}
	c := scan()
	if c.Digests = true; relateFolder(t, c, dir).Copies[0].SHA256 == "" {
		t.Error("checksums were asked for")
	}
}

func TestRelateWithoutLookingInside(t *testing.T) {
	dir := collection(t)
	c := scan()
	c.Inspect = false
	r := relateFolder(t, c, dir)
	same(t, told(t, dir, r), "copies a/holiday.jpg b/f001.doc c/f002")
	if len(r.NotLooked) == 0 || !strings.Contains(r.NotLooked[0], "--inspect") || r.Summary.Looked != 0 || !r.Complete {
		t.Errorf("%+v", r)
	}
	// Only files that share their size had to be read.
	if r.Hashed != 3 || r.Summary.Unique != 5 {
		t.Errorf("%d files were read, %d unique", r.Hashed, r.Summary.Unique)
	}
}

func report(t *testing.T, dir string) string {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	s, _ := setup(t, Fast, "", "", "")
	s.Free = enough
	a, err := Analyze(t.Context(), []string{dir}, s)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRelateFromReport(t *testing.T) {
	dir := collection(t)
	c := scan()
	c.Reports = []string{report(t, dir)}
	r := relateFolder(t, c)
	same(t, told(t, dir, r), "copies a/holiday.jpg b/f001.doc c/f002", "proven a/minutes.docx holds a/holiday.jpg", "likely d/f004.xmp describes d/f003.jpg")
	// Ids are those of the analysis, so that both reports fit together.
	var a Analysis
	b, _ := os.ReadFile(c.Reports[0])
	if json.Unmarshal(b, &a) != nil || !slices.ContainsFunc(a.Files, func(f Analyzed) bool { return f.ID == r.Copies[0].Files[0] }) {
		t.Error("the ids differ from those in the analysis")
	}

	// The files may be gone when nothing has to be opened.
	c.Inspect = false
	if err := os.RemoveAll(filepath.Join(dir, "c")); err != nil {
		t.Fatal(err)
	}
	r = relateFolder(t, c)
	same(t, told(t, dir, r), "copies a/holiday.jpg b/f001.doc c/f002")
	if r.Copies[0].Reclaimable != nil || r.Hashed != 0 || len(r.NotLooked) < 2 {
		t.Errorf("%+v", r)
	}

	// Old checksums are not used for files that changed since.
	put(t, dir, map[string][]byte{"b/f001.doc": []byte("something else")})
	c.Inspect = true
	r = relateFolder(t, c)
	if len(r.Copies) != 0 || len(r.Unread) != 2 || !strings.Contains(r.Unread[0].Why+r.Unread[1].Why, "changed") || !strings.Contains(r.Unread[0].Why+r.Unread[1].Why, "no longer") {
		t.Errorf("%+v", r.Unread)
	}
}

func TestRelateRefusesOtherReports(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string][]byte{"plan.json": []byte(`{"schema":"analysis-1","estimate":{"files":3}}`), "other.json": []byte(`{"schema":"analysis-9"}`), "text": []byte("no JSON")})
	for _, name := range []string{"plan.json", "other.json", "text", "missing"} {
		c := scan()
		c.Reports = []string{filepath.Join(dir, name)}
		if _, err := Relate(context.Background(), nil, c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	c := scan()
	c.Reports = []string{filepath.Join(dir, "plan.json")}
	if _, err := Relate(context.Background(), []string{dir}, c); err == nil {
		t.Error("files and a report together were accepted")
	}
	if _, err := Relate(context.Background(), nil, scan()); err == nil {
		t.Error("nothing to do was accepted")
	}
}

func TestHardLinksAreOneFile(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, map[string][]byte{"a": partstest.PNG(1), "b": partstest.PNG(1)})
	if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "c")); err != nil {
		t.Skip(err)
	}
	g := relateFolder(t, scan(), dir).Copies[0]
	if len(g.Files) != 3 || g.Stored != 2 || len(g.Linked) != 1 || len(g.Linked[0]) != 2 || g.Reclaimable == nil || *g.Reclaimable != g.Bytes || g.Spare != 2*g.Bytes {
		t.Errorf("%+v", g)
	}
}

func TestLinksAndSpecialFilesAreNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a privilege")
	}
	dir := t.TempDir()
	put(t, dir, map[string][]byte{"a": partstest.PNG(1)})
	if err := os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	if r := relateFolder(t, scan(), dir); len(r.Copies) != 0 || len(r.Unread) != 1 || !strings.Contains(r.Unread[0].Why, "link") {
		t.Errorf("%+v", r)
	}
}

func TestRelateIsRepeatable(t *testing.T) {
	dir := collection(t)
	one := func(workers int, roots ...string) string {
		c := scan()
		c.Workers = workers
		r := relateFolder(t, c, roots...)
		r.Millis = 0
		b, _ := json.Marshal(r)
		return string(b)
	}
	a := one(1, dir)
	if b := one(8, dir); a != b {
		t.Errorf("\n%s\n%s", a, b)
	}
	if b := one(3, filepath.Join(dir, "a"), dir); a != b {
		t.Errorf("\n%s\n%s", a, b)
	}
}

func TestRelateStopsAndGoesOn(t *testing.T) {
	dir := collection(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Relate(ctx, []string{dir}, scan())
	if err != nil || r.Complete || len(r.Incomplete) == 0 || len(r.Copies) != 0 || r.Summary.Unread == 0 {
		t.Errorf("%v %+v", err, r)
	}
	c := scan()
	c.Budget = time.Nanosecond
	if r := relateFolder(t, c, dir); r.Complete || !strings.Contains(r.Incomplete[0], "time") {
		t.Errorf("%+v", r.Incomplete)
	}
	// A limit inside one file leaves the run incomplete too.
	c = scan()
	c.Limits.Entries = 1
	put(t, dir, map[string][]byte{"z.zip": partstest.Zip(partstest.E("1", []byte("first")), partstest.E("2", []byte("second")))})
	if r := relateFolder(t, c, dir); r.Complete || len(r.Partly) != 1 || r.Partly[0].Outcome != relate.Limited {
		t.Errorf("%+v", r)
	}
}

func TestJournalSparesLooks(t *testing.T) {
	dir := collection(t)
	path := filepath.Join(t.TempDir(), "journal")
	run := func(change func(*RelateScan)) Relations {
		j, err := vlm.OpenJournal(path)
		if err != nil {
			t.Fatal(err)
		}
		defer j.Close()
		c := scan()
		c.Journal = j
		if change != nil {
			change(&c)
		}
		return relateFolder(t, c, dir)
	}
	a := run(nil)
	b := run(nil)
	if a.Reused != 0 || b.Reused != 3 || !slices.Equal(told(t, dir, a), told(t, dir, b)) {
		t.Errorf("reused %d, then %d", a.Reused, b.Reused)
	}
	// Other limits can give another signature, so nothing is reused.
	if c := run(func(c *RelateScan) { c.Limits.Entries-- }); c.Reused != 0 {
		t.Errorf("reused %d with other limits", c.Reused)
	}
	text, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(text), "holiday-1") {
		t.Errorf("the journal holds an id as it is: %v", err)
	}
}
