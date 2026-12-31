package collect

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func titled(text string, inText bool) borrow.Name {
	c := evidence.ChannelStored
	if inText {
		c = evidence.ChannelContent
	}
	return borrow.Name{Base: "x", Level: naming.Descriptive, Basis: "file", Confidence: naming.High, InText: inText, Parts: []naming.Part{{Is: "title", Text: text, Channel: c}}}
}

// file has its id as content too, unless of names another one.
func file(id string, titles ...string) File {
	f := File{ID: id, Path: "/r/" + id + ".pdf", Bytes: 1000, SHA256: "sha-" + id, Area: "documents", Filename: "name-" + id + ".pdf"}
	for _, t := range titles {
		f.Names = append(f.Names, titled(t, true))
	}
	return f
}

func files(ids string) (out []File) {
	for _, id := range strings.Fields(ids) {
		out = append(out, file(id))
	}
	return out
}

func link(from, to string, t relate.Type, reading string, why ...string) relate.Relation {
	r := relate.Relation{From: from, To: to, Type: t, Strength: relate.Possible}
	for _, w := range why {
		r.Evidence = append(r.Evidence, relate.Evidence{What: w})
	}
	if reading != "" {
		r.Reading = &relate.Reading{What: reading, Strength: relate.Possible}
	}
	return r
}

func family(ids string) relate.Family {
	return relate.Family{ID: "versions-1", Files: strings.Fields(ids), Order: "none", Reading: relate.Reading{What: "versions", Strength: relate.Possible}}
}

// told lists collections as kind:member,member in their fixed order.
func told(r Result) (out []string) {
	for _, x := range r.Collections {
		var ids []string
		for _, m := range x.Members {
			ids = append(ids, m.File)
		}
		out = append(out, string(x.Kind)+":"+strings.Join(ids, ","))
	}
	return out
}

func want(t *testing.T, r Result, all ...string) {
	t.Helper()
	if got := told(r); !slices.Equal(got, all) {
		t.Fatalf("got  %q\nwant %q", got, all)
	}
}

func TestStarsDoNotChain(t *testing.T) {
	r := Build(files("a b c d e"), relate.Result{Relations: []relate.Relation{
		link("b", "a", relate.TextWithin, "part-of"), link("c", "b", relate.TextWithin, "part-of"),
		link("d", "c", relate.OverlapsText, "revised"), link("e", "d", relate.PrefixOf, "cut-off"),
	}}, Options{})
	want(t, r, "versions:c,d", "renditions:a,b", "renditions:b,c", "damaged:d,e")
	for _, x := range r.Collections {
		if x.Strength != relate.Possible || x.Center != x.Members[0].File {
			t.Errorf("%+v", x)
		}
	}
	if s := r.Summary; s.Several != 3 || s.Unassigned != 0 || s.Members != 8 {
		t.Errorf("%+v", s)
	}
}

func TestCommonMaterialConnectsNothing(t *testing.T) {
	fs := files("a b c d e f g logo")
	in := relate.Result{
		Templates: []relate.TemplateGroup{{Files: []string{"a", "b", "c"}}},
		Passages:  []relate.PassageGroup{{Files: []string{"c", "d"}, Words: 50}},
		Shared:    []relate.Shared{{In: []relate.Where{{File: "d"}, {File: "e"}}}},
	}
	for _, id := range strings.Fields("a b c d e f") {
		in.Relations = append(in.Relations, link(id, "logo", relate.Holds, "", "equal bytes"))
	}
	for _, x := range [][2]string{{"a", "same-template"}, {"b", "same-layout"}, {"c", "separate-shots"}} {
		in.Relations = append(in.Relations, link(x[0], "g", relate.OverlapsText, x[1]))
	}
	r := Build(fs, in, Options{Transactions: true})
	want(t, r)
	if len(r.Common) != 4 || r.Summary.Unassigned != len(fs) || r.Summary.Unused["same-template"] != 1 {
		t.Fatalf("%+v", r)
	}
	// A picture in a few documents is reported, beside each of them.
	in.Relations = in.Relations[:2]
	want(t, Build(fs, in, Options{}), "embedded:a,logo", "embedded:b,logo")
}

