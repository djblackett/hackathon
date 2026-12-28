// Command bench measures the relation engine on made-up signatures. It reads
// no files, so it says nothing about the time for hashing real ones.
//
//	go run ./evaluation/relate/bench <workload> <signatures>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/relate/relatetest"
)

func used() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("a workload and a number of signatures are needed")
	}
	n, err := strconv.Atoi(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	w := relatetest.Workload(os.Args[1])
	files := relatetest.Files(w, n)
	parts := 0
	for _, f := range files {
		if f.Inside != nil {
			parts += len(f.Inside.Parts)
		}
	}
	runtime.GC()
	before, peak, stop, done := used(), uint64(0), make(chan bool), make(chan bool)
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				peak = max(peak, used())
			}
		}
	}()
	begin := time.Now()
	r, err := relate.Relate(context.Background(), files)
	if err != nil {
		log.Fatal(err)
	}
	took := time.Since(begin)
	begin = time.Now()
	b, err := json.Marshal(r)
	if err != nil {
		log.Fatal(err)
	}
	written := time.Since(begin)
	peak = max(peak, used())
	close(stop)
	<-done
	got := relatetest.Counts{Groups: r.Summary.Groups, Instances: r.Summary.Instances, Holds: r.Summary.Relations[relate.Holds][relate.Proven], Likely: r.Summary.Relations[relate.Describes][relate.Likely], Insufficient: r.Summary.Relations[relate.Describes][relate.Insufficient]}
	phases := map[string]float64{}
	for k, d := range r.Took {
		phases[k] = ms(d)
	}
	out := map[string]any{"workload": w, "signatures": n, "components": parts, "relate_ms": ms(took), "phases_ms": phases, "report_ms": ms(written), "report_mb": float64(len(b)) / 1e6,
		"signatures_mb": float64(before) / 1e6, "added_mb": float64(max(peak, before)-before) / 1e6, "groups": len(r.Copies), "relations": len(r.Relations), "correct": got == relatetest.Truth(w, n)}
	b, err = json.Marshal(out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(b))
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
