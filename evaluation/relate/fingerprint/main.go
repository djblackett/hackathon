// Command fingerprint compares ways to compare texts on the documents that
// evaluation/relate/texts.py made, and checks how far a sampled signature is
// from the whole one. It prints counts only.
//
//	go run ./evaluation/relate/fingerprint .m3-relate/texts-dev-<recipe>
package main

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"math"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/doctext"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

type about struct {
	Group, Version int
	Case, Family   string
	Quote          any
}

type document struct {
	about
	doc    textprint.Document
	strict string
	words  []string
	sign   relate.Text
}

// label repeats the rules of texts.py.
func label(a, b *document) string {
	switch {
	case a.Group == b.Group && a.Version == b.Version:
		return "equal"
	case a.Group == b.Group:
		c := a.Case
		if c == "form" {
			c = b.Case
		}
		switch c {
		case "part", "cut-off":
			return "part"
		case "noisy":
			return "noisy"
		}
		return "revised"
	case a.Family != "" && a.Family == b.Family:
		switch strings.Split(a.Family, "-")[0] {
		case "web", "source", "report":
			return "frame"
		}
		return "template"
	case a.Quote != nil && a.Quote == b.Quote:
		return "passage"
	}
	return "unrelated"
}

var key = make([]byte, 32)

type set map[uint64]struct{}

func toSet(h []uint64) set {
	s := make(set, len(h))
	for _, x := range h {
		s[x] = struct{}{}
	}
	return s
}

// shares is the larger part of either set that the other has.
func shares(a, b any) float64 {
	p, q := a.(set), b.(set)
	if len(p) > len(q) {
		p, q = q, p
	}
	if len(p) == 0 {
		return 0
	}
	n := 0
	for h := range p {
		if _, ok := q[h]; ok {
			n++
		}
	}
	return float64(n) / float64(len(p))
}

func equal(a, b any) float64 {
	if a == b {
		return 1
	}
	return 0
}

func mix(h, i uint64) uint64 {
	h ^= i * 0x9e3779b97f4a7c15
	h = (h ^ h>>30) * 0xbf58476d1ce4e5b9
	h = (h ^ h>>27) * 0x94d049bb133111eb
	return h ^ h>>31
}

func letters(d *document, n int) []uint64 {
	r := []rune(strings.ToLower(d.strict))
	one := make([]string, len(r))
	for i, c := range r {
		one[i] = string(c)
	}
	return textprint.Prints(one, n, key)
}

type method struct {
	name  string
	make  func(d *document) any
	score func(a, b any) float64
	bytes func(x any) int
}

func eight(x any) int { return 8 * len(x.(set)) }

func words(n int) func(d *document) any {
	return func(d *document) any { return toSet(textprint.Prints(d.words, n, key)) }
}

var methods = []method{
	{"checksum of the strict text", func(d *document) any { return d.sign.Strict }, equal, func(any) int { return 16 }},
	{"checksum of the words", func(d *document) any { return d.sign.Same }, equal, func(any) int { return 16 }},
	{"all runs of 3 words", words(3), shares, eight},
	{"all runs of 4 words", words(4), shares, eight},
	{"all runs of 5 words", words(5), shares, eight},
	{"all runs of 8 words", words(8), shares, eight},
	{"all runs of 9 characters", func(d *document) any { return toSet(letters(d, 9)) }, shares, eight},
	{"all runs of 20 characters", func(d *document) any { return toSet(letters(d, 20)) }, shares, eight},
	{"SimHash, 64 bits", func(d *document) any {
		var c [64]int
		for _, h := range textprint.Prints(d.words, 4, key) {
			for i := range c {
				c[i] += int(h>>i&1)*2 - 1
			}
		}
		var out uint64
		for i, n := range c {
			if n > 0 {
				out |= 1 << i
			}
		}
		return out
	}, func(a, b any) float64 { return 1 - float64(bits.OnesCount64(a.(uint64)^b.(uint64)))/64 }, func(any) int { return 8 }},
	{"MinHash, 128 values", func(d *document) any {
		var m [128]uint64
		for i := range m {
			m[i] = math.MaxUint64
		}
		for _, h := range textprint.Prints(d.words, 4, key) {
			for i := range m {
				m[i] = min(m[i], mix(h, uint64(i)+1))
			}
		}
		return m
	}, func(a, b any) float64 {
		p, q := a.([128]uint64), b.([128]uint64)
		n := 0
		for i := range p {
			if p[i] == q[i] && p[i] != math.MaxUint64 {
				n++
			}
		}
		return float64(n) / 128
	}, func(any) int { return 1024 }},
	{"winnowing, 4 words in windows of 8", func(d *document) any {
		h := textprint.Prints(d.words, 4, key)
		out := set{}
		for i := 0; i+8 <= len(h); i++ {
			out[slices.Min(h[i:i+8])] = struct{}{}
		}
		return out
	}, shares, eight},
	{"one in 8 of the runs of 4 words", func(d *document) any {
		out := set{}
		for _, h := range textprint.Prints(d.words, 4, key) {
			if h < math.MaxUint64/8 {
				out[h] = struct{}{}
			}
		}
		return out
	}, shares, eight},
	{"chunks cut by content, about 32 words", func(d *document) any {
		one := textprint.Prints(d.words, 1, key)
		out, from := set{}, 0
		for i, h := range one {
			if h%32 == 0 && i-from >= 8 || i == len(one)-1 {
				out[textprint.Prints(d.words[from:i+1], i+1-from, key)[0]] = struct{}{}
				from = i + 1
			}
		}
		return out
	}, shares, eight},
	{"structure: headings and lengths of blocks", func(d *document) any {
		var s []string
		for _, b := range d.doc.Blocks {
			n := bits.Len(uint(len(strings.Fields(b.Text))))
			s = append(s, string(rune('a'+n)))
			if b.Heading {
				s[len(s)-1] += "h"
			}
		}
		return toSet(textprint.Prints(s, 4, key))
	}, shares, eight},
	{"the chosen signature", func(d *document) any { return d.sign }, func(a, b any) float64 {
		p, q := a.(relate.Text), b.(relate.Text)
		return max(share(&p, &q))
	}, func(x any) int { b, _ := json.Marshal(x); return len(b) }},
}