func TestStandardTextConnectsNothing(t *testing.T) {
	fs := []File{file("a", "The MIT License (MIT)"), file("b", "MIT License"), file("c", "Harbor bridge handbook"), file("d", "Contributor Covenant Code of Conduct")}
	in := relate.Result{Families: []relate.Family{family("a b")}, Texts: []relate.TextGroup{{ID: "text-1", Files: []string{"a", "b"}, Strength: relate.Proven}},
		Relations: []relate.Relation{link("c", "d", relate.Holds, "", "equal bytes"), link("b", "d", relate.TextWithin, "part-of")}}
	r := Build(fs, in, Options{})
	want(t, r)
	for _, c := range r.Common {
		if c.Count == 0 || c.What == "form" {
			t.Errorf("%+v", c)
		}
	}
}

// A wrapped line in the middle of a licence can be all that names it.
func TestStandardTextByItsLines(t *testing.T) {
	for text, want := range map[string]bool{
		"'Software'), to deal in the Software without restriction, including": true, "in the Software without restriction, including without limitation the rights": true,
		"a copy of this software and associated documentation files (the": true, "list of conditions and the following disclaimer.": true, "Our Pledge": true, "Apache License": true, "License": true,
		"Software for bridge inspection": false, "Licence plates of the northern district": false, "Our plans for the harbor": false, "Distribution of birds by source of water": false,
	} {
		if standardText.MatchString(text) != want {
			t.Errorf("%q", text)
		}
	}
}

func TestMuchCitedDocumentConnectsNothing(t *testing.T) {
	fs, in := files("law"), relate.Result{}
	for i := range mostReferrers + 1 {
		id := fmt.Sprintf("p%02d", i)
		fs = append(fs, file(id))
		in.Relations = append(in.Relations, link(id, "law", relate.RefersTo, ""))
	}
	want(t, Build(fs, in, Options{}))
	in.Relations = in.Relations[:3]
	want(t, Build(fs, in, Options{}), "references:law,p00,p01,p02")
}

func TestAmbiguityStays(t *testing.T) {
	open := link("x", "", relate.PrefixOf, "cut-off")
	open.Fits, open.Candidates = 2, []string{"a", "b"}
	weak := link("c", "a", relate.PrefixOf, "cut-off")
	weak.Reading.Strength = relate.Strength("unresolved")
	r := Build(files("a b c d x"), relate.Result{Relations: []relate.Relation{open, weak, link("d", "a", relate.PrefixOf, "cut-off"), link("d", "b", relate.PrefixOf, "cut-off")}}, Options{})
	want(t, r, "damaged:a,d", "damaged:b,d")
	for _, x := range r.Collections {
		if !x.Members[1].Undecided || x.Members[0].Undecided || len(x.Review) == 0 {
			t.Errorf("%+v", x)
		}
	}
	if len(r.Open) != 1 || !slices.Equal(r.Open[0].Candidates, []string{"a", "b"}) || len(r.Open[0].Collections) != 2 {
		t.Errorf("%+v", r.Open)
	}
}

func TestConflictsAndGapsAreShown(t *testing.T) {
	f := family("a b")
	f.Conflicts = []string{"both say that they replace the other"}
	fs := files("a b")
	fs[1].Undone = "it is too large"
	x := Build(fs, relate.Result{Families: []relate.Family{f}}, Options{}).Collections[0]
	if len(x.Conflicts) != 1 || !strings.Contains(strings.Join(x.Review, ";"), "contradict") || !strings.Contains(strings.Join(x.Members[1].Notes, ";"), "too large") {
		t.Fatalf("%+v", x)
	}
}

func TestCopiesAreOneMember(t *testing.T) {
	fs := files("a b c d")
	fs[1].SHA256 = fs[0].SHA256
	fs[3].SHA256, fs[3].Bytes = fs[2].SHA256, 0
	fs[2].Bytes = 0
	r := Build(fs, relate.Result{Relations: []relate.Relation{link("c", "a", relate.PrefixOf, "cut-off")}}, Options{})
	want(t, r, "damaged:a,c", "equal-files:a,b") // empty files say nothing
	if r.Collections[0].Files != 4 || r.Collections[0].Members[0].Copies != 1 || r.Collections[1].Strength != relate.Proven {
		t.Errorf("%+v", r.Collections[0])
	}
}

