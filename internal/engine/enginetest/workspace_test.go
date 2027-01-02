package enginetest

import (
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
)

func TestMain(m *testing.M) { app.WorkerMain(); m.Run() }

// A made workspace has to open as a finished scan does, with everything that
// measurements are meant to cover.
func TestAWorkspaceIsComplete(t *testing.T) {
	dir := t.TempDir()
	made, err := Write(t.Context(), dir, Options{Files: 600, Equal: 60, Hub: 40})
	if err != nil {
		t.Fatal(err)
	}
	c, err := engine.At(dir).OpenCatalog()
	if err != nil {
		t.Fatal(err)
	}
	all := engine.Window{Limit: 100}
	files := c.Facets()
	copies, _ := c.Duplicates(engine.CopyQuery{Window: all})
	families, _ := c.Families(engine.FamilyQuery{Window: all})
	groups, err := c.Collections(engine.CollectionQuery{}, all)
	if err != nil {
		t.Fatal(err)
	}
	if files.Files != 600 || files.Damaged == 0 || files.NotRead == 0 || copies.Total != made.Copies || copies.Total == 0 || families.Total != made.Families || families.Total == 0 || groups.Total != made.Collections || groups.Total == 0 {
		t.Fatalf("%+v %+v", made, files)
	}
	d, err := c.File(made.Borrower)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Row.Borrowed || d.Offers == nil || d.Offers.Borrowed[0].Source != made.Lender {
		t.Errorf("no borrowed name: %+v", d.Row)
	}
	if d, err = c.File(made.Hub); err != nil || d.Related < 39 {
		t.Errorf("%d relations of the hub, %v", d.Related, err)
	}
	if p, err := c.Copies(made.Equal, all); err != nil || p.Total != 59 {
		t.Errorf("%d copies, %v", p.Total, err)
	}
	if n, err := Size(dir); err != nil || n < 600_000 {
		t.Errorf("%d bytes, %v", n, err)
	}
}