// share is what each of two signatures has of the other.
func share(s, t *relate.Text) (from, to float64) {
	limit := uint64(math.MaxUint64) >> max(s.Level, t.Level)
	n, a, b := 0, 0, 0
	for i, j := 0, 0; i < len(s.Prints) || j < len(t.Prints); {
		switch {
		case j == len(t.Prints) || i < len(s.Prints) && s.Prints[i] < t.Prints[j]:
			if s.Prints[i] <= limit {
				a++
			}
			i++
		case i == len(s.Prints) || t.Prints[j] < s.Prints[i]:
			if t.Prints[j] <= limit {
				b++
			}
			j++
		default:
			if s.Prints[i] <= limit {
				n, a, b = n+1, a+1, b+1
			}
			i++
			j++
		}
	}
	if a == 0 || b == 0 {
		return 0, 0
	}
	return float64(n) / float64(a), float64(n) / float64(b)
}

func round(f float64) float64 { return math.Round(f*10000) / 10000 }

func each(n int, do func(i int)) {
	var w sync.WaitGroup
	next := make(chan int)
	for range 12 {
		w.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	w.Wait()
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("the folder of a corpus is needed")
	}
	b, err := os.ReadFile(strings.TrimRight(os.Args[1], "/") + ".json")
	if err != nil {
		log.Fatal(err)
	}
	var stored struct{ Truth map[string]about }
	if err := json.Unmarshal(b, &stored); err != nil {
		log.Fatal(err)
	}
	names := slices.Sorted(maps.Keys(stored.Truth))
	docs := make([]*document, len(names))
	each(len(names), func(i int) {
		d := &document{about: stored.Truth[names[i]]}
		d.doc = doctext.Read(context.Background(), filepath.Join(os.Args[1], names[i]), doctext.Defaults)
		d.strict, d.words, d.sign = textprint.Strict(d.doc), textprint.Words(d.doc), textprint.Sign(d.doc, key)
		docs[i] = d
	})
	docs = slices.DeleteFunc(docs, func(d *document) bool { return len(d.words) < 20 })

	type pair struct {
		a, b int
		what string
	}
	pairs := map[string][]pair{}
	for i := range docs {
		for j := range i {
			if l := label(docs[j], docs[i]); l != "unrelated" {
				pairs[l] = append(pairs[l], pair{j, i, l})
			}
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for len(pairs["unrelated"]) < 50000 {
		i, j := r.IntN(len(docs)), r.IntN(len(docs))
		if i != j && label(docs[i], docs[j]) == "unrelated" {
			pairs["unrelated"] = append(pairs["unrelated"], pair{i, j, "unrelated"})
		}
	}
	out := map[string]any{"documents": len(docs)}
	counts := map[string]int{}
	for l, p := range pairs {
		counts[l] = len(p)
	}
	out["pairs"] = counts

	var table []map[string]any
	for _, m := range methods {
		made := make([]any, len(docs))
		begin := time.Now()
		size := 0
		for i, d := range docs {
			made[i] = m.make(d)
		}
		took := time.Since(begin)
		for _, x := range made {
			size += m.bytes(x)
		}
		scores := map[string][]float64{}
		for l, ps := range pairs {
			s := make([]float64, len(ps))
			each(len(ps), func(i int) { s[i] = m.score(made[ps[i].a], made[ps[i].b]) })
			slices.Sort(s)
			scores[l] = s
		}
		// The score that one unrelated pair in a thousand exceeds.
		u := scores["unrelated"]
		limit := u[len(u)*999/1000]
		found := map[string]float64{}
		for l, s := range scores {
			at, _ := slices.BinarySearchFunc(s, limit, func(x, y float64) int {
				if x > y {
					return 1
				}
				return -1
			})
			found[l] = round(float64(len(s)-at) / float64(len(s)))
		}
		table = append(table, map[string]any{"method": m.name, "limit": round(limit), "found": found, "revised_above_template": round(above(scores["revised"], scores["template"])),
			"bytes": size / len(docs), "microseconds": took.Microseconds() / int64(len(docs))})
	}
	out["methods"] = table

	// The same work with and without an index, one core each.
	begin, alike := time.Now(), 0
	for i := range docs {
		for j := range i {
			if a, b := share(&docs[j].sign, &docs[i].sign); max(a, b) >= .3 {
				alike++
			}
		}
	}
	every := time.Since(begin)
	files := make([]relate.File, len(docs))
	for i, d := range docs {
		id := strconv.Itoa(i)
		files[i] = relate.File{ID: id, Path: id, Name: id, Bytes: 1, Content: strings.Repeat("0", 64-len(id)) + id, Text: &d.sign}
	}
	begin = time.Now()
	got, err := relate.Relate(context.Background(), files)
	if err != nil {
		log.Fatal(err)
	}
	out["all_pairs"] = map[string]any{"pairs": len(docs) * (len(docs) - 1) / 2, "alike": alike, "ms": every.Milliseconds(), "with_index_ms": time.Since(begin).Milliseconds(), "pairs_checked_with_index": got.Summary.Texts.Pairs}

	// How far samples are from the whole. Only pairs with something in common count.
	var some []pair
	for _, l := range []string{"equal", "revised", "part", "noisy", "passage", "template", "frame"} {
		p := pairs[l]
		r.Shuffle(len(p), func(i, j int) { p[i], p[j] = p[j], p[i] })
		some = append(some, p[:min(len(p), 400)]...)
	}
	var samples []map[string]any
	for _, most := range []int{1024, 512, 256, 128, 64, 32} {
		thin := make([]relate.Text, len(docs))
		for i, d := range docs {
			thin[i] = d.sign
			thin[i].Thin(most)
		}
		var off []float64
		called, wrong := map[string]int{}, map[string]int{}
		for _, p := range some {
			s, t := &thin[p.a], &thin[p.b]
			if max(s.Level, t.Level) == 0 || max(docs[p.a].sign.Level, docs[p.b].sign.Level) > 0 {
				continue
			}
			a, b := share(s, t)
			x, y := share(&docs[p.a].sign, &docs[p.b].sign)
			off = append(off, math.Abs(a-x), math.Abs(b-y))
			// An overlap counts from 30 %. It is wrong when it is really below 25 %.
			strength := "possible"
			if n := min(len(s.Prints), len(t.Prints)); n < 12 {
				continue
			} else if n >= 128 {
				strength = "likely"
			}
			if max(a, b) >= .3 {
				called[strength]++
				if max(x, y) < .25 {
					wrong[strength]++
				}
			}
		}
		if len(off) == 0 {
			continue
		}
		slices.Sort(off)
		samples = append(samples, map[string]any{"fingerprints": most, "shares": len(off), "median_error": round(off[len(off)/2]), "error_95": round(off[len(off)*95/100]), "error_most": round(off[len(off)-1]), "overlaps_called": called, "overlaps_wrong": wrong})
	}
	out["samples"] = samples
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", " ")
	if err := e.Encode(out); err != nil {
		log.Fatal(err)
	}
}

// above is the chance that a value of a is larger than one of b, with ties
// half. 0.5 means that the score cannot tell them apart.
func above(a, b []float64) float64 {
	total := 0.0
	for _, x := range a {
		lo, _ := slices.BinarySearch(b, x)
		hi, _ := slices.BinarySearchFunc(b, x, func(y, x float64) int {
			if y > x {
				return 1
			}
			return -1
		})
		total += float64(lo) + float64(hi-lo)/2
	}
	return total / float64(max(1, len(a)*len(b)))
}
