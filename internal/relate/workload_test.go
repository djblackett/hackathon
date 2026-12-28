package relate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/relate/relatetest"
)

func run(t testing.TB, files []relate.File) relate.Result {
	t.Helper()
	r, err := relate.Relate(context.Background(), files)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Every workload states how many relations it was built with.
func TestWorkloads(t *testing.T) {
	for _, w := range relatetest.Workloads {
		files := relatetest.Files(w, 2000)
		r, want := run(t, files), relatetest.Truth(w, 2000)
		got := relatetest.Counts{Groups: r.Summary.Groups, Instances: r.Summary.Instances, Holds: r.Summary.Relations[relate.Holds][relate.Proven], Likely: r.Summary.Relations[relate.Describes][relate.Likely], Insufficient: r.Summary.Relations[relate.Describes][relate.Insufficient]}
		if len(files) != 2000 || got != want {
			t.Errorf("%s: %d files, got %+v, want %+v", w, len(files), got, want)
		}
	}
}

func TestResultIsRepeatableAndCancellable(t *testing.T) {
	files := relatetest.Files(relatetest.Mixed, 3000)
	a, _ := json.Marshal(run(t, files))
	for range 3 {
		if b, _ := json.Marshal(run(t, files)); string(a) != string(b) {
			t.Fatal("two runs differ")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := relate.Relate(ctx, files); err == nil {
		t.Error("cancellation was ignored")
	}
}

func BenchmarkRelate(b *testing.B) {
	for _, w := range relatetest.Workloads {
		for _, n := range []int{1000, 10000, 100000} {
			files := relatetest.Files(w, n)
			b.Run(fmt.Sprintf("%s/%d", w, n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					run(b, files)
				}
			})
		}
	}
}
