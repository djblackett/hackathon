package engine_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

func made(t *testing.T) (*engine.Catalog, enginetest.Made) {
	t.Helper()
	dir := t.TempDir()
	m, err := enginetest.Write(t.Context(), dir, enginetest.Options{Files: 800, Equal: 120, Hub: 130})
	if err != nil {
		t.Fatal(err)
	}
	c, err := engine.At(dir).OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func page(from, n int) engine.Window { return engine.Window{Offset: from, Limit: n} }

func TestAGroupOfCopiesComesInPages(t *testing.T) {
	c, m := made(t)
	g, err := c.CopyGroup(m.Equal, page(100, 50))
	if err != nil {
		t.Fatal(err)
	}
	if g.Group.Files != 120 || g.Members.Total != 120 || len(g.Members.Items) != 20 || g.Group.Named != 1 {
		t.Errorf("%+v with %d members", g.Group, len(g.Members.Items))
	}
	// Any member leads to the same group.
	other, err := c.CopyGroup(g.Members.Items[3].ID, page(0, 1))
	if err != nil || other.Group.ID != g.Group.ID || other.Members.Items[0].ID != g.Group.ID {
		t.Errorf("%+v, %v", other, err)
	}
	for _, id := range []string{"", "../names.json", m.Borrower} { // the last has no copies
		if _, err := c.CopyGroup(id, page(0, 5)); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// Extra bytes are arithmetic. What a disk would free is known only if somebody
// looked at the storage, and hard links free nothing.
func TestExtraBytesAreNotFreeBytes(t *testing.T) {
	c, _ := made(t)
	all, err := c.Duplicates(engine.CopyQuery{Window: page(0, 1000)})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, g := range all.Items {
		if g.Extra != int64(g.Files-1)*g.Bytes || g.Total != int64(g.Files)*g.Bytes {
			t.Errorf("%+v", g)
		}
		switch g.Files {
		case 2:
			if g.Reclaimable == nil || *g.Reclaimable != g.Extra || g.Linked != 0 {
				t.Errorf("two files: %+v", g)
			}
		case 3:
			if g.Reclaimable == nil || *g.Reclaimable != g.Bytes || g.Linked != 1 {
				t.Errorf("two of three share their storage: %+v", g)
			}
		case 5:
			if g.Reclaimable != nil {
				t.Errorf("nobody looked: %+v", g)
			}
		}
		seen[g.Files] = true
	}
	if !seen[2] || !seen[3] || !seen[5] {
		t.Error(seen)
	}
}

func TestRelatedFilesAreKeptApartByKind(t *testing.T) {
	c, m := made(t)
	kins, err := c.Kins(m.Borrower)
	if err != nil || kins[engine.KinCopy] != 1 || kins[engine.KinEqual] != 0 {
		t.Fatalf("%v, %v", kins, err)
	}
	p, err := c.Related(m.Borrower, engine.KinCopy, page(0, 10))
	if err != nil || p.Total != 1 {
		t.Fatal(p, err)
	}
	x := p.Items[0]
	if x.Type != "prefix-of" || x.Reading != "cut-off" || x.Strength != relate.Proven || x.ReadingStrength != relate.Possible || x.Role != "from" || x.Other == nil || x.Other.ID != m.Lender {
		t.Errorf("%+v", x)
	}
	// From the other side the same relation has the other role.
	p, err = c.Related(m.Lender, engine.KinCopy, page(0, 10))
	if err != nil || !slices.ContainsFunc(p.Items, func(y engine.LinkRow) bool {
		return y.ID == x.ID && y.Role == "to" && y.Other.ID == m.Borrower
	}) {
		t.Errorf("%+v, %v", p.Items, err)
	}
	// Nothing is lost between the kinds.
	d, err := c.File(m.Hub)
	if err != nil {
		t.Fatal(err)
	}
	kins, err = c.Kins(m.Hub)
	if err != nil || kins[engine.KinSimilar] < d.Related {
		t.Errorf("%v of %d, %v", kins, d.Related, err)
	}
	p, err = c.Related(m.Hub, engine.KinSimilar, page(100, 50))
	if err != nil || p.Total != 129 || len(p.Items) != 29 {
		t.Errorf("%d of %d, %v", len(p.Items), p.Total, err)
	}
	if _, err := c.Related("nobody", engine.KinCopy, page(0, 1)); !errors.Is(err, engine.ErrNotFound) {
		t.Error(err)
	}
	if _, err := c.Related(m.Hub, "friends", page(0, 1)); err == nil {
		t.Error("an unknown kind was accepted")
	}
}

func TestALinkTellsItsEvidenceAndLimits(t *testing.T) {
	c, m := made(t)
	p, err := c.Related(m.Borrower, engine.KinCopy, page(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.Link(p.Items[0].ID, page(0, 10))
	if err != nil {
		t.Fatal(err)
	}
	if d.Members.Total != 2 || d.Members.Items[0].File.ID != m.Borrower || d.Members.Items[1].Role != "to" || len(d.Evidence) != 1 || d.Evidence[0].Origin != relate.Compared || len(d.Limits) == 0 || len(d.Reading.Because) != 2 {
		t.Errorf("%+v", d)
	}
	families, err := c.Families(engine.FamilyQuery{Window: page(0, 100)})
	if err != nil {
		t.Fatal(err)
	}
	orders := map[string]bool{}
	for _, f := range families.Items {
		d, err := c.Link(f.ID, page(0, 3))
		if err != nil || d.Kin != engine.KinRelated || d.Members.Total != 5 || len(d.Members.Items) != 3 || d.Order != f.Order || len(d.Conflicts) != len(f.Conflicts) {
			t.Fatalf("%+v, %v", d, err)
		}
		if f.Order == "complete" && (len(d.Steps) != 4 || d.Steps[0].Earlier.Path == "" || d.StepsInAll != 4) {
			t.Errorf("steps: %+v", d.Steps)
		}
		orders[f.Order] = true
	}
	if len(orders) != 3 {
		t.Error(orders)
	}
	for _, id := range []string{"", "relation-0", "relation--1", "relation-999999", "relation-1x", "relation-01", "versions-", "../x", "content-nobody"} {
		if _, err := c.Link(id, page(0, 1)); !errors.Is(err, engine.ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// A reference that fits several files names them all and chooses none.
func TestCandidatesAreNotChosen(t *testing.T) {
	c, _ := made(t)
	files, err := c.Files(engine.FileQuery{Window: page(0, 800)})
	if err != nil {
		t.Fatal(err)
	}
	from, fits := 0, 0
	for _, f := range files.Items {
		p, err := c.Related(f.ID, engine.KinRelated, page(0, 50))
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range p.Items {
			if x.Type != string(relate.RefersTo) {
				continue
			}
			if x.Strength != relate.Insufficient || x.Role == "from" && (x.Other != nil || x.Files != 2) || x.Role == "candidate" && x.Other == nil {
				t.Errorf("%+v", x)
			}
			if x.Role == "from" {
				from++
			} else {
				fits++
			}
		}
	}
	if from == 0 || fits < from {
		t.Errorf("%d references fit %d files", from, fits)
	}
}

// Every borrowed name has to lead back to its source and to the relation.
func TestABorrowedNameLeadsBack(t *testing.T) {
	c, _ := made(t)
	yes := true
	files, err := c.Files(engine.FileQuery{Borrowed: &yes, Window: page(0, 800)})
	if err != nil || files.Total < 20 {
		t.Fatal(files.Total, err)
	}
	kinds := map[string]bool{}
	for _, f := range files.Items {
		d, err := c.File(f.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range d.Offers.Borrowed {
			x, err := c.Link(b.Link, page(0, 1000))
			if err != nil {
				t.Fatalf("%s: %v", b.Link, err)
			}
			kinds[b.Relation] = true
			has := func(id string) bool {
				copies, _ := c.Copies(id, page(0, 1000))
				return slices.ContainsFunc(x.Members.Items, func(m engine.LinkMember) bool {
					return m.File.ID == id || slices.ContainsFunc(copies.Items, func(o engine.FileRow) bool { return o.ID == m.File.ID })
				})
			}
			if !has(b.Source) || !has(f.ID) {
				t.Errorf("%s does not connect %s and %s: %+v", b.Link, b.Source, f.ID, x.Members.Items)
			}
		}
	}
	if !kinds["same-content"] || !kinds["prefix-of"] || !kinds["overlaps-text"] {
		t.Error(kinds)
	}
}

// relate writes a relation once for all copies of a file. Each copy has to
// show it, and to say which one was compared.
func TestCopiesShareTheirRelations(t *testing.T) {
	c := opened(t, []relate.Relation{{Type: relate.Holds, From: "a1", To: "b", Strength: relate.Proven}})
	p, err := c.Related("a2", engine.KinPart, page(0, 10))
	if err != nil || p.Total != 1 || p.Items[0].Through != "a1" || p.Items[0].Other.ID != "b" {
		t.Fatalf("%+v, %v", p.Items, err)
	}
	if p, _ = c.Related("a1", engine.KinPart, page(0, 10)); p.Items[0].Through != "" {
		t.Errorf("%+v", p.Items[0])
	}
}

// What is too uncertain isn't called a copy or a part, whatever was read into it.
func TestUncertainReadingsStaySimilar(t *testing.T) {
	c := opened(t, []relate.Relation{
		{Type: relate.ShowsPart, From: "a1", To: "b", Strength: relate.Insufficient, Reading: &relate.Reading{What: "same-layout", Strength: relate.Insufficient}},
		{Type: relate.LooksLike, From: "a1", To: "b", Strength: relate.Possible, Reading: &relate.Reading{What: "saved-again", Strength: relate.Insufficient}},
		{Type: "a-later-type", From: "a1", To: "b", Strength: relate.Possible},
		{Type: relate.Mentions, From: "a1", To: "missing", Strength: relate.Possible},
	})
	k, err := c.Kins("b")
	if err != nil || k[engine.KinSimilar] != 2 || k[engine.KinRelated] != 1 || k[engine.KinCopy]+k[engine.KinPart] != 0 {
		t.Errorf("%v, %v", k, err)
	}
	// A file that the analysis doesn't list is told, and can't be opened.
	p, err := c.Related("a1", engine.KinRelated, page(0, 10))
	if err != nil || p.Total != 2 || p.Items[1].Other != nil || p.Items[1].Missing != 1 {
		t.Errorf("%+v, %v", p.Items, err)
	}
}

// opened makes a review of a1 and a2, which are equal, and b.
func opened(t *testing.T, relations []relate.Relation) *engine.Catalog {
	t.Helper()
	w := engine.At(t.TempDir())
	files := []app.Analyzed{{ID: "a1", Path: "/x/a1", Bytes: 9, SHA256: "a"}, {ID: "a2", Path: "/x/a2", Bytes: 9, SHA256: "a"}, {ID: "b", Path: "/x/b", Bytes: 7, SHA256: "b"}}
	if err := utils.PrivateJSON(w.File(app.NamesFile), app.Analysis{Schema: app.AnalysisSchema, Complete: true, Files: files}, false); err != nil {
		t.Fatal(err)
	}
	if err := utils.PrivateJSON(w.File(app.RelationsFile), app.Relations{Schema: app.RelationsSchema, Complete: true, Versions: map[string]string{"rules": relate.Version}, Result: relate.Result{Relations: relations}}, false); err != nil {
		t.Fatal(err)
	}
	c, err := w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c
}
