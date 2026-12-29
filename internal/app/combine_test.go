package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/parts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func TestSupportCanBeReadBack(t *testing.T) {
	want := []naming.Part{
		{Is: "title", Text: `The "Harbor", written in the file: a \ study`, Channel: evidence.ChannelContent}, {Is: "date", Text: "2024-01-02", Channel: evidence.ChannelStored},
		{Is: "thing", Text: "éléphant\tgris", Channel: evidence.ChannelSeen}, {Is: "place", Text: "x", Channel: evidence.ChannelRecognised}, {Is: "title", Text: "y", Channel: evidence.ChannelOutside}}
	got := partsOf(support(naming.FusedName{Parts: want, Agreed: []evidence.Channel{evidence.ChannelStored}}))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func write(t *testing.T, path string, v any) string {
	t.Helper()
	b, ok := v.([]byte)
	if !ok {
		var err error
		if b, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// related makes a folder with a document in two formats, a cut-off copy and an
// unrelated file, and both reports about it.
func related(t *testing.T) (dir, names, relations string) {
	t.Helper()
	dir, out := t.TempDir(), t.TempDir()
	words := strings.Repeat("The regional survey counted every household twice and compared the results with older records. ", 12)
	write(t, filepath.Join(dir, "a.html"), []byte("<!doctype html><html><head><title>Regional Population Report</title></head><body><h1>Regional Population Report</h1><p>"+words+"</p></body></html>"))
	write(t, filepath.Join(dir, "b.html"), []byte("<!doctype html><html><head></head><body><div>Regional Population Report</div><p>"+words+"</p></body></html>"))
	write(t, filepath.Join(dir, "c.bin"), []byte{0, 1, 2, 0xff})
	c, _ := setup(t, Fast, "", "", "")
	names = write(t, filepath.Join(out, "names.json"), analyze(t, dir, c))
	r, err := Relate(t.Context(), nil, RelateScan{Reports: []string{names}, Text: true, TextLimits: doctext.Defaults, Limits: parts.Defaults, Workers: 2, Memory: 64})
	if err != nil {
		t.Fatal(err)
	}
	return dir, names, write(t, filepath.Join(out, "relations.json"), r)
}

func combine(t *testing.T, c CombineScan) Combination {
	t.Helper()
	if c.Verify == "" {
		c.Verify = VerifySize
	}
	c.Limit, c.Workers = 80, 2
	r, err := Combine(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCombineKeepsBothNames(t *testing.T) {
	dir, names, relations := related(t)
	before := snapshot(t, dir)
	r := combine(t, CombineScan{Analyses: []string{names}, Relations: relations, Verify: VerifyChecksum})
	if !r.Complete || r.Gains.Files != 3 {
		t.Fatalf("%+v", r)
	}
	var b CombinedFile
	for _, f := range r.Files {
		if filepath.Base(f.Path) == "b.html" {
			b = f
		}
	}
	if len(b.Borrowed) != 1 || b.Borrowed[0].Filename != "regional-population-report.html" || !b.Borrowed[0].Verified || b.Review != CareCheck || b.Own.Name == b.Borrowed[0].Name {
		j, _ := json.MarshalIndent(r, "", " ")
		t.Fatalf("%s", j)
	}
	if after := snapshot(t, dir); !slices.Equal(before, after) {
		t.Fatal("files were changed")
	}
	// Without relations there is nothing here to combine.
	if r := combine(t, CombineScan{Analyses: []string{names}}); len(r.Files) != 0 || !r.Complete {
		t.Fatalf("%+v", r)
	}
}

func TestCombineKeepsAnUnknownExtension(t *testing.T) {
	c := &combiner{byID: map[string]int{}}
	for i, path := range []string{"x/a.docx", "x/a", "x/a.b c", "x/.."} {
		c.byID[path] = i
		c.files = append(c.files, known{Analyzed: Analyzed{ID: path, Path: path}})
	}
	var r borrow.Result
	for _, f := range c.files {
		r.Files = append(r.Files, borrow.Outcome{File: f.ID, Borrowed: []evidence.Borrowed{{Name: "report", Use: evidence.UseAlternative, Source: "x/a"}}})
	}
	c.report(r)
	for i, want := range []string{"report.docx", "report", "report", "report"} {
		if got := c.out.Files[i].Borrowed[0].Filename; got != want {
			t.Errorf("%s: %q", c.files[i].Path, got)
		}
	}
}

func TestCombineNoticesChanges(t *testing.T) {
	dir, names, relations := related(t)
	scan := CombineScan{Analyses: []string{names}, Relations: relations}
	a := filepath.Join(dir, "a.html")
	old, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	left := func(r Combination, why string) {
		t.Helper()
		for _, f := range r.Files {
			if len(f.Borrowed) > 0 {
				t.Fatalf("a changed file still lends: %+v", f)
			}
		}
		if r.Complete || len(r.Left) != 1 || r.Left[0].Why != why {
			t.Fatalf("%+v %+v", r.Left, r.Incomplete)
		}
	}
	// The same size is only noticed by its checksum.
	write(t, a, slices.Concat(old[:len(old)-1], []byte("!")))
	if r := combine(t, scan); !r.Complete {
		t.Fatalf("%+v", r.Incomplete)
	}
	scan.Verify = VerifyChecksum
	left(combine(t, scan), "the file changed since the analysis")
	scan.Verify = VerifySize
	write(t, a, old[:100])
	left(combine(t, scan), "the file changed since the analysis")
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	left(combine(t, scan), "the file is no longer there")
	scan.Verify = VerifyNone
	if r := combine(t, scan); !r.Complete || len(r.Left) > 0 {
		t.Fatalf("%+v", r)
	}
	// Relations of another state of the files are not mixed in.
	c, _ := setup(t, Fast, "", "", "")
	write(t, a, []byte("# Another document\n\nwith other words\n"))
	other := write(t, filepath.Join(t.TempDir(), "n.json"), analyze(t, dir, c))
	r := combine(t, CombineScan{Analyses: []string{other}, Relations: relations})
	if r.Complete || !strings.Contains(strings.Join(r.Incomplete, " "), "run relate --from") {
		t.Fatalf("%+v", r.Incomplete)
	}
	r = combine(t, CombineScan{Analyses: []string{names, other}, Relations: relations})
	if r.Complete || len(r.Left) == 0 || r.Left[0].Why != "two analyses state different contents" {
		t.Fatalf("%+v", r)
	}
}

func TestCombineRefusesOtherReports(t *testing.T) {
	_, names, relations := related(t)
	out := t.TempDir()
	result := write(t, filepath.Join(out, "combined.json"), combine(t, CombineScan{Analyses: []string{names}, Relations: relations}))
	var r Relations
	b, _ := os.ReadFile(relations)
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	r.Versions["rules"] = "relate-0"
	old := write(t, filepath.Join(out, "old.json"), r)
	for _, c := range []CombineScan{{}, {Analyses: []string{result}}, {Analyses: []string{relations}}, {Analyses: []string{names}, Relations: names}, {Analyses: []string{names}, Relations: result}, {Analyses: []string{names}, Relations: old}, {Analyses: []string{names}, Verify: "maybe"}} {
		if c.Verify == "" {
			c.Verify = VerifySize
		}
		c.Limit, c.Workers = 80, 1
		if _, err := Combine(t.Context(), c); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	// So a borrowed name can never come back as a file's own.
}

func TestCombineNeverGivesMoreThanReview(t *testing.T) {
	_, names, relations := related(t)
	r := combine(t, CombineScan{Analyses: []string{names}, Relations: relations})
	for _, f := range r.Files {
		for _, b := range f.Borrowed {
			if b.Use != evidence.UseRejected && f.Review != CareCheck {
				t.Errorf("%+v", f)
			}
		}
	}
	b, _ := json.Marshal(r)
	for _, text := range []string{"counted every household", relate.Version} {
		if strings.Contains(string(b), text) {
			t.Errorf("the report holds %q", text)
		}
	}
}