func named(t *testing.T, r Result, k Kind) *Collection {
	t.Helper()
	for _, x := range r.Collections {
		if x.Kind == k {
			return x
		}
	}
	t.Fatalf("no %s in %q", k, told(r))
	return nil
}

func TestNames(t *testing.T) {
	const bridge, survey = "Harbor bridge inspection", "Regional population survey"
	stored := func(id, title string) File {
		f := file(id)
		f.Names = []borrow.Name{titled(title, false)}
		return f
	}
	copyOf := func(id, of, title string) File {
		f := file(id, title)
		f.SHA256 = "sha-" + of
		return f
	}
	for name, c := range map[string]struct {
		files []File
		opt   Options
		want  string // "" for the id
	}{
		"two sources":           {[]File{file("a", bridge), file("b", bridge), file("c")}, Options{}, "harbor-bridge-inspection"},
		"one source":            {[]File{file("a", bridge), file("b")}, Options{}, ""},
		"copies are one source": {[]File{file("a", bridge), file("b"), copyOf("c", "a", bridge)}, Options{}, ""},
		"tie":                   {[]File{file("a", bridge), file("b", bridge), file("c", survey), file("d", survey)}, Options{}, ""},
		"one misleading member": {[]File{file("a", survey), file("b", bridge), file("c", bridge)}, Options{}, "harbor-bridge-inspection"},
		"stored only":           {[]File{stored("a", bridge), stored("b", bridge), stored("c", bridge)}, Options{}, ""},
		"heading":               {[]File{file("a", "Getting started"), file("b", "Getting started")}, Options{}, ""},
		"kind of document":      {[]File{file("a", "Purchase order"), file("b", "Purchase order")}, Options{}, ""},
		"person":                {[]File{file("a", "Report by Ada Brook"), file("b", "Report by Ada Brook")}, Options{}, ""},
		"person on request":     {[]File{file("a", "Report by Ada Brook"), file("b", "Report by Ada Brook")}, Options{Identifying: true}, "report-by-ada-brook"},
		"organisation":          {[]File{file("a", "Handbook of Corvane Timber Ltd"), file("b", "Handbook of Corvane Timber Ltd")}, Options{}, ""},
		"no name":               {files("a b"), Options{}, ""},
	} {
		ids := ""
		for _, f := range c.files {
			ids += f.ID + " "
		}
		x := named(t, Build(c.files, relate.Result{Families: []relate.Family{family(ids)}}, c.opt), Versions)
		if got := x.Name; got != c.want && (c.want != "" || got != x.ID) || x.Neutral != (c.want == "") || x.NameWhy == "" {
			t.Errorf("%s: %q, %s", name, got, x.NameWhy)
		}
	}
	// Labels, uncertain and disputed names never count.
	for i, bad := range []func(*borrow.Name){func(n *borrow.Name) { n.Basis = "labels" }, func(n *borrow.Name) { n.Confidence = naming.Low }, func(n *borrow.Name) { n.Disputed = true }, func(n *borrow.Name) { n.Level = naming.Category }, func(n *borrow.Name) { n.Parts[0].Is = "thing" }} {
		fs := []File{file("a", bridge), file("b", bridge)}
		bad(&fs[0].Names[0])
		bad(&fs[1].Names[0])
		if x := named(t, Build(fs, relate.Result{Families: []relate.Family{family("a b")}}, Options{}), Versions); !x.Neutral {
			t.Errorf("%d: %q", i, x.Name)
		}
	}
	// Sensitive details in a file keep its title out too.
	fs := []File{file("a", bridge), file("b", bridge)}
	fs[0].Guarded, fs[1].Guarded = true, true
	if x := named(t, Build(fs, relate.Result{Families: []relate.Family{family("a b")}}, Options{}), Versions); !x.Neutral {
		t.Errorf("%q", x.Name)
	}
}

func TestTableHasNoTitle(t *testing.T) {
	fs := []File{file("a", "Number of stars by month"), file("b")}
	fs[0].Table, fs[1].SHA256 = true, fs[0].SHA256
	if x := Build(fs, relate.Result{}, Options{}).Collections[0]; !x.Neutral {
		t.Errorf("%q", x.Name)
	}
}

