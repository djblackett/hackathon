package engine

import (
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"time"
)

// TestMeasureCatalog measures a workspace that evaluation/engine/scale.py
// made. It prints JSON and judges nothing.
func TestMeasureCatalog(t *testing.T) {
	dir := os.Getenv("ENGINE_SCALE")
	if dir == "" {
		t.Skip("needs ENGINE_SCALE, a workspace to measure")
	}
	heap := func() float64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc) / (1 << 20)
	}
	out := map[string]any{}
	before, begin := heap(), time.Now()
	c, err := At(dir).OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	out["open_ms"] = float64(time.Since(begin).Microseconds()) / 1000
	out["heap_mb"] = heap() - before
	out["files"], out["collections"] = len(c.rows), len(c.Review().View().Items)
	page := Window{Offset: len(c.rows) / 2, Limit: 200}
	mid := c.rows[len(c.rows)/2].ID
	group := c.Review().View().Items[0].ID
	// The file with the most relations, and the largest group of equal files.
	hub, most := mid, 0
	for _, r := range c.rows {
		n := 0
		kins, err := c.Kins(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		for kin, k := range kins {
			if kin != KinEqual {
				n += k
			}
		}
		if n > most {
			hub, most = r.ID, n
		}
	}
	equal, err := c.Duplicates(CopyQuery{Window: Window{Limit: 1}})
	if err != nil {
		t.Fatal(err)
	}
	queries := map[string]func() error{}
	if most > 0 {
		out["relations of one file, most"] = most
		kin, n := Kin(""), 0
		kins, _ := c.Kins(hub)
		for k, x := range kins {
			if k != KinEqual && x > n {
				kin, n = k, x
			}
		}
		last := Window{Offset: max(0, n-10), Limit: 10}
		links, err := c.Related(hub, kin, last)
		if err != nil {
			t.Fatal(err)
		}
		queries["the file with the most relations"] = func() error { _, err := c.File(hub); return err }
		queries["its relations, last page"] = func() error { _, err := c.Related(hub, kin, last); return err }
		queries["one relation"] = func() error { _, err := c.Link(links.Items[0].ID, Window{Limit: 25}); return err }
	}
	if equal.Total > 0 {
		g := equal.Items[0]
		out["files of one group, most"] = g.Files
		queries["the largest group, last page"] = func() error {
			_, err := c.CopyGroup(g.ID, Window{Offset: max(0, g.Files-25), Limit: 25})
			return err
		}
	}
	for name, f := range map[string]func() error{
		"a page by path":           func() error { _, err := c.Files(FileQuery{Window: page}); return err },
		"a page by proposed name":  func() error { _, err := c.Files(FileQuery{Sort: ByName, Window: page}); return err },
		"a page by size, reversed": func() error { _, err := c.Files(FileQuery{Sort: BySize, Descending: true, Window: page}); return err },
		"text in names":            func() error { _, err := c.Files(FileQuery{Text: "western", Window: page}); return err },
		"copied files":             func() error { _, err := c.Files(FileQuery{Copied: yes(true), Window: page}); return err },
		"files of a collection":    func() error { _, err := c.Files(FileQuery{Collection: group, Window: Window{Limit: 200}}); return err },
		"counts for the filters":   func() error { c.Facets(); return nil },
		"one file":                 func() error { _, err := c.File(mid); return err },
		"duplicate groups":         func() error { _, err := c.Duplicates(CopyQuery{Window: Window{Limit: 200}}); return err },
		"version families":         func() error { _, err := c.Families(FamilyQuery{Window: Window{Limit: 200}}); return err },
		"collections":              func() error { _, err := c.Collections(CollectionQuery{}, Window{Limit: 200}); return err },
		"members":                  func() error { _, err := c.Members(group, Window{Limit: 200}); return err },
	} {
		queries[name] = f
	}
	for name, f := range queries {
		worst := time.Duration(0)
		for range 5 {
			begin := time.Now()
			if err := f(); err != nil {
				t.Fatal(name, err)
			}
			worst = max(worst, time.Since(begin))
		}
		out[name+", worst of 5, ms"] = float64(worst.Microseconds()) / 1000
	}
	b, _ := json.MarshalIndent(out, "", " ")
	t.Logf("%s", b)
}
