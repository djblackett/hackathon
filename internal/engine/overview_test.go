package engine_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

func grouped(t *testing.T) (*engine.Catalog, enginetest.Made) {
	t.Helper()
	dir := t.TempDir()
	m, err := enginetest.Write(t.Context(), dir, enginetest.Options{Files: 900, Equal: 100, Hub: 90, Family: 150})
	if err != nil {
		t.Fatal(err)
	}
	c, err := engine.At(dir).OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

// Every count of the overview leads to a list, and the list has to have as many
// entries as the count says.
func TestEveryCountLeadsToItsFiles(t *testing.T) {
	c, _ := grouped(t)
	o := c.Overview()
	yes, no := true, false
	files := map[string]struct {
		want int
		q    engine.FileQuery
	}{
		"all":         {o.Files, engine.FileQuery{}},
		"own":         {o.Own, engine.FileQuery{Named: &yes, Borrowed: &no}},
		"borrowed":    {o.Borrowed, engine.FileQuery{Borrowed: &yes}},
		"unnamed":     {o.Unnamed, engine.FileQuery{Named: &no}},
		"check":       {o.Review[app.CareCheck], engine.FileQuery{Review: []app.Care{app.CareCheck}}},
		"damaged":     {o.Damaged, engine.FileQuery{Damaged: &yes}},
		"not read":    {o.NotRead, engine.FileQuery{NotRead: &yes}},
		"unreadable":  {o.Unreadable, engine.FileQuery{Findings: []app.Finding{app.Unreadable}}},
		"not reached": {o.NotExamined, engine.FileQuery{Findings: []app.Finding{app.NotExamined}}},
		"reason":      {o.Reasons[0].Files, engine.FileQuery{Reasons: []string{o.Reasons[0].Why}}},
		"equal":       {o.Equal.Files, engine.FileQuery{Copied: &yes}},
		"related":     {o.Related.Files, engine.FileQuery{Related: &yes}},
		"versions":    {o.Related.Versions, engine.FileQuery{Versioned: &yes}},
		"several":     {o.Collections.Several, engine.FileQuery{Several: &yes}},
		"unsettled":   {o.Collections.Unsettled, engine.FileQuery{Unsettled: &yes}},
		"without":     {o.Collections.Without, engine.FileQuery{Collected: &no}},
		"documents":   {o.Types["documents"], engine.FileQuery{Types: []string{"documents"}}},
	}
	for name, x := range files {
		x.q.Window = page(0, 1)
		if p, err := c.Files(x.q); err != nil || p.Total != x.want {
			t.Errorf("%s: %d counted and %d listed, %v", name, x.want, p.Total, err)
		}
		if x.want == 0 && name != "not reached" {
			t.Errorf("%s: the sample has none, so nothing was tested", name)
		}
	}
	if o.Own+o.Borrowed+o.Unnamed != o.Files {
		t.Errorf("%+v", o)
	}
	// The report of collect counts some of this itself.
	s := c.Review().View().Report.Summary
	if s.Several != o.Collections.Several || s.Unassigned != o.Collections.Without || s.Undecided == 0 || o.Collections.Unsettled < s.Undecided {
		t.Errorf("collect says %+v and the overview %+v", s, o.Collections)
	}
	for order, n := range o.Related.Orders {
		if p, err := c.Families(engine.FamilyQuery{Orders: []string{order}, Window: page(0, 1)}); err != nil || p.Total != n || n == 0 {
			t.Errorf("%s: %d and %d, %v", order, n, p.Total, err)
		}
	}
	if p, err := c.Families(engine.FamilyQuery{Contradictory: &yes, Window: page(0, 1)}); err != nil || p.Total != o.Related.Contradictory || p.Total == 0 {
		t.Errorf("%d, %v", p.Total, err)
	}
	for kind, n := range o.Collections.Kinds {
		if p, err := c.Collections(engine.CollectionQuery{Kinds: []collect.Kind{kind}}, page(0, 1)); err != nil || p.Total != n {
			t.Errorf("%s: %d and %d, %v", kind, n, p.Total, err)
		}
	}
	if p, err := c.Collections(engine.CollectionQuery{Doubtful: true}, page(0, 1)); err != nil || p.Total != o.Collections.Doubtful {
		t.Errorf("%d, %v", p.Total, err)
	}
	groups, err := c.Duplicates(engine.CopyQuery{Window: page(0, 1000)})
	if err != nil || groups.Total != o.Equal.Groups {
		t.Errorf("%d, %v", groups.Total, err)
	}
	extra, unlooked := int64(0), 0
	for _, g := range groups.Items {
		extra += g.Extra
		if g.Reclaimable == nil {
			unlooked++
		}
	}
	if extra != o.Equal.Extra || unlooked != o.Equal.Unlooked || o.Equal.Stored >= extra {
		t.Errorf("%d %d and %+v", extra, unlooked, o.Equal)
	}
	if len(o.Parts) != 1 || o.Parts[0].Part != app.PartOCR {
		t.Errorf("only what was missing counts: %+v", o.Parts)
	}
	if len(o.Gaps) < 2 || !slices.ContainsFunc(o.Gaps, func(g engine.Gap) bool { return g.Chosen }) {
		t.Errorf("%+v", o.Gaps)
	}
}

// Without the other reports their counts are missing and not zero.
func TestAnOverviewOfNamesAlone(t *testing.T) {
	w := engine.At(t.TempDir())
	if err := utils.PrivateJSON(w.File(app.NamesFile), app.Analysis{Schema: app.AnalysisSchema, Files: []app.Analyzed{{ID: "a", Path: "/x/a"}}}, false); err != nil {
		t.Fatal(err)
	}
	c, err := w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if o := c.Overview(); o.Related != nil || o.Collections != nil || o.Files != 1 || o.Unnamed != 1 {
		t.Errorf("%+v", o)
	}
	if _, err := c.Family("versions-1", page(0, 1)); !errors.Is(err, engine.ErrNotFound) {
		t.Error(err)
	}
	if _, err := c.Collection("versions-1", page(0, 1)); !errors.Is(err, engine.ErrNotFound) {
		t.Error(err)
	}
	if p, err := c.Families(engine.FamilyQuery{Window: page(0, 1)}); err != nil || p.Total != 0 {
		t.Error(p, err)
	}
}

func TestAFamilyInItsStatedOrder(t *testing.T) {
	c, m := grouped(t)
	d, err := c.Family(m.Ordered, page(0, 100))
	if err != nil {
		t.Fatal(err)
	}
	if d.Places != 60 || d.Members.Total != 60 || d.Silent != 0 || d.Steps != 59 || len(d.Limits) == 0 || d.Collection == "" {
		t.Errorf("%+v", d)
	}
	for i, x := range d.Members.Items { // the report lists the latest first
		if x.Place != i+1 || x.Says == "" || x.File.Path == "" {
			t.Fatalf("%d: %+v", i, x)
		}
		// Each was compared with the first one of the report only.
		if (x.File.ID == d.First.ID) != (len(x.With) == 0) || len(x.With) > 0 && x.With[0].Other.ID != d.First.ID {
			t.Errorf("%d: %+v", i, x.With)
		}
	}
	steps, err := c.FamilySteps(m.Ordered, page(50, 50))
	if err != nil || steps.Total != 59 || len(steps.Items) != 9 || len(steps.Items[0].Because) != 1 {
		t.Errorf("%+v, %v", steps, err)
	}
	// Without an order nothing gets a place, and its pages stay small.
	d, err = c.Family(m.Family, page(125, 50))
	if err != nil || d.Places != 0 || d.Members.Total != 150 || len(d.Members.Items) != 25 || d.Silent != 150 || d.Members.Items[3].Place != 0 || d.Members.Items[3].With == nil {
		t.Errorf("%+v, %v", d, err)
	}
	if p, err := c.Files(engine.FileQuery{Family: m.Family, Window: page(0, 1)}); err != nil || p.Total != 150 {
		t.Error(p.Total, err)
	}
	if _, err := c.Files(engine.FileQuery{Family: "relation-1", Window: page(0, 1)}); !errors.Is(err, engine.ErrNotFound) {
		t.Error(err)
	}
}

func TestFamiliesAreFoundByTheirMembers(t *testing.T) {
	c, m := grouped(t)
	d, err := c.Family(m.Family, page(149, 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{d.Members.Items[0].File.Path, d.Members.Items[0].File.Proposed} {
		p, err := c.Families(engine.FamilyQuery{Text: text, Window: page(0, 10)})
		if err != nil || p.Total != 1 || p.Items[0].ID != m.Family {
			t.Errorf("%q: %+v, %v", text, p, err)
		}
	}
	p, err := c.Families(engine.FamilyQuery{Sort: engine.ByFiles, Descending: true, Window: page(0, 2)})
	if err != nil || p.Items[0].ID != m.Family || p.Items[1].ID != m.Ordered {
		t.Errorf("%+v, %v", p, err)
	}
	for _, q := range []engine.FamilyQuery{{Sort: "age"}, {Orders: []string{"newest"}}} {
		q.Window = page(0, 1)
		if _, err := c.Families(q); err == nil {
			t.Errorf("accepted %+v", q)
		}
	}
}

func TestACollectionTellsWhyAndWhatIsUnclear(t *testing.T) {
	c, m := grouped(t)
	family, err := c.Family(m.Family, page(0, 1))
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.Collection(family.Collection, page(100, 25))
	if err != nil || d.Kind != collect.Versions || d.Link != m.Family || d.Members != 150 || len(d.Page.Items) != 25 || d.Limit == "" || d.Center == nil {
		t.Fatalf("%+v, %v", d, err)
	}
	if x := d.Page.Items[0]; len(x.With) == 0 || x.With[0].Other.ID != d.Center.ID || x.File.Path == "" {
		t.Errorf("%+v", x)
	}
	if _, err := c.Collection(d.ID[:len(d.ID)-2], page(0, 1)); !errors.Is(err, engine.ErrNotFound) {
		t.Errorf("a shortened id: %v", err)
	}
	// A member is found by its path only when asked for.
	path := d.Page.Items[7].File.Path
	for _, anywhere := range []bool{false, true} {
		p, err := c.Collections(engine.CollectionQuery{Text: path, Anywhere: anywhere}, page(0, 10))
		if err != nil || (p.Total > 0) != anywhere {
			t.Errorf("%v: %d, %v", anywhere, p.Total, err)
		}
	}
	p, err := c.Collections(engine.CollectionQuery{Sort: engine.ByFiles, Descending: true}, page(0, 1))
	if err != nil || p.Items[0].ID != d.ID {
		t.Errorf("%+v, %v", p.Items, err)
	}
	// A copy is in the collections of its content, although the report names
	// only one file for it.
	yes := true
	files, err := c.Files(engine.FileQuery{Copied: &yes, Several: &yes, Window: page(0, 100)})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files.Items {
		x, err := c.File(f.ID)
		if err != nil || len(x.Collections) < 2 {
			t.Errorf("%s: %d collections, %v", f.Path, len(x.Collections), err)
		}
	}
	files, err = c.Files(engine.FileQuery{Unsettled: &yes, Window: page(0, 1)})
	if err != nil || files.Total == 0 {
		t.Fatal(files.Total, err)
	}
	if x, err := c.File(files.Items[0].ID); err != nil || len(x.Unsettled) == 0 || x.Unsettled[0].Fits < 2 || len(x.Unsettled[0].Candidates) == 0 {
		t.Errorf("%+v, %v", x.Unsettled, err)
	}
}

// Reports can be wrong or made to harm. None of this may stop the program.
func TestStrangeFamilies(t *testing.T) {
	w := engine.At(t.TempDir())
	files := []app.Analyzed{{ID: "a", Path: "/x/a", SHA256: "a"}, {ID: "b", Path: "/x/b", SHA256: "b"}}
	circle := []relate.Step{{Earlier: "a", Later: "b"}, {Earlier: "b", Later: "a"}, {Earlier: "gone", Later: "gone"}}
	families := []relate.Family{{ID: "empty"}, {ID: "circle", Order: "complete", Files: []string{"a", "b"}, Steps: circle}, {ID: "strangers", Order: "newest", Files: []string{"x", "a", "a"}}}
	if err := utils.PrivateJSON(w.File(app.NamesFile), app.Analysis{Schema: app.AnalysisSchema, Files: files}, false); err != nil {
		t.Fatal(err)
	}
	if err := utils.PrivateJSON(w.File(app.RelationsFile), app.Relations{Schema: app.RelationsSchema, Versions: map[string]string{"rules": relate.Version}, Result: relate.Result{Families: families}}, false); err != nil {
		t.Fatal(err)
	}
	c, err := w.OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	c.Overview()
	for _, sort := range []engine.Sort{"", engine.ByPath, engine.ByName, engine.ByFiles} {
		if p, err := c.Families(engine.FamilyQuery{Text: "", Sort: sort, Window: page(0, 9)}); err != nil || p.Total != 3 {
			t.Error(p, err)
		}
	}
	for _, f := range families {
		if _, err := c.Family(f.ID, page(0, 9)); err != nil {
			t.Error(f.ID, err)
		}
		if _, err := c.FamilySteps(f.ID, page(0, 9)); err != nil {
			t.Error(f.ID, err)
		}
	}
	if d, _ := c.Family("circle", page(0, 9)); d.Places != 0 || d.Members.Items[0].Place != 0 {
		t.Errorf("a circle has no order: %+v", d)
	}
	if d, _ := c.Family("strangers", page(0, 9)); d.Unlisted != 1 || !d.Members.Items[0].Unlisted {
		t.Errorf("%+v", d)
	}
}