func TestSharedTitleIsTakenAway(t *testing.T) {
	fs := []File{file("a", "Notes on concurrency"), file("b"), file("c", "Notes on concurrency"), file("d")}
	r := Build(fs, relate.Result{Relations: []relate.Relation{link("b", "a", relate.TextWithin, "part-of"), link("d", "c", relate.TextWithin, "part-of")}}, Options{})
	for _, x := range r.Collections {
		if !x.Neutral || len(x.OtherName) != 1 {
			t.Errorf("%+v", x)
		}
	}
}

func refers(from, to string) relate.Relation {
	return link(from, to, relate.RefersTo, "same-transaction", "it names an order number that the other states as its own", relate.SameOrganisation)
}

func TestTransactions(t *testing.T) {
	number := link("i1", "o1", relate.RefersTo, "same-transaction", "it names an order number that the other states as its own")
	loose := refers("i1", "o1")
	loose.Strength, loose.Reading.Strength = "unresolved", "unresolved"
	group := func(ids string, s relate.Strength) relate.SharedID {
		return relate.SharedID{ID: "ids-1", Type: "invoice", Files: strings.Fields(ids), Reading: &relate.Reading{What: "same-transaction", Strength: s, Because: []string{"x"}}}
	}
	table := files("o1 i1")
	table[1].Table = true
	for name, c := range map[string]struct {
		files []File
		in    relate.Result
		want  []string
		open  int
	}{
		"receipt over invoice":      {files("o1 i1 r1 d1"), relate.Result{Relations: []relate.Relation{refers("i1", "o1"), refers("r1", "i1"), refers("d1", "o1")}}, []string{"transaction:o1,i1,r1,d1"}, 0},
		"number alone":              {files("o1 i1"), relate.Result{Relations: []relate.Relation{number}}, []string{"references:o1,i1"}, 0},
		"table of numbers":          {table, relate.Result{Relations: []relate.Relation{refers("i1", "o1")}}, []string{"references:o1,i1"}, 0},
		"statement of two":          {files("o1 i1 o2 i2 s"), relate.Result{Relations: []relate.Relation{refers("i1", "o1"), refers("i2", "o2"), refers("s", "i1"), refers("s", "i2")}}, []string{"transaction:o1,i1", "transaction:o2,i2", "references:i1,s", "references:i2,s"}, 1},
		"circle":                    {files("a b c"), relate.Result{Relations: []relate.Relation{refers("a", "b"), refers("b", "c"), refers("c", "a")}}, []string{"references:a,c", "references:b,a", "references:c,b"}, 3},
		"first paper is not clear":  {files("i1 o1 r1"), relate.Result{Relations: []relate.Relation{loose, refers("r1", "i1")}}, []string{"references:i1,r1"}, 1},
		"order is not here":         {files("i1 d1"), relate.Result{SharedIDs: []relate.SharedID{group("i1 d1", relate.Possible)}}, []string{"transaction:i1,d1"}, 0},
		"one number, two documents": {files("i1 d1"), relate.Result{SharedIDs: []relate.SharedID{group("i1 d1", "unresolved")}}, nil, 0},
	} {
		r := Build(c.files, c.in, Options{Transactions: true})
		if got := told(r); !slices.Equal(got, c.want) || len(r.Open) != c.open {
			t.Errorf("%s: %q, %+v", name, got, r.Open)
		}
		for _, x := range Build(c.files, c.in, Options{}).Collections {
			if x.Kind == Transaction {
				t.Errorf("%s: a transaction without being asked", name)
			}
		}
	}
	// Papers of one form are no versions when they belong to different orders.
	in := relate.Result{Families: []relate.Family{family("i1 i2")}, Relations: []relate.Relation{refers("i1", "o1"), refers("i2", "o2")}}
	want(t, Build(files("i1 i2 o1 o2"), in, Options{Transactions: true}), "transaction:o1,i1", "transaction:o2,i2")
}

func TestStatedProject(t *testing.T) {
	group := func(ids string) relate.SharedID {
		return relate.SharedID{Type: "project", Files: strings.Fields(ids), Reading: &relate.Reading{What: "same-project", Strength: relate.Possible}}
	}
	want(t, Build(files("a b c"), relate.Result{SharedIDs: []relate.SharedID{group("a b c")}}, Options{}), "stated-project:a,b,c")
	// Two lists of issues share numbers row by row.
	var in relate.Result
	for range mostNumbers + 1 {
		in.SharedIDs = append(in.SharedIDs, group("a b"))
	}
	want(t, Build(files("a b c"), in, Options{}))
}

