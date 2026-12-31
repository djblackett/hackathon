package collect

import (
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/borrow"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

func report(fs []File, in relate.Result) *Report {
	return &Report{Result: Build(fs, in, Options{}), Files: fs}
}

// sample has versions a, b, c with a copy of a, and parts d and e of a.
func sample() *Report {
	fs := files("a a2 b c d e z")
	fs[1].SHA256 = fs[0].SHA256
	return report(fs, relate.Result{Families: []relate.Family{family("a b c")}, Relations: []relate.Relation{link("d", "a", relate.TextWithin, "part-of"), link("e", "a", relate.TextWithin, "part-of")}})
}

func idOf(t *testing.T, r *Report, k Kind) string { return named(t, r.Result, k).ID }

func do(t *testing.T, r *Report, b *Book, id string, f func(*Item, *Decision) error) *View {
	t.Helper()
	if _, err := Look(r, b, nil).Edit(b, id, "now", f); err != nil {
		t.Fatal(err)
	}
	return Look(r, b, nil)
}

func members(x *Item) string {
	var ids []string
	for _, m := range x.Members {
		ids = append(ids, m.File)
	}
	return strings.Join(ids, " ")
}

func TestEdits(t *testing.T) {
	r, b := sample(), &Book{}
	id := idOf(t, r, Versions)
	before := members(Look(r, b, nil).Items[0])
	do(t, r, b, id, Rename("bridge"))
	do(t, r, b, id, Prefer("b"))
	v := do(t, r, b, id, Split([]string{"c"}, "tunnel"))
	x, err := v.Find(id)
	if err != nil || members(x) != "a b" || x.Name != "bridge" || x.Prefer != "b" || !x.Edited || x.Files != 3 {
		t.Fatalf("%+v %v", x, err)
	}
	part, err := v.Find(id + "/1")
	if err != nil || members(part) != "c" || part.Name != "tunnel" {
		t.Fatalf("%+v %v", part, err)
	}
	v = do(t, r, b, id, Remove([]string{"b"}))
	if x, _ := v.Find(id); members(x) != "a" || x.Prefer != "" || x.Removed != 1 {
		t.Fatalf("%+v", x)
	}
	if !slices.ContainsFunc(v.Unassigned(), func(f *File) bool { return f.ID == "b" }) {
		t.Error("a removed file is not listed as unassigned")
	}
	for name, f := range map[string]func(*Item, *Decision) error{"all": Remove([]string{"a"}), "stranger": Remove([]string{"z"}), "removed": Prefer("b"), "none": Remove(nil), "path": Rename("../x"), "part": Split([]string{"a"}, "x/y")} {
		if _, err := v.Edit(b, id, "now", f); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := v.Edit(b, id+"/1", "now", Decide(Accepted)); err == nil {
		t.Error("a part was decided apart")
	}
	if len(b.Decisions) != 1 {
		t.Fatalf("%+v", b.Decisions)
	}
	if !b.Reset(id) || b.Reset(id) || members(Look(r, b, nil).Items[0]) != before {
		t.Error("reset did not restore what was found")
	}
}

func TestMergeIsForPeople(t *testing.T) {
	r, b := sample(), &Book{}
	v, one, two := Look(r, b, nil), idOf(t, r, Versions), idOf(t, r, Renditions)
	id, err := v.Merge(b, []string{one, two}, "harbor", "now")
	if err != nil {
		t.Fatal(err)
	}
	v = Look(r, b, nil)
	x, err := v.Find(id)
	if err != nil || members(x) != "a b c d e" || x.State != Accepted || x.Name != "harbor" || x.Files != 6 || x.Strength != relate.Possible {
		t.Fatalf("%+v %v", x, err)
	}
	if y, _ := v.Find(one); y.Into != id {
		t.Error("the source does not say where it went")
	}
	for _, bad := range [][]string{{one}, {one, one}, {one, id}, {one, "none"}} {
		if _, err := v.Merge(b, bad, "", "now"); err == nil {
			t.Errorf("%v was merged", bad)
		}
	}
}

func TestDecisionsStopCounting(t *testing.T) {
	accept := func(t *testing.T) (*Report, *Book, string) {
		r, b := sample(), &Book{}
		id := idOf(t, r, Versions)
		do(t, r, b, id, Decide(Accepted))
		if _, err := Look(r, b, nil).Merge(b, []string{id, idOf(t, r, Renditions)}, "both", "now"); err != nil {
			t.Fatal(err)
		}
		if v := Look(r, b, nil); len(v.Stale) != 0 {
			t.Fatal(v.Stale)
		}
		return r, b, id
	}
	t.Run("a copy changed", func(t *testing.T) {
		r, b, _ := accept(t)
		if v := Look(r, b, map[string]string{"a2": "it changed"}); len(v.Stale) != 1 {
			t.Fatalf("%+v", v.Stale) // the merged one holds a alone
		}
		if v := Look(r, b, map[string]string{"b": "it changed"}); len(v.Stale) != 2 || v.Items[0].State != Undecided {
			t.Fatalf("%+v", v.Stale)
		}
		if v := Look(r, b, map[string]string{"z": "it changed"}); len(v.Stale) != 0 {
			t.Fatalf("a stranger changed: %+v", v.Stale)
		}
	})
	for name, change := range map[string]func(*relate.Result, []File) []File{
		"new member":    func(in *relate.Result, fs []File) []File { in.Families[0] = family("a b c z"); return fs },
		"less strength": func(in *relate.Result, fs []File) []File { in.Families[0].Reading.Strength = relate.Likely; return fs },
		"contradiction": func(in *relate.Result, fs []File) []File { in.Families[0].Conflicts = []string{"x"}; return fs },
		"new content": func(in *relate.Result, fs []File) []File {
			fs[2].SHA256 = "sha-zz"
			fs[2].ID = "b9"
			in.Families[0] = family("a b9 c")
			return fs
		},
		"gone": func(in *relate.Result, fs []File) []File { in.Families = nil; return fs },
	} {
		t.Run(name, func(t *testing.T) {
			_, b, id := accept(t)
			in := relate.Result{Families: []relate.Family{family("a b c")}, Relations: []relate.Relation{link("d", "a", relate.TextWithin, "part-of"), link("e", "a", relate.TextWithin, "part-of")}}
			fs := files("a a2 b c d e z")
			fs[1].SHA256 = fs[0].SHA256
			fs = change(&in, fs)
			r := report(fs, in)
			v := Look(r, b, nil)
			if len(v.Stale) != 2 || slices.ContainsFunc(v.Items, func(i *Item) bool { return i.State != Undecided }) {
				t.Fatalf("%+v", v.Stale)
			}
			if name == "gone" {
				if !b.Reset(id) {
					t.Error("a decision about something gone cannot be forgotten")
				}
				return
			}
			dropped, err := v.Edit(b, idOf(t, r, Versions), "later", Decide(Rejected))
			if err != nil || !dropped {
				t.Errorf("%v %v", dropped, err)
			}
		})
	}
}

func TestFind(t *testing.T) {
	v := Look(sample(), &Book{}, nil)
	if _, err := v.Find("versions"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "none"} {
		if _, err := v.Find(bad); err == nil {
			t.Errorf("%q was found", bad)
		}
	}
}

// ---- plans

func plan(t *testing.T, r *Report, b *Book) (Plan, map[string]PlannedFile) {
	t.Helper()
	p := Organize(Look(r, b, nil), false)
	if wrong, _ := Check(&p, r); len(wrong) > 0 {
		t.Fatalf("%+v", wrong)
	}
	by := map[string]PlannedFile{}
	for _, x := range p.Items {
		by[x.ID] = x
	}
	return p, by
}

func TestPlan(t *testing.T) {
	r, b := sample(), &Book{}
	p, by := plan(t, r, b)
	if len(p.Items) != 7 || by["a2"].Folder != folderCopies || by["z"].Folder != "unsorted/documents" || by["b"].Reviewed {
		t.Fatalf("%+v", p.Items)
	}
	versions, parts := idOf(t, r, Versions), idOf(t, r, Renditions)
	if by["b"].Folder != "documents/"+versions || by["a"].Collection != versions || !slices.Contains(by["a"].AlsoIn, parts) || by["d"].Collection != parts {
		t.Fatalf("%+v", p.Items)
	}
	// Two accepted collections suggest two folders for a, and nobody chose.
	do(t, r, b, versions, Decide(Accepted))
	do(t, r, b, parts, Decide(Accepted))
	p, by = plan(t, r, b)
	if x := by["a"]; x.Action != Choose || len(x.Choices) != 2 || !x.Ambiguous || !by["b"].Reviewed {
		t.Fatalf("%+v", x)
	}
	if _, open := Check(&p, r); len(open) != 1 {
		t.Fatalf("%+v", open)
	}
	// A rejected collection suggests nothing.
	do(t, r, b, parts, Decide(Rejected))
	if _, by = plan(t, r, b); by["a"].Collection != versions || by["d"].Folder != "unsorted/documents" {
		t.Fatalf("%+v", by)
	}
	// Only accepted ones count on request.
	if p := Organize(Look(r, &Book{}, nil), true); slices.ContainsFunc(p.Items, func(x PlannedFile) bool { return x.Collection != "" }) {
		t.Fatalf("%+v", p.Items)
	}
	// A preferred copy gets the place.
	do(t, r, b, idOf(t, r, Files), Prefer("a2"))
	if _, by = plan(t, r, b); by["a"].Folder != folderCopies || by["a2"].Collection != versions {
		t.Fatalf("%+v", by)
	}
}

func TestPlanKeepsChangedFiles(t *testing.T) {
	r := sample()
	p := Organize(Look(r, &Book{}, map[string]string{"b": "it changed"}), false)
	for _, x := range p.Items {
		if (x.Action == Keep) != (x.ID == "b") {
			t.Errorf("%+v", x)
		}
	}
}

func TestPlanNumbersTakenNames(t *testing.T) {
	fs := files("a b c")
	for i, n := range []string{"Report.pdf", "report.pdf", "report-2.pdf"} {
		fs[i].Filename = n
	}
	fs = append(fs, file("d"), file("e"))
	fs[3].Filename, fs[3].Path = "", "/r/CON.txt"
	fs[4].Filename, fs[4].Path = "", "/r/a:b\u202e"+strings.Repeat("é", 200)+".pdf"
	_, by := plan(t, report(fs, relate.Result{}), &Book{})
	names := map[string]bool{}
	for _, x := range by {
		names[strings.ToLower(x.Filename)] = true
	}
	if len(names) != 5 || by["b"].Collided != "report.pdf" || by["d"].Filename == "CON.txt" || by["e"].NameFrom != "present name, made safe" {
		t.Fatalf("%+v", by)
	}
}

func TestDamagedFilesGoAside(t *testing.T) {
	r := report(files("a b c"), relate.Result{Relations: []relate.Relation{link("b", "a", relate.PrefixOf, "cut-off")}})
	if _, by := plan(t, r, &Book{}); by["b"].Folder != folderDamaged || by["a"].Folder != "unsorted/documents" {
		t.Fatalf("%+v", by)
	}
}

func TestCheckRefuses(t *testing.T) {
	r := sample()
	for name, spoil := range map[string]func(*Plan){
		"schema":          func(p *Plan) { p.Schema = "x" },
		"traversal":       func(p *Plan) { p.Items[0].Folder = "a/../../b" },
		"traversal name":  func(p *Plan) { p.Items[0].Filename = ".." },
		"absolute":        func(p *Plan) { p.Items[0].Folder = "/etc" },
		"drive":           func(p *Plan) { p.Items[0].Folder = "C:/x" },
		"backslash":       func(p *Plan) { p.Items[0].Folder = `a\b` },
		"share":           func(p *Plan) { p.Items[0].Folder = "//host/share" },
		"no folder":       func(p *Plan) { p.Items[0].Folder = "" },
		"empty level":     func(p *Plan) { p.Items[0].Folder = "a//b" },
		"separator":       func(p *Plan) { p.Items[0].Filename = "a/b" },
		"reserved":        func(p *Plan) { p.Items[0].Filename = "nul.txt" },
		"reserved folder": func(p *Plan) { p.Items[0].Folder = "aux" },
		"dot at the end":  func(p *Plan) { p.Items[0].Folder = "a." },
		"hidden":          func(p *Plan) { p.Items[0].Filename = ".bashrc" },
		"invisible":       func(p *Plan) { p.Items[0].Filename = "a\u202egpj.exe" },
		"control":         func(p *Plan) { p.Items[0].Filename = "a\nb" },
		"not composed":    func(p *Plan) { p.Items[0].Filename = "e\u0301.pdf" },
		"long name":       func(p *Plan) { p.Items[0].Filename = strings.Repeat("a", 300) },
		"long path":       func(p *Plan) { p.Items[0].Folder = strings.Repeat("a", 100) + "/" + strings.Repeat("b", 100) },
		"deep":            func(p *Plan) { p.Items[0].Folder = "a/b/c/d/e" },
		"same place": func(p *Plan) {
			p.Items[1].Folder, p.Items[1].Filename = p.Items[0].Folder, strings.ToUpper(p.Items[0].Filename)
		},
		"file is a folder": func(p *Plan) { p.Items[0].Folder, p.Items[0].Filename, p.Items[1].Folder = "x", "y", "x/y" },
		"two spellings":    func(p *Plan) { p.Items[0].Folder, p.Items[1].Folder = "Survey", "survey" },
		"unknown source":   func(p *Plan) { p.Items[0].ID = "nobody" },
		"other path":       func(p *Plan) { p.Items[0].Source = "/etc/passwd" },
		"other content":    func(p *Plan) { p.Items[0].SHA256 = "x" },
		"twice":            func(p *Plan) { p.Items[1] = p.Items[0] },
		"missing":          func(p *Plan) { p.Items = p.Items[1:] },
		"action":           func(p *Plan) { p.Items[0].Action = "delete" },
	} {
		p, _ := plan(t, r, &Book{})
		spoil(&p)
		if wrong, _ := Check(&p, r); len(wrong) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
}

func FuzzCheckPath(f *testing.F) {
	for _, s := range []string{"a/b", "../x", "/", "a\\b", "C:", "a/./b", "\u202e", "con"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, folder, name string) {
		if checkPath(folder, name) != nil {
			return
		}
		full := folder + "/" + name
		if strings.HasPrefix(full, "/") || strings.ContainsAny(full, "\\:\x00") || slices.Contains(strings.Split(full, "/"), "..") || len(full) > pathBytes {
			t.Fatalf("%q was accepted", full)
		}
	})
}

// Any name that a file system allows must lead to a valid plan.
func FuzzPlanNames(f *testing.F) {
	for _, s := range []string{"a.pdf", "a." + strings.Repeat("b", 118), strings.Repeat("-", 119), "\ufe0f.x", "con", ". .", "e\u0301", strings.Repeat("\u0301", 60), "\xff\xfe"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		fs := files("a b c")
		fs[0].Path, fs[0].Filename, fs[1].Path, fs[1].Filename = "/r/"+a, "", "/r/"+b, b
		fs[0].Names = []borrow.Name{titled(a, true)}
		r := report(fs, relate.Result{Relations: []relate.Relation{link("b", "a", relate.TextWithin, "part-of")}})
		p := Organize(Look(r, &Book{}, nil), false)
		if wrong, _ := Check(&p, r); len(wrong) > 0 {
			t.Fatalf("%q %q: %+v", a, b, wrong)
		}
	})
}
