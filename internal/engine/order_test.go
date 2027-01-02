package engine_test

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/collect"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

var strongest = []relate.Strength{relate.Proven, relate.Likely, relate.Possible, relate.Insufficient}

// The strongest relations come first, whatever their letters, then the larger
// groups. Every page is part of one order.
func TestCollectionsAreSortedByMeaning(t *testing.T) {
	c, _ := grouped(t)
	list := func(q engine.CollectionQuery) []engine.CollectionRow {
		var out []engine.CollectionRow
		for {
			p, err := c.Collections(q, page(len(out), 7))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p.Items...)
			if len(out) >= p.Total {
				return out
			}
		}
	}
	all := list(engine.CollectionQuery{Sort: engine.ByFirm, Descending: true})
	if all[0].Strength != relate.Proven || all[len(all)-1].Strength == relate.Proven {
		t.Fatal("made-up collections need several strengths", all[0], all[len(all)-1])
	}
	for i := 1; i < len(all); i++ {
		a, b := all[i-1], all[i]
		if n := cmp.Or(slices.Index(strongest, a.Strength)-slices.Index(strongest, b.Strength), b.Files-a.Files); n > 0 {
			t.Fatalf("%s %d before %s %d", a.Strength, a.Files, b.Strength, b.Files)
		} else if n == 0 && a.Name == "" && b.Name != "" {
			t.Fatal("an untitled one before one with a title")
		}
	}
	keys := map[engine.Sort]func(engine.CollectionRow) int{
		engine.ByFiles: func(x engine.CollectionRow) int { return x.Files },
		engine.ByKind:  func(x engine.CollectionRow) int { return slices.Index(collect.Kinds, x.Kind) },
		engine.ByDoubt: func(x engine.CollectionRow) int {
			if x.Doubtful {
				return 1
			}
			return 0
		},
		engine.ByFirm:     func(x engine.CollectionRow) int { return -slices.Index(strongest, x.Strength) },
		engine.ByDecision: func(x engine.CollectionRow) int { return 0 },
	}
	for by, key := range keys {
		for _, down := range []bool{false, true} {
			got := list(engine.CollectionQuery{Sort: by, Descending: down})
			if len(got) != len(all) {
				t.Fatal(by, len(got), len(all))
			}
			if !slices.IsSortedFunc(got, func(a, b engine.CollectionRow) int {
				if down {
					a, b = b, a
				}
				return key(a) - key(b)
			}) {
				t.Errorf("not sorted by %s, down %v", by, down)
			}
			if again := list(engine.CollectionQuery{Sort: by, Descending: down}); !reflect.DeepEqual(got, again) {
				t.Errorf("%s depends on chance", by)
			}
		}
	}
	// Those without a title come last in both directions.
	for _, down := range []bool{false, true} {
		got := list(engine.CollectionQuery{Sort: engine.ByName, Descending: down})
		first := slices.IndexFunc(got, func(x engine.CollectionRow) bool { return x.Name == "" })
		if first <= 0 || slices.ContainsFunc(got[first:], func(x engine.CollectionRow) bool { return x.Name != "" }) {
			t.Error("untitled ones are not at the end", first, down)
		}
	}
	if _, err := c.Collections(engine.CollectionQuery{Sort: "usefulness"}, page(0, 1)); err == nil {
		t.Error("an unknown order was accepted")
	}
}

func TestCopiesAndFamiliesAreSortedAndFound(t *testing.T) {
	c, _ := grouped(t)
	usual, err := c.Duplicates(engine.CopyQuery{Window: page(0, 1000)})
	if err != nil {
		t.Fatal(err)
	}
	extra, err := c.Duplicates(engine.CopyQuery{Sort: engine.ByExtra, Descending: true, Window: page(0, 1000)})
	if err != nil || extra.Total != usual.Total {
		t.Fatal(err, extra.Total, usual.Total)
	}
	for by, key := range map[engine.Sort]func(engine.CopyRow) int64{
		engine.ByFiles: func(x engine.CopyRow) int64 { return int64(x.Files) }, engine.BySize: func(x engine.CopyRow) int64 { return x.Bytes },
		engine.ByTotal: func(x engine.CopyRow) int64 { return x.Total }, engine.ByExtra: func(x engine.CopyRow) int64 { return x.Extra }, engine.ByNamed: func(x engine.CopyRow) int64 { return int64(x.Named) },
	} {
		got, err := c.Duplicates(engine.CopyQuery{Sort: by, Window: page(0, 1000)})
		if err != nil || got.Total != usual.Total || !slices.IsSortedFunc(got.Items, func(a, b engine.CopyRow) int { return cmp.Compare(key(a), key(b)) }) {
			t.Error(by, err)
		}
	}
	path := usual.Items[0].Path
	got, err := c.Duplicates(engine.CopyQuery{Text: strings.ToUpper(path), Window: page(0, 10)})
	if err != nil || got.Total != 1 || got.Items[0].Path != path {
		t.Error("a group is not found by its path", err, got.Total)
	}
	stated := []string{"none", "partial", "complete"}
	for by, key := range map[engine.Sort]func(engine.FamilyRow) int{
		engine.ByStated: func(x engine.FamilyRow) int { return slices.Index(stated, x.Order) }, engine.ByConflict: func(x engine.FamilyRow) int { return len(x.Conflicts) },
		engine.ByFirm: func(x engine.FamilyRow) int { return -slices.Index(strongest, x.Reading.Strength) },
	} {
		got, err := c.Families(engine.FamilyQuery{Sort: by, Descending: true, Window: page(0, 1000)})
		if err != nil || len(got.Items) == 0 || !slices.IsSortedFunc(got.Items, func(a, b engine.FamilyRow) int { return key(b) - key(a) }) {
			t.Error(by, err)
		}
	}
	if files, err := c.Files(engine.FileQuery{Sort: engine.ByCare, Descending: true, Window: page(0, 1)}); err != nil || files.Items[0].Review != "check" {
		t.Error("files that need a close look are not first", err)
	}
}

// A label only repeats what all proposed names begin with. It is never given to
// a group that has a title.
func TestLabelsAreNoTitles(t *testing.T) {
	c, _ := grouped(t)
	p, err := c.Families(engine.FamilyQuery{Window: page(0, 1000)})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range p.Items {
		if f.Label == "" {
			continue
		}
		if n++; f.Title != "" {
			t.Fatal("both a title and a label", f)
		}
		d, err := c.Family(f.ID, page(0, 1000))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range d.Members.Items {
			if m.File.Borrowed || !strings.HasPrefix(m.File.Proposed, f.Label) {
				t.Fatalf("%q is not what %q begins with", f.Label, m.File.Proposed)
			}
		}
	}
	t.Log(n, "labels")
}