func TestSameInputSameResult(t *testing.T) {
	fs, in := crowd(200)
	a, _ := json.Marshal(Build(fs, in, Options{Transactions: true}))
	b, _ := json.Marshal(Build(fs, in, Options{Transactions: true}))
	if string(a) != string(b) {
		t.Fatal("two runs differ")
	}
	// An id follows from content, so it stays when files move or join.
	x := Build(files("a b"), relate.Result{Relations: []relate.Relation{link("b", "a", relate.TextWithin, "part-of")}}, Options{}).Collections[0]
	moved := files("a b c")
	moved[0].Path = "/elsewhere/z"
	y := Build(moved, relate.Result{Relations: []relate.Relation{link("c", "a", relate.TextWithin, "part-of"), link("b", "a", relate.TextWithin, "part-of")}}, Options{}).Collections[0]
	if x.ID != y.ID {
		t.Fatal(x.ID, y.ID)
	}
}

// crowd has one family, one much copied file and one center, all large.
func crowd(n int) ([]File, relate.Result) {
	var fs []File
	var in relate.Result
	ids := make([]string, n)
	for i := range n {
		ids[i] = fmt.Sprintf("f%06d", i)
		f := file(ids[i], "Survey of the northern district")
		if i%4 == 1 {
			f.SHA256 = "copied"
		}
		fs = append(fs, f)
		if i > 0 {
			in.Relations = append(in.Relations, link(ids[i], ids[0], relate.PrefixOf, "cut-off"))
		}
	}
	in.Families = []relate.Family{family(strings.Join(ids, " "))}
	return fs, in
}

func TestExportedCopiesAreToldApart(t *testing.T) {
	fs, _ := equals(3)
	notes := func() (out []string) {
		for _, m := range Build(fs, relate.Result{}, Options{}).Collections[0].Members {
			out = append(out, strings.Join(m.Notes, " "))
		}
		return out
	}
	if got := strings.Join(notes(), ""); strings.Contains(got, "exported") {
		t.Errorf("%q", got)
	}
	fs[1].Exported = "x.zip"
	got := notes()
	if strings.Contains(got[0], "exported") || !strings.Contains(got[1], "it was exported") || strings.Contains(got[2], "exported") {
		t.Errorf("%q", got)
	}
}

// equals are many files with the same bytes.
func equals(n int) ([]File, relate.Result) {
	fs := make([]File, n)
	for i := range fs {
		fs[i] = file(fmt.Sprintf("f%06d", i), "Survey of the northern district")
		fs[i].SHA256 = "copied"
	}
	return fs, relate.Result{}
}

func TestLargeGroupsStayLinear(t *testing.T) {
	for name, make := range map[string]func(int) ([]File, relate.Result){"crowd": crowd, "equal files": equals} {
		cost := func(n int) time.Duration {
			fs, in := make(n)
			best := time.Hour
			for range 3 {
				begin := time.Now()
				r := Build(fs, in, Options{Transactions: true})
				rep := &Report{Result: r, Files: fs}
				p := Organize(Look(rep, &Book{}, nil), false)
				if wrong, _ := Check(&p, rep); len(wrong) > 0 {
					t.Fatal(wrong[0])
				}
				best = min(best, time.Since(begin))
			}
			return best
		}
		small, large := cost(2000), cost(20_000)
		if large > 40*small+100*time.Millisecond { // 10 when linear, 100 when quadratic
			t.Errorf("%s: 2,000 files took %s, 20,000 took %s", name, small, large)
		}
	}
}

func TestPackageHasNoCapabilities(t *testing.T) {
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	const own = "github.com/djblackett/bootdev-hackathon/internal/"
	for name, f := range pkgs["collect"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, i := range f.Imports {
			switch p := strings.Trim(i.Path.Value, `"`); p {
			case "cmp", "crypto/sha256", "encoding/hex", "errors", "fmt", "io", "path", "regexp", "slices", "strconv", "strings", "unicode", "golang.org/x/text/unicode/norm",
				own + "borrow", own + "evidence", own + "naming", own + "relate", own + "utils":
			default:
				t.Errorf("%s imports %s", name, p)
			}
		}
	}
}
