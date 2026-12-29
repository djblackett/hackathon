package relatetest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/docfacts"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

const (
	Trade     Workload = "links-trade"         // orders, invoices and deliveries of 200 firms, in projects of 12 files
	OneNumber Workload = "links-one-number"    // one half states one invoice number, the other half refers to it
	OneCode   Workload = "links-one-project"   // everything names one project and one firm
	ManyRefs  Workload = "links-many"          // 200 references in each document
	ShortIDs  Workload = "links-short-numbers" // invoices of many firms that all start to count at 1
	Numbered  Workload = "texts-numbered"      // 20 numbered versions of each text
	OneFamily Workload = "texts-one-family"    // everything is a numbered version of one text
)

// LinkWorkloads are the collections with ids and stated versions.
var LinkWorkloads = []Workload{Trade, OneNumber, OneCode, ManyRefs, ShortIDs, Numbered, OneFamily}

// Linked reports whether a workload needs the options for versions and
// references.
func (w Workload) Linked() bool { return slices.Contains(LinkWorkloads, w) }

// Facts adds to files what their made-up documents state, within a size.
func Facts(w Workload, files []relate.File, most int64) {
	id := func(t relate.IDType, v int, role relate.Role, weak bool) relate.StatedID {
		return relate.StatedID{Type: t, Value: uint64(v) + 1, Role: role, At: "title block", Weak: weak}
	}
	n, key := len(files), make([]byte, 32)
	each(n, func(i int) {
		f := relate.Facts{Scheme: docfacts.Scheme, Key: "k", Whole: true}
		switch w {
		case Trade:
			firm := uint64(i/12%200 + 1)
			f.Orgs = []uint64{firm}
			f.IDs = []relate.StatedID{id(relate.IDProject, i/12, relate.Unsure, false)}
			kinds := []relate.IDType{relate.IDPurchase, relate.IDInvoice, relate.IDDelivery}
			f.IDs = append(f.IDs, id(kinds[i%3], i, relate.Own, false))
			if f.Issuer = firm; i%3 > 0 {
				f.IDs = append(f.IDs, id(kinds[i%3-1], i-1, relate.Refers, false))
			}
		case OneNumber:
			f.Orgs = []uint64{1, uint64(i + 2)}
			f.IDs = []relate.StatedID{id(relate.IDInvoice, 1, []relate.Role{relate.Own, relate.Refers}[i%2], false)}
			f.Issuer = uint64(i + 2)
		case OneCode:
			f.Orgs = []uint64{1}
			f.IDs = []relate.StatedID{id(relate.IDProject, 1, relate.Unsure, false)}
		case ManyRefs:
			f.IDs = []relate.StatedID{id(relate.IDPublication, i, relate.Own, false)}
			for k := range 200 {
				f.IDs = append(f.IDs, id(relate.IDPublication, (i+7*k+1)%n, relate.Refers, false))
			}
		case ShortIDs:
			f.Orgs, f.Issuer = []uint64{uint64(i/50 + 1)}, uint64(i/50+1)
			f.IDs = []relate.StatedID{id(relate.IDInvoice, i%50, relate.Own, true)}
		case Numbered, OneFamily:
			v := i % 20
			if w == OneFamily {
				v = i
			}
			f = docfacts.Read(textprint.Document{Format: "txt", Class: textprint.Prose, Outcome: relate.Whole, Blocks: []textprint.Block{{Text: fmt.Sprintf("Version %d\n", v+1)}, {Text: text(w, i)}}}, key)
		}
		f.Thin(most)
		files[i].Facts = &f
	})
}

// LinkCounts are the statements that such a collection was built for.
type LinkCounts struct{ Refers, Unclear, Groups, Families, Ordered int }

// LinkTruth returns them.
func LinkTruth(w Workload, n int) LinkCounts {
	switch w {
	case Trade:
		return LinkCounts{Refers: n / 3 * 2, Groups: (n + 11) / 12}
	case OneNumber:
		return LinkCounts{Unclear: n / 2}
	case OneCode:
		return LinkCounts{Groups: 1}
	case ManyRefs:
		return LinkCounts{Refers: 200 * n}
	case Numbered:
		return LinkCounts{Families: n / 20, Ordered: n / 20}
	case OneFamily:
		return LinkCounts{Families: 1}
	}
	return LinkCounts{}
}

// GotLinks counts what a result says. Statements that a limit left out are
// added, because the result counts them.
func GotLinks(r *relate.Result) (c LinkCounts) {
	for s, n := range r.Summary.Relations[relate.RefersTo] {
		if s == relate.Insufficient {
			c.Unclear += n
		} else {
			c.Refers += n
		}
	}
	c.Groups, c.Families = len(r.SharedIDs), len(r.Families)
	for _, f := range r.Families {
		if f.Order == "complete" {
			c.Ordered++
		}
	}
	return c
}

func numbered(b *strings.Builder, w Workload, n uint64) {
	family := n / 20
	if w == OneFamily {
		family = 0
	}
	for part := range uint64(20) {
		seed := 1<<44 + family*100 + part
		if part == n%20 {
			seed = 1<<45 + n
		}
		say(b, seed, 20, len(words))
	}
}
