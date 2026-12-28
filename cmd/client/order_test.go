package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Files that want one name, in sizes that make later ones finish first.
func crowded(t *testing.T, o options, n int) {
	t.Helper()
	for i := range n {
		fixture(t, o, fmt.Sprintf("%02d.md", i), fmt.Sprintf("# Quarterly budget review\nversion %02d\n%s", i, strings.Repeat("Ordinary supporting detail for the review. ", (n-i)*(i%3)*400)))
	}
}

func TestNamesDoNotDependOnWorkers(t *testing.T) {
	for _, mode := range []string{"dry", "copy", "move"} {
		var want []string
		for _, workers := range []int{1, 3, 8, 8} {
			o := setup(t)
			o.workers, o.dry, o.move = workers, mode == "dry", mode == "move"
			crowded(t, o, 12)
			if !o.move {
				if err := os.MkdirAll(o.output, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(o.output, "quarterly-budget-review.md"), []byte("mine"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var got []string
			for i, e := range runBatch(t, o).Entries {
				got = append(got, e.Status+" "+filepath.Base(e.SourcePath)+" "+filepath.Base(e.DestinationPath))
				if o.dry {
					continue
				}
				if b, err := os.ReadFile(e.DestinationPath); err != nil || !strings.Contains(string(b), fmt.Sprintf("version %02d\n", i)) {
					t.Fatalf("%s: %q does not hold file %d: %v", mode, e.DestinationPath, i, err)
				}
			}
			if !o.move {
				if b, _ := os.ReadFile(filepath.Join(o.output, "quarterly-budget-review.md")); string(b) != "mine" {
					t.Fatal("an existing file was replaced")
				}
			}
			if want == nil {
				want = got
			} else if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("%s with %d workers:\n%s\nwant\n%s", mode, workers, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
	}
}

func TestCancelledPublicationIsReportedAsSuch(t *testing.T) {
	o := setup(t)
	o.workers = 1
	crowded(t, o, 40)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if found, _ := filepath.Glob(filepath.Join(o.output, "*.md")); len(found) > 0 {
				cancel()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	_ = batch(ctx, o)
	copied := 0
	for _, e := range readReport(t, o.reportPath).Entries {
		_, err := os.Stat(e.DestinationPath)
		switch {
		case e.Status == "copied" && err == nil:
			copied++
		case e.Status == "cancelled" && (e.DestinationPath == "" || os.IsNotExist(err)):
		default:
			t.Fatalf("%s is reported as %s: %v", e.SourcePath, e.Status, err)
		}
	}
	if copied == 0 {
		t.Fatal("nothing was copied before cancellation")
	}
}
