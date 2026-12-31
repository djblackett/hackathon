package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/collect"
)

func collectOf(t *testing.T, c CollectScan) collect.Report {
	t.Helper()
	if c.Verify == "" {
		c.Verify = VerifyChecksum
	}
	c.Workers = 2
	r, err := Collect(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCollect(t *testing.T) {
	dir, names, relations := related(t)
	r := collectOf(t, CollectScan{Analyses: []string{names}, Relations: relations})
	if !r.Complete || len(r.Files) != 3 || len(r.Collections) != 1 || r.Collections[0].Kind != collect.Text || r.Collections[0].Name != "regional-population-report" || r.Summary.Unassigned != 1 {
		t.Fatalf("%+v", r)
	}
	// A changed file is left out with everything that rests on it.
	if err := os.WriteFile(filepath.Join(dir, "b.html"), []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "c.bin")); err != nil {
		t.Fatal(err)
	}
	r = collectOf(t, CollectScan{Analyses: []string{names}, Relations: relations})
	if r.Complete || len(r.Files) != 1 || len(r.Left) != 2 || len(r.Collections) != 0 {
		t.Fatalf("%+v", r)
	}
	if r = collectOf(t, CollectScan{Analyses: []string{names}, Relations: relations, Verify: VerifyNone}); len(r.Files) != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestCollectRefusesOtherReports(t *testing.T) {
	_, names, relations := related(t)
	junk := write(t, filepath.Join(t.TempDir(), "junk.json"), []byte(`{"schema":"x"`))
	for name, c := range map[string]CollectScan{
		"none": {}, "swapped": {Analyses: []string{relations}, Relations: names}, "damaged": {Analyses: []string{names}, Relations: junk},
		"combined": {Analyses: []string{names}, Relations: relations, Combined: names}, "damaged combined": {Analyses: []string{names}, Relations: relations, Combined: junk},
		"verify": {Analyses: []string{names}, Relations: relations, Verify: "x"},
	} {
		c.Workers = 2
		if c.Verify == "" {
			c.Verify = VerifySize
		}
		if _, err := Collect(t.Context(), c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestReviewFiles(t *testing.T) {
	_, names, relations := related(t)
	r := Review{Dir: filepath.Join(t.TempDir(), "review")}
	if err := r.Make(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Collections(); err == nil || !strings.Contains(err.Error(), "run collections scan") {
		t.Error(err)
	}
	report := collectOf(t, CollectScan{Analyses: []string{names}, Relations: relations})
	if err := r.Write(CollectionsFile, report, true); err != nil {
		t.Fatal(err)
	}
	back, err := r.Collections()
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(report)
	b, _ := json.Marshal(back)
	if string(a) != string(b) {
		t.Error("the report changed on its way through a file")
	}
	for name, spoil := range map[string]func(*collect.Report){
		"member": func(c *collect.Report) { c.Collections[0].Members[0].File = "x" },
		"empty":  func(c *collect.Report) { c.Collections[0].Members = nil },
		"null":   func(c *collect.Report) { c.Collections[0] = nil },
		"rules":  func(c *collect.Report) { c.Rules = "collect-0" },
	} {
		var c collect.Report
		if err := json.Unmarshal(a, &c); err != nil {
			t.Fatal(err)
		}
		spoil(&c)
		if err := r.Write(CollectionsFile, c, true); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Collections(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, bad := range []string{`{`, `{"schema":"x"}`, `{"schema":"collection-decisions-1","decisions":[{"colection":"x"}]}`, `{"schema":"collection-decisions-1"} {}`} {
		write(t, r.File(DecisionsFile), []byte(bad))
		if _, err := r.Book(); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, bad := range []string{`{`, `{"schema":"organization-1","items":[{"foldr":"x"}]}`} {
		if _, err := ReadPlan(write(t, r.File(PlanFile), []byte(bad))); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}
