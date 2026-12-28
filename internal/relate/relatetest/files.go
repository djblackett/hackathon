// Package relatetest makes up signatures of large collections, for tests and
// measurements. No file exists behind them.
package relatetest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// Workload is a kind of collection.
type Workload string

const (
	Unique   Workload = "mostly-unique" // 1 file in 50 has a copy
	Small    Workload = "small-groups"  // everything exists three times
	Huge     Workload = "huge-groups"   // three contents make up nine tenths
	Repeated Workload = "repeated-ids"  // every file claims one of ten ids
	Embedded Workload = "embedded"      // a tenth are containers of 100 components
	Mixed    Workload = "mixed"         // a bit of everything
)

var Workloads = []Workload{Unique, Small, Huge, Repeated, Embedded, Mixed}

// Counts are the relations a workload was built with.
type Counts struct{ Groups, Instances, Holds, Likely, Insufficient int }

func sum(kind string, i int) string {
	h := sha256.Sum256([]byte(kind + strconv.Itoa(i)))
	return hex.EncodeToString(h[:])
}

func file(i int, content string) relate.File {
	name := fmt.Sprintf("f%07d.jpg", i)
	folder := fmt.Sprintf("recup_dir.%d", i/500+1)
	return relate.File{ID: fmt.Sprintf("%016x", i), Path: folder + "/" + name, Name: name, Folder: folder, Bytes: 4096, Content: content, Usual: "jpg", Place: strconv.Itoa(i)}
}

// kind maps a file of the mixed workload to the workload it is taken from.
func kind(w Workload, i int) Workload {
	if w != Mixed {
		return w
	}
	return Workloads[i/1000%5]
}

// Files returns n signatures, the same ones every time. n must be a multiple
// of 1000.
func Files(w Workload, n int) []relate.File {
	out := make([]relate.File, n)
	for i := range out {
		block, at := i/1000, i%1000
		k := kind(w, i)
		content := sum("alone", i)
		switch k {
		case Unique:
			if at >= 980 {
				content = sum("alone", block*1000+at-980)
			}
		case Small:
			if at < 999 {
				content = sum("small", block*1000+at/3)
			}
		case Huge:
			if at < 900 {
				content = sum("huge", at%3)
			}
		}
		f := file(i, content)
		switch k {
		case Repeated:
			// Ten photos claim each id, so a sidecar for it cannot be placed.
			// Every tenth file is a sidecar, half of them with an id of its own photo.
			f.Inside = &relate.Inside{Version: "made-up", Kind: "jpeg", Outcome: relate.Whole, Document: sum("id", at%10)}
			switch {
			case at < 50:
				f.Inside.Document = sum("own id", i)
			case at >= 900 && at < 950:
				f.Inside = sidecar(sum("own id", i-900))
			case at >= 950:
				f.Inside = sidecar(sum("id", at%10))
			}
		case Embedded:
			// 100 containers of 100 components, of which 5 are files here.
			if at < 100 {
				f.Inside = &relate.Inside{Version: "made-up", Kind: "zip", Outcome: relate.Whole}
				for c := range 100 {
					part := relate.Part{Content: sum("part", i*100+c), Bytes: 4096, At: "part " + strconv.Itoa(c)}
					if c < 5 {
						part.Content = sum("alone", block*1000+100+at*5+c)
					}
					f.Inside.Parts = append(f.Inside.Parts, part)
				}
			}
		}
		out[i] = f
	}
	return out
}

func sidecar(id string) *relate.Inside {
	return &relate.Inside{Version: "made-up", Kind: "xmp", Outcome: relate.Whole, Claims: []relate.Claim{{Type: relate.Describes, At: "xmp", Document: id}}}
}

// Truth is what Files built in.
func Truth(w Workload, n int) (c Counts) {
	huge := 0
	for block := range n / 1000 {
		switch kind(w, block*1000) {
		case Unique:
			c.Groups, c.Instances = c.Groups+20, c.Instances+40
		case Small:
			c.Groups, c.Instances = c.Groups+333, c.Instances+999
		case Huge:
			huge = 3
			c.Instances += 900
		case Repeated:
			c.Likely, c.Insufficient = c.Likely+50, c.Insufficient+50
		case Embedded:
			c.Holds += 500
		}
	}
	c.Groups += huge
	return c
}
