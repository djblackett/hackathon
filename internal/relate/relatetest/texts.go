package relatetest

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"sync"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

const (
	Prose      Workload = "texts-unique"      // no text has anything in common with another
	Versions   Workload = "texts-versions"    // 1 text in 10 has a changed version
	Families   Workload = "texts-families"    // 40 filled-in copies of each form
	OneForm    Workload = "texts-one-form"    // everything is one form
	Notices    Workload = "texts-notice"      // every text ends with one notice
	Repetitive Workload = "texts-repetitive"  // short texts out of the same 50 words
	SameTexts  Workload = "texts-same"        // ten texts, each stored in very many files
	Chained    Workload = "texts-overlapping" // each text shares a part with the next
	Clusters   Workload = "texts-clusters"    // 20 versions of each text
	Longer     Workload = "texts-long"        // 20,000 words each
)

// TextWorkloads are the collections of texts.
var TextWorkloads = []Workload{Prose, Versions, Families, OneForm, Notices, Repetitive, SameTexts, Chained, Clusters, Longer}

var words = func() (out []string) {
	r := rand.New(rand.NewPCG(1, 1))
	for range 20000 {
		w := ""
		for range 2 + r.IntN(3) {
			w += string("bcdfghklmnprstvw"[r.IntN(16)]) + string("aeiou"[r.IntN(5)])
		}
		out = append(out, w)
	}
	return out
}()

func say(b *strings.Builder, seed uint64, n, from int) {
	r := rand.New(rand.NewPCG(seed, 9))
	for range n {
		b.WriteString(words[r.IntN(from)])
		b.WriteByte(' ')
	}
}

func text(w Workload, i int) string {
	var b strings.Builder
	n := uint64(i)
	switch w {
	case Versions:
		if i%10 == 1 { // a version of the text before it
			say(&b, 1000+n-1, 360, len(words))
			say(&b, 1<<40+n, 40, len(words))
			break
		}
		say(&b, 1000+n, 400, len(words))
	case Families, OneForm:
		form := n / 40
		if w == OneForm {
			form = 0
		}
		r := rand.New(rand.NewPCG(n, 5))
		for f := range uint64(12) {
			say(&b, 1<<41+form*100+f, 20, len(words))
			fmt.Fprintf(&b, "%d ", r.IntN(1e6))
		}
	case Notices:
		say(&b, 1000+n, 200, len(words))
		say(&b, 1, 120, len(words))
	case Repetitive:
		say(&b, 1000+n, 30+i%40, 50)
	case SameTexts:
		say(&b, n%10, 400, len(words))
	case Chained:
		say(&b, 1000+n, 150, len(words))
		say(&b, 1000+n+1, 150, len(words))
	case Clusters:
		for part := range uint64(20) {
			seed := 1<<42 + n/20*100 + part
			if part == n%20 {
				seed = 1<<43 + n
			}
			say(&b, seed, 20, len(words))
		}
	case Numbered, OneFamily:
		numbered(&b, w, n)
	case Longer:
		say(&b, 1000+n, 20000, len(words))
	default:
		say(&b, 1000+n, 400, len(words))
	}
	return b.String()
}

// Texts returns n files with signatures of made-up texts, the same ones every
// time. n must be a multiple of 1000.
func Texts(w Workload, n, most int) []relate.File {
	out := make([]relate.File, n)
	key := make([]byte, 32)
	each(n, func(i int) {
		f := file(i, sum("text", i))
		t := textprint.Sign(textprint.Document{Format: "txt", Class: textprint.Prose, Blocks: []textprint.Block{{Text: text(w, i)}}}, key)
		t.Thin(most)
		f.Text = &t
		out[i] = f
	})
	return out
}

// each calls do for 0 to n-1 on all processors.
func each(n int, do func(int)) {
	next := make(chan int)
	var group sync.WaitGroup
	for range runtime.NumCPU() {
		group.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	group.Wait()
}

// TextCounts are the statements that a collection of texts was built for.
type TextCounts struct{ Same, Templates, Passages, Relations int }

// TextTruth returns them.
func TextTruth(w Workload, n int) TextCounts {
	switch w {
	case Versions:
		return TextCounts{Relations: n / 10}
	case Families:
		return TextCounts{Templates: n / 40}
	case OneForm:
		return TextCounts{Templates: 1}
	case Notices:
		return TextCounts{Passages: 1}
	case SameTexts:
		return TextCounts{Same: 10}
	case Chained:
		return TextCounts{Relations: n - 1}
	}
	return TextCounts{}
}

// GotTexts counts what a result says.
func GotTexts(r *relate.Result) TextCounts {
	return TextCounts{len(r.Texts), len(r.Templates), len(r.Passages), len(r.Relations)}
}

// Named reports whether a workload is one of texts.
func (w Workload) Named() bool { return strings.HasPrefix(string(w), "texts-") }
